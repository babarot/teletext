package tui

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/doc"
)

// sim is a world in which anything happens at any time.
type sim struct {
	*world
	r   *rand.Rand
	did []string // what happened, for when it goes wrong
	// key and off are the text that was the first on the screen when it was
	// scrolled last, if it has to be there still.
	reading bool
	key     doc.Key
	off     int
	apart   bool // the first row is of something without text, before that
	held    *spot
	doc     *doc.Doc // that key is of
	plan    plan
	folds   map[string]bool // whether each is open, by its summary
	edits   int
	// shapes tells of each version after how many changes of whole blocks it is.
	// Between two of the same number lines were added, and no more.
	shapes map[string]int
	shape  int
}

// step is something that can happen. To have more happen, add a line to steps.
type step struct {
	name   string
	weight int
	// scrolls tells that it may move the text, so that something else is read.
	scrolls bool
	do      func(s *sim) string // tells what it did
}

// keyOf presses one of the keys.
func keyOf(names ...string) func(s *sim) string {
	return func(s *sim) string {
		k := names[s.r.IntN(len(names))]
		s.keyNow(k)
		return k
	}
}

var steps = []step{
	{"scroll", 10, true, keyOf("j", "k", "space", "b", "g", "G", "]", "[")},
	{"wheel", 6, true, func(s *sim) string {
		b := []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown}[s.r.IntN(2)]
		s.send(tea.MouseWheelMsg{Button: b})
		return fmt.Sprint(b)
	}},
	{"take the bar", 4, true, func(s *sim) string {
		y := s.r.IntN(s.m.h)
		s.send(tea.MouseClickMsg{X: s.m.w - 1, Y: y, Button: tea.MouseLeft})
		return fmt.Sprint(y)
	}},
	{"drag", 6, true, func(s *sim) string {
		x, y := s.r.IntN(s.m.w), s.r.IntN(s.m.h+20)-10
		s.send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
		return fmt.Sprintf("%d,%d", x, y)
	}},
	{"let go", 3, false, func(s *sim) string {
		s.send(tea.MouseReleaseMsg{X: s.r.IntN(s.m.w), Y: s.r.IntN(s.m.h), Button: tea.MouseLeft})
		return ""
	}},
	{"code", 4, false, keyOf("h", "l")},
	{"fold all", 2, false, keyOf("O", "C")},
	{"width", 3, false, keyOf("<", ">")},
	{"size", 6, false, func(s *sim) string {
		w, h := 1+s.r.IntN(130), 1+s.r.IntN(50)
		s.send(tea.WindowSizeMsg{Width: w, Height: h})
		return fmt.Sprintf("%dx%d", w, h)
	}},
	{"press", 8, false, func(s *sim) string {
		x, y := s.r.IntN(s.m.w), s.r.IntN(s.m.h)
		places := s.m.screen().Places
		if len(places) > 0 && s.r.IntN(4) > 0 {
			p := places[s.r.IntN(len(places))]
			x, y = p.X, p.Y
		}
		if _, ok := places.At(x, y).Target.(barPlace); ok {
			return "not the bar"
		}
		s.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if s.r.IntN(6) == 0 {
			s.send(tea.MouseMotionMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
		}
		s.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		return fmt.Sprintf("%d,%d", x, y)
	}},
	{"setting", 5, false, func(s *sim) string {
		var b strings.Builder
		for _, d := range config.All() {
			if s.r.IntN(4) > 0 || !strings.Contains("text code table details front_matter theme end_space scrollbar", strings.Split(d.Name, ".")[0]) {
				continue
			}
			var v any = 20 + s.r.IntN(120)
			if d.Name != "text.width" {
				c := d.Choices(config.Default())
				v = c[s.r.IntN(len(c))]
			}
			if t, ok := v.(string); ok {
				v = strconv.Quote(t)
			}
			fmt.Fprintf(&b, "%s = %v\n", d.Name, v)
		}
		select {
		case s.conf <- config.Parse([]byte(b.String())):
			return strings.ReplaceAll(b.String(), "\n", "; ")
		default:
			return "not looked for"
		}
	}},
	{"answer", 1, false, func(s *sim) string {
		s.send(tea.ForegroundColorMsg{Color: s.fore})
		s.send(tea.BackgroundColorMsg{Color: s.back})
		return ""
	}},
	{"turn", 3, false, func(s *sim) string {
		g := []ground{night, day}[s.r.IntN(2)]
		s.wears(g)
		if s.r.IntN(3) > 0 {
			s.tells(g.dark)
		}
		return fmt.Sprint("dark ", g.dark)
	}},
	{"focus", 2, false, func(s *sim) string {
		s.send(tea.BlurMsg{})
		s.send(tea.FocusMsg{})
		return ""
	}},
	{"emoji", 1, false, func(s *sim) string {
		s.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
		return ""
	}},
	{"edit", 8, false, func(s *sim) string {
		parts := strings.Split(s.disk.says(), "\n\n")
		s.edits++
		i, words := s.r.IntN(len(parts)), fmt.Sprintf("Edit %d", s.edits)
		what := ""
		switch s.r.IntN(4) {
		case 0:
			what, parts = "add", slices.Insert(parts, i, words)
		case 1:
			what, parts[i] = "write", words+"\n"+parts[i]
		case 2:
			what, parts[i] = "write over", words
		default:
			to := min(i+1+s.r.IntN(4), len(parts))
			what, parts = fmt.Sprint("take away to ", to), slices.Delete(parts, i, to)
		}
		s.shape++
		s.write(strings.Join(parts, "\n\n"))
		return fmt.Sprintf("%s at %d, %d", what, i, s.edits)
	}},
	{"add lines", 5, false, func(s *sim) string {
		lines := strings.Split(s.disk.says(), "\n")
		s.edits++
		i := s.r.IntN(len(lines))
		indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " "))]
		n := 1 + s.r.IntN(3)*20
		for k := range n { // each begins as the line that it comes before
			lines = slices.Insert(lines, i+k, fmt.Sprintf("%sLine %d of %d", indent, k, s.edits))
		}
		if s.r.IntN(2) == 0 { // and in another place at once
			at := s.r.IntN(len(lines))
			lines = slices.Insert(lines, at, lines[at])
		}
		s.write(strings.Join(lines, "\n"))
		return fmt.Sprintf("%d at %d, %d", n, i, s.edits)
	}},
	{"save", 1, false, func(s *sim) string { s.disk.write(s.disk.says()); return "" }},
	{"lose", 2, false, func(s *sim) string { s.disk.lose(errGone); return "" }},
	{"close", 1, false, func(s *sim) string { s.disk.lose(errClosed); return "" }},
	{"back", 5, false, func(s *sim) string { s.disk.back(); return "" }},
	{"time", 12, false, func(s *sim) string {
		d := time.Duration(s.r.IntN(400)) * time.Millisecond
		s.pass(d)
		return d.String()
	}},
}

