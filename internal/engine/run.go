package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/ipc"
	"github.com/acristoffers/paner/internal/prompt"
)

// result is how a step ended.
type result struct {
	state  State
	reason string
	code   int
}

// runStep runs a step that holds a slot, then gives the slot back.
func (e *Engine) runStep(ctx context.Context, s *step) {
	defer e.wg.Done()

	e.mu.Lock()
	logName := s.cfg.ID + ".log"
	if s.status.Attempt > 1 {
		logName = fmt.Sprintf("%s.%d.log", s.cfg.ID, s.status.Attempt)
	}
	logPath := filepath.Join(e.logDir, logName)
	f, err := os.Create(logPath)
	if err == nil {
		s.log = f
		s.status.LogPath = logPath
		e.update(s)
	}
	envv := e.stepEnv(s)
	e.mu.Unlock()

	r := e.execStep(ctx, s, envv, &stepWriter{e: e, id: s.cfg.ID, file: f})

	e.mu.Lock()
	defer e.mu.Unlock()
	if r.state == Failed && err != nil && r.reason == "" {
		r.reason = err.Error()
	}
	s.status.ExitCode = r.code
	e.release(s)
	e.setState(s, r.state, r.reason)
	e.schedule()
}

// stepEnv builds the environment of a step. The lock must be held.
func (e *Engine) stepEnv(s *step) env {
	envv := e.env.clone()
	dir := s.cfg.BaseDir
	envv.set("PANER", e.exe)
	envv.set(ipc.EnvSocket, filepath.Join(e.runDir, "socket"))
	envv.set(ipc.EnvToken, s.token)
	envv.set("PANER_STEP", s.cfg.ID)
	envv.set("PANER_DIR", dir)
	envv.set("PANER_PREAMBLE", filepath.Join(e.runDir, "preamble.sh"))
	envv.set("PANER_LOG_DIR", e.logDir)
	shims := filepath.Join(e.runDir, "bin")
	if s.cfg.Privileged {
		shims = filepath.Join(e.runDir, "privileged")
		envv.set("SUDO_ASKPASS", filepath.Join(e.runDir, "askpass"))
	}
	path, _ := envv.get("PATH")
	envv.set("PATH", shims+":"+path)

	deps := config.Dependencies(e.cfg.Steps, s.cfg.ID)
	for _, other := range e.steps {
		if other.cfg != nil && deps[other.cfg.ID] {
			for _, kv := range other.outputs {
				envv.set(kv.Key, kv.Value)
			}
		}
	}
	for _, kv := range s.cfg.Env {
		envv.set(kv.Key, envv.expand(kv.Value, dir))
	}
	return envv
}

