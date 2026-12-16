package config

import (
	"fmt"
	"slices"
)

// findCycle returns the ids of a dependency cycle, its first id repeated at
// the end, or nil when there is none.
func findCycle(steps []*Step) []string {
	byID := map[string]*Step{}
	for _, s := range steps {
		byID[s.ID] = s
	}
	const (
		unvisited = iota
		visiting
		visited
	)
	state := map[string]int{}
	var stack []string
	var cycle []string

	var visit func(id string) bool
	visit = func(id string) bool {
		switch state[id] {
		case visiting:
			for i, other := range stack {
				if other == id {
					cycle = append(append([]string{}, stack[i:]...), id)
				}
			}
			return true
		case visited:
			return false
		}
		state[id] = visiting
		stack = append(stack, id)
		if s, ok := byID[id]; ok && slices.ContainsFunc(s.Needs, visit) {
			return true
		}
		stack = stack[:len(stack)-1]
		state[id] = visited
		return false
	}

	for _, s := range steps {
		if visit(s.ID) {
			return cycle
		}
	}
	return nil
}

// Levels groups the steps by dependency depth: the first level needs
// nothing, and each step needs only steps of earlier levels. Steps keep
// their load order within a level.
func Levels(steps []*Step) ([][]*Step, error) {
	level := map[string]int{}
	remaining := steps
	var levels [][]*Step
	for len(remaining) > 0 {
		var current, next []*Step
		for _, s := range remaining {
			ready := true
			for _, need := range s.Needs {
				if l, ok := level[need]; !ok || l >= len(levels) {
					ready = false
					break
				}
			}
			if ready {
				current = append(current, s)
			} else {
				next = append(next, s)
			}
		}
		if len(current) == 0 {
			return nil, fmt.Errorf("dependency cycle or unknown dependency among %d steps", len(next))
		}
		for _, s := range current {
			level[s.ID] = len(levels)
		}
		levels = append(levels, current)
		remaining = next
	}
	return levels, nil
}

// Dependencies returns the ids of every step that id needs, directly or not.
func Dependencies(steps []*Step, ids ...string) map[string]bool {
	byID := map[string]*Step{}
	for _, s := range steps {
		byID[s.ID] = s
	}
	deps := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		s, ok := byID[id]
		if !ok {
			return
		}
		for _, need := range s.Needs {
			if !deps[need] {
				deps[need] = true
				walk(need)
			}
		}
	}
	for _, id := range ids {
		walk(id)
	}
	return deps
}
