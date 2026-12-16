package prompt

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func answer(t *testing.T, q Question, input string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w.WriteString(input)
	w.Close()
	var out bytes.Buffer
	return AskLine(r, &out, q)
}

func TestAskLine(t *testing.T) {
	cases := []struct {
		q     Question
		input string
		want  string
	}{
		{Question{Type: Confirm, Default: Yes}, "\n", Yes},
		{Question{Type: Confirm}, "\n", No},
		{Question{Type: Confirm}, "maybe\ny\n", Yes},
		{Question{Type: Input, Default: "robot"}, "\n", "robot"},
		{Question{Type: Input}, "jetson\n", "jetson"},
		{Question{Type: Password}, "secret\n", "secret"},
		{Question{Type: Choose, Options: []string{"2GB", "8GB"}, Default: "8GB"}, "\n", "8GB"},
		{Question{Type: Choose, Options: []string{"2GB", "8GB"}}, "1\n", "2GB"},
		{Question{Type: Filter, Options: []string{"Europe/Paris", "America/Sao_Paulo"}}, "nope\nsao\n", "America/Sao_Paulo"},
	}
	for _, c := range cases {
		got, err := answer(t, c.q, c.input)
		if err != nil || got != c.want {
			t.Errorf("%s with %q: %q, %v; want %q", c.q.Type, c.input, got, err, c.want)
		}
	}
	if _, err := answer(t, Question{Type: Input}, ""); err != ErrCancelled {
		t.Errorf("end of input gave %v", err)
	}
}

func TestMatch(t *testing.T) {
	options := []string{"Europe/Paris", "Europe/Prague", "America/Sao_Paulo"}
	cases := map[string]string{
		"":             "Europe/Paris,Europe/Prague,America/Sao_Paulo",
		"europe pra":   "Europe/Prague",
		"Europe/Paris": "Europe/Paris",
		"eupa":         "Europe/Paris,Europe/Prague",
		"zzz":          "",
	}
	for filter, want := range cases {
		if got := strings.Join(Match(options, filter), ","); got != want {
			t.Errorf("%q: %q, want %q", filter, got, want)
		}
	}
}
