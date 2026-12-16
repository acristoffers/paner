package ui

import (
	"fmt"
	"os"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
)

// Run runs cfg in the terminal UI, until the user quits. It returns the
// final status of the steps and where their logs are.
func Run(cfg *config.Config, opts engine.Options, th theme.Theme) ([]engine.Status, string, error) {
	events := newBatcher()
	a := &asker{send: func(tea.Msg) {}}
	opts.Asker = a
	opts.Notify = events.push

	e, err := engine.New(cfg, opts)
	if err != nil {
		return nil, "", err
	}

	originalBackground := termenv.DefaultOutput().BackgroundColor()
	termenv.DefaultOutput().SetBackgroundColor(termenv.ColorProfile().Color(string(th.Background)))

	p := tea.NewProgram(New(th, cfg.Name, e, e.Statuses(), events), tea.WithAltScreen())
	a.send = p.Send
	final, err := p.Run()

	termenv.DefaultOutput().SetBackgroundColor(originalBackground)
	if e.Running() {
		fmt.Fprintln(os.Stderr, "Stopping the running steps…")
	}
	e.Close()
	statuses := e.Statuses()

	if err != nil {
		return statuses, e.LogDir(), err
	}
	if m, ok := final.(Model); ok && m.err != nil {
		return statuses, e.LogDir(), m.err
	}
	return statuses, e.LogDir(), nil
}
