package engine

import (
	"maps"
	"os"
	"strings"
)

// env is an ordered set of environment variables.
type env struct {
	keys []string
	vals map[string]string
}

func newEnv() env { return env{vals: map[string]string{}} }

func envFromOS() env {
	e := newEnv()
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			e.set(k, v)
		}
	}
	return e
}

func (e env) clone() env {
	c := env{keys: append([]string(nil), e.keys...), vals: make(map[string]string, len(e.vals))}
	maps.Copy(c.vals, e.vals)
	return c
}

func (e *env) set(k, v string) {
	if _, ok := e.vals[k]; !ok {
		e.keys = append(e.keys, k)
	}
	e.vals[k] = v
}

func (e env) get(k string) (string, bool) {
	v, ok := e.vals[k]
	return v, ok
}

func (e env) list() []string {
	out := make([]string, 0, len(e.keys))
	for _, k := range e.keys {
		out = append(out, k+"="+e.vals[k])
	}
	return out
}

// expand replaces $VAR and ${VAR} in s, with PANER_DIR set to dir.
func (e env) expand(s, dir string) string {
	return os.Expand(s, func(k string) string {
		if k == "PANER_DIR" && dir != "" {
			return dir
		}
		return e.vals[k]
	})
}
