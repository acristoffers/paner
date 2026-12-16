package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultShell runs script files when no shell is configured.
var DefaultShell = []string{"bash", "-euo", "pipefail"}

// DefaultFiles are looked for in the working directory when no path is given.
var DefaultFiles = []string{"paner.yml", "paner.yaml"}

// file is the content of one YAML file.
type file struct {
	Name        string     `yaml:"name"`
	MaxParallel int        `yaml:"max_parallel"`
	Autostart   *bool      `yaml:"autostart"`
	Shell       []string   `yaml:"shell"`
	Env         OrderedMap `yaml:"env"`
	Vars        OrderedMap `yaml:"vars"`
	Preamble    string     `yaml:"preamble"`
	Include     []string   `yaml:"include"`
	Steps       []*Step    `yaml:"steps"`
}

// Errors gathers the problems found in the files, one per line.
type Errors []string

func (e Errors) Error() string { return strings.Join(e, "\n") }

// DefaultPaths returns the paths to load when none is given: the first
// default file found in the working directory.
func DefaultPaths() ([]string, error) {
	for _, name := range DefaultFiles {
		if _, err := os.Stat(name); err == nil {
			return []string{name}, nil
		}
	}
	return nil, fmt.Errorf("no %s in the current directory: give the file or directory to run", strings.Join(DefaultFiles, " or "))
}

// Load reads files and directories, follows their includes, and validates
// the result. A directory stands for its paner.yml, or if it has none for
// every *.yml and *.yaml file in it, in name order.
func Load(paths ...string) (*Config, error) {
	l := loader{seen: map[string]bool{}, cfg: &Config{}}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			files, err := yamlFiles(path)
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				return nil, fmt.Errorf("%s: no YAML files", path)
			}
			for _, f := range files {
				if err := l.load(f); err != nil {
					return nil, err
				}
			}
		} else if err := l.load(path); err != nil {
			return nil, err
		}
	}
	if len(l.cfg.Shell) == 0 {
		l.cfg.Shell = DefaultShell
	}
	if err := Validate(l.cfg); err != nil {
		return nil, err
	}
	return l.cfg, nil
}

// yamlFiles returns the files a directory stands for: its paner.yml (or
// paner.yaml) alone, which includes what it needs, or else all its YAML
// files.
func yamlFiles(dir string) ([]string, error) {
	for _, name := range DefaultFiles {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return []string{path}, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if !entry.IsDir() && (ext == ".yml" || ext == ".yaml") {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

type loader struct {
	seen         map[string]bool
	cfg          *Config
	autostartSet bool
}

func (l *loader) load(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if l.seen[abs] {
		return nil
	}
	l.seen[abs] = true

	data, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	display := displayPath(abs)

	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return yamlError(display, err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return yamlError(display, err)
	}

	dir := filepath.Dir(abs)
	cfg := l.cfg
	cfg.Files = append(cfg.Files, display)
	if cfg.Name == "" {
		cfg.Name = f.Name
	}
	if cfg.MaxParallel == 0 {
		cfg.MaxParallel = f.MaxParallel
	}
	if !l.autostartSet && f.Autostart != nil {
		cfg.Autostart, l.autostartSet = *f.Autostart, true
	}
	if len(cfg.Shell) == 0 {
		cfg.Shell = f.Shell
	}
	for _, kv := range f.Env {
		cfg.Env = append(cfg.Env, EnvVar{Name: kv.Key, Value: kv.Value, Dir: dir})
	}
	varLines := keyLines(&root, "vars")
	for i, kv := range f.Vars {
		cfg.Vars = append(cfg.Vars, Var{Name: kv.Key, Run: kv.Value, Dir: dir, File: display, Line: varLines[i]})
	}
	if f.Preamble != "" {
		if cfg.Preamble != "" && !strings.HasSuffix(cfg.Preamble, "\n") {
			cfg.Preamble += "\n"
		}
		cfg.Preamble += f.Preamble
	}
	stepLines := itemLines(&root, "steps")
	for i, step := range f.Steps {
		if step == nil {
			return fmt.Errorf("%s:%d: empty step", display, stepLines[i])
		}
		step.File, step.Line, step.BaseDir = display, stepLines[i], dir
		if step.ID == "" {
			step.ID = slug(step.Name)
		}
		cfg.Steps = append(cfg.Steps, step)
	}

	for _, pattern := range f.Include {
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(dir, pattern)
		}
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return fmt.Errorf("%s: include %q: %v", display, pattern, err)
		}
		if len(matches) == 0 {
			return fmt.Errorf("%s: include %q matches no file", display, pattern)
		}
		sort.Strings(matches)
		for _, match := range matches {
			if err := l.load(match); err != nil {
				return err
			}
		}
	}
	return nil
}

// displayPath is path relative to the working directory when it is below it.
func displayPath(abs string) string {
	wd, err := os.Getwd()
	if err != nil {
		return abs
	}
	rel, err := filepath.Rel(wd, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return abs
	}
	return rel
}

var yamlLine = regexp.MustCompile(`(?:yaml: )?line (\d+): `)

// yamlError rewrites yaml.v3's "line N:" into "file:N:".
func yamlError(path string, err error) error {
	if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
		var errs Errors
		for _, e := range typeErr.Errors {
			errs = append(errs, rewriteLine(path, e))
		}
		return errs
	}
	return Errors{rewriteLine(path, err.Error())}
}

var unknownField = regexp.MustCompile(`field (\S+) not found in type config\.(\w+)`)

func rewriteLine(path, msg string) string {
	msg = unknownField.ReplaceAllStringFunc(msg, func(m string) string {
		parts := unknownField.FindStringSubmatch(m)
		kind := map[string]string{"file": "file", "Step": "step", "Prompt": "prompt", "Condition": "condition", "Action": "action", "Option": "option"}[parts[2]]
		if kind == "" {
			kind = strings.ToLower(parts[2])
		}
		return fmt.Sprintf("unknown %s key %q", kind, parts[1])
	})
	if yamlLine.MatchString(msg) {
		return yamlLine.ReplaceAllString(msg, path+":$1: ")
	}
	return path + ": " + strings.TrimPrefix(msg, "yaml: ")
}

// mappingValue returns the value of key in the document's top-level map.
func mappingValue(root *yaml.Node, key string) *yaml.Node {
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	m := root.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// itemLines returns the line of each item of the top-level sequence key.
func itemLines(root *yaml.Node, key string) []int {
	var lines []int
	if seq := mappingValue(root, key); seq != nil {
		for _, item := range seq.Content {
			lines = append(lines, item.Line)
		}
	}
	return lines
}

// keyLines returns the line of each key of the top-level map key.
func keyLines(root *yaml.Node, key string) []int {
	var lines []int
	if m := mappingValue(root, key); m != nil {
		for i := 0; i < len(m.Content); i += 2 {
			lines = append(lines, m.Content[i].Line)
		}
	}
	return lines
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(name string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
}
