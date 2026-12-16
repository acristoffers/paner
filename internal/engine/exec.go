package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// killGrace is how long a cancelled process group has between SIGTERM and SIGKILL.
var killGrace = 5 * time.Second

// command runs argv in its own process group, with stdin on /dev/null. A
// cancelled context sends SIGTERM to the whole group, then SIGKILL. It
// returns the exit code, 128+signal when killed by a signal.
func command(ctx context.Context, argv []string, dir string, environ []string, stdout, stderr io.Writer) (int, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = environ
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		time.AfterFunc(killGrace, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		return nil
	}
	// A background process left behind may hold the output open: stop waiting for it.
	cmd.WaitDelay = killGrace + time.Second

	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return exitErr.ExitCode(), nil
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return cmd.ProcessState.ExitCode(), nil
	}
	return -1, err
}

// shellCommand runs a command line with the configured shell, after the preamble.
func (e *Engine) shellCommand(ctx context.Context, line, dir string, envv env, stdout, stderr io.Writer) (int, error) {
	script := line
	if e.cfg.Preamble != "" {
		script = e.cfg.Preamble + "\n" + line
	}
	argv := append(append([]string{}, e.cfg.Shell...), "-c", script)
	return command(ctx, argv, dir, envv.list(), stdout, stderr)
}

// runScript runs an inline script, after the preamble, or a script file. A
// file that is executable runs by itself, any other runs with the shell.
func (e *Engine) runScript(ctx context.Context, s *step, dir string, envv env, inline, file string, out io.Writer) (int, error) {
	var argv []string
	if inline != "" {
		path := filepath.Join(e.runDir, "scripts", fmt.Sprintf("%s-%d.sh", s.cfg.ID, s.status.Attempt))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return -1, err
		}
		content := inline
		if e.cfg.Preamble != "" {
			content = e.cfg.Preamble + "\n" + inline
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return -1, err
		}
		argv = append(append([]string{}, e.cfg.Shell...), path)
	} else {
		path := resolve(s.cfg.BaseDir, envv.expand(file, s.cfg.BaseDir))
		info, err := os.Stat(path)
		if err != nil {
			return -1, err
		}
		if info.Mode()&0o111 != 0 {
			argv = []string{path}
		} else {
			argv = append(append([]string{}, e.cfg.Shell...), path)
		}
	}
	return command(ctx, argv, dir, envv.list(), out, out)
}

func resolve(base, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

// stepWriter sends a step's output to its log file and to the frontend.
type stepWriter struct {
	e    *Engine
	id   string
	file *os.File
}

func (w *stepWriter) Write(p []byte) (int, error) {
	if w.file != nil {
		_, _ = w.file.Write(p)
	}
	w.e.notify(OutputEvent{Step: w.id, Data: append([]byte(nil), p...)})
	return len(p), nil
}

// header writes a dim line telling what runs next.
func header(w io.Writer, kind, command string) {
	first, _, multi := strings.Cut(strings.TrimSpace(command), "\n")
	if multi {
		first += " …"
	}
	fmt.Fprintf(w, "\x1b[2m› %s: %s\x1b[0m\n", kind, first)
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
