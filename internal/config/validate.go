package config

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	varPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Validate checks the merged configuration: ids, dependencies, prompts and cycles.
func Validate(cfg *Config) error {
	var errs Errors
	add := func(pos, format string, args ...any) {
		errs = append(errs, pos+": "+fmt.Sprintf(format, args...))
	}

	if cfg.MaxParallel < 0 {
		errs = append(errs, "max_parallel must not be negative")
	}
	for _, v := range cfg.Vars {
		if !varPattern.MatchString(v.Name) {
			add(fmt.Sprintf("%s:%d", v.File, v.Line), "invalid variable name %q", v.Name)
		}
	}

	byID := map[string]*Step{}
	for _, s := range cfg.Steps {
		pos := s.Pos()
		switch {
		case s.ID == "":
			add(pos, "a step needs an id or a name")
			continue
		case !idPattern.MatchString(s.ID):
			add(pos, "invalid id %q: use letters, digits, '.', '_' and '-'", s.ID)
		}
		if other, ok := byID[s.ID]; ok {
			add(pos, "duplicate id %q, first declared at %s", s.ID, other.Pos())
			continue
		}
		byID[s.ID] = s
	}

	for _, s := range cfg.Steps {
		pos := s.Pos()
		if s.Run != "" && s.Script != "" {
			add(pos, "step %s: use run or script, not both", s.ID)
		}
		for _, need := range s.Needs {
			if need == s.ID {
				add(pos, "step %s needs itself", s.ID)
			} else if _, ok := byID[need]; !ok {
				add(pos, "step %s needs unknown step %q", s.ID, need)
			}
		}
		for _, lock := range s.Locks {
			if strings.TrimSpace(lock) == "" {
				add(pos, "step %s: empty lock name", s.ID)
			}
		}
		for i, c := range s.Conditions {
			if strings.TrimSpace(c.Run) == "" {
				add(pos, "step %s: condition %d has no run", s.ID, i+1)
			}
			if c.Else != "" && c.Else != ThenSkip && c.Else != ThenFail {
				add(pos, "step %s: condition %d: else must be skip or fail, not %q", s.ID, i+1, c.Else)
			}
		}
		vars := map[string]bool{}
		for _, p := range s.Prompts {
			if p == nil {
				add(pos, "step %s: empty prompt", s.ID)
				continue
			}
			validatePrompt(s, p, vars, add)
		}
	}

	if len(errs) == 0 {
		if cycle := findCycle(cfg.Steps); cycle != nil {
			errs = append(errs, fmt.Sprintf("%s: dependency cycle: %s", byID[cycle[0]].Pos(), strings.Join(cycle, " → ")))
		}
	}

	if len(errs) > 0 {
		return errs
	}
	return nil
}

func validatePrompt(s *Step, p *Prompt, vars map[string]bool, add func(string, string, ...any)) {
	pos := s.Pos()
	name := p.Var
	if !varPattern.MatchString(p.Var) {
		add(pos, "step %s: prompt variable %q is not a valid name", s.ID, p.Var)
	} else if vars[p.Var] {
		add(pos, "step %s: prompt variable %s is used twice", s.ID, p.Var)
	}
	vars[p.Var] = true

	switch p.Type {
	case Confirm, Input, Password, Choose, Filter:
	case "":
		add(pos, "step %s: prompt %s has no type (confirm, input, password, choose or filter)", s.ID, name)
	default:
		add(pos, "step %s: prompt %s has unknown type %q", s.ID, name, p.Type)
	}

	hasOptions := len(p.Options) > 0 || p.OptionsFrom != ""
	switch p.Type {
	case Choose, Filter:
		if !hasOptions {
			add(pos, "step %s: prompt %s needs options or options_from", s.ID, name)
		}
		if len(p.Options) > 0 && p.OptionsFrom != "" {
			add(pos, "step %s: prompt %s: use options or options_from, not both", s.ID, name)
		}
	default:
		if hasOptions {
			add(pos, "step %s: prompt %s: only choose and filter prompts have options", s.ID, name)
		}
		if p.Empty != nil {
			add(pos, "step %s: prompt %s: only choose and filter prompts have empty", s.ID, name)
		}
	}
	if p.Type != Confirm && (p.Yes != nil || p.No != nil) {
		add(pos, "step %s: prompt %s: only confirm prompts have yes and no", s.ID, name)
	}
	if p.Default != "" && p.DefaultFrom != "" {
		add(pos, "step %s: prompt %s: use default or default_from, not both", s.ID, name)
	}
	if p.Type == Confirm && p.Default != "" {
		if _, ok := ParseBool(p.Default); !ok {
			add(pos, "step %s: prompt %s: default %q is not a yes/no value", s.ID, name, p.Default)
		}
	}

	check := func(what string, a *Action) {
		if a == nil {
			return
		}
		switch a.Then {
		case "", ThenDone, ThenSkip, ThenFail:
		default:
			add(pos, "step %s: prompt %s: %s: then must be done, skip or fail, not %q", s.ID, name, what, a.Then)
		}
		if a.Run != "" && a.Script != "" {
			add(pos, "step %s: prompt %s: %s: use run or script, not both", s.ID, name, what)
		}
		if a.Then != "" && (a.Run != "" || a.Script != "") {
			add(pos, "step %s: prompt %s: %s: then ends the step, so it cannot also run a script", s.ID, name, what)
		}
	}
	check("yes", p.Yes)
	check("no", p.No)
	if p.Empty != nil {
		if p.Empty.Run != "" || p.Empty.Script != "" {
			add(pos, "step %s: prompt %s: empty only takes then and reason", s.ID, name)
		}
		check("empty", p.Empty)
	}
	for _, o := range p.Options {
		check("option "+o.Label, &o.Action)
	}
}

// ParseBool reads a yes/no answer or default.
func ParseBool(s string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes", "true", "1", "on":
		return true, true
	case "n", "no", "false", "0", "off":
		return false, true
	}
	return false, false
}
