// Package ui is paner's terminal interface: the steps on the left, the
// details and output of the selected one on the right.
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/logbuf"
	"github.com/acristoffers/paner/internal/prompt"
	"github.com/acristoffers/paner/internal/theme"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Panes that take the focus.
const (
	focusSteps = iota
	focusOutput
)

// settleDelay is how long the first of several questions waits for the others.
const settleDelay = 150 * time.Millisecond

// tickInterval paces the spinner and the clocks.
const tickInterval = 100 * time.Millisecond

type (
	tickMsg    struct{}
	startedMsg struct{ err error }
	// askMsg brings a question from the engine.
	askMsg struct{ question *question }
	// withdrawMsg says nobody waits for the answer of a question anymore.
	withdrawMsg struct{ id int }
	// showMsg opens the first question, once the questions sent together have arrived.
	showMsg struct{}
	// pagerDoneMsg comes back when the pager exits.
	pagerDoneMsg struct{ err error }
)

// stepView is what the UI knows of a step.
type stepView struct {
	status engine.Status
	output *logbuf.Buffer
}

// Engine is the part of the engine the UI drives.
type Engine interface {
	Start(ctx context.Context) error
	Retry(id string) error
	Cancel(id string) error
	Skip(id string) error
	Run(id string) error
	RunAll() error
	Running() bool
	LogDir() string
}

// Model is the Bubble Tea model of the UI.
type Model struct {
	theme  theme.Theme
	title  string
	engine Engine
	events *batcher

	steps []*stepView
	byID  map[string]*stepView

	width, height int
	focus         int
	// selected is the id of the selected step.
	selected string
	// listOffset is the first step line shown.
	listOffset int
	// scroll is the first output line shown, when not following.
	scroll int
	follow bool

	filter    string
	filtering bool

	questions   []*question
	batch       int
	batchStart  time.Time
	modal       *modal
	modalHidden bool

	help        bool
	confirmQuit bool
	quitting    bool

	// started is when steps last began to run; elapsed adds up the time
	// they ran before, while idle steps waited for the user.
	started  time.Time
	elapsed  time.Duration
	finished bool
	frame    int
	flash    string
	flashAt  time.Time
	err      error
}

