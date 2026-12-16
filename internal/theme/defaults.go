package theme

import (
	"fmt"
	"math"

	"github.com/charmbracelet/lipgloss"
)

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

// SelectionForeground is the color of text on SelectionBackground: the
// theme's foreground or background, whichever stands out more. Themes pick
// light selections (text in the background color) as well as dark ones
// (text in the foreground color).
func (t Theme) SelectionForeground() lipgloss.Color {
	sel, okSel := luminance(t.SelectionBackground)
	fg, okFg := luminance(t.Foreground)
	bg, okBg := luminance(t.Background)
	if !okSel || !okFg || !okBg {
		return t.Background
	}
	if contrast(sel, fg) > contrast(sel, bg) {
		return t.Foreground
	}
	return t.Background
}

// luminance is the relative luminance of a #rrggbb color, as WCAG defines it.
func luminance(c lipgloss.Color) (float64, bool) {
	var r, g, b uint8
	if _, err := fmt.Sscanf(string(c), "#%02x%02x%02x", &r, &g, &b); err != nil {
		return 0, false
	}
	channel := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b), true
}

func contrast(a, b float64) float64 {
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}
