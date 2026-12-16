// Package config reads paner's YAML files: the steps to run, their
// dependencies, conditions and prompts.
package config

import (
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the merged content of every loaded file.
type Config struct {
	// Name of the run, from the first file that sets it.
	Name string
	// MaxParallel caps the number of steps running at once; 0 means the number of CPUs.
	MaxParallel int
	// Autostart starts every step when the TUI opens, instead of waiting
	// for the user to start them, from the first file that sets it.
	Autostart bool
	// Shell is the command line that runs a script file, with the file appended.
	Shell []string
	// Env holds the variables of every file, in load order.
	Env []EnvVar
	// Vars are computed once, in load order, before any step runs.
	Vars []Var
	// Preamble is prepended to every inline script: the preambles of every file, in load order.
	Preamble string
	// Steps in load order.
	Steps []*Step
	// Files that were loaded, in load order.
	Files []string
}

// EnvVar is a variable of a top-level or step env map. Its value is expanded
// against the environment built so far when a step starts.
type EnvVar struct {
	Name  string
	Value string
	// Dir is the directory of the file declaring it, exported as PANER_DIR while expanding.
	Dir string
}

// Var is a variable whose value is the output of a command.
type Var struct {
	Name string
	Run  string
	Dir  string
	File string
	Line int
}

// Step is one unit of work.
type Step struct {
	ID           string      `yaml:"id"`
	Name         string      `yaml:"name"`
	Description  string      `yaml:"description"`
	Needs        []string    `yaml:"needs"`
	Run          string      `yaml:"run"`
	Script       string      `yaml:"script"`
	Dir          string      `yaml:"dir"`
	Env          OrderedMap  `yaml:"env"`
	Privileged   bool        `yaml:"privileged"`
	Locks        []string    `yaml:"locks"`
	Conditions   []Condition `yaml:"conditions"`
	DoneIf       string      `yaml:"done_if"`
	Prompts      []*Prompt   `yaml:"prompts"`
	Timeout      Duration    `yaml:"timeout"`
	AllowFailure bool        `yaml:"allow_failure"`

	// File and Line locate the step's declaration.
	File string `yaml:"-"`
	Line int    `yaml:"-"`
	// BaseDir is the directory of the declaring file: relative paths are resolved against it.
	BaseDir string `yaml:"-"`
}

// Title is the name shown for the step: its name, or its id.
func (s *Step) Title() string {
	if s.Name != "" {
		return s.Name
	}
	return s.ID
}

// Pos is the step's position, as file:line.
func (s *Step) Pos() string {
	return fmt.Sprintf("%s:%d", s.File, s.Line)
}

// Condition is a command that must succeed for the step to run.
type Condition struct {
	Run    string `yaml:"run"`
	Reason string `yaml:"reason"`
	// Else is what happens when the command fails: skip (default) or fail.
	Else string `yaml:"else"`
}

// Prompt types.
const (
	Confirm  = "confirm"
	Input    = "input"
	Password = "password"
	Choose   = "choose"
	Filter   = "filter"
)

// Then values of an action.
const (
	ThenDone = "done"
	ThenSkip = "skip"
	ThenFail = "fail"
)

// Prompt is a question asked before the step runs. Its answer is exported as Var.
type Prompt struct {
	Var         string   `yaml:"var"`
	Type        string   `yaml:"type"`
	Header      string   `yaml:"header"`
	Placeholder string   `yaml:"placeholder"`
	Options     []Option `yaml:"options"`
	OptionsFrom string   `yaml:"options_from"`
	Default     string   `yaml:"default"`
	DefaultFrom string   `yaml:"default_from"`
	When        string   `yaml:"when"`
	Empty       *Action  `yaml:"empty"`
	Yes         *Action  `yaml:"yes"`
	No          *Action  `yaml:"no"`
}

// Action is what an answer does: replace the step's script, or end the step.
type Action struct {
	Run    string `yaml:"run"`
	Script string `yaml:"script"`
	Then   string `yaml:"then"`
	Reason string `yaml:"reason"`
}

// IsZero reports whether the action does nothing.
func (a *Action) IsZero() bool {
	return a == nil || (a.Run == "" && a.Script == "" && a.Then == "")
}

// Option is a choice of a choose or filter prompt. It is written as a plain
// string, or as a map with a label, a value and an action.
type Option struct {
	Label string
	Value string
	Action
}

var optionKeys = map[string]bool{"label": true, "value": true, "run": true, "script": true, "then": true, "reason": true}

func (o *Option) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		o.Label, o.Value = node.Value, node.Value
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: an option is a string or a map", node.Line)
	}
	// Custom unmarshalers lose the decoder's KnownFields: check the keys here.
	for i := 0; i < len(node.Content); i += 2 {
		if key := node.Content[i]; !optionKeys[key.Value] {
			return fmt.Errorf("line %d: unknown option key %q", key.Line, key.Value)
		}
	}
	var raw struct {
		Label  string `yaml:"label"`
		Value  string `yaml:"value"`
		Run    string `yaml:"run"`
		Script string `yaml:"script"`
		Then   string `yaml:"then"`
		Reason string `yaml:"reason"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	o.Label, o.Value = raw.Label, raw.Value
	o.Action = Action{Run: raw.Run, Script: raw.Script, Then: raw.Then, Reason: raw.Reason}
	if o.Label == "" {
		o.Label = o.Value
	}
	if o.Value == "" {
		o.Value = o.Label
	}
	if o.Label == "" {
		return fmt.Errorf("line %d: an option needs a label or a value", node.Line)
	}
	return nil
}

// OrderedMap is a string map that keeps the order of its keys.
type OrderedMap []KV

// KV is an entry of an OrderedMap.
type KV struct {
	Key   string
	Value string
}

func (m *OrderedMap) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a map", node.Line)
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if value.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: the value of %s must be a string", value.Line, key.Value)
		}
		*m = append(*m, KV{Key: key.Value, Value: value.Value})
	}
	return nil
}

// Duration is a time.Duration written as "90s" or "5m".
type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return fmt.Errorf("line %d: %v", node.Line, err)
	}
	*d = Duration(parsed)
	return nil
}
