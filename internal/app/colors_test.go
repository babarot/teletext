package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// asked finds the questions about colors, and half one that is not whole yet: a
// terminal gets what is written in pieces of any size.
var (
	asked = regexp.MustCompile(`\x1b\](?:4;(\d+)|(1[01]));\?(?:\x07|\x1b\\)`)
	half  = regexp.MustCompile(`\x1b(?:\](?:[41][0-9;?]*\x1b?)?)?$`)
)

// colors is a terminal that answers questions about its colors in its own way.
type colors struct {
	// say is what it answers to all of the first questions at once, by their
	// numbers: 4;0 to 4;15, 10 and 11. None is a terminal that never does.
	say  []string
	rest string
	got  map[string]bool
	told bool
}

const allColors = 18

// takes leaves the questions out of what the program writes. answer is what the
// terminal says now.
func (c *colors) takes(b []byte) (rest, answer string) {
	s := c.rest + string(b)
	c.rest = half.FindString(s)
	s = strings.TrimSuffix(s, c.rest)
	for _, q := range asked.FindAllStringSubmatch(s, -1) {
		if c.got == nil {
			c.got = map[string]bool{}
		}
		c.got[q[0]] = true
	}
	if len(c.got) == allColors && !c.told {
		c.told, answer = true, strings.Join(c.say, "")
	}
	return asked.ReplaceAllString(s, ""), answer
}

// answers are those of a light terminal.
func answers() (sixteen []string, fore, back string) {
	for i := range 16 {
		sixteen = append(sixteen, fmt.Sprintf("\x1b]4;%d;rgb:%02x%02x/4040/8080\x1b\\", i, i*9, i*9))
	}
	return sixteen, "\x1b]10;rgb:2020/2020/2020\x1b\\", "\x1b]11;rgb:fafa/fafa/fafa\x1b\\"
}

// TestColorsOfTheTerminal has terminals tell their colors in several orders, and
// never. The first question is written past the renderer, and nothing of either
// may be within the other.
func TestColorsOfTheTerminal(t *testing.T) {
	t.Parallel()
	sixteen, fore, back := answers()
	join := func(parts ...[]string) (out []string) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	shown := func(t *testing.T, c *colors) string {
		p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}, colors: c})
		p.wants("Greetings", "Good morning.", "▸ More")
		// With an answer that comes late it is drawn once more
		var is string
		for same := 0; same < 10; time.Sleep(20 * time.Millisecond) {
			p.mu.Lock()
			now := p.emu.Render()
			p.mu.Unlock()
			if same++; now != is {
				is, same = now, 0
			}
		}
		all := p.written()
		whole := "\x1b]4;0;?\x07"
		for i := 1; i < 16; i++ {
			whole += fmt.Sprintf("\x1b]4;%d;?\x07", i)
		}
		if whole += "\x1b]10;?\x07\x1b]11;?\x07"; !strings.Contains(all, whole) {
			t.Errorf("the question is not in one piece in %q", all[:min(len(all), 1500)])
		}
		p.types("q")
		p.ends(0)
		return is
	}
	want := map[string]string{}
	for _, tt := range []struct {
		name, like string
		say        []string
	}{
		{"in order", "light", join(sixteen, []string{fore, back})},
		{"the text last of the 16", "light", join([]string{fore}, sixteen, []string{back})},
		{"the background first", "back", join([]string{back, fore}, sixteen)},
		{"the background alone", "back", []string{back}},
		{"never", "silent", nil},
		{"all but the background", "silent", join(sixteen, []string{fore})},
	} {
		is := shown(t, &colors{say: tt.say})
		if want[tt.like] == "" {
			want[tt.like] = is
		}
		if is != want[tt.like] {
			t.Errorf("%s: the screen is\n%q, want\n%q", tt.name, is, want[tt.like])
		}
	}
	if want["light"] == want["silent"] || want["light"] == want["back"] || want["back"] == want["silent"] {
		t.Error("two that tell other things look the same")
	}
}