func (s *sim) write(src string) {
	s.shapes[src] = s.shape
	s.disk.write(src)
}

// keyNow presses a key, and does not wait for what comes of it.
func (s *sim) keyNow(name string) {
	k := tea.Key{Code: []rune(name)[0], Text: name}
	if name == "space" {
		k = tea.Key{Code: tea.KeySpace, Text: " "}
	}
	s.send(tea.KeyPressMsg(k))
}

// checks are what has to be true whatever happens. To have more looked at, add a
// line.
var checks = []struct {
	name string
	is   func(s *sim) string // tells what is wrong
}{
	{"one layout at a time", func(s *sim) string {
		if d := s.m.doc(); d.rows != nil && d.laying == nil && d.plan != s.m.plan() {
			return "nothing brings the rows that the settings ask for"
		}
		return ""
	}},
	{"what is folded stays", func(s *sim) string {
		d := s.m.doc()
		folds := map[string]bool{}
		many := map[string]int{}
		for b := range d.doc.All() {
			if b.Kind == doc.Details {
				folds[b.Text] = d.rows.Open(b)
				many[b.Text]++
			}
		}
		for summary, n := range many {
			if n > 1 {
				delete(folds, summary)
			}
		}
		if s.doc != nil && d.doc != s.doc && d.plan == s.plan {
			for summary, open := range folds {
				if was, ok := s.folds[summary]; ok && was != open {
					return fmt.Sprintf("another version has %q open: %v", summary, open)
				}
			}
		}
		s.folds, s.plan = folds, d.plan
		return ""
	}},
	{"what is read stays", func(s *sim) string {
		d := s.m.doc()
		s.turn()
		if s.look(false); !s.reading || d.top == 0 || d.top == d.maxTop(s.m) || atSummary(d) {
			return ""
		}
		if row, shown := d.rows.RowOf(doc.Place{Key: s.key, Off: s.off}); !shown {
			if d.top != row {
				return fmt.Sprintf("row %d is the first, and what hides the text is row %d", d.top, row)
			}
			return ""
		}
		if !reads(s.world, s.key, s.off) {
			k, off := first(s.world)
			return fmt.Sprintf("%v at %d is the first on the screen and not %v at %d; row %d of %d, held %+v", k, off, s.key, s.off, d.top, d.maxTop(s.m), d.held)
		}
		return ""
	}},
}