// execStep checks the conditions, asks the prompts and runs the script.
func (e *Engine) execStep(ctx context.Context, s *step, envv env, out io.Writer) result {
	cfg := s.cfg
	dir := resolve(cfg.BaseDir, envv.expand(cfg.Dir, cfg.BaseDir))
	if dir == "" {
		dir = cfg.BaseDir
	}
	interrupted := func() result {
		e.mu.Lock()
		defer e.mu.Unlock()
		if s.userCancelled {
			return result{Cancelled, "cancelled by the user", -1}
		}
		return result{Cancelled, "the run was stopped", -1}
	}
	failed := func(err error) result {
		if ctx.Err() != nil {
			return interrupted()
		}
		return result{Failed, err.Error(), -1}
	}

	if cfg.Privileged {
		if err := e.ensureSudo(ctx, s, out); err != nil {
			if errors.Is(err, prompt.ErrCancelled) {
				return interrupted()
			}
			return failed(err)
		}
	}

	for i, c := range cfg.Conditions {
		header(out, "condition", c.Run)
		code, err := e.shellCommand(ctx, c.Run, dir, envv, out, out)
		if ctx.Err() != nil {
			return interrupted()
		}
		if err != nil {
			return failed(fmt.Errorf("condition %d: %w", i+1, err))
		}
		e.addCheck(s, Check{Kind: "condition", Command: c.Run, Passed: code == 0})
		if code != 0 {
			reason := c.Reason
			if reason == "" {
				reason = "condition not met: " + firstLine(c.Run)
			}
			if c.Else == config.ThenFail {
				return result{Failed, reason, -1}
			}
			return result{Skipped, reason, -1}
		}
	}

	if cfg.DoneIf != "" {
		header(out, "done_if", cfg.DoneIf)
		code, err := e.shellCommand(ctx, cfg.DoneIf, dir, envv, out, out)
		if ctx.Err() != nil {
			return interrupted()
		}
		if err != nil {
			return failed(fmt.Errorf("done_if: %w", err))
		}
		e.addCheck(s, Check{Kind: "done_if", Command: cfg.DoneIf, Passed: code == 0})
		if code == 0 {
			return result{UpToDate, "already done", -1}
		}
	}

	inline, file := cfg.Run, cfg.Script
	for _, p := range cfg.Prompts {
		value, set, action, err := e.ask(ctx, s, p, envv, dir, out)
		if errors.Is(err, prompt.ErrCancelled) || ctx.Err() != nil {
			return interrupted()
		}
		if err != nil {
			return result{Failed, err.Error(), -1}
		}
		if set {
			envv.set(p.Var, value)
		}
		if action.IsZero() {
			continue
		}
		reason := action.Reason
		if reason == "" && action.Then != "" {
			reason = fmt.Sprintf("%s: %s", promptTitle(p), displayValue(p, value))
		}
		switch action.Then {
		case config.ThenDone:
			return result{Succeeded, reason, -1}
		case config.ThenSkip:
			return result{Skipped, reason, -1}
		case config.ThenFail:
			return result{Failed, reason, -1}
		}
		if action.Run != "" {
			inline, file = action.Run, ""
		} else if action.Script != "" {
			inline, file = "", action.Script
		}
	}

	if inline == "" && file == "" {
		return result{Succeeded, "", -1}
	}

	e.mu.Lock()
	e.setState(s, Running, "")
	e.mu.Unlock()

	runCtx := ctx
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(cfg.Timeout))
		defer cancel()
	}
	code, err := e.runScript(runCtx, s, dir, envv, inline, file, out)
	if ctx.Err() != nil {
		return interrupted()
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return result{Failed, fmt.Sprintf("timed out after %s", time.Duration(cfg.Timeout)), code}
	}
	if err != nil {
		return result{Failed, err.Error(), code}
	}

	e.mu.Lock()
	kind, declared := s.declaredKind, s.declaredReason
	e.mu.Unlock()
	switch {
	case code != 0:
		if kind == ipc.KindFail && declared != "" {
			return result{Failed, declared, code}
		}
		return result{Failed, fmt.Sprintf("exit code %d", code), code}
	case kind == ipc.KindSkip:
		return result{Skipped, declared, code}
	case kind == ipc.KindFail:
		return result{Failed, declared, code}
	}
	return result{Succeeded, "", code}
}

func (e *Engine) addCheck(s *step, c Check) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s.status.Checks = append(s.status.Checks, c)
	e.update(s)
}

func (e *Engine) addAnswer(s *step, a Answer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s.status.Answers = append(s.status.Answers, a)
	e.update(s)
}