// New returns a model showing the steps of statuses, driven by e.
func New(th theme.Theme, title string, e Engine, statuses []engine.Status, events *batcher) Model {
	m := Model{theme: th, title: title, engine: e, events: events, byID: map[string]*stepView{}, follow: true, started: time.Now()}
	for _, st := range statuses {
		v := &stepView{status: st, output: logbuf.New(0)}
		m.steps = append(m.steps, v)
		m.byID[st.ID] = v
	}
	if len(m.steps) > 0 {
		m.selected = m.steps[0].status.ID
	}
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tick()}
	if m.events != nil {
		cmds = append(cmds, m.events.next())
	}
	if m.engine != nil {
		e := m.engine
		cmds = append(cmds, func() tea.Msg { return startedMsg{err: e.Start(context.Background())} })
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(tickInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tickMsg:
		m.frame++
		if m.flash != "" && time.Since(m.flashAt) > 4*time.Second {
			m.flash = ""
		}
		return m, tick()

	case startedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, tea.Quit
		}
		return m, nil

	case eventBatch:
		for _, ev := range msg {
			m.apply(ev)
		}
		return m, m.events.next()

	case askMsg:
		m.enqueue(msg.question)
		if m.modal == nil && len(m.questions) == 1 {
			// Steps starting together ask together: wait for them all, so
			// that the first question shown is the one of the first step.
			return m, tea.Tick(settleDelay, func(time.Time) tea.Msg { return showMsg{} })
		}
		return m, nil

	case showMsg:
		return m, m.showQuestion()

	case withdrawMsg:
		for i, q := range m.questions {
			if q.id == msg.id {
				m.questions = append(m.questions[:i:i], m.questions[i+1:]...)
				if m.modal != nil && m.modal.question.id == msg.id {
					m.modal = nil
				}
				break
			}
		}
		return m, m.showQuestion()

	case pagerDoneMsg:
		if msg.err != nil {
			m.setFlash("pager: " + msg.err.Error())
		}
		return m, nil

	case tea.KeyMsg:
		// Keys typed fast can come as one message: outside text inputs, each is a command.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste && m.modal == nil && !m.filtering {
			var model tea.Model = m
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				var cmd tea.Cmd
				model, cmd = model.(Model).key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				cmds = append(cmds, cmd)
			}
			return model, tea.Batch(cmds...)
		}
		return m.key(msg)
	}

	if m.modal != nil {
		var cmd tea.Cmd
		m.modal.input, cmd = m.modal.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

// apply updates the model from an engine event.
func (m *Model) apply(ev any) {
	switch ev := ev.(type) {
	case engine.StatusEvent:
		if v, ok := m.byID[ev.Status.ID]; ok {
			v.status = ev.Status
		}
		if st := ev.Status.State; !st.Done() && st != engine.Idle {
			m.resume()
		}
	case engine.OutputEvent:
		if v, ok := m.byID[ev.Step]; ok {
			v.output.Write(ev.Data)
		}
	case engine.ResetEvent:
		if v, ok := m.byID[ev.Step]; ok {
			v.output.Reset()
			if ev.Step == m.selected {
				m.follow = true
			}
		}
		m.resume()
	case engine.FinishedEvent:
		if !m.finished {
			m.finished = true
			m.elapsed += time.Since(m.started)
		}
	}
}

// resume restarts the clock when steps run after the run had finished.
func (m *Model) resume() {
	if m.finished {
		m.finished = false
		m.started = time.Now()
	}
}

// runTime is how long steps have been running.
func (m *Model) runTime() time.Duration {
	if m.finished {
		return m.elapsed
	}
	return m.elapsed + time.Since(m.started)
}

// hasIdle reports whether some steps wait for the user to start them.
func (m *Model) hasIdle() bool {
	for _, v := range m.steps {
		if v.status.State == engine.Idle {
			return true
		}
	}
	return false
}

// enqueue queues a question. Questions are asked in the order they come,
// except that those coming together, as steps starting together ask, are
// asked in the order of their steps.
func (m *Model) enqueue(q *question) {
	now := time.Now()
	if now.Sub(m.batchStart) > settleDelay {
		m.batch++
		m.batchStart = now
	}
	q.batch = m.batch
	index := func(id string) int {
		for i, v := range m.steps {
			if v.status.ID == id {
				return i
			}
		}
		return -1 // sudo and other questions of no step come first
	}
	at := len(m.questions)
	for i, other := range m.questions {
		if i == 0 && m.modal != nil {
			continue // the question on screen stays first
		}
		if other.batch > q.batch || other.batch == q.batch && index(q.q.Step) < index(other.q.Step) {
			at = i
			break
		}
	}
	m.questions = append(m.questions[:at], append([]*question{q}, m.questions[at:]...)...)
}

// showQuestion opens the oldest question, unless the user hid the questions.
func (m *Model) showQuestion() tea.Cmd {
	if len(m.questions) == 0 {
		m.modal, m.modalHidden = nil, false
		return nil
	}
	if m.modal != nil || m.modalHidden {
		return nil
	}
	m.modal = newModal(m.questions[0])
	if id := m.questions[0].q.Step; id != "" {
		if _, ok := m.byID[id]; ok {
			m.selectStep(id)
		}
	}
	if m.modal.input.Focused() {
		return textinput.Blink
	}
	return nil
}

// answer replies to the question of the modal and shows the next one.
func (m *Model) answer(value string, err error) tea.Cmd {
	q := m.modal.question
	q.reply <- askReply{answer: value, err: err}
	for i, other := range m.questions {
		if other == q {
			m.questions = append(m.questions[:i:i], m.questions[i+1:]...)
			break
		}
	}
	m.modal = nil
	return m.showQuestion()
}

func (m *Model) setFlash(s string) {
	m.flash, m.flashAt = s, time.Now()
}

// visible returns the steps that match the filter.
func (m *Model) visible() []*stepView {
	if m.filter == "" {
		return m.steps
	}
	var out []*stepView
	f := strings.ToLower(m.filter)
	for _, v := range m.steps {
		if strings.Contains(strings.ToLower(v.status.Name), f) || strings.Contains(strings.ToLower(v.status.ID), f) {
			out = append(out, v)
		}
	}
	return out
}

func (m *Model) selectedIndex(steps []*stepView) int {
	for i, v := range steps {
		if v.status.ID == m.selected {
			return i
		}
	}
	return -1
}

func (m *Model) selectStep(id string) {
	if id != m.selected {
		m.selected = id
		m.follow = true
	}
}

func (m *Model) moveSelection(delta int) {
	steps := m.visible()
	if len(steps) == 0 {
		return
	}
	i := m.selectedIndex(steps)
	if i < 0 {
		i = 0
	} else {
		i = max(0, min(len(steps)-1, i+delta))
	}
	m.selectStep(steps[i].status.ID)
}

func (m *Model) current() *stepView {
	return m.byID[m.selected]
}

func (m Model) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.confirmQuit {
		switch key {
		case "y", "Y", "enter", "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		default:
			m.confirmQuit = false
		}
		return m, nil
	}

	if m.modal != nil {
		switch key {
		case "ctrl+c":
			return m.quit()
		case "esc":
			if !m.modal.escape() {
				m.modal, m.modalHidden = nil, true
			}
			return m, nil
		}
		value, done, cmd := m.modal.update(msg)
		if done {
			return m, tea.Batch(cmd, m.answer(value, nil))
		}
		return m, cmd
	}

	if m.help {
		m.help = false
		return m, nil
	}

	if m.filtering {
		switch key {
		case "enter":
			m.filtering = false
		case "esc":
			m.filtering, m.filter = false, ""
		case "backspace":
			if r := []rune(m.filter); len(r) > 0 {
				m.filter = string(r[:len(r)-1])
			}
		case "ctrl+c":
			return m.quit()
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				m.filter += string(msg.Runes)
			}
		}
		if steps := m.visible(); len(steps) > 0 && m.selectedIndex(steps) < 0 {
			m.selectStep(steps[0].status.ID)
		}
		return m, nil
	}

	half := max(1, m.outputHeight()/2)
	switch key {
	case "q", "ctrl+c":
		return m.quit()
	case "?":
		m.help = true
	case "tab", "shift+tab":
		m.focus = 1 - m.focus
	case "h", "left":
		m.focus = focusSteps
	case "l", "right":
		m.focus = focusOutput
	case "j", "down":
		if m.focus == focusSteps {
			m.moveSelection(1)
		} else {
			m.scrollBy(1)
		}
	case "k", "up":
		if m.focus == focusSteps {
			m.moveSelection(-1)
		} else {
			m.scrollBy(-1)
		}
	case "g", "home":
		if m.focus == focusSteps {
			m.moveSelection(-len(m.steps))
		} else {
			m.follow, m.scroll = false, 0
		}
	case "G", "end":
		if m.focus == focusSteps {
			m.moveSelection(len(m.steps))
		} else {
			m.follow = true
		}
	case "ctrl+d", "pgdown":
		m.scrollBy(half)
	case "ctrl+u", "pgup":
		m.scrollBy(-half)
	case "f":
		m.follow = !m.follow
		if !m.follow {
			m.scroll = m.maxScroll()
		}
	case "/":
		m.filtering = true
	case "esc":
		m.filter = ""
	case "r":
		if v := m.current(); v != nil {
			if err := m.engine.Retry(v.status.ID); err != nil {
				m.setFlash(err.Error())
			} else {
				m.setFlash("running " + v.status.Name + " again")
			}
		}
	case "x":
		if v := m.current(); v != nil {
			if err := m.engine.Cancel(v.status.ID); err != nil {
				m.setFlash(err.Error())
			}
		}
	case "s":
		if v := m.current(); v != nil {
			if err := m.engine.Skip(v.status.ID); err != nil {
				m.setFlash(err.Error())
			}
		}
	case "e":
		if v := m.current(); v != nil {
			if v.status.LogPath == "" {
				m.setFlash("no log yet")
			} else {
				return m, openPager(v.status.LogPath)
			}
		}
	case "enter":
		if v := m.current(); v != nil {
			if err := m.engine.Run(v.status.ID); err != nil {
				m.setFlash(err.Error())
			} else {
				m.setFlash("running " + v.status.Name)
			}
		}
	case "a":
		if err := m.engine.RunAll(); err != nil {
			m.setFlash(err.Error())
		} else {
			m.setFlash("running every step")
		}
	case "p":
		if len(m.questions) == 0 {
			m.setFlash("no question waiting")
			return m, nil
		}
		m.modalHidden = false
		// The selected step's question first, if it has one.
		for i, q := range m.questions {
			if q.q.Step == m.selected && i > 0 {
				m.questions[0], m.questions[i] = m.questions[i], m.questions[0]
			}
		}
		return m, m.showQuestion()
	}
	return m, nil
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.engine != nil && m.engine.Running() {
		m.confirmQuit = true
		return m, nil
	}
	m.quitting = true
	return m, tea.Quit
}

