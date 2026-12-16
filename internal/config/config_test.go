package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFull(t *testing.T) {
	dir := t.TempDir()
	root := write(t, dir, "paner.yml", `
name: Installer
max_parallel: 3
env:
  B: two
  A: one
vars:
  HAS_APT: echo yes
preamble: |
  helper() { :; }
include: [steps/*.yml]
steps:
  - name: Install Packages
    privileged: true
    locks: [dpkg]
    timeout: 90s
    conditions:
      - run: 'true'
        reason: no apt
        else: fail
    done_if: 'false'
    run: echo hi
  - id: swap
    needs: [install-packages]
    prompts:
      - var: SWAP_SIZE
        type: choose
        options: [2GB, {label: Big, value: 32GB, run: echo big}, {label: None, then: done}]
        default: 8GB
      - var: OK
        type: confirm
        default: false
        "no": {then: skip, reason: declined}
`)
	write(t, dir, "steps/b.yml", `
preamble: other() { :; }
steps:
  - id: later
    needs: [swap]
    script: run.sh
`)

	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "Installer" || cfg.MaxParallel != 3 {
		t.Errorf("name %q, max_parallel %d", cfg.Name, cfg.MaxParallel)
	}
	if len(cfg.Shell) != 3 || cfg.Shell[0] != "bash" {
		t.Errorf("default shell not applied: %v", cfg.Shell)
	}
	if len(cfg.Env) != 2 || cfg.Env[0].Name != "B" || cfg.Env[1].Name != "A" {
		t.Errorf("env order lost: %+v", cfg.Env)
	}
	if len(cfg.Vars) != 1 || cfg.Vars[0].Line != 8 {
		t.Errorf("vars: %+v", cfg.Vars)
	}
	if !strings.Contains(cfg.Preamble, "helper") || !strings.Contains(cfg.Preamble, "other") {
		t.Errorf("preambles not merged: %q", cfg.Preamble)
	}
	if len(cfg.Steps) != 3 {
		t.Fatalf("%d steps", len(cfg.Steps))
	}
	first := cfg.Steps[0]
	if first.ID != "install-packages" || first.Line != 13 || !first.Privileged {
		t.Errorf("first step: %+v", first)
	}
	if time.Duration(first.Timeout) != 90*time.Second {
		t.Errorf("timeout %v", first.Timeout)
	}
	if first.Conditions[0].Else != ThenFail {
		t.Errorf("condition: %+v", first.Conditions[0])
	}
	swap := cfg.Steps[1]
	opts := swap.Prompts[0].Options
	if len(opts) != 3 || opts[0].Value != "2GB" || opts[1].Value != "32GB" || opts[1].Run != "echo big" || opts[2].Then != ThenDone || opts[2].Value != "None" {
		t.Errorf("options: %+v", opts)
	}
	if swap.Prompts[1].Default != "false" || swap.Prompts[1].No.Then != ThenSkip || swap.Prompts[1].No.Reason != "declined" {
		t.Errorf("confirm prompt: %+v %+v", swap.Prompts[1], swap.Prompts[1].No)
	}
	if cfg.Steps[2].BaseDir != filepath.Join(dir, "steps") {
		t.Errorf("base dir %q", cfg.Steps[2].BaseDir)
	}
}

func TestLoadDirectory(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "b.yaml", "steps: [{id: b, run: 'true'}]")
	write(t, dir, "a.yml", "steps: [{id: a, run: 'true'}]")
	write(t, dir, "c.txt", "not yaml")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Steps) != 2 || cfg.Steps[0].ID != "a" || cfg.Steps[1].ID != "b" {
		t.Errorf("steps not loaded in name order: %v %v", cfg.Steps[0].ID, cfg.Steps[1].ID)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]struct{ yaml, want string }{
		"unknown key":        {"steps:\n  - id: a\n    rn: x\n", "x.yml:3: unknown step key \"rn\""},
		"unknown option key": {"steps:\n  - id: a\n    prompts:\n      - {var: X, type: choose, options: [{lable: x}]}\n", "x.yml:4: unknown option key \"lable\""},
		"missing need":       {"steps:\n  - id: a\n    needs: [b]\n", "x.yml:2: step a needs unknown step \"b\""},
		"duplicate":          {"steps:\n  - id: a\n  - id: a\n", "x.yml:3: duplicate id \"a\", first declared at x.yml:2"},
		"cycle":              {"steps:\n  - {id: a, needs: [c]}\n  - {id: b, needs: [a]}\n  - {id: c, needs: [b]}\n", "dependency cycle: a → c → b → a"},
		"no id":              {"steps:\n  - run: x\n", "x.yml:2: a step needs an id or a name"},
		"bad type":           {"steps:\n  - id: a\n    prompts: [{var: X, type: pick}]\n", "unknown type \"pick\""},
		"choose no options":  {"steps:\n  - id: a\n    prompts: [{var: X, type: choose}]\n", "needs options or options_from"},
		"bad then":           {"steps:\n  - id: a\n    prompts: [{var: X, type: confirm, yes: {then: stop}}]\n", "then must be done, skip or fail"},
		"bad var":            {"steps:\n  - id: a\n    prompts: [{var: 1X, type: input}]\n", "not a valid name"},
		"bad else":           {"steps:\n  - id: a\n    conditions: [{run: x, else: maybe}]\n", "else must be skip or fail"},
		"run and script":     {"steps:\n  - {id: a, run: x, script: y}\n", "use run or script, not both"},
		"bad duration":       {"steps:\n  - {id: a, timeout: soon}\n", "x.yml:2: time: invalid duration"},
		"syntax":             {"steps: [\n", "x.yml:"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			write(t, dir, "x.yml", c.yaml)
			_, err := Load("x.yml")
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not contain %q", err, c.want)
			}
		})
	}
}

func TestLevels(t *testing.T) {
	steps := []*Step{
		{ID: "c", Needs: []string{"a", "b"}},
		{ID: "a"},
		{ID: "b", Needs: []string{"a"}},
		{ID: "d"},
	}
	levels, err := Levels(steps)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, level := range levels {
		var ids []string
		for _, s := range level {
			ids = append(ids, s.ID)
		}
		got = append(got, strings.Join(ids, ","))
	}
	if strings.Join(got, " | ") != "a,d | b | c" {
		t.Errorf("levels: %v", got)
	}
	deps := Dependencies(steps, "c")
	if len(deps) != 2 || !deps["a"] || !deps["b"] {
		t.Errorf("dependencies: %v", deps)
	}
}

func TestLoadDirectoryWithRoot(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "paner.yml", "include: [z.yml]\nsteps: [{id: root, run: 'true'}]")
	write(t, dir, "a.yml", "steps: [{id: ignored, run: 'true'}]")
	write(t, dir, "z.yml", "steps: [{id: included, run: 'true'}]")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Steps) != 2 || cfg.Steps[0].ID != "root" || cfg.Steps[1].ID != "included" {
		t.Errorf("steps: %v, %v", cfg.Steps[0].ID, cfg.Steps[len(cfg.Steps)-1].ID)
	}
}

func TestAutostart(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.yml", "steps: [{id: a, run: 'true'}]\n")
	write(t, dir, "b.yml", "autostart: true\nsteps: [{id: b, run: 'true'}]\n")
	write(t, dir, "c.yml", "autostart: false\nsteps: [{id: c, run: 'true'}]\n")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Autostart {
		t.Error("autostart from the first file that sets it is lost")
	}
	cfg, err = Load(filepath.Join(dir, "a.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Autostart {
		t.Error("autostart is on by default")
	}
}
