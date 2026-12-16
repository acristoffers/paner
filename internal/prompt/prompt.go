// Package prompt describes the questions paner asks the user, and answers
// them on a plain terminal.
package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// Question types, as in the YAML files.
const (
	Confirm  = "confirm"
	Input    = "input"
	Password = "password"
	Choose   = "choose"
	Filter   = "filter"
)

// Confirm answers.
const (
	Yes = "true"
	No  = "false"
)

var (
	// ErrCancelled means the question was withdrawn: the step was cancelled or the user quit.
	ErrCancelled = errors.New("cancelled")
	// ErrNoAnswer means nobody can answer: there is no terminal to ask on.
	ErrNoAnswer = errors.New("no answer: not running interactively")
)

// Question is one thing to ask the user.
type Question struct {
	// Step is the id of the asking step, StepName its title.
	Step     string `json:"step,omitempty"`
	StepName string `json:"step_name,omitempty"`
	Type     string `json:"type"`
	// Var is the variable the answer goes to, if any.
	Var         string   `json:"var,omitempty"`
	Header      string   `json:"header,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []string `json:"options,omitempty"`
	// Default is the preselected option, the initial text or, for confirm, Yes or No.
	Default string `json:"default,omitempty"`
}

// Title is the text that asks the question.
func (q Question) Title() string {
	if q.Header != "" {
		return q.Header
	}
	if q.Var != "" {
		return q.Var
	}
	switch q.Type {
	case Confirm:
		return "Continue?"
	case Password:
		return "Password"
	case Choose, Filter:
		return "Choose"
	}
	return "Answer"
}

// Secret reports whether the answer must not be shown.
func (q Question) Secret() bool { return q.Type == Password }

// AskLine asks q on a line-oriented terminal: in reads the answers and out
// shows the question. A password is read without echo when in is a terminal.
func AskLine(in *os.File, out io.Writer, q Question) (string, error) {
	reader := bufio.NewReader(in)
	readLine := func() (string, error) {
		line, err := reader.ReadString('\n')
		if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
			if errors.Is(err, io.EOF) {
				return "", ErrCancelled
			}
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	prefix := ""
	if q.StepName != "" {
		prefix = "[" + q.StepName + "] "
	}

	switch q.Type {
	case Confirm:
		hint := "y/N"
		if q.Default == Yes {
			hint = "Y/n"
		}
		for {
			fmt.Fprintf(out, "%s%s [%s] ", prefix, q.Title(), hint)
			line, err := readLine()
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(line) == "" {
				if q.Default == Yes {
					return Yes, nil
				}
				return No, nil
			}
			if value, ok := parseBool(line); ok {
				if value {
					return Yes, nil
				}
				return No, nil
			}
		}

	case Password:
		fmt.Fprintf(out, "%s%s: ", prefix, q.Title())
		if term.IsTerminal(int(in.Fd())) {
			bytes, err := term.ReadPassword(int(in.Fd()))
			fmt.Fprintln(out)
			if err != nil {
				return "", err
			}
			return string(bytes), nil
		}
		return readLine()

	case Choose, Filter:
		fmt.Fprintf(out, "%s%s\n", prefix, q.Title())
		defaultIndex := -1
		for i, option := range q.Options {
			mark := " "
			if option == q.Default {
				mark, defaultIndex = "*", i
			}
			fmt.Fprintf(out, " %s %2d) %s\n", mark, i+1, option)
		}
		for {
			if defaultIndex >= 0 {
				fmt.Fprintf(out, "Number or text [%d]: ", defaultIndex+1)
			} else {
				fmt.Fprint(out, "Number or text: ")
			}
			line, err := readLine()
			if err != nil {
				return "", err
			}
			line = strings.TrimSpace(line)
			if line == "" && defaultIndex >= 0 {
				return q.Options[defaultIndex], nil
			}
			if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(q.Options) {
				return q.Options[n-1], nil
			}
			if matches := Match(q.Options, line); len(matches) == 1 {
				return matches[0], nil
			}
		}

	default:
		if q.Default != "" {
			fmt.Fprintf(out, "%s%s [%s]: ", prefix, q.Title(), q.Default)
		} else {
			fmt.Fprintf(out, "%s%s: ", prefix, q.Title())
		}
		line, err := readLine()
		if err != nil {
			return "", err
		}
		if line == "" {
			return q.Default, nil
		}
		return line, nil
	}
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes", "true", "1", "on":
		return true, true
	case "n", "no", "false", "0", "off":
		return false, true
	}
	return false, false
}

// Match returns the options matching a filter text: an exact match alone if
// there is one, else the options holding every word of the filter, case
// ignored, else the options holding its letters in order (fuzzy).
func Match(options []string, filter string) []string {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return options
	}
	for _, option := range options {
		if option == filter {
			return []string{option}
		}
	}
	lower := strings.ToLower(filter)
	words := strings.Fields(lower)
	var matches []string
	for _, option := range options {
		o := strings.ToLower(option)
		all := true
		for _, word := range words {
			if !strings.Contains(o, word) {
				all = false
				break
			}
		}
		if all {
			matches = append(matches, option)
		}
	}
	if len(matches) > 0 {
		return matches
	}
	for _, option := range options {
		if fuzzy(strings.ToLower(option), lower) {
			matches = append(matches, option)
		}
	}
	return matches
}

func fuzzy(s, pattern string) bool {
	runes := []rune(pattern)
	i := 0
	for _, r := range s {
		if i < len(runes) && runes[i] == r {
			i++
		}
	}
	return i == len(runes)
}
