package ui

import (
	"fmt"

	"github.com/acristoffers/paner/internal/theme"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/truncate"
)

// Frame is a bordered pane with its title in the top border, as in tmux-tui.
type Frame struct {
	title    string
	contents string
	width    int
	height   int
	focused  bool
}

func (frame Frame) View(theme theme.Theme) string {
	roundedBorder := lipgloss.RoundedBorder()

	// Account for paddings and borders
	width := frame.width - 2
	height := frame.height - 2

	// Labeled top border
	truncated := truncate.String(fmt.Sprintf(" %s ", frame.title), uint(width-2))
	title := lipgloss.PlaceHorizontal(width-1, lipgloss.Left, truncated, lipgloss.WithWhitespaceChars(roundedBorder.Top))
	borderTop := fmt.Sprintf("%s%s%s%s", roundedBorder.TopLeft, roundedBorder.Top, title, roundedBorder.TopRight)

	style := lipgloss.NewStyle().
		Background(theme.Background).
		BorderBackground(theme.Background).
		BorderForeground(theme.Foreground).
		Foreground(theme.Foreground)

	// The content area is the inner width minus the 1 column paddings.
	contents := style.Align(lipgloss.Left, lipgloss.Top).
		MaxWidth(width - 2).
		MaxHeight(height).
		Render(frame.contents)

	header := style.SetString(borderTop)
	pane := style.Border(lipgloss.RoundedBorder(), false, true, true, true).
		Height(height).
		PaddingLeft(1).
		PaddingRight(1).
		Width(width).
		SetString(contents)

	if frame.focused {
		header = header.Foreground(theme.Accent).BorderForeground(theme.Accent)
		pane = pane.Foreground(theme.Accent).BorderForeground(theme.Accent)
	}

	return lipgloss.JoinVertical(lipgloss.Top, header.String(), pane.String())
}
