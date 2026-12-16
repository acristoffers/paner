package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/ipc"
)

// Options tune a run.
type Options struct {
	// Asker answers the prompts. Nil means nobody can answer.
	Asker Asker
	// Notify receives the events. It is called with the engine's lock held,
	// from many goroutines: it must be quick and safe for concurrent use.
	Notify func(any)
	// LogDir is where the logs go; empty means $XDG_STATE_HOME/paner/<name>/<time>.
	LogDir string
	// Only runs these steps and the steps they need.
	Only []string
	// Skip marks these steps as skipped.
	Skip []string
	// Set gives values to prompt and vars variables, as the environment does.
	Set map[string]string
	// AcceptDefaults answers prompts that have a default without asking.
	AcceptDefaults bool
	// MaxParallel overrides the configuration's max_parallel.
	MaxParallel int
	// Executable is paner itself, which steps call as their helper. Empty means os.Executable.
	Executable string
	// Manual leaves the steps idle until Run or RunAll starts them. Setup
	// still runs at the start, but asks the sudo password only when the
	// first privileged step starts.
	Manual bool
}

// Engine runs a configuration once; steps can be retried while it lives.
type Engine struct {
	cfg  *config.Config
	opts Options

	mu    sync.Mutex
	cond  *sync.Cond
	steps []*step
	byID  map[string]*step
	setup *step

	maxParallel int
	running     int
	locks       map[string]string // lock → id of the step holding it
	setupDone   bool
	finished    bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	runDir   string
	logDir   string
	server   *ipc.Server
	exe      string
	sudo     string
	env      env // after setup
	tokens   map[string]*step
	askToken string
	password string
	pwMu     sync.Mutex
	// sudoMu serializes asking the sudo password; sudoReady says sudo can run.
	sudoMu    sync.Mutex
	sudoReady bool
}

// step is the engine's state of a step.
type step struct {
	cfg    *config.Step // nil for the setup step
	status Status
	cancel context.CancelFunc
	// userCancelled tells a cancellation by the user from the end of the run.
	userCancelled bool
	token         string
	// declared is what the script said with paner status skip|fail.
	declaredKind   string
	declaredReason string
	// outputs are set by the script with paner set, for the steps needing it.
	outputs []config.KV
	log     *os.File
}

// New prepares a run of cfg. Nothing runs until Start.
func New(cfg *config.Config, opts Options) (*Engine, error) {
	e := &Engine{
		cfg:    cfg,
		opts:   opts,
		byID:   map[string]*step{},
		locks:  map[string]string{},
		tokens: map[string]*step{},
	}
	e.cond = sync.NewCond(&e.mu)

	selected := cfg.Steps
	known := map[string]bool{}
	for _, s := range cfg.Steps {
		known[s.ID] = true
	}
	for _, id := range append(append([]string{}, opts.Only...), opts.Skip...) {
		if !known[id] {
			return nil, fmt.Errorf("unknown step %q", id)
		}
	}
	if len(opts.Only) > 0 {
		keep := config.Dependencies(cfg.Steps, opts.Only...)
		for _, id := range opts.Only {
			keep[id] = true
		}
		selected = nil
		for _, s := range cfg.Steps {
			if keep[s.ID] {
				selected = append(selected, s)
			}
		}
	}

	// Without vars, setup only asks the sudo password, which a manual run
	// asks when the first privileged step starts.
	sudo := false
	for _, s := range selected {
		sudo = sudo || (s.Privileged && !opts.Manual)
	}
	if len(cfg.Vars) > 0 || sudo {
		desc := "Computes the variables"
		switch {
		case sudo && len(cfg.Vars) > 0:
			desc += " and asks the sudo password"
		case sudo:
			desc = "Asks the sudo password"
		}
		e.setup = &step{status: Status{ID: SetupID, Name: "Setup", Description: desc, State: Pending, ExitCode: -1}}
		e.steps = append(e.steps, e.setup)
		e.byID[SetupID] = e.setup
	}

	skip := map[string]bool{}
	for _, id := range opts.Skip {
		skip[id] = true
	}
	initial := Pending
	if opts.Manual {
		initial = Idle
	}
	for _, s := range selected {
		st := &step{cfg: s, status: Status{
			ID:          s.ID,
			Name:        s.Title(),
			Description: s.Description,
			Needs:       s.Needs,
			Privileged:  s.Privileged,
			AllowFail:   s.AllowFailure,
			Pos:         s.Pos(),
			State:       initial,
			ExitCode:    -1,
			Attempt:     1,
		}}
		if skip[s.ID] {
			st.status.State, st.status.Reason = Skipped, "skipped with --skip"
		}
		e.steps = append(e.steps, st)
		e.byID[s.ID] = st
	}

	e.maxParallel = cfg.MaxParallel
	if opts.MaxParallel > 0 {
		e.maxParallel = opts.MaxParallel
	}
	if e.maxParallel <= 0 {
		e.maxParallel = runtime.NumCPU()
	}
	return e, nil
}

