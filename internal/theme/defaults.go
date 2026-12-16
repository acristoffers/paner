package theme

import "github.com/charmbracelet/lipgloss"

// WithDefaults fills in the status colors that theme files written for
// tmux-tui lack, using the terminal's own ANSI green, red and blue.
func (t Theme) WithDefaults() Theme {
	if t.Green == "" {
		t.Green = lipgloss.Color("2")
	}
	if t.Red == "" {
		t.Red = lipgloss.Color("1")
	}
	if t.Blue == "" {
		t.Blue = lipgloss.Color("4")
	}
	return t
}
