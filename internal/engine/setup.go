package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/acristoffers/paner/internal/prompt"
)

// writeShims writes the preamble and the commands put first in the steps'
// PATH: paner itself, and a sudo that asks the password through paner in
// privileged steps and refuses to run in the others.
func (e *Engine) writeShims() error {
	if err := os.WriteFile(filepath.Join(e.runDir, "preamble.sh"), []byte(e.cfg.Preamble+"\n"), 0o600); err != nil {
		return err
	}
	e.sudo, _ = exec.LookPath("sudo")

	plain := filepath.Join(e.runDir, "bin")
	privileged := filepath.Join(e.runDir, "privileged")
	for _, dir := range []string{plain, privileged} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		if err := os.Symlink(e.exe, filepath.Join(dir, "paner")); err != nil {
			return err
		}
	}

	deny := "#!/bin/sh\necho \"paner: step $PANER_STEP is not privileged: add 'privileged: true' to it to use sudo\" >&2\nexit 1\n"
	allow := "#!/bin/sh\necho 'paner: sudo not found' >&2\nexit 127\n"
	if e.sudo != "" {
		allow = fmt.Sprintf("#!/bin/sh\nexec %s -A \"$@\"\n", shellQuote(e.sudo))
	}
	if e.askToken == "" {
		e.askToken = newToken()
	}
	askpass := fmt.Sprintf("#!/bin/sh\nPANER_SOCKET=%s PANER_TOKEN=%s exec %s askpass \"$@\"\n",
		shellQuote(filepath.Join(e.runDir, "socket")), e.askToken, shellQuote(e.exe))

	for path, content := range map[string]string{
		filepath.Join(plain, "sudo"):       deny,
		filepath.Join(privileged, "sudo"):  allow,
		filepath.Join(e.runDir, "askpass"): askpass,
	} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			return err
		}
	}
	return nil
}

// baseEnv is the environment of the run before the vars: the process's,
// the configuration's env and the --set values.
func (e *Engine) baseEnv() env {
	envv := envFromOS()
	for _, v := range e.cfg.Env {
		if _, ok := e.opts.Set[v.Name]; !ok {
			envv.set(v.Name, envv.expand(v.Value, v.Dir))
		}
	}
	for k, v := range e.opts.Set {
		envv.set(k, v)
	}
	return envv
}

// runSetup computes the vars and asks the sudo password, then lets the steps run.
func (e *Engine) runSetup() {
	defer e.wg.Done()
	s := e.setup

	e.mu.Lock()
	ctx, cancel := context.WithCancel(e.ctx)
	s.cancel = cancel
	s.userCancelled = false
	logPath := filepath.Join(e.logDir, "setup.log")
	if s.status.Attempt > 1 {
		logPath = filepath.Join(e.logDir, fmt.Sprintf("setup.%d.log", s.status.Attempt))
	}
	f, _ := os.Create(logPath)
	if f != nil {
		s.status.LogPath = logPath
		e.update(s)
	}
	e.mu.Unlock()
	defer cancel()
	if f != nil {
		defer f.Close()
	}
	out := &stepWriter{e: e, id: SetupID, file: f}

	envv, err := e.computeVars(ctx, s, out)
	if err == nil && e.needsSudo() {
		err = e.ensureSudo(ctx, s, out)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	s.cancel = nil
	if err != nil {
		state, reason := Failed, err.Error()
		if ctx.Err() != nil {
			state, reason = Cancelled, "the run was stopped"
			if s.userCancelled {
				reason = "cancelled by the user"
			}
		}
		e.setState(s, state, reason)
		for _, other := range e.steps {
			if other != s && (other.status.State == Pending || other.status.State == Waiting) {
				e.setState(other, Blocked, "setup did not succeed")
			}
		}
		e.schedule()
		return
	}
	e.env = envv
	e.setupDone = true
	e.setState(s, Succeeded, "")
	e.schedule()
}

// computeVars runs the vars commands, in order. A variable already in the
// environment keeps its value.
func (e *Engine) computeVars(ctx context.Context, s *step, out io.Writer) (env, error) {
	envv := e.baseEnv()
	path, _ := envv.get("PATH")
	for _, v := range e.cfg.Vars {
		if value, ok := envv.get(v.Name); ok {
			fmt.Fprintf(out, "%s=%s \x1b[2m(from the environment)\x1b[0m\n", v.Name, value)
			e.addAnswer(s, Answer{Var: v.Name, Value: value, Source: "environment"})
			continue
		}
		header(out, "var "+v.Name, v.Run)
		local := envv.clone()
		local.set("PANER_DIR", v.Dir)
		local.set("PATH", filepath.Join(e.runDir, "bin")+":"+path)
		var buf bytes.Buffer
		code, err := e.shellCommand(ctx, v.Run, v.Dir, local, &buf, out)
		if err == nil && code != 0 {
			err = fmt.Errorf("exit code %d", code)
		}
		if err != nil {
			return env{}, fmt.Errorf("var %s (%s:%d): %w", v.Name, v.File, v.Line, err)
		}
		value := strings.TrimRight(buf.String(), "\r\n")
		envv.set(v.Name, value)
		fmt.Fprintf(out, "%s=%s\n", v.Name, value)
		e.addAnswer(s, Answer{Var: v.Name, Value: value, Source: "computed"})
	}
	return envv, nil
}

// needsSudo reports whether a privileged step is to run.
func (e *Engine) needsSudo() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.steps {
		if st := s.status.State; s.cfg != nil && s.cfg.Privileged && !st.Done() && st != Idle {
			return true
		}
	}
	return false
}

