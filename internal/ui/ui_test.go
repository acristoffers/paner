package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/prompt"
	"github.com/acristoffers/paner/internal/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// fakeEngine records the commands of the UI.
type fakeEngine struct {
	calls   []string
	running bool
}

func (f *fakeEngine) Start(context.Context) error { return nil }
func (f *fakeEngine) Retry(id string) error       { f.calls = append(f.calls, "retry "+id); return nil }
func (f *fakeEngine) Cancel(id string) error      { f.calls = append(f.calls, "cancel "+id); return nil }
func (f *fakeEngine) Skip(id string) error        { f.calls = append(f.calls, "skip "+id); return nil }
func (f *fakeEngine) Run(id string) error         { f.calls = append(f.calls, "run "+id); return nil }
func (f *fakeEngine) RunAll() error               { f.calls = append(f.calls, "run all"); return nil }
func (f *fakeEngine) Running() bool               { return f.running }
func (f *fakeEngine) LogDir() string              { return "" }

func newTestModel(t *testing.T) (Model, *fakeEngine) {
	t.Helper()
	e := &fakeEngine{}
	statuses := []engine.Status{
		{ID: "apt", Name: "Install packages", State: engine.Running, Started: time.Now(), ExitCode: -1},
		{ID: "swap", Name: "Create swap", State: engine.Pending, ExitCode: -1},
		{ID: "shell", Name: "Set up shell", State: engine.Skipped, Reason: "only for Jetson machines", ExitCode: -1},
	}
	m := New(theme.DraculaTheme, "Installer", e, statuses, nil)
	return update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30}), e
}

