package ui

import (
	"fmt"
	"strings"

	"github.com/acristoffers/paner/internal/engine"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// layout gives the sizes of the panes.
type layout struct {
	listWidth, rightWidth    int
	paneHeight               int
	detailsHeight, outHeight int
}

func (m *Model) layout() layout {
	var l layout
	l.listWidth = max(24, min(56, m.width/3))
	if m.width < 60 {
		l.listWidth = m.width / 2
	}
	l.rightWidth = m.width - l.listWidth
	l.paneHeight = max(3, m.height-1) // the status bar takes a line
	l.detailsHeight = min(len(m.detailLines(l.rightWidth-4))+2, max(5, l.paneHeight*2/5))
	l.outHeight = l.paneHeight - l.detailsHeight
	if l.outHeight < 3 {
		l.outHeight = 3
		l.detailsHeight = max(0, l.paneHeight-3)
	}
	return l
}

// outputHeight is how many output lines the output pane shows.
func (m *Model) outputHeight() int {
	if m.height == 0 {
		return 10
	}
	return max(1, m.layout().outHeight-2)
}

func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	if m.quitting {
		return ""
	}
	l := m.layout()

	list := Frame{title: m.listTitle(), contents: m.listView(l.listWidth-4, l.paneHeight-2), width: l.listWidth, height: l.paneHeight, focused: m.focus == focusSteps}
	details := Frame{title: "Details", contents: strings.Join(m.detailLines(l.rightWidth-4), "\n"), width: l.rightWidth, height: l.detailsHeight}
	output := Frame{title: m.outputTitle(), contents: m.outputView(l.rightWidth-4, l.outHeight-2), width: l.rightWidth, height: l.outHeight, focused: m.focus == focusOutput}

	right := output.View(m.theme)
	if l.detailsHeight >= 3 {
		right = lipgloss.JoinVertical(lipgloss.Left, details.View(m.theme), right)
	}
	screen := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.JoinHorizontal(lipgloss.Top, list.View(m.theme), right),
		m.statusBar())

	switch {
	case m.confirmQuit:
		screen = overlay(screen, m.box("Steps are still running.\nQuit and stop them? (y/n)"), m.width, m.height)
	case m.modal != nil:
		screen = overlay(screen, m.modal.view(m.theme, m.width, len(m.questions)), m.width, m.height)
	case m.help:
		screen = overlay(screen, m.box(helpText), m.width, m.height)
	}
	return screen
}

func (m *Model) listTitle() string {
	title := "Steps"
	if m.title != "" {
		title = m.title
	}
	if m.filtering || m.filter != "" {
		cursor := ""
		if m.filtering {
			cursor = "▏"
		}
		title += " /" + m.filter + cursor
	}
	return title
}

// stateStyle colors a state's mark.
func (m *Model) stateStyle(st engine.State) lipgloss.Style {
	base := lipgloss.NewStyle().Background(m.theme.Background).Foreground(m.theme.Foreground)
	switch st {
	case engine.Succeeded, engine.UpToDate:
		return base.Foreground(m.theme.Green)
	case engine.Failed:
		return base.Foreground(m.theme.Red)
	case engine.Checking, engine.Running:
		return base.Foreground(m.theme.Blue)
	case engine.Prompting:
		return base.Foreground(m.theme.Secondary).Bold(true)
	case engine.Blocked, engine.Cancelled:
		return base.Foreground(m.theme.Secondary)
	case engine.Skipped, engine.Idle, engine.Pending, engine.Waiting:
		return base.Faint(true)
	}
	return base
}

func (m *Model) icon(st engine.State) string {
	if st == engine.Running || st == engine.Checking {
		return spinner[m.frame%len(spinner)]
	}
	return st.Icon()
}