// ask answers a prompt: from the environment, by its default with --yes, or
// by asking the user. set is false when the prompt's when condition fails.
func (e *Engine) ask(ctx context.Context, s *step, p *config.Prompt, envv env, dir string, out io.Writer) (value string, set bool, action *config.Action, err error) {
	answer := Answer{Var: p.Var, Header: promptTitle(p), Secret: p.Type == config.Password}
	options := p.Options

	if v, ok := envv.get(p.Var); ok {
		value, action = resolveAnswer(p, options, v)
		answer.Value, answer.Source = displayValue(p, value), "environment"
		e.addAnswer(s, answer)
		return value, true, action, nil
	}

	if p.When != "" {
		header(out, "when "+p.Var, p.When)
		code, err := e.shellCommand(ctx, p.When, dir, envv, out, out)
		if err != nil {
			return "", false, nil, fmt.Errorf("prompt %s: when: %w", p.Var, err)
		}
		e.addCheck(s, Check{Kind: "when " + p.Var, Command: p.When, Passed: code == 0})
		if code != 0 {
			return "", false, nil, nil
		}
	}

	if p.OptionsFrom != "" {
		header(out, "options of "+p.Var, p.OptionsFrom)
		var buf bytes.Buffer
		code, err := e.shellCommand(ctx, p.OptionsFrom, dir, envv, &buf, out)
		if err == nil && code != 0 {
			err = fmt.Errorf("exit code %d", code)
		}
		if err != nil {
			return "", false, nil, fmt.Errorf("prompt %s: options_from: %w", p.Var, err)
		}
		options = nil
		for line := range strings.SplitSeq(buf.String(), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				options = append(options, config.Option{Label: line, Value: line})
			}
		}
	}
	if (p.Type == config.Choose || p.Type == config.Filter) && len(options) == 0 {
		if p.Empty != nil {
			empty := *p.Empty
			if empty.Then == "" {
				empty.Then = config.ThenSkip
			}
			if empty.Reason == "" {
				empty.Reason = fmt.Sprintf("%s: nothing to choose from", promptTitle(p))
			}
			return "", false, &empty, nil
		}
		return "", false, nil, fmt.Errorf("prompt %s: nothing to choose from", p.Var)
	}

	def := p.Default
	if p.DefaultFrom != "" {
		header(out, "default of "+p.Var, p.DefaultFrom)
		var buf bytes.Buffer
		code, err := e.shellCommand(ctx, p.DefaultFrom, dir, envv, &buf, out)
		if err != nil {
			return "", false, nil, fmt.Errorf("prompt %s: default_from: %w", p.Var, err)
		}
		if code == 0 {
			def = strings.TrimSpace(buf.String())
		}
	}
	if p.Type == config.Confirm {
		def = prompt.No
		if b, _ := config.ParseBool(def); b {
			def = prompt.Yes
		}
	}
	defLabel := def
	if len(options) > 0 {
		defLabel = ""
		for _, o := range options {
			if o.Value == def || o.Label == def {
				defLabel = o.Label
			}
		}
	}

	if e.opts.AcceptDefaults && defLabel != "" {
		value, action = resolveAnswer(p, options, defLabel)
		answer.Value, answer.Source = displayValue(p, value), "default"
		e.addAnswer(s, answer)
		return value, true, action, nil
	}

	q := prompt.Question{
		Step: s.cfg.ID, StepName: s.cfg.Title(), Type: p.Type, Var: p.Var,
		Header: p.Header, Placeholder: p.Placeholder, Default: defLabel,
	}
	for _, o := range options {
		q.Options = append(q.Options, o.Label)
	}
	got, err := e.askUser(ctx, s, q)
	if err != nil {
		if errors.Is(err, prompt.ErrNoAnswer) {
			return "", false, nil, fmt.Errorf("prompt %s: %v: set %s, or give --yes when it has a default", p.Var, err, p.Var)
		}
		return "", false, nil, err
	}
	value, action = resolveAnswer(p, options, got)
	answer.Value, answer.Source = displayValue(p, value), "asked"
	e.addAnswer(s, answer)
	return value, true, action, nil
}

// askUser asks the frontend, with the step shown as prompting meanwhile. A
// step waiting for the user gives its slot to another step, but keeps its
// locks; it takes the slot back with the answer, even if that goes over
// max_parallel for a while.
func (e *Engine) askUser(ctx context.Context, s *step, q prompt.Question) (string, error) {
	if e.opts.Asker == nil {
		return "", prompt.ErrNoAnswer
	}
	e.mu.Lock()
	previous := s.status.State
	e.setState(s, Prompting, "")
	if s.cfg != nil {
		e.running--
		e.schedule()
	}
	e.mu.Unlock()

	answer, err := e.opts.Asker.Ask(ctx, q)

	e.mu.Lock()
	if s.cfg != nil {
		e.running++
	}
	if s.status.State == Prompting {
		e.setState(s, previous, "")
	}
	e.mu.Unlock()
	return answer, err
}

// resolveAnswer maps an answer to the value exported and to its action.
func resolveAnswer(p *config.Prompt, options []config.Option, answer string) (string, *config.Action) {
	switch p.Type {
	case config.Confirm:
		if b, _ := config.ParseBool(answer); b {
			return prompt.Yes, p.Yes
		}
		return prompt.No, p.No
	case config.Choose, config.Filter:
		for _, o := range options {
			if o.Label == answer || o.Value == answer {
				action := o.Action
				return o.Value, &action
			}
		}
	}
	return answer, nil
}

func promptTitle(p *config.Prompt) string {
	if p.Header != "" {
		return p.Header
	}
	return p.Var
}

func displayValue(p *config.Prompt, value string) string {
	if p.Type == config.Password {
		return "••••••"
	}
	if p.Type == config.Confirm {
		if value == prompt.Yes {
			return "yes"
		}
		return "no"
	}
	return value
}

func firstLine(s string) string {
	first, _, multi := strings.Cut(strings.TrimSpace(s), "\n")
	if multi {
		return first + " …"
	}
	return first
}
