package engine

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/ipc"
	"github.com/acristoffers/paner/internal/prompt"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// handle answers the helper commands that steps run.
func (e *Engine) handle(ctx context.Context, req ipc.Request) ipc.Response {
	if req.Kind == ipc.KindAskpass {
		return e.askpass(ctx, req)
	}

	e.mu.Lock()
	s, ok := e.tokens[req.Token]
	if !ok || !s.status.State.Active() {
		e.mu.Unlock()
		return ipc.Response{Error: "this step is not running"}
	}

	switch req.Kind {
	case ipc.KindNote:
		s.status.Note = req.Text
		e.update(s)
	case ipc.KindSkip, ipc.KindFail:
		s.declaredKind, s.declaredReason = req.Kind, req.Text
		if req.Text == "" && req.Kind == ipc.KindFail {
			s.declaredReason = "failed"
		}
	case ipc.KindSet:
		if !keyPattern.MatchString(req.Key) {
			e.mu.Unlock()
			return ipc.Response{Error: fmt.Sprintf("invalid variable name %q", req.Key)}
		}
		replaced := false
		for i, kv := range s.outputs {
			if kv.Key == req.Key {
				s.outputs[i].Value, replaced = req.Value, true
			}
		}
		if !replaced {
			s.outputs = append(s.outputs, config.KV{Key: req.Key, Value: req.Value})
		}
	case ipc.KindPrompt:
		e.mu.Unlock()
		return e.runtimePrompt(ctx, s, req)
	default:
		e.mu.Unlock()
		return ipc.Response{Error: fmt.Sprintf("unknown request %q", req.Kind)}
	}
	e.mu.Unlock()
	return ipc.Response{}
}

// runtimePrompt asks a question that a running script sends with paner prompt.
func (e *Engine) runtimePrompt(ctx context.Context, s *step, req ipc.Request) ipc.Response {
	if req.Question == nil {
		return ipc.Response{Error: "no question"}
	}
	q := *req.Question
	q.Step, q.StepName = s.cfg.ID, s.cfg.Title()
	if q.Type == prompt.Confirm && q.Default != prompt.Yes {
		q.Default = prompt.No
	}
	if (q.Type == prompt.Choose || q.Type == prompt.Filter) && len(q.Options) == 0 {
		return ipc.Response{Error: "nothing to choose from"}
	}

	if e.opts.AcceptDefaults && q.Default != "" {
		return ipc.Response{Value: q.Default}
	}

	// The question goes away with the client or with the step.
	e.mu.Lock()
	stepCancel := s.cancel
	e.mu.Unlock()
	if stepCancel == nil {
		return ipc.Response{Error: "this step is not running"}
	}
	answer, err := e.askUser(ctx, s, q)
	switch {
	case errors.Is(err, prompt.ErrCancelled), ctx.Err() != nil:
		return ipc.Response{Cancelled: true}
	case err != nil:
		return ipc.Response{Error: err.Error()}
	}
	return ipc.Response{Value: answer}
}

// askpass gives sudo the password of the run, asking it if needed.
func (e *Engine) askpass(ctx context.Context, req ipc.Request) ipc.Response {
	if req.Token != e.askToken {
		return ipc.Response{Error: "not a privileged step"}
	}
	e.pwMu.Lock()
	password := e.password
	e.pwMu.Unlock()
	if password != "" {
		return ipc.Response{Value: password}
	}
	if e.opts.Asker == nil {
		return ipc.Response{Error: prompt.ErrNoAnswer.Error()}
	}
	header := req.Text
	if header == "" {
		header = "sudo password"
	}
	answer, err := e.opts.Asker.Ask(ctx, prompt.Question{Type: prompt.Password, Header: header, StepName: "sudo"})
	if err != nil {
		if errors.Is(err, prompt.ErrCancelled) {
			return ipc.Response{Cancelled: true}
		}
		return ipc.Response{Error: err.Error()}
	}
	// A wrong password is given to sudo, which says so, but not kept.
	if e.checkPassword(ctx, answer) {
		e.pwMu.Lock()
		e.password = answer
		e.pwMu.Unlock()
	}
	return ipc.Response{Value: answer}
}