func update(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func keys(s string) []tea.Msg {
	var msgs []tea.Msg
	for _, r := range s {
		msgs = append(msgs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return msgs
}

func screen(m Model) string { return ansi.Strip(m.View()) }

func TestLayout(t *testing.T) {
	m, _ := newTestModel(t)
	m = update(t, m, eventBatch{
		engine.OutputEvent{Step: "apt", Data: []byte("\x1b[32mReading\x1b[0m package lists\n50%\r100%\n")},
	})
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 30 {
		t.Errorf("%d lines, want 30", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != 120 {
			t.Errorf("line %d is %d wide: %q", i, w, ansi.Strip(line))
		}
	}
	s := screen(m)
	for _, want := range []string{"Installer", "Install packages", "Set up shell only for Jetson", "Reading package lists", "100%", "Output (2 lines)"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "50%") {
		t.Error("the carriage return did not rewrite the line")
	}
}

func TestSelectionAndCommands(t *testing.T) {
	m, e := newTestModel(t)
	if m.selected != "apt" {
		t.Fatalf("selected %s", m.selected)
	}
	m = update(t, m, keys("j")...)
	if m.selected != "swap" {
		t.Errorf("j selected %s", m.selected)
	}
	m = update(t, m, keys("sjr")...)
	m = update(t, m, keys("G")...)
	m = update(t, m, keys("gx")...)
	want := "skip swap,retry shell,cancel apt"
	if got := strings.Join(e.calls, ","); got != want {
		t.Errorf("calls %q, want %q", got, want)
	}

	// Keys typed fast arrive together.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("jj")})
	if m.selected != "shell" {
		t.Errorf("jj selected %s", m.selected)
	}
}

func TestFilter(t *testing.T) {
	m, _ := newTestModel(t)
	m = update(t, m, keys("/swap")...)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	s := screen(m)
	if strings.Contains(s, "Install packages") || !strings.Contains(s, "Create swap") {
		t.Errorf("filter not applied:\n%s", s)
	}
	if m.selected != "swap" {
		t.Errorf("selected %s", m.selected)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if !strings.Contains(screen(m), "Install packages") {
		t.Error("esc did not clear the filter")
	}
}

func ask(m Model, q prompt.Question) (Model, *question) {
	qu := &question{id: int(time.Now().UnixNano()), q: q, reply: make(chan askReply, 1)}
	next, _ := m.Update(askMsg{question: qu})
	next, _ = next.(Model).Update(showMsg{})
	return next.(Model), qu
}

func TestQuestions(t *testing.T) {
	m, _ := newTestModel(t)
	m, qu := ask(m, prompt.Question{Step: "swap", StepName: "Create swap", Type: prompt.Choose, Header: "Swap size", Options: []string{"2GB", "8GB", "16GB"}, Default: "8GB"})
	s := screen(m)
	if !strings.Contains(s, "Create swap asks:") || !strings.Contains(s, "Swap size") || !strings.Contains(s, "› 8GB") {
		t.Fatalf("modal not shown:\n%s", s)
	}
	if m.selected != "swap" {
		t.Errorf("the asking step is not selected: %s", m.selected)
	}

	// esc hides the question, p brings it back.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.modal != nil || !strings.Contains(screen(m), "1 question(s) waiting") {
		t.Fatal("esc did not hide the question")
	}
	m = update(t, m, keys("p")...)
	if m.modal == nil {
		t.Fatal("p did not show the question")
	}

	m = update(t, m, keys("j")...)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	select {
	case r := <-qu.reply:
		if r.answer != "16GB" || r.err != nil {
			t.Errorf("answer %q, %v", r.answer, r.err)
		}
	default:
		t.Fatal("no answer")
	}
	if m.modal != nil || len(m.questions) != 0 {
		t.Error("the answered question is still there")
	}
}

func TestQuestionKinds(t *testing.T) {
	cases := []struct {
		q    prompt.Question
		keys []tea.Msg
		want string
	}{
		{prompt.Question{Type: prompt.Confirm, Default: prompt.No}, keys("y"), prompt.Yes},
		{prompt.Question{Type: prompt.Confirm, Default: prompt.Yes}, []tea.Msg{tea.KeyMsg{Type: tea.KeyEnter}}, prompt.Yes},
		{prompt.Question{Type: prompt.Confirm, Default: prompt.Yes}, append(keys("l"), tea.KeyMsg{Type: tea.KeyEnter}), prompt.No},
		{prompt.Question{Type: prompt.Input, Default: "robot"}, []tea.Msg{tea.KeyMsg{Type: tea.KeyEnter}}, "robot"},
		{prompt.Question{Type: prompt.Input}, append(keys("jetson"), tea.KeyMsg{Type: tea.KeyEnter}), "jetson"},
		{prompt.Question{Type: prompt.Password}, append(keys("pw"), tea.KeyMsg{Type: tea.KeyEnter}), "pw"},
		{prompt.Question{Type: prompt.Choose, Options: []string{"a", "b", "c"}}, keys("3"), "c"},
		{prompt.Question{Type: prompt.Choose, Options: []string{"alpha", "beta"}}, append(keys("/bet"), tea.KeyMsg{Type: tea.KeyEnter}), "beta"},
		{prompt.Question{Type: prompt.Filter, Options: []string{"Europe/Paris", "America/Sao_Paulo"}}, append(keys("sao"), tea.KeyMsg{Type: tea.KeyEnter}), "America/Sao_Paulo"},
	}
	for _, c := range cases {
		m, _ := newTestModel(t)
		m, qu := ask(m, c.q)
		m = update(t, m, c.keys...)
		select {
		case r := <-qu.reply:
			if r.answer != c.want {
				t.Errorf("%s: answer %q, want %q", c.q.Type, r.answer, c.want)
			}
		default:
			t.Errorf("%s: no answer; screen:\n%s", c.q.Type, screen(m))
		}
	}
}

func TestPasswordHidden(t *testing.T) {
	m, _ := newTestModel(t)
	m, _ = ask(m, prompt.Question{Type: prompt.Password, Header: "[sudo] password"})
	m = update(t, m, keys("hunter2")...)
	if strings.Contains(screen(m), "hunter2") {
		t.Error("the password is shown")
	}
}

func TestQuestionOrderAndWithdraw(t *testing.T) {
	m, _ := newTestModel(t)
	late := &question{id: 1, q: prompt.Question{Step: "shell", Type: prompt.Input}, reply: make(chan askReply, 1)}
	early := &question{id: 2, q: prompt.Question{Step: "apt", Type: prompt.Input}, reply: make(chan askReply, 1)}
	m = update(t, m, askMsg{question: late}, askMsg{question: early}, showMsg{})
	if m.modal == nil || m.modal.question != early {
		t.Fatal("questions arriving together are not in step order")
	}
	m = update(t, m, withdrawMsg{id: 2})
	if len(m.questions) != 1 || m.modal == nil || m.modal.question != late {
		t.Error("withdrawn question still shown")
	}
}

func TestQuitConfirmation(t *testing.T) {
	m, e := newTestModel(t)
	e.running = true
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m = next.(Model)
	if cmd != nil || !m.confirmQuit || !strings.Contains(screen(m), "Quit and stop them?") {
		t.Fatal("quitting with running steps did not ask")
	}
	m = update(t, m, keys("n")...)
	if m.confirmQuit {
		t.Error("n did not cancel")
	}
	e.running = false
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Error("q did not quit")
	}
}

func TestOutputScroll(t *testing.T) {
	m, _ := newTestModel(t)
	var out strings.Builder
	for i := 1; i <= 100; i++ {
		out.WriteString("line ")
		out.WriteString(strings.Repeat("x", i%3))
		out.WriteString("\n")
	}
	m = update(t, m, eventBatch{engine.OutputEvent{Step: "apt", Data: []byte(out.String())}})
	m = update(t, m, keys("l")...) // focus the output
	m = update(t, m, keys("k")...)
	if m.follow {
		t.Error("scrolling up keeps following")
	}
	if !strings.Contains(screen(m), "of 100, f: follow") {
		t.Errorf("title does not show the position:\n%s", screen(m))
	}
	m = update(t, m, keys("G")...)
	if !m.follow {
		t.Error("G does not follow")
	}
}

func TestOverlayKeepsWidth(t *testing.T) {
	bg := strings.Repeat(strings.Repeat("·", 40)+"\n", 9) + strings.Repeat("·", 40)
	out := overlay(bg, "╭──╮\n│ab│\n╰──╯", 40, 10)
	for i, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w != 40 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	if !strings.Contains(out, "│ab│") {
		t.Error("overlay missing")
	}
}

func TestManualStart(t *testing.T) {
	e := &fakeEngine{}
	statuses := []engine.Status{
		{ID: "apt", Name: "Install packages", State: engine.Idle, ExitCode: -1},
		{ID: "swap", Name: "Create swap", State: engine.Idle, ExitCode: -1},
	}
	m := New(theme.DraculaTheme, "Installer", e, statuses, nil)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30}, eventBatch{engine.FinishedEvent{}})
	s := screen(m)
	for _, want := range []string{"○ Install packages", "enter runs it", "not started: enter runs it", "enter: run step · a: run all", "○ 2"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "done in") {
		t.Errorf("idle steps shown as done:\n%s", s)
	}

	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = update(t, m, keys("a")...)
	if got := strings.Join(e.calls, ","); got != "run apt,run all" {
		t.Errorf("calls %q", got)
	}

	// The clock counts only the time steps run.
	m.elapsed = 3 * time.Second
	m = update(t, m, eventBatch{engine.StatusEvent{Status: engine.Status{ID: "apt", Name: "Install packages", State: engine.Running, Started: time.Now()}}})
	if m.finished || m.runTime() < 3*time.Second || m.runTime() > 4*time.Second {
		t.Errorf("finished %v, run time %s", m.finished, m.runTime())
	}
	m = update(t, m, eventBatch{
		engine.StatusEvent{Status: engine.Status{ID: "apt", Name: "Install packages", State: engine.Succeeded}},
		engine.StatusEvent{Status: engine.Status{ID: "swap", Name: "Create swap", State: engine.Succeeded}},
		engine.FinishedEvent{},
	})
	if s := screen(m); !strings.Contains(s, "done in 3s") {
		t.Errorf("screen lacks the run time:\n%s", s)
	}
}
