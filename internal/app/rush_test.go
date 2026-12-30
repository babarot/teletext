package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestFastWheel has the wheel turn faster than the screen can be drawn, and one step
// back at the end of that.
func TestFastWheel(t *testing.T) {
	t.Parallel()
	const down, up = "\x1b[<65;20;10M", "\x1b[<64;20;10M"
	var src strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&src, "Paragraph %d.\n\n", i)
	}
	p := open(t, opening{args: []string{"a.md"}, files: map[string]string{"a.md": src.String()}})
	p.wants("Paragraph 0.")
	p.types(strings.Repeat(down, 400) + up)
	// Each step is three rows, and a paragraph two of them, after the two blank rows
	// at the start
	first := func() string {
		_, rest, _ := strings.Cut(p.screen(), "Paragraph ")
		n, _, _ := strings.Cut(rest, ".")
		return n
	}
	p.until("the first is where the last step went", func() bool { return first() == "598" })
	time.Sleep(100 * time.Millisecond)
	if is := first(); is != "598" {
		t.Errorf("it went on to %s", is)
	}
	p.types(strings.Repeat(down, 1000) + up + "q")
	p.ends(0)
}