// ensureSudo makes sure sudo can run, asking the password once for the
// whole run. Steps calling it together wait for the first to get it.
func (e *Engine) ensureSudo(ctx context.Context, s *step, out io.Writer) error {
	e.sudoMu.Lock()
	defer e.sudoMu.Unlock()
	if e.sudoReady {
		return nil
	}
	if err := e.acquireSudo(ctx, s, out); err != nil {
		return err
	}
	e.sudoReady = true
	return nil
}

// acquireSudo asks the sudo password and checks it, unless sudo needs none.
func (e *Engine) acquireSudo(ctx context.Context, s *step, out io.Writer) error {
	if os.Geteuid() == 0 {
		fmt.Fprintln(out, "sudo: running as root")
		return nil
	}
	if e.sudo == "" {
		return errors.New("privileged steps need sudo, which is not installed")
	}
	e.pwMu.Lock()
	known := e.password != ""
	e.pwMu.Unlock()
	if known {
		return nil
	}
	if code, err := command(ctx, []string{e.sudo, "-n", "-k", "true"}, "", os.Environ(), io.Discard, io.Discard); err == nil && code == 0 {
		fmt.Fprintln(out, "sudo: no password needed")
		return nil
	}

	name := "you"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	for attempt := 1; attempt <= 3; attempt++ {
		q := prompt.Question{Step: s.status.ID, StepName: s.status.Name, Type: prompt.Password, Header: fmt.Sprintf("[sudo] password for %s", name)}
		if attempt > 1 {
			q.Header += " (wrong password, try again)"
		}
		password, err := e.askUser(ctx, s, q)
		if err != nil {
			if errors.Is(err, prompt.ErrNoAnswer) {
				return errors.New("privileged steps need the sudo password, and paner cannot ask for it")
			}
			return err
		}
		if e.checkPassword(ctx, password) {
			e.pwMu.Lock()
			e.password = password
			e.pwMu.Unlock()
			fmt.Fprintln(out, "sudo: password accepted")
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fmt.Fprintln(out, "sudo: wrong password")
	}
	return errors.New("wrong sudo password")
}

func (e *Engine) checkPassword(ctx context.Context, password string) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.sudo, "-k", "-S", "-p", "", "true")
	cmd.Stdin = strings.NewReader(password + "\n")
	return cmd.Run() == nil
}