// Statuses returns a snapshot of every step, setup first, in load order.
func (e *Engine) Statuses() []Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Status, len(e.steps))
	for i, s := range e.steps {
		out[i] = s.status.clone()
	}
	return out
}

// LogDir is where the logs of the run go.
func (e *Engine) LogDir() string { return e.logDir }

// Start prepares the run directory, the logs and the socket, then starts
// the steps. The run stops when ctx ends.
func (e *Engine) Start(ctx context.Context) error {
	e.ctx, e.cancel = context.WithCancel(ctx)
	if err := e.prepare(); err != nil {
		e.cancel()
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.setup != nil {
		e.setState(e.setup, Running, "")
		e.setup.status.Started = time.Now()
		e.wg.Add(1)
		go e.runSetup()
	} else {
		e.env = e.baseEnv()
		e.setupDone = true
		e.schedule()
	}
	return nil
}

// prepare creates the run and log directories, the helper shims and the socket.
func (e *Engine) prepare() error {
	exe := e.opts.Executable
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return err
		}
	}
	e.exe = exe

	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "paner-")
	if err != nil {
		return err
	}
	e.runDir = dir

	e.logDir = e.opts.LogDir
	if e.logDir == "" {
		state := os.Getenv("XDG_STATE_HOME")
		if state == "" {
			home, _ := os.UserHomeDir()
			state = filepath.Join(home, ".local", "state")
		}
		name := slug(e.cfg.Name)
		if name == "" {
			name = "paner"
		}
		e.logDir = filepath.Join(state, "paner", name, time.Now().Format("2006-01-02T15-04-05"))
	}
	if err := os.MkdirAll(e.logDir, 0o755); err != nil {
		return err
	}

	if err := e.writeShims(); err != nil {
		return err
	}
	server, err := ipc.Listen(filepath.Join(dir, "socket"), e.handle)
	if err != nil {
		return err
	}
	e.server = server
	return nil
}

// Close stops every step, waits for them and removes the run directory.
func (e *Engine) Close() {
	e.CancelAll()
	e.wg.Wait()
	if e.server != nil {
		e.server.Close()
	}
	if e.runDir != "" {
		os.RemoveAll(e.runDir)
	}
}

// Wait blocks until every step reached a final state, or is idle.
func (e *Engine) Wait() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for !e.allDone() {
		e.cond.Wait()
	}
}

// allDone reports whether nothing runs or waits to run.
func (e *Engine) allDone() bool {
	for _, s := range e.steps {
		if !s.status.State.Done() && s.status.State != Idle {
			return false
		}
	}
	return true
}

// Failed counts the failed steps, the blocked ones excluded.
func (e *Engine) Failed() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.failedLocked()
}

func (e *Engine) failedLocked() int {
	n := 0
	for _, s := range e.steps {
		if s.status.State == Failed && !s.status.AllowFail {
			n++
		}
	}
	return n
}

// Running reports whether any step is active.
func (e *Engine) Running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.steps {
		if s.status.State.Active() || (s == e.setup && s.status.State == Running) {
			return true
		}
	}
	return false
}

func (e *Engine) notify(ev any) {
	if e.opts.Notify != nil {
		e.opts.Notify(ev)
	}
}

// setState changes a step's state and reports it. The lock must be held.
func (e *Engine) setState(s *step, state State, reason string) {
	if state == Failed && s.status.AllowFail {
		reason = strings.TrimPrefix(reason+"; allowed to fail", "; ")
	}
	s.status.State, s.status.Reason = state, reason
	if state.Done() && !s.status.Started.IsZero() && s.status.Finished.IsZero() {
		s.status.Finished = time.Now()
	}
	e.notify(StatusEvent{Status: s.status.clone()})
	if state.Done() {
		e.cond.Broadcast()
	}
}

// update reports a change of a step other than its state. The lock must be held.
func (e *Engine) update(s *step) {
	e.notify(StatusEvent{Status: s.status.clone()})
}

