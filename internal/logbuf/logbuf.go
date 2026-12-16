// Package logbuf turns a step's raw output into lines fit for display: a
// carriage return rewrites the current line, as progress bars expect, color
// sequences are kept and every other control sequence is dropped.
package logbuf

import (
	"strings"
	"unicode/utf8"
)

// DefaultMaxLines is how many lines a buffer keeps when not told otherwise.
const DefaultMaxLines = 10000

// Buffer holds the last lines of an output. It is not safe for concurrent use.
type Buffer struct {
	max   int
	lines []string
	// dropped counts the lines dropped from the start to stay under max.
	dropped int

	// cur is the line being written; it is in lines only once complete.
	cur []cell
	// seq holds the color sequences seen since the last character.
	seq string
	// col is where the next character goes in cur: a carriage return moves it to 0.
	col int
	// esc holds an unfinished escape sequence, carried over to the next Write.
	esc []byte
	// partial holds the bytes of an unfinished UTF-8 character.
	partial []byte

	// OnLine, if set, is called with each completed line.
	OnLine func(string)
}

// New returns a buffer keeping at most max lines; max <= 0 means DefaultMaxLines.
func New(max int) *Buffer {
	if max <= 0 {
		max = DefaultMaxLines
	}
	return &Buffer{max: max}
}

// Write adds output; it never fails.
func (b *Buffer) Write(p []byte) (int, error) {
	data := p
	if len(b.partial) > 0 {
		data = append(append([]byte{}, b.partial...), p...)
		b.partial = nil
	}
	i := 0
	for i < len(data) {
		if len(b.esc) > 0 {
			n, done := b.continueEscape(data[i:])
			i += n
			if !done {
				return len(p), nil
			}
			continue
		}
		c := data[i]
		switch {
		case c == 0x1b:
			b.esc = []byte{c}
			i++
		case c == '\n':
			b.endLine()
			i++
		case c == '\r':
			b.col = 0
			i++
		case c == '\b':
			if b.col > 0 {
				b.col--
			}
			i++
		case c == '\t':
			b.put('\t')
			i++
		case c < 0x20 || c == 0x7f:
			i++ // other control characters
		case c < utf8.RuneSelf:
			b.put(rune(c))
			i++
		default:
			if !utf8.FullRune(data[i:]) {
				b.partial = append([]byte{}, data[i:]...)
				return len(p), nil
			}
			r, size := utf8.DecodeRune(data[i:])
			b.put(r)
			i += size
		}
	}
	return len(p), nil
}

// cell is a character of the current line, with the color sequences that
// come right before it.
type cell struct {
	seq string
	r   rune
}

// put writes a character at the cursor, overwriting what is there.
func (b *Buffer) put(r rune) {
	c := cell{seq: b.seq, r: r}
	b.seq = ""
	if b.col < len(b.cur) {
		b.cur[b.col] = c
	} else {
		b.cur = append(b.cur, c)
	}
	b.col++
}

// continueEscape consumes bytes of an escape sequence. It returns how many
// bytes it used and whether the sequence is over.
func (b *Buffer) continueEscape(data []byte) (int, bool) {
	for i, c := range data {
		b.esc = append(b.esc, c)
		if len(b.esc) == 2 {
			switch c {
			case '[', ']', 'P', '_', '^', 'X':
				continue
			default:
				// Two-character sequence, such as ESC 7.
				b.esc = nil
				return i + 1, true
			}
		}
		switch b.esc[1] {
		case '[': // CSI: parameters, then a final byte in 0x40–0x7e
			if c >= 0x40 && c <= 0x7e {
				seq := string(b.esc)
				b.esc = nil
				switch c {
				case 'm':
					b.seq += seq
				case 'K':
					// Erase in line: drop what follows the cursor, as progress bars expect.
					if b.col < len(b.cur) {
						b.cur = b.cur[:b.col]
					}
				}
				return i + 1, true
			}
		default: // OSC and other strings: end at BEL or ST
			if c == 0x07 || (c == '\\' && len(b.esc) >= 2 && b.esc[len(b.esc)-2] == 0x1b) {
				b.esc = nil
				return i + 1, true
			}
		}
		if len(b.esc) > 256 {
			b.esc = nil // runaway sequence
			return i + 1, true
		}
	}
	return len(data), false
}

func (b *Buffer) endLine() {
	line := b.render()
	b.cur, b.col, b.seq = b.cur[:0], 0, ""
	b.lines = append(b.lines, line)
	if len(b.lines) > b.max {
		drop := len(b.lines) - b.max
		b.lines = append(b.lines[:0:0], b.lines[drop:]...)
		b.dropped += drop
	}
	if b.OnLine != nil {
		b.OnLine(line)
	}
}

// render turns the current line into a string. A line that sets colors ends
// with a reset, so that they never bleed into the next lines.
func (b *Buffer) render() string {
	var sb strings.Builder
	colored := b.seq != ""
	for _, c := range b.cur {
		if c.seq != "" {
			colored = true
			sb.WriteString(c.seq)
		}
		sb.WriteRune(c.r)
	}
	if colored {
		sb.WriteString("\x1b[0m")
	}
	return sb.String()
}

// Flush completes the current line, if it holds anything.
func (b *Buffer) Flush() {
	if len(b.cur) > 0 {
		b.endLine()
	}
}

// Len is the number of lines held, the current one included.
func (b *Buffer) Len() int {
	if len(b.cur) > 0 {
		return len(b.lines) + 1
	}
	return len(b.lines)
}

// Dropped is how many lines were dropped from the start.
func (b *Buffer) Dropped() int { return b.dropped }

// Lines returns the lines from start to end (exclusive), the current one
// included as the last.
func (b *Buffer) Lines(start, end int) []string {
	n := b.Len()
	start = max(0, min(start, n))
	end = max(start, min(end, n))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		if i < len(b.lines) {
			out = append(out, b.lines[i])
		} else {
			out = append(out, b.render())
		}
	}
	return out
}

// Reset empties the buffer.
func (b *Buffer) Reset() {
	onLine, maxLines := b.OnLine, b.max
	*b = Buffer{max: maxLines, OnLine: onLine}
}

// Strip removes every escape sequence from s.
func Strip(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b {
			sb.WriteByte(s[i])
			continue
		}
		if i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
		} else {
			i++
		}
	}
	return sb.String()
}
