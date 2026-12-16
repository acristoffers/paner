// Package plain runs steps without a TUI: their output goes to stdout line
// by line, prefixed by the step, and questions are asked on the terminal.
package plain

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/logbuf"
	"github.com/acristoffers/paner/internal/prompt"
	"golang.org/x/term"
)

// Frontend prints events and asks questions on a line-oriented terminal.
type Frontend struct {
	out   io.Writer
	color bool
	// in is the terminal to ask on, nil when there is none.
	in *os.File

	mu     sync.Mutex
	names  map[string]string
	states map[string]engine.State
	bufs   map[string]*logbuf.Buffer
	// While a question is asked, output is held back in pending.
	asking  bool
	pending []string

	askMu sync.Mutex
}

// New returns a frontend writing to out. in is the terminal to ask on, or nil.
func New(out io.Writer, color bool, in *os.File) *Frontend {
	return &Frontend{
		out: out, color: color, in: in,
		names: map[string]string{}, states: map[string]engine.State{}, bufs: map[string]*logbuf.Buffer{},
	}
}

func (f *Frontend) style(code, s string) string {
	if !f.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// emit prints a line, or holds it back while a question is asked. f.mu must be held.
func (f *Frontend) emit(line string) {
	if f.asking {
		f.pending = append(f.pending, line)
		return
	}
	fmt.Fprintln(f.out, line)
}

// Notify handles an engine event.
func (f *Frontend) Notify(ev any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch ev := ev.(type) {
	case engine.StatusEvent:
		st := ev.Status
		f.names[st.ID] = st.Name
		previous, seen := f.states[st.ID]
		f.states[st.ID] = st.State
		if seen && previous == st.State {
			return
		}
		switch {
		case st.State == engine.Running && previous != engine.Prompting:
			f.emit(f.style("1", "▸ "+st.Name))
		case st.State.Done():
			if b := f.bufs[st.ID]; b != nil {
				b.Flush()
			}
			f.emit(StatusLine(st, f.color))
		}
	case engine.OutputEvent:
		b := f.bufs[ev.Step]
		if b == nil {
			b = logbuf.New(100)
			id := ev.Step
			b.OnLine = func(line string) {
				if !f.color {
					line = logbuf.Strip(line)
				}
				f.emit(f.style("2", "["+f.label(id)+"]") + " " + line)
			}
			f.bufs[ev.Step] = b
		}
		b.Write(ev.Data)
	case engine.ResetEvent:
		delete(f.bufs, ev.Step)
	}
}

func (f *Frontend) label(id string) string {
	if id == engine.SetupID {
		return "setup"
	}
	return id
}

// Ask asks a question on the terminal, holding back the output meanwhile.
func (f *Frontend) Ask(ctx context.Context, q prompt.Question) (string, error) {
	if f.in == nil {
		return "", prompt.ErrNoAnswer
	}
	f.askMu.Lock()
	defer f.askMu.Unlock()

	f.mu.Lock()
	f.asking = true
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.asking = false
		for _, line := range f.pending {
			fmt.Fprintln(f.out, line)
		}
		f.pending = nil
		f.mu.Unlock()
	}()

	type reply struct {
		answer string
		err    error
	}
	done := make(chan reply, 1)
	go func() {
		answer, err := prompt.AskLine(f.in, os.Stderr, q)
		done <- reply{answer, err}
	}()
	select {
	case r := <-done:
		return r.answer, r.err
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr)
		return "", prompt.ErrCancelled
	}
}

// StatusLine is a step's final state as one line: mark, name, reason or note, duration.
func StatusLine(st engine.Status, color bool) string {
	code := map[engine.State]string{
		engine.Succeeded: "32", engine.UpToDate: "32", engine.Skipped: "2", engine.Failed: "31",
		engine.Blocked: "33", engine.Cancelled: "33",
	}[st.State]
	mark := st.State.Icon()
	name := st.Name
	if st.State == engine.Skipped || st.State == engine.Blocked || st.State == engine.Cancelled {
		name = strikethrough(name, color)
	}
	var extra []string
	if st.Reason != "" {
		extra = append(extra, st.Reason)
	}
	if st.State == engine.Idle {
		extra = append(extra, "not started")
	}
	if st.Note != "" {
		extra = append(extra, st.Note)
	}
	line := name
	if len(extra) > 0 {
		line += " (" + strings.Join(extra, "; ") + ")"
	}
	if d := st.Duration(); d > 0 && st.State != engine.Blocked {
		line += " " + dim(formatDuration(d), color)
	}
	if color && code != "" {
		mark = "\x1b[" + code + "m" + mark + "\x1b[0m"
	}
	return mark + " " + line
}

func strikethrough(s string, color bool) string {
	if !color {
		return s
	}
	return "\x1b[9m" + s + "\x1b[0m"
}

func dim(s string, color bool) string {
	if !color {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return d.Truncate(time.Second).String()
}

// Summary prints one line per step, and where the logs are.
func Summary(w io.Writer, statuses []engine.Status, logDir string, color bool) {
	for _, st := range statuses {
		fmt.Fprintln(w, StatusLine(st, color))
	}
	if logDir != "" {
		fmt.Fprintln(w, dim("Logs: "+logDir, color))
	}
}

// Run runs cfg without a TUI. Questions are asked on the terminal, if stdin is one.
func Run(cfg *config.Config, opts engine.Options) ([]engine.Status, string, error) {
	color := term.IsTerminal(int(os.Stdout.Fd()))
	var in *os.File
	if term.IsTerminal(int(os.Stdin.Fd())) {
		in = os.Stdin
	}
	f := New(os.Stdout, color, in)
	opts.Asker = f
	opts.Notify = f.Notify

	e, err := engine.New(cfg, opts)
	if err != nil {
		return nil, "", err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := e.Start(ctx); err != nil {
		return nil, "", err
	}
	go func() {
		<-ctx.Done()
		e.CancelAll()
	}()
	e.Wait()
	statuses := e.Statuses()
	e.Close()
	return statuses, e.LogDir(), nil
}