func (m *Model) scrollBy(delta int) {
	if m.follow {
		m.scroll = m.maxScroll()
	}
	m.scroll = max(0, min(m.maxScroll(), m.scroll+delta))
	m.follow = m.scroll >= m.maxScroll()
}

func (m *Model) maxScroll() int {
	v := m.current()
	if v == nil {
		return 0
	}
	return max(0, v.output.Len()-m.outputHeight())
}

// openPager shows a log in $PAGER, less by default.
func openPager(path string) tea.Cmd {
	pager := os.Getenv("PAGER")
	if pager == "" {
		pager = "less -R"
	}
	cmd := exec.Command("sh", "-c", pager+` "$1"`, "pager", path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return pagerDoneMsg{err} })
}

// asker sends the engine's questions to the program.
type asker struct {
	send   func(tea.Msg)
	nextID atomic.Int64
}

func (a *asker) Ask(ctx context.Context, q prompt.Question) (string, error) {
	qu := &question{id: int(a.nextID.Add(1)), q: q, reply: make(chan askReply, 1)}
	a.send(askMsg{question: qu})
	select {
	case r := <-qu.reply:
		return r.answer, r.err
	case <-ctx.Done():
		a.send(withdrawMsg{id: qu.id})
		return "", prompt.ErrCancelled
	}
}

// formatElapsed shows the time of the run in whole seconds: 0s, 42s, 3m05s.
func formatElapsed(d time.Duration) string {
	d = d.Truncate(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return d.String()
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return d.Truncate(time.Second).String()
}