// lineOf finds a line of code in the next version, when there is one of it in
// each: where it begins, and how far in it the place is.
func lineOf(now, old *doc.Doc, was *doc.Block, off int) (block *doc.Block, at, in int) {
	if was.Kind != doc.Code {
		return nil, 0, 0
	}
	start := strings.LastIndexByte(was.Text[:off], '\n') + 1
	line, _, _ := strings.Cut(was.Text[start:], "\n")
	find := func(d *doc.Doc) (n int) {
		for b := range d.All() {
			if b.Kind != doc.Code {
				continue
			}
			from := 0
			for l := range strings.SplitSeq(b.Text, "\n") {
				if l == line {
					n++
					block, at = b, from
				}
				from += len(l) + 1
			}
		}
		return n
	}
	if find(old) != 1 || find(now) != 1 {
		return nil, 0, 0
	}
	return block, at, off - start
}

// turn finds what is read in the next version, if it says the same and there is
// one of it in each.
func (s *sim) turn() {
	d := s.m.doc()
	if s.doc == d.doc {
		return
	}
	only := func(d *doc.Doc, like *doc.Block) (only *doc.Block) {
		for b := range d.All() {
			if b.Kind == like.Kind && b.Text == like.Text {
				if only != nil {
					return nil
				}
				only = b
			}
		}
		return only
	}
	if s.reading {
		was := s.doc.Block(s.key)
		if is := only(d.doc, was); is != nil && only(s.doc, was) != nil {
			s.key = is.Key
		} else if block, at, in := lineOf(d.doc, s.doc, was, s.off); block != nil && s.shapes[d.doc.Source()] == s.shapes[s.doc.Source()] {
			s.key, s.off = block.Key, at+in
		} else {
			s.reading = false
		}
		if s.apart { // something else can come between the two
			s.reading = false
		}
	}
	s.doc = d.doc
}

// anew is the screen of a model that begins as this one is now.
func (s *sim) anew(src string) string {
	var out string
	d := s.m.doc()
	m := *s.m
	of := newDocument(d.src)
	of.doc = d.doc
	m.docs = []*document{of}
	msg := of.layOut(&m)().(laidMsg) //nolint:errcheck // it gives no other
	msg.rows.Adopt(d.rows.State())
	msg.rows.Refresh()
	of.rows, of.plan, of.top = msg.rows, msg.job.plan, d.top
	for _, l := range m.screen().Lines {
		out += l.String() + "\n"
	}
	return out
}

// TestSimulation has things happen at random, and looks at the screen after each.
// SIM=<seed> runs one again, and SIM=x<n> as many as that.
func TestSimulation(t *testing.T) {
	seeds, from := 30, 1
	if s := os.Getenv("SIM"); s != "" {
		if n, ok := strings.CutPrefix(s, "x"); ok {
			seeds, _ = strconv.Atoi(n)
		} else {
			from, _ = strconv.Atoi(s)
			seeds = 1
		}
	}
	docs := []string{sample(t, walkthrough), sample(t, blocks), strings.Repeat(sample(t, blocks)+"\n\n", 5), "", "a\n"}
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { simulate(t, seed, docs[seed%len(docs)]) })
	}
}

