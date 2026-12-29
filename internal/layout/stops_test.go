package layout

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// stops are the texts of all that can be chosen, with the row of each, or with
// a minus when it is not seen.
func stops(l *Layout) string {
	var out []string
	for _, s := range l.Stops() {
		name := "> " + s.Block.Text
		if s.Link >= 0 {
			k := l.doc.Links[s.Link]
			name = s.Block.Text[k.From:k.To]
		}
		row, seen := l.StopAt(s)
		if !seen {
			name = "-" + name
		}
		out = append(out, fmt.Sprintf("%s@%d", name, row))
	}
	return strings.Join(out, ", ")
}

func TestLinkStops(t *testing.T) {
	src := "[a](#x) and a [longer one](#x)\n\n" + // rows 0 to 2
		"<details>\n<summary>sum [in](#x)</summary>\n\n[b](#x)\n\n<details>\n<summary>deep</summary>\n\n[c](#x)\n\n</details>\n\n</details>\n\n" +
		"| [t](#x) | u |\n|--|--|\n| v | [w](#x) |\n\n" +
		"[![2x1](a.png)](#x) [![3x1](a.png) x](#x)\n\nn[^1]\n\n[^1]: [note](#x)\n"
	d := parse(t, src)
	l := lay(t, d, Options{Width: 12, Picture: drawnAs})
	const shut = "a@0, longer one@1, > sum in@3, in@3, -b@3, -> deep@3, -c@3, t@5, w@6, -2x1@8, 3x1 x@8, 1@10, note@14"
	if got := stops(l); got != shut {
		t.Errorf("folded:\n%s, want\n%s\n%s", got, shut, screen(l))
	}
	for _, s := range l.Stops() {
		if s.Link < 0 {
			l.Fold(s.Block, true)
		}
	}
	if got := stops(l); strings.Contains(strings.ReplaceAll(got, "-2x1", ""), "-") {
		t.Errorf("unfolded, some are not seen: %s\n%s", got, screen(l))
	}
	if n := len(lay(t, parse(t, "nothing"), Options{Width: 12}).Stops()); n != 0 {
		t.Errorf("%d in a document without any", n)
	}
}

// TestManyLinks checks that a link takes no longer to find for there being many
// in one block. Ten times as many take ten times as long, and near a hundred
// times when all of the block is looked at for each. It is the one against the
// other, since how long either takes is up to the machine.
func TestManyLinks(t *testing.T) {
	took := func(n int) time.Duration {
		l := lay(t, parse(t, strings.Repeat("[**a**](b) ", n)), Options{Width: 80})
		if got := len(l.Stops()); got != n {
			t.Fatalf("there are %d of %d", got, n)
		}
		// Of the processors: on a busy machine the many are interrupted on the clock
		// each time, and the few are not.
		least := time.Hour
		for range 20 {
			start := used(t)
			for _, s := range l.Stops() {
				if _, seen := l.StopAt(s); !seen {
					t.Fatal("one is not seen")
				}
			}
			least = min(least, used(t)-start)
		}
		return least
	}
	if few, many := took(500), took(5000); many > 30*few {
		t.Errorf("500 take %v, and 5000 take %v", few, many)
	}
}
