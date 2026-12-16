// Package engine runs the steps of a configuration: it orders them by their
// dependencies, checks their conditions, asks their prompts, runs their
// scripts and reports what happens as events.
package engine

import (
	"context"
	"time"

	"github.com/acristoffers/paner/internal/prompt"
)

// State is where a step is in its life.
type State int

const (
	// Idle steps wait for the user to start them (Options.Manual).
	Idle State = iota
	// Pending steps wait for the steps they need.
	Pending
	// Waiting steps have what they need, and wait for a free slot or a lock.
	Waiting
	// Checking steps evaluate their conditions and done_if.
	Checking
	// Prompting steps wait for an answer from the user.
	Prompting
	// Running steps run their script.
	Running
	// Succeeded steps ran their script, or a prompt's answer ended them as done.
	Succeeded
	// UpToDate steps found their work already done, by done_if.
	UpToDate
	// Skipped steps did not run: a condition, an answer, the user or the script said so.
	Skipped
	// Failed steps failed.
	Failed
	// Blocked steps cannot run because a step they need failed or was cancelled.
	Blocked
	// Cancelled steps were stopped by the user.
	Cancelled
)

var stateNames = [...]string{"idle", "pending", "waiting", "checking", "prompting", "running", "succeeded", "up to date", "skipped", "failed", "blocked", "cancelled"}

func (s State) String() string {
	if int(s) < len(stateNames) {
		return stateNames[s]
	}
	return "unknown"
}

// Done reports whether the step reached a final state.
func (s State) Done() bool { return s >= Succeeded }

// Active reports whether the step holds a slot: it checks, prompts or runs.
func (s State) Active() bool { return s == Checking || s == Prompting || s == Running }

// Satisfies reports whether steps needing a step in this state may run.
func (s State) Satisfies() bool { return s == Succeeded || s == UpToDate || s == Skipped }

// SetupID is the id of the pseudo-step that computes the vars and asks the
// sudo password. Step ids cannot start with '@'.
const SetupID = "@setup"

// Answer is the answer to a prompt, as shown to the user.
type Answer struct {
	Var    string
	Header string
	Value  string
	Secret bool
	// Source tells where the answer came from: asked, environment or default.
	Source string
}

// Check is the result of a condition or done_if.
type Check struct {
	Kind    string // condition, done_if
	Command string
	Passed  bool
}

// Status is a snapshot of a step.
type Status struct {
	ID          string
	Name        string
	Description string
	Needs       []string
	Privileged  bool
	AllowFail   bool
	Pos         string

	State State
	// Reason explains a skipped, failed, blocked or waiting state.
	Reason string
	// Note is set by the script with paner status note.
	Note string
	// ExitCode of the script, -1 when it did not run or was killed.
	ExitCode int
	Started  time.Time
	Finished time.Time
	Attempt  int
	Answers  []Answer
	Checks   []Check
	LogPath  string
}

// Duration is how long the step ran, or has been running.
func (s Status) Duration() time.Duration {
	if s.Started.IsZero() {
		return 0
	}
	if s.Finished.IsZero() {
		return time.Since(s.Started)
	}
	return s.Finished.Sub(s.Started)
}

func (s Status) clone() Status {
	s.Needs = append([]string(nil), s.Needs...)
	s.Answers = append([]Answer(nil), s.Answers...)
	s.Checks = append([]Check(nil), s.Checks...)
	return s
}

// Events sent to Options.Notify.
type (
	// StatusEvent carries the new status of a step.
	StatusEvent struct{ Status Status }
	// OutputEvent carries raw output of a step.
	OutputEvent struct {
		Step string
		Data []byte
	}
	// ResetEvent says a step is run again: its previous output is gone.
	ResetEvent struct{ Step string }
	// FinishedEvent says every step reached a final state.
	FinishedEvent struct {
		Failed int
	}
)

// Asker answers questions: the TUI or the plain frontend.
type Asker interface {
	// Ask blocks until the user answers, or ctx ends (prompt.ErrCancelled).
	// It returns prompt.ErrNoAnswer when nobody can answer.
	Ask(ctx context.Context, q prompt.Question) (string, error)
}

var stateIcons = [...]string{"○", "·", "⌛", "…", "?", "▸", "✓", "≡", "◌", "✗", "⊘", "■"}

// Icon is the mark shown before a step in this state.
func (s State) Icon() string {
	if int(s) < len(stateIcons) {
		return stateIcons[s]
	}
	return " "
}
