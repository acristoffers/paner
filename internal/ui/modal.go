package ui

import (
	"fmt"
	"strings"

	"github.com/acristoffers/paner/internal/prompt"
	"github.com/acristoffers/paner/internal/theme"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// askReply answers a question asked by the engine.
type askReply struct {
	answer string
	err    error
}

// question is a question waiting for an answer.
type question struct {
	id    int
	batch int
	q     prompt.Question
	reply chan askReply
}

// listHeight is how many options a choose or filter modal shows at once.
const listHeight = 10

// modal asks the question at the head of the queue.
type modal struct {
	question *question
	input    textinput.Model
	// yes is the highlighted answer of a confirm question.
	yes bool
	// cursor is the highlighted option, an index in filtered.
	cursor   int
	filtered []string
}

func newModal(qu *question) *modal {
	m := &modal{question: qu}
	q := qu.q
	m.input = textinput.New()
	m.input.Prompt = "› "
	m.input.Placeholder = q.Placeholder
	switch q.Type {
	case prompt.Confirm:
		m.yes = q.Default == prompt.Yes
	case prompt.Password:
		m.input.EchoMode = textinput.EchoPassword
		m.input.EchoCharacter = '•'
		m.input.Focus()
	case prompt.Choose, prompt.Filter:
		m.filtered = q.Options
		for i, o := range q.Options {
			if o == q.Default {
				m.cursor = i
			}
		}
		if q.Type == prompt.Filter {
			if m.input.Placeholder == "" {
				m.input.Placeholder = "type to filter"
			}
			m.input.Focus()
		}
	default:
		m.input.SetValue(q.Default)
		m.input.CursorEnd()
		m.input.Focus()
	}
	return m
}

// update handles a key. It returns the answer once given.
func (m *modal) update(msg tea.KeyMsg) (answer string, answered bool, cmd tea.Cmd) {
	q := m.question.q
	key := msg.String()
	switch q.Type {
	case prompt.Confirm:
		switch key {
		case "y", "Y":
			return prompt.Yes, true, nil
		case "n", "N":
			return prompt.No, true, nil
		case "left", "right", "h", "l", "tab", "shift+tab":
			m.yes = !m.yes
		case "enter":
			if m.yes {
				return prompt.Yes, true, nil
			}
			return prompt.No, true, nil
		}
		return "", false, nil

	case prompt.Choose, prompt.Filter:
		switch key {
		case "enter":
			if len(m.filtered) == 0 {
				return "", false, nil
			}
			return m.filtered[m.cursor], true, nil
		case "up", "ctrl+p", "ctrl+k":
			m.move(-1)
			return "", false, nil
		case "down", "ctrl+n", "ctrl+j":
			m.move(1)
			return "", false, nil
		case "pgup":
			m.move(-listHeight)
			return "", false, nil
		case "pgdown":
			m.move(listHeight)
			return "", false, nil
		}
		if q.Type == prompt.Choose && !m.input.Focused() {
			switch key {
			case "k":
				m.move(-1)
			case "j":
				m.move(1)
			case "g", "home":
				m.cursor = 0
			case "G", "end":
				m.cursor = max(0, len(m.filtered)-1)
			case "/":
				return "", false, m.input.Focus()
			default:
				if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
					if n := int(key[0] - '1'); n < len(m.filtered) {
						return m.filtered[n], true, nil
					}
				}
			}
			return "", false, nil
		}
		before := m.input.Value()
		m.input, cmd = m.input.Update(msg)
		if m.input.Value() != before {
			selected := ""
			if m.cursor < len(m.filtered) {
				selected = m.filtered[m.cursor]
			}
			m.filtered = prompt.Match(q.Options, m.input.Value())
			m.cursor = 0
			for i, o := range m.filtered {
				if o == selected {
					m.cursor = i
				}
			}
		}
		return "", false, cmd

	default:
		if key == "enter" {
			value := m.input.Value()
			if value == "" && q.Type != prompt.Password {
				value = q.Default
			}
			return value, true, nil
		}
		m.input, cmd = m.input.Update(msg)
		return "", false, cmd
	}
}