func simulate(t *testing.T, seed int, src string) {
	r := rand.New(rand.NewPCG(uint64(seed), 1)) //nolint:gosec // it is to be the same each time
	s := &sim{r: r, shapes: map[string]int{}}
	// Drawn here, as what goes on in the background would draw them in any order
	some := func() func() time.Duration {
		d := time.Duration(r.IntN(200)) * time.Millisecond
		return func() time.Duration { return d }
	}
	lag, find, read, layout := some(), some(), some(), some()
	if r.IntN(3) == 0 { // the file changes again before there are rows
		layout = func() time.Duration { return 2 * time.Second }
	}
	begin(t, 40+r.IntN(100), 5+r.IntN(40), src, func(x setup) {
		x.world.lag, x.world.colors.wait, x.world.layout = lag, find, layout
		x.world.disk.wait = read
	}, func(x *world) {
		s.world = x
		defer func() {
			if x.t.Failed() {
				x.t.Logf("seed %d:\n%s\n%s", seed, strings.Join(s.did[max(len(s.did)-25, 0):], "\n"), x.screen())
			}
		}()
		x.each = func(tea.Msg) {
			checkScreen(x)
			if x.m.doc().rows == nil {
				return
			}
			for _, c := range checks {
				if wrong := c.is(s); wrong != "" {
					x.t.Fatalf("%s: %s", c.name, wrong)
				}
			}
		}
		total := 0
		for _, st := range steps {
			total += st.weight
		}
		for range 150 {
			n := r.IntN(total)
			i := slices.IndexFunc(steps, func(st step) bool { n -= st.weight; return n < 0 })
			st := steps[i]
			s.look(st.scrolls)
			s.did = append(s.did, st.name)
			if did := st.do(s); did != "" {
				s.did[len(s.did)-1] += ": " + did
			}
			if x.quit {
				x.t.Fatal("it quit")
			}
		}
		// In the end the screen is that of the state, however it came about
		x.pass(time.Minute)
		if d, is := x.m.doc(), x.disk.look(); is.Err != nil {
			if d.err != is.Err && d.doc != nil { //nolint:errorlint // it is the very one
				x.t.Errorf("the file has %v, and the document %v", is.Err, d.err)
			}
			x.disk.back()
			x.pass(time.Minute)
		}
		if d := x.m.doc(); d.doc.Source() != x.disk.says() || d.err != nil {
			x.t.Fatalf("the screen is not that of the file, with %v", d.err)
		}
		x.send(tea.MouseReleaseMsg{Button: tea.MouseLeft})
		x.send(tea.FocusMsg{})
		x.pass(time.Minute)
		if x.m.bar.left != 0 {
			x.t.Error("the scrollbar stays")
		}
		if is := x.m.terminal.known.Background; is != x.back {
			x.t.Errorf("the colors go with %v on a terminal of %v", is, x.back)
		}
		if want := s.anew(src); x.styles() != want {
			x.t.Errorf("drawn anew the screen is\n%s", want)
		}
	})
}

// look takes down what is read, once after it was scrolled: nothing else may
// change it. It is found by the rows alone, and not by what the document holds.
func (s *sim) look(scrolls bool) {
	d := s.m.doc()
	if d.rows != nil {
		s.turn()
	}
	switch {
	case d.rows == nil || scrolls:
		s.reading, s.held = false, nil
	case d.held == nil:
		s.key, s.off = first(s.world)
		at, _ := d.rows.PlaceAt(d.top)
		s.apart = at.Key != s.key
		s.reading, s.held = s.off >= 0 && !atSummary(d) && d.top != d.maxTop(s.m), nil
	case s.held == nil:
		s.held = d.held
	case s.held != d.held:
		// Something was pressed on another screen than that of the place: it was
		// folded away, or the document had ended
		s.reading = false
	}
}