func (m *Model) listView(width, height int) string {
	steps := m.visible()
	if len(steps) == 0 {
		return lipgloss.NewStyle().Faint(true).Render("no step matches")
	}
	sel := m.selectedIndex(steps)
	if sel >= 0 {
		if sel < m.listOffset {
			m.listOffset = sel
		}
		if sel >= m.listOffset+height {
			m.listOffset = sel - height + 1
		}
	}
	m.listOffset = max(0, min(m.listOffset, len(steps)-height))

	base := lipgloss.NewStyle().Background(m.theme.Background).Foreground(m.theme.Foreground)
	dim := base.Faint(true)
	var lines []string
	for i := m.listOffset; i < len(steps) && i < m.listOffset+height; i++ {
		st := steps[i].status
		selected := i == sel

		mark := m.icon(st.State)
		name := st.Name
		right := ""
		if d := st.Duration(); d > 0 && st.State != engine.Pending && st.State != engine.Waiting {
			right = formatDuration(d)
		}
		extra := st.Note
		if extra == "" && (st.State == engine.Skipped || st.State == engine.Failed || st.State == engine.Blocked || st.State == engine.Cancelled) {
			extra = st.Reason
		}

		avail := width - 2 - lipgloss.Width(right) - 1
		name = ansi.Truncate(name, max(1, avail), "…")
		extraSpace := avail - lipgloss.Width(name) - 1
		extraText := ""
		if extra != "" && extraSpace > 3 {
			extraText = " " + ansi.Truncate(extra, extraSpace, "…")
		}
		pad := max(0, width-2-lipgloss.Width(name)-lipgloss.Width(extraText)-lipgloss.Width(right))

		if selected {
			bg := lipgloss.NewStyle().Background(m.theme.SelectionBackground).Foreground(m.theme.SelectionForeground()).Bold(true)
			if m.focus != focusSteps {
				bg = bg.Bold(false)
			}
			lines = append(lines, bg.Render(mark+" "+name+extraText+strings.Repeat(" ", pad)+right))
			continue
		}
		nameStyle := base
		if st.State == engine.Skipped || st.State == engine.Blocked || st.State == engine.Cancelled {
			nameStyle = dim.Strikethrough(true)
		}
		lines = append(lines, m.stateStyle(st.State).Render(mark)+base.Render(" ")+nameStyle.Render(name)+dim.Render(extraText)+base.Render(strings.Repeat(" ", pad))+dim.Render(right))
	}
	return strings.Join(lines, "\n")
}

// detailLines describes the selected step.
func (m *Model) detailLines(width int) []string {
	v := m.current()
	if v == nil || width <= 0 {
		return nil
	}
	st := v.status
	base := lipgloss.NewStyle().Background(m.theme.Background).Foreground(m.theme.Foreground)
	label := base.Foreground(m.theme.Accent)
	dim := base.Faint(true)
	trunc := func(s string) string { return ansi.Truncate(s, width, "…") }

	var lines []string
	title := base.Bold(true).Render(st.Name)
	if st.ID != st.Name && st.ID != engine.SetupID {
		title += dim.Render(" (" + st.ID + ")")
	}
	state := m.stateStyle(st.State).Render(st.State.Icon() + " " + st.State.String())
	switch {
	case st.Reason != "":
		state += dim.Render(" — " + st.Reason)
	case st.State == engine.Idle:
		state += dim.Render(" — enter runs it, with the steps it needs")
	}
	lines = append(lines, trunc(title), trunc(state))
	if st.Description != "" {
		for l := range strings.SplitSeq(ansi.Wrap(st.Description, width, " "), "\n") {
			lines = append(lines, dim.Render(l))
		}
	}
	if st.Note != "" {
		lines = append(lines, trunc(label.Render("Note: ")+base.Render(st.Note)))
	}

	var facts []string
	if len(st.Needs) > 0 {
		facts = append(facts, "needs "+strings.Join(st.Needs, ", "))
	}
	if st.Privileged {
		facts = append(facts, "privileged")
	}
	if st.AllowFail {
		facts = append(facts, "may fail")
	}
	if st.Attempt > 1 {
		facts = append(facts, fmt.Sprintf("attempt %d", st.Attempt))
	}
	if d := st.Duration(); d > 0 {
		facts = append(facts, formatDuration(d))
	}
	if st.ExitCode >= 0 {
		facts = append(facts, fmt.Sprintf("exit %d", st.ExitCode))
	}
	if len(facts) > 0 {
		lines = append(lines, trunc(dim.Render(strings.Join(facts, " · "))))
	}
	for _, c := range st.Checks {
		mark := m.stateStyle(engine.Succeeded).Render("✓")
		if !c.Passed {
			mark = m.stateStyle(engine.Failed).Render("✗")
		}
		lines = append(lines, trunc(mark+base.Render(" "+c.Kind+": ")+dim.Render(firstLine(c.Command))))
	}
	for _, a := range st.Answers {
		name := a.Var
		if a.Header != "" && a.Header != a.Var {
			name = a.Header
		}
		lines = append(lines, trunc(label.Render(name+": ")+base.Render(a.Value)+dim.Render(" ("+a.Source+")")))
	}
	if st.LogPath != "" {
		lines = append(lines, trunc(dim.Render("log: "+st.LogPath)))
	}
	return lines
}

func firstLine(s string) string {
	first, _, multi := strings.Cut(strings.TrimSpace(s), "\n")
	if multi {
		return first + " …"
	}
	return first
}

func (m *Model) outputTitle() string {
	v := m.current()
	if v == nil {
		return "Output"
	}
	n := v.output.Len()
	if m.follow || n <= m.outputHeight() {
		return fmt.Sprintf("Output (%d lines)", n)
	}
	return fmt.Sprintf("Output (%d-%d of %d, f: follow)", m.scroll+1, min(n, m.scroll+m.outputHeight()), n)
}