// schedule starts the steps that can start and blocks the ones that never
// will. The lock must be held.
func (e *Engine) schedule() {
	for changed := e.setupDone && e.ctx.Err() == nil; changed; {
		changed = false
		for _, s := range e.steps {
			if s.cfg == nil || (s.status.State != Pending && s.status.State != Waiting) {
				continue
			}
			ready, blockedBy := e.dependencies(s)
			if blockedBy != "" {
				e.setState(s, Blocked, blockedBy)
				changed = true
				continue
			}
			if !ready {
				if s.status.State != Pending {
					e.setState(s, Pending, "")
				}
				continue
			}
			if reason := e.waitReason(s); reason != "" {
				if s.status.State != Waiting || s.status.Reason != reason {
					e.setState(s, Waiting, reason)
				}
				continue
			}
			e.start(s)
		}
	}

	if e.allDone() {
		if !e.finished {
			e.finished = true
			e.notify(FinishedEvent{Failed: e.failedLocked()})
		}
	} else {
		e.finished = false
	}
}

// dependencies tells whether the steps s needs are done, or the reason it never will run.
func (e *Engine) dependencies(s *step) (ready bool, blockedBy string) {
	ready = true
	for _, id := range s.cfg.Needs {
		dep, ok := e.byID[id]
		if !ok {
			continue // not selected with --only: cannot happen, as needs are kept
		}
		st := dep.status.State
		switch {
		case st.Satisfies():
		case st == Failed && dep.status.AllowFail:
		case st == Failed:
			return false, fmt.Sprintf("needs %s, which failed", id)
		case st == Blocked:
			return false, fmt.Sprintf("needs %s, which is blocked", id)
		case st == Cancelled:
			return false, fmt.Sprintf("needs %s, which was cancelled", id)
		case st == Idle:
			return false, fmt.Sprintf("needs %s, which was not started", id)
		default:
			ready = false
		}
	}
	return ready, ""
}

// waitReason is why a ready step cannot start yet, or "".
func (e *Engine) waitReason(s *step) string {
	for _, lock := range s.cfg.Locks {
		if holder, ok := e.locks[lock]; ok {
			return fmt.Sprintf("waiting for lock %s, held by %s", lock, holder)
		}
	}
	if e.running >= e.maxParallel {
		return fmt.Sprintf("waiting for a free slot (%d running)", e.running)
	}
	return ""
}

// start takes a slot and the locks of s and runs it. The lock must be held.
func (e *Engine) start(s *step) {
	e.running++
	for _, lock := range s.cfg.Locks {
		e.locks[lock] = s.cfg.ID
	}
	ctx, cancel := context.WithCancel(e.ctx)
	s.cancel = cancel
	s.userCancelled = false
	s.token = newToken()
	e.tokens[s.token] = s
	s.status.Started = time.Now()
	s.status.Finished = time.Time{}
	e.setState(s, Checking, "")
	e.wg.Add(1)
	go e.runStep(ctx, s)
}

// release gives back the slot and locks of s. The lock must be held.
func (e *Engine) release(s *step) {
	e.running--
	for _, lock := range s.cfg.Locks {
		if e.locks[lock] == s.cfg.ID {
			delete(e.locks, lock)
		}
	}
	delete(e.tokens, s.token)
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.log != nil {
		s.log.Close()
		s.log = nil
	}
}

// Cancel stops a step: an active one is killed, a pending one never runs.
func (e *Engine) Cancel(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.byID[id]
	if !ok {
		return fmt.Errorf("unknown step %q", id)
	}
	switch st := s.status.State; {
	case st.Active() || (s == e.setup && st == Running):
		s.userCancelled = true
		if s.cancel != nil {
			s.cancel()
		}
	case st == Pending || st == Waiting:
		e.setState(s, Cancelled, "cancelled by the user")
		e.schedule()
	case st == Idle:
		return fmt.Errorf("%s was not started", s.status.Name)
	default:
		return fmt.Errorf("%s already finished: %s", s.status.Name, st)
	}
	return nil
}

// Skip marks a step that has not started as skipped.
func (e *Engine) Skip(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.byID[id]
	if !ok || s.cfg == nil {
		return fmt.Errorf("unknown step %q", id)
	}
	if st := s.status.State; st != Idle && st != Pending && st != Waiting && st != Blocked {
		return fmt.Errorf("%s has started: only steps that have not started can be skipped", s.status.Name)
	}
	e.setState(s, Skipped, "skipped by the user")
	e.schedule()
	return nil
}

