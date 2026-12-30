package tui

import (
	"strings"
	"testing"
	"time"
)

const chapters = `# The *start*

one

## Setting up

two

### By hand

three

## 設定する

<details>
<summary>more</summary>

### Deep in it

four

</details>

# The end

five
`

// far is chapters with so much text that each heading can be the first row.
func far() string {
	return strings.ReplaceAll(chapters, "\n\n#", strings.Repeat("\n\nwords", 20)+"\n\n#")
}

func TestOutline(t *testing.T) {
	t.Parallel()
	in(t, 100, 24, far(), with(t, "scrollbar", "never"), func(x *world) {
		x.keys("]", "]", "j", "j", "o")
		golden(t, "outline", x.screen())
		x.keys("down", "enter") // from the one that is read
		if x.m.over != nil || x.top() != "設定する" {
			t.Errorf("%q is the first row", x.top())
		}
		x.keys("o", "/")
		x.types("deep")
		x.has("Deep in it")
		x.hasNot("By hand", "The end")
		x.keys("enter")
		if x.top() != "│ Deep in it" { // which was folded away
			t.Errorf("%q is the first row", x.top())
		}
		x.keys("o", "/")
		x.types("nothing")
		x.has("No matches")
		x.keys("enter", "esc", "esc")
		if x.top() != "│ Deep in it" {
			t.Errorf("%q is the first row", x.top())
		}
		x.keys("o")
		x.clickOn("The start")
		if x.m.shown.top != 0 {
			t.Errorf("row %d is the first", x.m.shown.top)
		}
	})
}

func TestOutlineByRomaji(t *testing.T) {
	t.Parallel()
	dict, _ := dictionaries(map[string]string{"/dict": kana})
	in(t, 100, 24, far(), all(dict, with(t, "scrollbar", "never")), func(x *world) {
		x.keys("o", "/")
		x.types("settei")
		x.pass(time.Second)
		x.keys("enter")
		if x.top() != "設定する" {
			t.Errorf("%q is the first row", x.top())
		}
	})
}

// TestOutlineKeys goes through the headings with the keys of the text.
func TestOutlineKeys(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, far(), with(t, "scrollbar", "never"), func(x *world) {
		x.keys("o", "j", "j", "k")
		x.has("⏎ go   / filter")
		x.keys("enter")
		if x.top() != "Setting up" {
			t.Errorf("%q is the first row", x.top())
		}
		if x.keys("o", "o"); x.kind() != -1 {
			t.Error("the key that opened it does not close it")
		}
		x.keys("o", "/", "o")
		if x.kind() != outlinePopup {
			t.Error("a letter closes it")
		}
	})
}

// TestOutlineFollows has the list be that of the version on the screen, with the
// same heading chosen.
func TestOutlineFollows(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, far(), with(t, "scrollbar", "never"), func(x *world) {
		x.keys("o", "down", "down")
		x.disk.write("# New\n\nzero\n\n" + far())
		x.pass(time.Second)
		x.has("│  New")
		x.keys("enter")
		if x.top() != "By hand" {
			t.Errorf("%q is the first row:\n%s", x.top(), x.screen())
		}
	})
	in(t, 100, 40, "no heading", nil, func(x *world) {
		x.keys("o", "enter")
		x.has("Outline", "No matches")
		x.disk.write("")
		x.pass(time.Second)
		x.keys("enter", "esc")
	})
}
