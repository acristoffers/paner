package engine_test

import (
	"context"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/acristoffers/paner/internal/cli"
	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/ipc"
	"github.com/acristoffers/paner/internal/prompt"
)

// The steps call paner as their helper: the test binary plays its part.
func TestMain(m *testing.M) {
	if os.Getenv(ipc.EnvSocket) != "" {
		cli.Execute()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAsker answers from a map of variable (or header) to answer.
type fakeAsker struct {
	mu      sync.Mutex
	answers map[string]string
	asked   []prompt.Question
}

func (f *fakeAsker) Ask(ctx context.Context, q prompt.Question) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, q)
	for _, key := range []string{q.Var, q.Header} {
		if a, ok := f.answers[key]; ok {
			return a, nil
		}
	}
	return "", prompt.ErrNoAnswer
}

func (f *fakeAsker) questions() []prompt.Question {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]prompt.Question(nil), f.asked...)
}

type harness struct {
	t   *testing.T
	dir string
	e   *engine.Engine
}

// start loads yaml, written in a fresh directory, and starts it.
func start(t *testing.T, yaml string, opts engine.Options) *harness {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "paner.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	opts.Executable = exe
	if opts.LogDir == "" {
		opts.LogDir = filepath.Join(dir, "logs")
	}
	e, err := engine.New(cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return &harness{t: t, dir: dir, e: e}
}

// run starts yaml and waits for every step to finish.
func run(t *testing.T, yaml string, opts engine.Options) *harness {
	h := start(t, yaml, opts)
	done := make(chan struct{})
	go func() { h.e.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("run did not finish: %+v", h.e.Statuses())
	}
	return h
}

func (h *harness) status(id string) engine.Status {
	for _, st := range h.e.Statuses() {
		if st.ID == id {
			return st
		}
	}
	h.t.Fatalf("no step %s", id)
	return engine.Status{}
}

func (h *harness) expect(id string, state engine.State, reason string) {
	h.t.Helper()
	st := h.status(id)
	if st.State != state || !strings.Contains(st.Reason, reason) {
		h.t.Errorf("%s: %s (%q), want %s (%q)\nlog: %s", id, st.State, st.Reason, state, reason, h.log(id))
	}
}

func (h *harness) log(id string) string {
	st := h.status(id)
	if st.LogPath == "" {
		return ""
	}
	data, _ := os.ReadFile(st.LogPath)
	return string(data)
}

func (h *harness) file(name string) string {
	data, err := os.ReadFile(filepath.Join(h.dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func TestOrderAndParallelism(t *testing.T) {
	h := run(t, `
max_parallel: 4
steps:
  - id: a
    run: sleep 0.2; touch a.done
  - id: b
    needs: [a]
    run: test -f a.done
  # c and d succeed only if they run at the same time.
  - id: c
    run: touch c; for i in $(seq 100); do [ -f d ] && exit 0; sleep 0.02; done; exit 1
  - id: d
    run: touch d; for i in $(seq 100); do [ -f c ] && exit 0; sleep 0.02; done; exit 1
`, engine.Options{})
	for _, id := range []string{"a", "b", "c", "d"} {
		h.expect(id, engine.Succeeded, "")
	}
}

func TestLocksAndSlots(t *testing.T) {
	busy := `[ -f busy ] && exit 1; touch busy; sleep 0.1; rm busy`
	h := run(t, `
max_parallel: 8
steps:
  - {id: a, locks: [dpkg], run: '`+busy+`'}
  - {id: b, locks: [dpkg], run: '`+busy+`'}
  - {id: c, locks: [dpkg], run: '`+busy+`'}
`, engine.Options{})
	for _, id := range []string{"a", "b", "c"} {
		h.expect(id, engine.Succeeded, "")
	}

	h = run(t, `
steps:
  - {id: a, run: '`+busy+`'}
  - {id: b, run: '`+busy+`'}
`, engine.Options{MaxParallel: 1})
	h.expect("a", engine.Succeeded, "")
	h.expect("b", engine.Succeeded, "")
}

func TestFailures(t *testing.T) {
	h := run(t, `
steps:
  - {id: bad, run: exit 3}
  - {id: after, needs: [bad], run: 'true'}
  - {id: chained, needs: [after], run: 'true'}
  - {id: tolerated, allow_failure: true, run: exit 1}
  - {id: tolerant, needs: [tolerated], run: 'true'}
  - {id: slow, timeout: 200ms, run: sleep 10}
`, engine.Options{})
	h.expect("bad", engine.Failed, "exit code 3")
	if st := h.status("bad"); st.ExitCode != 3 {
		t.Errorf("exit code %d", st.ExitCode)
	}
	h.expect("after", engine.Blocked, "needs bad, which failed")
	h.expect("chained", engine.Blocked, "needs after, which is blocked")
	h.expect("tolerated", engine.Failed, "exit code 1")
	h.expect("tolerant", engine.Succeeded, "")
	h.expect("slow", engine.Failed, "timed out")
	if h.e.Failed() != 2 {
		t.Errorf("%d failed", h.e.Failed())
	}
}

func TestConditions(t *testing.T) {
	h := run(t, `
vars:
  IS_JETSON: echo no
steps:
  - id: jetson
    conditions:
      - {run: '[[ $IS_JETSON == yes ]]', reason: only for Jetson machines}
    run: touch ran
  - id: broken
    conditions:
      - {run: 'false', reason: mmcli not installed, else: fail}
    run: 'true'
  - id: ok
    conditions: [{run: 'true'}]
    done_if: 'false'
    run: touch ok
  - id: done
    done_if: 'true'
    run: exit 1
  - id: after-skip
    needs: [jetson, done]
    run: 'true'
`, engine.Options{})
	h.expect("jetson", engine.Skipped, "only for Jetson machines")
	h.expect("broken", engine.Failed, "mmcli not installed")
	h.expect("ok", engine.Succeeded, "")
	h.expect("done", engine.UpToDate, "")
	h.expect("after-skip", engine.Succeeded, "")
	if h.file("ran") != "" || h.file("ok") == "" && !fileExists(filepath.Join(h.dir, "ok")) {
		t.Error("conditions did not gate the scripts")
	}
	if checks := h.status("ok").Checks; len(checks) != 2 || !checks[0].Passed || checks[1].Passed {
		t.Errorf("checks: %+v", checks)
	}
	if answers := h.status(engine.SetupID).Answers; len(answers) != 1 || answers[0].Value != "no" {
		t.Errorf("setup answers: %+v", answers)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestPrompts(t *testing.T) {
	asker := &fakeAsker{answers: map[string]string{
		"T_SIZE":        "Big",
		"T_RECONFIGURE": "no",
		"T_NAME":        "jetson",
		"T_HOW":         "Leave as is",
	}}
	h := run(t, `
steps:
  - id: choose
    prompts:
      - var: T_SIZE
        type: choose
        options: [2GB, {label: Big, value: 32GB}]
    run: echo "$T_SIZE" > size
  - id: confirm
    prompts:
      - var: T_RECONFIGURE
        type: confirm
        header: Reconfigure?
        "no": {then: done, reason: kept}
    run: exit 1
  - id: input
    prompts:
      - {var: T_NAME, type: input, default: robot}
    run: echo "$T_NAME" > name
  - id: option-action
    prompts:
      - var: T_HOW
        type: choose
        options:
          - {label: Crossover, run: echo crossover > how}
          - {label: Leave as is, then: skip}
    run: exit 1
  - id: option-run
    prompts:
      - var: T_MODE
        type: choose
        options:
          - {label: Crossover, run: echo crossover > mode}
    run: exit 1
  - id: from-env
    prompts:
      - {var: T_FROM_ENV, type: input}
    run: echo "$T_FROM_ENV" > from-env
  - id: when
    prompts:
      - {var: T_NEVER, type: input, when: 'false'}
    run: echo "${T_NEVER:-unset}" > when
  - id: empty
    prompts:
      - {var: T_FILE, type: choose, options_from: 'true', empty: {reason: no file found}}
    run: exit 1
  - id: dynamic
    prompts:
      - {var: T_TZ_NAME, type: filter, options_from: 'printf "a\nb\n"', default_from: echo b}
    run: echo "$T_TZ_NAME" > tz
  - id: unanswerable
    prompts:
      - {var: T_NOBODY, type: input}
    run: 'true'
`, engine.Options{Asker: asker, Set: map[string]string{"T_FROM_ENV": "given", "T_MODE": "Crossover"}, AcceptDefaults: true})

	h.expect("choose", engine.Succeeded, "")
	if got := h.file("size"); got != "32GB" {
		t.Errorf("T_SIZE=%q", got)
	}
	h.expect("confirm", engine.Succeeded, "kept")
	h.expect("input", engine.Succeeded, "")
	if got := h.file("name"); got != "robot" {
		t.Errorf("T_NAME=%q: --yes should take the default", got)
	}
	h.expect("option-action", engine.Skipped, "T_HOW: Leave as is")
	h.expect("option-run", engine.Succeeded, "")
	if got := h.file("mode"); got != "crossover" {
		t.Errorf("the option's run did not replace the script: %q", got)
	}
	h.expect("from-env", engine.Succeeded, "")
	if got := h.file("from-env"); got != "given" {
		t.Errorf("T_FROM_ENV=%q", got)
	}
	h.expect("when", engine.Succeeded, "")
	if got := h.file("when"); got != "unset" {
		t.Errorf("T_NEVER=%q", got)
	}
	h.expect("empty", engine.Skipped, "no file found")
	h.expect("dynamic", engine.Succeeded, "")
	if got := h.file("tz"); got != "b" {
		t.Errorf("T_TZ_NAME=%q: default_from not used", got)
	}
	h.expect("unanswerable", engine.Failed, "set T_NOBODY")

	for _, q := range asker.questions() {
		if q.Var == "T_NAME" || q.Var == "T_NEVER" || q.Var == "T_FROM_ENV" || q.Var == "T_MODE" {
			t.Errorf("%s should not have been asked", q.Var)
		}
		if q.Var == "T_SIZE" && (len(q.Options) != 2 || q.Options[1] != "Big") {
			t.Errorf("T_SIZE options: %v", q.Options)
		}
	}
}

func TestHelpers(t *testing.T) {
	asker := &fakeAsker{answers: map[string]string{"Machine": "b", "Sure?": "yes"}}
	h := run(t, `
steps:
  - id: producer
    run: |
      paner status note requires restart
      paner set MACHINE=rover OTHER=x
  - id: consumer
    needs: [producer]
    run: echo "$MACHINE" > machine
  - id: unrelated
    run: echo "${MACHINE:-none}" > unrelated
  - id: skipper
    run: paner status skip no modem
  - id: failer
    run: paner status fail VIN not found
  - id: asker
    run: |
      choice=$(paner prompt choose --header Machine a b c)
      paner prompt confirm "Sure?" && sure=yes
      echo "$choice $sure" > asked
  - id: sudoer
    run: sudo true
`, engine.Options{Asker: asker})

	h.expect("producer", engine.Succeeded, "")
	if note := h.status("producer").Note; note != "requires restart" {
		t.Errorf("note %q", note)
	}
	if got := h.file("machine"); got != "rover" {
		t.Errorf("MACHINE=%q in the dependent step", got)
	}
	if got := h.file("unrelated"); got != "none" {
		t.Errorf("MACHINE=%q leaked to an unrelated step", got)
	}
	h.expect("skipper", engine.Skipped, "no modem")
	h.expect("failer", engine.Failed, "VIN not found")
	h.expect("asker", engine.Succeeded, "")
	if got := h.file("asked"); got != "b yes" {
		t.Errorf("runtime prompts gave %q", got)
	}
	h.expect("sudoer", engine.Failed, "exit code 1")
	if log := h.log("sudoer"); !strings.Contains(log, "step sudoer is not privileged") {
		t.Errorf("sudo shim message missing: %q", log)
	}
}

func TestCancelKillsProcessGroup(t *testing.T) {
	h := start(t, `
steps:
  - id: long
    run: |
      sleep 60 &
      echo $! > child
      wait
  - id: next
    needs: [long]
    run: 'true'
`, engine.Options{})
	deadline := time.Now().Add(5 * time.Second)
	for h.file("child") == "" || h.status("long").State != engine.Running {
		if time.Now().After(deadline) {
			t.Fatal("step did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := h.e.Cancel("long"); err != nil {
		t.Fatal(err)
	}
	h.e.Wait()
	h.expect("long", engine.Cancelled, "cancelled by the user")
	h.expect("next", engine.Blocked, "cancelled")

	var pid int
	if _, err := fmtSscan(h.file("child"), &pid); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("child %d survived the cancellation", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRetry(t *testing.T) {
	h := run(t, `
steps:
  - id: flaky
    run: |
      if [ ! -f tried ]; then touch tried; exit 1; fi
  - id: after
    needs: [flaky]
    run: touch after
`, engine.Options{})
	h.expect("flaky", engine.Failed, "exit code 1")
	h.expect("after", engine.Blocked, "")

	if err := h.e.Retry("flaky"); err != nil {
		t.Fatal(err)
	}
	h.e.Wait()
	h.expect("flaky", engine.Succeeded, "")
	h.expect("after", engine.Succeeded, "")
	if st := h.status("flaky"); st.Attempt != 2 || !strings.HasSuffix(st.LogPath, "flaky.2.log") {
		t.Errorf("attempt %d, log %s", st.Attempt, st.LogPath)
	}
}

func TestSkipAndOnly(t *testing.T) {
	h := run(t, `
steps:
  - {id: a, run: touch a}
  - {id: b, needs: [a], run: touch b}
  - {id: c, run: touch c}
  - {id: d, run: touch d}
`, engine.Options{Only: []string{"b", "d"}, Skip: []string{"d"}})
	var ids []string
	for _, st := range h.e.Statuses() {
		ids = append(ids, st.ID)
	}
	if strings.Join(ids, ",") != "a,b,d" {
		t.Errorf("selected %v", ids)
	}
	h.expect("d", engine.Skipped, "--skip")
	if !fileExists(filepath.Join(h.dir, "b")) || fileExists(filepath.Join(h.dir, "d")) {
		t.Error("wrong steps ran")
	}
}

func TestEnvAndPreamble(t *testing.T) {
	h := run(t, `
env:
  GREETING: hello from ${PANER_DIR}
vars:
  WHO: echo world
preamble: |
  say() { echo "$1" > "$2"; }
steps:
  - id: a
    env:
      FULL: $GREETING to $WHO
    run: say "$FULL" out
`, engine.Options{})
	h.expect("a", engine.Succeeded, "")
	if got, want := h.file("out"), "hello from "+h.dir+" to world"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func fmtSscan(s string, pid *int) (int, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	*pid = n
	if n == 0 {
		return 0, os.ErrInvalid
	}
	return 1, nil
}

// fakeSudo writes a sudo that wants the password "secret": it checks it on
// stdin with -S, asks $SUDO_ASKPASS with -A, and never runs as root.
func fakeSudo(t *testing.T) string {
	dir := t.TempDir()
	script := `#!/bin/sh
askpass=no stdin=no
while [ $# -gt 0 ]; do
  case "$1" in
    -n) exit 1 ;;
    -A) askpass=yes ;;
    -S) stdin=yes ;;
    -p) shift ;;
    -k) ;;
    *) break ;;
  esac
  shift
done
if [ $stdin = yes ]; then read -r pw; elif [ $askpass = yes ]; then pw=$("$SUDO_ASKPASS" "[sudo] password:"); else exit 1; fi
[ "$pw" = secret ] || { echo "sudo: wrong password" >&2; exit 1; }
exec "$@"
`
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSudo(t *testing.T) {
	t.Setenv("PATH", fakeSudo(t)+":"+os.Getenv("PATH"))
	asker := &fakeAsker{answers: map[string]string{}}
	var wrongOnce sync.Once
	askerFn := askFunc(func(ctx context.Context, q prompt.Question) (string, error) {
		asker.mu.Lock()
		asker.asked = append(asker.asked, q)
		asker.mu.Unlock()
		answer := "secret"
		wrongOnce.Do(func() { answer = "wrong" })
		return answer, nil
	})
	h := run(t, `
steps:
  - id: root
    privileged: true
    run: sudo sh -c 'echo ran > as-root'
  - id: plain
    run: echo plain > plain
`, engine.Options{Asker: askerFn})
	h.expect(engine.SetupID, engine.Succeeded, "")
	h.expect("root", engine.Succeeded, "")
	h.expect("plain", engine.Succeeded, "")
	if got := h.file("as-root"); got != "ran" {
		t.Errorf("privileged step output %q\nlog: %s", got, h.log("root"))
	}
	questions := asker.questions()
	if len(questions) != 2 || questions[0].Type != prompt.Password || !strings.Contains(questions[1].Header, "try again") {
		t.Errorf("questions: %+v", questions)
	}
}

type askFunc func(context.Context, prompt.Question) (string, error)

func (f askFunc) Ask(ctx context.Context, q prompt.Question) (string, error) { return f(ctx, q) }

// wait blocks until nothing runs or waits to run.
func (h *harness) wait() {
	h.t.Helper()
	done := make(chan struct{})
	go func() { h.e.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		h.t.Fatalf("run did not settle: %+v", h.e.Statuses())
	}
}

func TestManual(t *testing.T) {
	h := start(t, `
vars:
  X: echo x
steps:
  - id: a
    run: echo a >> order
  - id: b
    needs: [a]
    run: echo b >> order
  - id: c
    needs: [b]
    run: echo c >> order
  - id: d
    run: echo d >> order
  - id: e
    needs: [a]
    run: test -f ok
  - id: f
    needs: [e]
    run: echo f >> order
  - id: g
    run: echo g >> order
`, engine.Options{Manual: true})
	h.wait()
	h.expect(engine.SetupID, engine.Succeeded, "")
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		h.expect(id, engine.Idle, "")
	}
	if h.e.Cancel("a") == nil || h.e.Retry("a") == nil || h.e.Run(engine.SetupID) == nil {
		t.Error("cancel, retry or run accepted a step that cannot")
	}
	order := func() string { return strings.Join(strings.Fields(h.file("order")), " ") }

	// A step runs with the steps it needs, and nothing else.
	if err := h.e.Run("c"); err != nil {
		t.Fatal(err)
	}
	h.wait()
	if got := order(); got != "a b c" {
		t.Errorf("order %q", got)
	}
	for _, id := range []string{"d", "e", "f", "g"} {
		h.expect(id, engine.Idle, "")
	}

	// A failing need blocks it; the needs that succeeded do not run again.
	if err := h.e.Run("f"); err != nil {
		t.Fatal(err)
	}
	h.wait()
	h.expect("e", engine.Failed, "")
	h.expect("f", engine.Blocked, "needs e")

	// A finished step runs again, alone.
	if err := h.e.Run("c"); err != nil {
		t.Fatal(err)
	}
	h.wait()
	if got := order(); got != "a b c c" {
		t.Errorf("order after running c again %q", got)
	}

	// Running a blocked step runs the need that failed again.
	if err := os.WriteFile(filepath.Join(h.dir, "ok"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.e.Run("f"); err != nil {
		t.Fatal(err)
	}
	h.wait()
	h.expect("e", engine.Succeeded, "")
	h.expect("f", engine.Succeeded, "")
	if st := h.status("e"); st.Attempt != 2 {
		t.Errorf("e attempt %d, want 2", st.Attempt)
	}

	// Idle steps can be skipped; run all starts the others.
	if err := h.e.Skip("g"); err != nil {
		t.Fatal(err)
	}
	if err := h.e.RunAll(); err != nil {
		t.Fatal(err)
	}
	h.wait()
	h.expect("d", engine.Succeeded, "")
	h.expect("g", engine.Skipped, "")
	if got := order(); got != "a b c c f d" {
		t.Errorf("order after run all %q", got)
	}
	if h.e.RunAll() == nil {
		t.Error("run all with no idle step did not fail")
	}
}

func TestManualSudo(t *testing.T) {
	t.Setenv("PATH", fakeSudo(t)+":"+os.Getenv("PATH"))
	asker := &fakeAsker{answers: map[string]string{"[sudo] password for " + currentUser(t): "secret"}}
	h := start(t, `
steps:
  - id: plain
    run: echo plain > plain
  - id: root
    privileged: true
    run: sudo sh -c 'echo ran > as-root'
  - id: root2
    privileged: true
    run: sudo sh -c 'echo ran > as-root2'
`, engine.Options{Asker: asker, Manual: true})
	h.wait()
	for _, st := range h.e.Statuses() {
		if st.ID == engine.SetupID {
			t.Error("setup with no vars in a manual run")
		}
	}
	if err := h.e.Run("plain"); err != nil {
		t.Fatal(err)
	}
	h.wait()
	if n := len(asker.questions()); n != 0 {
		t.Errorf("%d questions before a privileged step ran", n)
	}
	if err := h.e.RunAll(); err != nil {
		t.Fatal(err)
	}
	h.wait()
	h.expect("root", engine.Succeeded, "")
	h.expect("root2", engine.Succeeded, "")
	questions := asker.questions()
	if len(questions) != 1 || questions[0].Type != prompt.Password || (questions[0].Step != "root" && questions[0].Step != "root2") {
		t.Errorf("questions: %+v", questions)
	}
	if h.file("as-root") != "ran" || h.file("as-root2") != "ran" {
		t.Errorf("privileged steps did not run as root:\n%s\n%s", h.log("root"), h.log("root2"))
	}
}

func currentUser(t *testing.T) string {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return u.Username
}