// escape handles the escape key inside the modal: it closes the filter of a
// choose question. It reports whether it used the key.
func (m *modal) escape() bool {
	if m.question.q.Type == prompt.Choose && m.input.Focused() {
		m.input.Blur()
		m.input.SetValue("")
		m.filtered = m.question.q.Options
		m.cursor = 0
		return true
	}
	return false
}

func (m *modal) move(delta int) {
	if len(m.filtered) == 0 {
		return
	}
	m.cursor = max(0, min(len(m.filtered)-1, m.cursor+delta))
}

// view renders the modal box, at most width columns wide.
func (m *modal) view(th theme.Theme, width, queued int) string {
	q := m.question.q
	inner := max(20, min(70, width-6))
	base := lipgloss.NewStyle().Background(th.Background).Foreground(th.Foreground)
	accent := base.Foreground(th.Accent).Bold(true)
	dim := base.Faint(true)
	selected := base.Background(th.SelectionBackground).Foreground(th.SelectionForeground()).Bold(true)

	var lines []string
	who := q.StepName
	if who == "" {
		who = q.Step
	}
	if who != "" {
		lines = append(lines, dim.Render(ansi.Truncate(who+" asks:", inner, "…")))
	}
	for l := range strings.SplitSeq(wrap(q.Title(), inner), "\n") {
		lines = append(lines, accent.Render(l))
	}
	lines = append(lines, "")

	switch q.Type {
	case prompt.Confirm:
		yes, no := base.Padding(0, 2).Render("Yes"), base.Padding(0, 2).Render("No")
		if m.yes {
			yes = selected.Padding(0, 2).Render("Yes")
		} else {
			no = selected.Padding(0, 2).Render("No")
		}
		lines = append(lines, yes+base.Render("  ")+no)
		lines = append(lines, "", dim.Render("y/n, ←/→ and enter"))

	case prompt.Choose, prompt.Filter:
		if q.Type == prompt.Filter || m.input.Focused() {
			m.input.Width = inner - 3
			lines = append(lines, m.input.View(), "")
		}
		start := max(0, min(m.cursor-listHeight/2, len(m.filtered)-listHeight))
		end := min(len(m.filtered), start+listHeight)
		if len(m.filtered) == 0 {
			lines = append(lines, dim.Render("no match"))
		}
		for i := start; i < end; i++ {
			label := ansi.Truncate(m.filtered[i], inner-5, "…")
			prefix := "  "
			if q.Type == prompt.Choose && !m.input.Focused() && i-start < 9 && start == 0 {
				prefix = fmt.Sprintf("%d ", i+1)
			}
			if i == m.cursor {
				lines = append(lines, selected.Render("› "+label))
			} else {
				lines = append(lines, dim.Render(prefix)+base.Render(label))
			}
		}
		if len(m.filtered) > listHeight {
			lines = append(lines, dim.Render(fmt.Sprintf("%d/%d", m.cursor+1, len(m.filtered))))
		}
		hint := "↑/↓ and enter"
		if q.Type == prompt.Choose && !m.input.Focused() {
			hint = "j/k, 1-9, / to filter, enter"
		}
		lines = append(lines, "", dim.Render(hint))

	default:
		m.input.Width = inner - 3
		lines = append(lines, m.input.View())
		if q.Type != prompt.Password && q.Default != "" {
			lines = append(lines, dim.Render(ansi.Truncate("default: "+q.Default, inner, "…")))
		}
		lines = append(lines, "", dim.Render("enter to answer"))
	}
	footer := "esc: answer later (p)"
	if queued > 1 {
		footer += fmt.Sprintf(" · %d more questions waiting", queued-1)
	}
	lines = append(lines, dim.Render(footer))

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(th.Accent).
		BorderBackground(th.Background).
		Background(th.Background).
		Padding(0, 1).
		Width(inner + 2)
	return box.Render(strings.Join(lines, "\n"))
}

// wrap breaks text into lines of at most width columns.
func wrap(text string, width int) string {
	return ansi.Wrap(text, width, " ")
}
