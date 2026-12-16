package logbuf

import (
	"strings"
	"testing"
)

func lines(b *Buffer) string {
	return strings.Join(b.Lines(0, b.Len()), "|")
}

func TestLines(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"plain":           {"a\nb\n", "a|b"},
		"partial":         {"a\nb", "a|b"},
		"carriage return": {"10%\r50%\r100%\ndone\n", "100%|done"},
		"overwrite less":  {"abcdef\rxy\n", "xycdef"},
		"crlf":            {"a\r\nb\r\n", "a|b"},
		"erase line":      {"abcdef\rxy\x1b[K\n", "xy"},
		"color kept":      {"\x1b[32mok\x1b[0m\n", "\x1b[32mok\x1b[0m"},
		"cursor dropped":  {"a\x1b[2Ab\x1b[?25l\n", "ab"},
		"osc dropped":     {"\x1b]0;title\x07x\n", "x"},
		"backspace":       {"ab\bc\n", "ac"},
		"utf8":            {"héllo ✓\n", "héllo ✓"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			b := New(0)
			b.Write([]byte(c.in))
			if got := lines(b); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSplitWrites(t *testing.T) {
	b := New(0)
	in := "\x1b[31mré\x1b[0m\n✓x\r\n"
	for i := 0; i < len(in); i++ {
		b.Write([]byte{in[i]})
	}
	if got := lines(b); got != "\x1b[31mré\x1b[0m|✓x" {
		t.Errorf("got %q", got)
	}
}

func TestMaxLines(t *testing.T) {
	b := New(3)
	var seen []string
	b.OnLine = func(l string) { seen = append(seen, l) }
	b.Write([]byte("1\n2\n3\n4\n5\n"))
	if got := lines(b); got != "3|4|5" {
		t.Errorf("got %q", got)
	}
	if b.Dropped() != 2 || len(seen) != 5 {
		t.Errorf("dropped %d, seen %v", b.Dropped(), seen)
	}
}

func TestStrip(t *testing.T) {
	if got := Strip("\x1b[1;32mok\x1b[0m done"); got != "ok done" {
		t.Errorf("got %q", got)
	}
}