func (m *Model) outputView(width, height int) string {
	v := m.current()
	if v == nil {
		return ""
	}
	n := v.output.Len()
	if n == 0 {
		msg := "no output yet"
		switch {
		case v.status.State == engine.Idle:
			msg = "not started: enter runs it"
		case v.status.State == engine.Pending || v.status.State == engine.Waiting:
			msg = "not started"
		case v.status.State.Done():
			msg = "no output"
		}
		return lipgloss.NewStyle().Faint(true).Render(msg)
	}
	start := m.scroll
	if m.follow {
		start = max(0, n-height)
	}
	start = max(0, min(start, n-1))
	lines := v.output.Lines(start, start+height)
	for i, line := range lines {
		lines[i] = ansi.Truncate(strings.ReplaceAll(line, "\t", "    "), width, "…")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) statusBar() string {
	base := lipgloss.NewStyle().Background(m.theme.Background).Foreground(m.theme.Foreground)
	dim := base.Faint(true)

	counts := map[engine.State]int{}
	for _, v := range m.steps {
		counts[v.status.State]++
	}
	var parts []string
	add := func(n int, mark string, state engine.State) {
		if n > 0 {
			parts = append(parts, m.stateStyle(state).Render(fmt.Sprintf("%s %d", mark, n)))
		}
	}
	add(counts[engine.Succeeded]+counts[engine.UpToDate], "✓", engine.Succeeded)
	add(counts[engine.Failed], "✗", engine.Failed)
	add(counts[engine.Running]+counts[engine.Checking], spinner[m.frame%len(spinner)], engine.Running)
	add(counts[engine.Prompting], "?", engine.Prompting)
	add(counts[engine.Pending]+counts[engine.Waiting], "·", engine.Pending)
	add(counts[engine.Idle], "○", engine.Idle)
	add(counts[engine.Skipped], "◌", engine.Skipped)
	add(counts[engine.Blocked]+counts[engine.Cancelled], "⊘", engine.Blocked)
	left := " " + strings.Join(parts, base.Render("  "))

	idle := m.hasIdle()
	right := formatElapsed(m.runTime())
	if m.finished && !idle {
		right = "done in " + right
	}
	right += " "

	middle := ""
	switch {
	case m.flash != "":
		middle = base.Foreground(m.theme.Secondary).Render(m.flash)
	case len(m.questions) > 0 && m.modal == nil:
		middle = base.Foreground(m.theme.Secondary).Bold(true).Render(fmt.Sprintf("%d question(s) waiting: p to answer", len(m.questions)))
	case idle:
		middle = dim.Render("enter: run step · a: run all · r/x/s: retry/cancel/skip · ?: help")
	case m.finished:
		middle = dim.Render("r: run again · e: log · q: quit · ?: help")
	default:
		middle = dim.Render("tab: focus · r/x/s: retry/cancel/skip · e: log · ?: help")
	}
	space := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	middle = ansi.Truncate(middle, max(0, space-2), "…")
	gap := max(0, space-lipgloss.Width(middle))
	return left + base.Render(strings.Repeat(" ", gap/2)) + middle + base.Render(strings.Repeat(" ", gap-gap/2)) + dim.Render(right)
}

// box renders a message in a bordered box.
func (m *Model) box(text string) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Accent).
		BorderBackground(m.theme.Background).
		Background(m.theme.Background).
		Foreground(m.theme.Foreground).
		Padding(0, 2).
		Render(text)
}

const helpText = `Keys

j/k, ↑/↓      select a step, or scroll the output
tab, h/l      switch between the steps and the output
g/G           first/last step, or top/bottom of the output
ctrl+d/ctrl+u scroll the output by half a page
f             follow the output
/             filter the steps (esc clears)
enter         run the selected step, with the steps it needs
a             run every step not started yet
p             answer the waiting questions
r             run the selected step again
x             cancel the selected step
s             skip the selected step
e             open the log in $PAGER
q             quit

any key closes this help`

// overlay draws fg centered over bg, a screen of width×height cells.
func overlay(bg, fg string, width, height int) string {
	bgLines := strings.Split(bg, "\n")
	fgLines := strings.Split(fg, "\n")
	fgWidth := 0
	for _, l := range fgLines {
		fgWidth = max(fgWidth, lipgloss.Width(l))
	}
	x := max(0, (width-fgWidth)/2)
	y := max(0, (height-len(fgLines))/2)
	for i, l := range fgLines {
		row := y + i
		if row >= len(bgLines) {
			break
		}
		under := bgLines[row]
		left := ansi.Truncate(under, x, "")
		if w := lipgloss.Width(left); w < x {
			left += strings.Repeat(" ", x-w)
		}
		right := ansi.TruncateLeft(under, x+lipgloss.Width(l), "")
		bgLines[row] = left + "\x1b[0m" + l + "\x1b[0m" + right
	}
	return strings.Join(bgLines, "\n")
}