// Retry runs a finished step again, with the blocked steps that need it.
func (e *Engine) Retry(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.byID[id]
	if !ok {
		return fmt.Errorf("unknown step %q", id)
	}
	if !s.status.State.Done() {
		return fmt.Errorf("%s has not finished: only finished steps can be run again", s.status.Name)
	}
	if e.ctx == nil || e.ctx.Err() != nil {
		return fmt.Errorf("the run is over")
	}

	if s == e.setup {
		e.reset(s)
		for _, other := range e.steps {
			if other.status.State == Blocked {
				e.reset(other)
			}
		}
		e.setupDone = false
		e.setState(s, Running, "")
		s.status.Started = time.Now()
		e.wg.Add(1)
		go e.runSetup()
		return nil
	}

	e.reset(s)
	e.unblock()
	e.schedule()
	return nil
}

// unblock gives another chance to the steps blocked by a step that is
// pending again, directly or not. The lock must be held.
func (e *Engine) unblock() {
	for changed := true; changed; {
		changed = false
		for _, other := range e.steps {
			if other.cfg == nil || other.status.State != Blocked {
				continue
			}
			for _, need := range other.cfg.Needs {
				if dep, ok := e.byID[need]; ok && (dep.status.State == Pending) {
					e.reset(other)
					changed = true
					break
				}
			}
		}
	}
}

// Run starts a step with the steps it needs that have not run, or did not
// succeed. A finished step runs again; the steps it needs that succeeded,
// were skipped or are up to date do not.
func (e *Engine) Run(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.byID[id]
	if !ok {
		return fmt.Errorf("unknown step %q", id)
	}
	if s == e.setup {
		return fmt.Errorf("setup runs by itself: r runs it again")
	}
	if err := e.canRun(); err != nil {
		return err
	}
	if st := s.status.State; !st.Done() && st != Idle {
		return fmt.Errorf("%s is already %s", s.status.Name, st)
	}

	deps := config.Dependencies(e.cfg.Steps, id)
	for _, other := range e.steps {
		if other.cfg == nil || !deps[other.cfg.ID] {
			continue
		}
		switch st := other.status.State; {
		case st == Idle:
			e.setState(other, Pending, "")
		case st == Failed && !other.status.AllowFail, st == Blocked, st == Cancelled:
			e.reset(other)
		}
	}
	if s.status.State == Idle {
		e.setState(s, Pending, "")
	} else {
		e.reset(s)
	}
	e.unblock()
	e.schedule()
	return nil
}

// RunAll starts every idle step.
func (e *Engine) RunAll() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.canRun(); err != nil {
		return err
	}
	n := 0
	for _, s := range e.steps {
		if s.status.State == Idle {
			e.setState(s, Pending, "")
			n++
		}
	}
	if n == 0 {
		return fmt.Errorf("every step was started already")
	}
	e.schedule()
	return nil
}

// canRun tells why steps cannot be started, if they cannot. The lock must be held.
func (e *Engine) canRun() error {
	if e.ctx == nil || e.ctx.Err() != nil {
		return fmt.Errorf("the run is over")
	}
	if e.setup != nil {
		if st := e.setup.status.State; st.Done() && st != Succeeded {
			return fmt.Errorf("setup did not succeed: r on it runs it again")
		}
	}
	return nil
}

// reset puts a step back to pending, for another attempt. The lock must be held.
func (e *Engine) reset(s *step) {
	attempt := s.status.Attempt
	if !s.status.Started.IsZero() {
		attempt++
	}
	s.status = Status{
		ID: s.status.ID, Name: s.status.Name, Description: s.status.Description,
		Needs: s.status.Needs, Privileged: s.status.Privileged, AllowFail: s.status.AllowFail, Pos: s.status.Pos,
		State: Pending, ExitCode: -1, Attempt: max(attempt, 1),
	}
	s.declaredKind, s.declaredReason, s.outputs = "", "", nil
	e.notify(ResetEvent{Step: s.status.ID})
	e.update(s)
}

// CancelAll stops the run: active steps are killed and the others never run.
func (e *Engine) CancelAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancel != nil {
		e.cancel()
	}
	for _, s := range e.steps {
		if st := s.status.State; st == Pending || st == Waiting {
			e.setState(s, Cancelled, "the run was stopped")
		}
	}
	if e.ctx == nil && !e.finished {
		e.finished = true
		e.notify(FinishedEvent{Failed: e.failedLocked()})
	}
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(name string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
}
