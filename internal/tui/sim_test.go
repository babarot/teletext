package tui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/match"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
)

// sim is a world in which anything happens at any time.
type sim struct {
	*world
	r   *rand.Rand
	did []string // what happened, for when it goes wrong
	// memory is of the document on the screen, and of all by theirs.
	*memory
	of    map[*document]*memory
	at    *document // that memory is of
	all   []step
	hush  atomic.Int64 // how long the terminal takes to be quiet
	cell  image.Point  // that the terminal told of last, if it was asked to
	edits int
	goes  bool   // the document is on its way to a place
	leads bool   // the step can have the sample go to where a value shows
	match string // the one that a search has gone to
}

// memory is what is known of one document.
type memory struct {
	file *disk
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
	// shapes tells of each version after how many changes of whole blocks it is.
	// Between two of the same number lines were added, and no more.
	shapes map[string]int
	shape  int
	// seen tells that it was on the screen, and since how many writes of its
	// file it has been coming to it.
	seen, coming bool
	since        int64
	before       int         // how often the file was read until it was opened
	first        files.Found // how the file was then
	listed       bool        // the list of bookmarks still reads it, for its headings
}

// follow has the memory be that of the document on the screen.
func (s *sim) follow() {
	for _, d := range s.m.all() {
		if s.of[d] == nil {
			f := s.folder.files[d.src.Path]
			if d == s.m.aside {
				f = newDisk(sampleText) // nobody reads or writes it
			}
			synctest.Wait() // a look that was given up may still come to the file
			s.of[d] = &memory{file: f, shapes: map[string]int{}, before: f.wasRead(), first: f.look(), listed: true}
		}
		if of, lists := s.of[d], s.m.book.asking == d.src.Path; of.listed || lists {
			of.before, of.listed = of.file.wasRead(), lists
		}
	}
	for d := range s.of {
		if d != s.at && d != s.m.sample && !slices.Contains(s.m.docs, d) {
			delete(s.of, d)
		}
	}
	d := s.m.doc()
	if s.at != d {
		s.at, s.memory = d, s.of[d]
		s.seen, s.coming = true, d.coming
		s.since = s.file.look().Stamp.Time
	}
}

// any is one of the files that are open, and most often that on the screen.
func (s *sim) any() *memory {
	if s.r.IntN(2) == 0 {
		return s.of[s.m.shown] // the sample has no file
	}
	return s.of[s.m.docs[s.r.IntN(len(s.m.docs))]]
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
		s.send(tea.MouseWheelMsg{Y: s.m.h, Button: b})
		return fmt.Sprint(b)
	}},
	{"take the bar", 4, true, func(s *sim) string {
		y := s.r.IntN(s.m.h)
		s.send(tea.MouseClickMsg{X: s.m.w - 1, Y: y, Button: tea.MouseLeft})
		return fmt.Sprint(y)
	}},
	{"take the tabs", 4, true, func(s *sim) string {
		x := s.r.IntN(s.m.w)
		s.send(tea.MouseClickMsg{X: x, Button: tea.MouseLeft})
		return fmt.Sprint(x)
	}},
	{"drag", 6, true, func(s *sim) string {
		x, y := s.r.IntN(s.m.w), s.r.IntN(s.m.h+20)-10
		s.send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
		return fmt.Sprintf("%d,%d", x, y)
	}},
	{"choose text", 12, true, func(s *sim) string {
		for i := 0; i < 5 && (s.m.over != nil || s.m.trying()); i++ {
			s.keyNow("esc")
		}
		s.pass(time.Duration(s.r.IntN(300)) * time.Millisecond) // else there are seldom rows
		g := s.m.geometry()
		if g.room == 0 || s.m.w < narrow || s.m.over != nil {
			return "there is no room"
		}
		at := func() tea.Mouse {
			return tea.Mouse{X: g.x + s.r.IntN(g.w), Y: g.above + s.r.IntN(g.room), Button: tea.MouseLeft}
		}
		from, to := at(), at()
		s.send(tea.MouseClickMsg(from))
		s.send(tea.MouseMotionMsg(to))
		did := fmt.Sprintf("%d,%d to %d,%d", from.X, from.Y, to.X, to.Y)
		if s.r.IntN(3) > 0 {
			s.reading, s.held = false, nil
			s.send(tea.MouseReleaseMsg(to))
			return did
		}
		return did + ", and holds on"
	}},
	{"hold at an edge", 4, true, func(s *sim) string {
		if !s.m.selecting() {
			return "nothing is held"
		}
		y := []int{0, s.m.h - 1}[s.r.IntN(2)]
		s.send(tea.MouseMotionMsg{X: s.r.IntN(s.m.w), Y: y, Button: tea.MouseLeft})
		return fmt.Sprint(y)
	}},
	{"copy", 5, false, keyOf("y")},
	{"let go", 3, false, func(s *sim) string {
		s.send(tea.MouseReleaseMsg{X: s.r.IntN(s.m.w), Y: s.r.IntN(s.m.h), Button: tea.MouseLeft})
		return ""
	}},
	{"tab", 8, false, keyOf("tab", "shift+tab")},
	{"close tab", 1, false, keyOf("x")},
	{"move tab", 2, false, keyOf("{", "}")},
	{"sort tabs", 1, false, keyOf("s")},
	{"wheel on tabs", 3, false, func(s *sim) string {
		b := []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown, tea.MouseWheelLeft, tea.MouseWheelRight}[s.r.IntN(4)]
		if !s.m.hasTabs() || s.m.w < narrow {
			return "there are none"
		}
		s.send(tea.MouseWheelMsg{Button: b})
		return fmt.Sprint(b)
	}},
	{"code", 4, false, keyOf("h", "l")},
	{"fold all", 2, false, keyOf("O", "C")},
	{"width", 3, false, keyOf("<", ">")},
	{"size", 6, false, func(s *sim) string {
		w, h := 1+s.r.IntN(130), 1+s.r.IntN(50)
		s.send(tea.WindowSizeMsg{Width: w, Height: h})
		return fmt.Sprintf("%dx%d", w, h)
	}},
	{"turn the phone", 3, false, func(s *sim) string {
		sizes := [][2]int{{48, 100}, {100, 48}, {71, 20}, {72, 20}, {40, 10}, {100, 9}, {100, 10}, {100, 19}, {100, 20}, {100, 29}, {100, 30}}
		size := sizes[s.r.IntN(len(sizes))]
		s.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		return fmt.Sprint(size)
	}},
	{"command", 4, true, func(s *sim) string {
		if s.m.over != nil || s.m.inEditor() {
			return "it cannot be"
		}
		defs := keymap.CommandDefs()
		name := defs[s.r.IntN(len(defs))].Does
		s.keyNow(":")
		for _, r := range name {
			s.send(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		s.reading, s.held = false, nil // it was looked at while one typed
		s.keyNow("enter")
		return name
	}},
	{"menu", 4, false, func(s *sim) string {
		if s.m.over == nil {
			s.send(tea.MouseClickMsg{X: s.m.geometry().x + 2, Button: tea.MouseLeft})
			s.send(tea.MouseReleaseMsg{X: s.m.geometry().x + 2, Button: tea.MouseLeft})
			return "press"
		}
		if s.m.over.kind != menuPopup {
			return "it is not there"
		}
		s.mayGo()
		return keyOf("j", "j", "k", "down", "enter", "enter", ",", "o", "/", "'", ":", "?", "esc")(s)
	}},
	{"keys", 3, false, keyOf("?")},
	{"in the keys", 8, false, func(s *sim) string {
		if s.m.over == nil || s.m.over.kind != keysPopup {
			return "they are not there"
		}
		return keyOf("z", "z", "j", "space", "G", "g", "k")(s)
	}},
	{"what's new", 6, false, func(s *sim) string {
		switch {
		case s.m.over == nil:
			return keyOf("?")(s)
		case s.m.over.kind == keysPopup:
			return keyOf("w")(s)
		case s.m.over.kind == whatsNewPopup:
			return keyOf("o", "j", "space", "G", "g", "k", "esc", "q")(s)
		}
		return "it cannot be"
	}},
	{"a release", 3, false, func(s *sim) string {
		is := site()[s.r.IntN(2)].Version
		s.rel.releasing(is)
		if s.r.IntN(2) == 0 { // another teletext finds it
			s.kept(func(k *record) { k.known = is })
		}
		return is.String()
	}},
	{"the network", 3, false, func(s *sim) string {
		s.rel.mu.Lock()
		defer s.rel.mu.Unlock()
		s.rel.lag, s.rel.down = time.Duration(s.r.IntN(3))*time.Second, s.r.IntN(3) == 0
		s.rel.slow = time.Duration(s.r.IntN(3)) * 300 * time.Millisecond
		return fmt.Sprint(s.rel.lag, " ", s.rel.down)
	}},
	{"an hour", 2, false, func(s *sim) string {
		s.rel.mu.Lock()
		s.rel.lookAt = time.Time{} // as if it were a day
		s.rel.mu.Unlock()
		s.send(hourMsg{})
		return ""
	}},
	{"press", 8, false, func(s *sim) string {
		if s.m.over != nil && s.m.over.kind == commandsPopup {
			return "one would not know what it does"
		}
		x, y := s.r.IntN(s.m.w), s.r.IntN(s.m.h)
		places := s.m.screen().Places
		if len(places) > 0 && s.r.IntN(4) > 0 {
			p := places[s.r.IntN(len(places))]
			x, y = p.X, p.Y
		}
		if _, ok := places.At(x, y).Target.(barPlace); ok {
			return "not the bar"
		}
		s.mayGo()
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
			if s.r.IntN(4) > 0 || !strings.Contains("text code table details front_matter theme start_space end_space scrollbar images tabs files release", strings.Split(d.Name, ".")[0]) {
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
		if !s.conf.write(b.String()) {
			return "not looked for"
		}
		return strings.ReplaceAll(b.String(), "\n", "; ")
	}},
	{"panel", 5, false, keyOf(",")},
	{"in the panel", 16, false, func(s *sim) string {
		if !s.m.trying() {
			return "there is none"
		}
		keys := []string{"down", "down", "up", "pgdown", "g", "l", "l", "l", "h", "enter", "r", "s", "s", "y", "esc"}
		return keyOf(keys...)(s)
	}},
	{"press in the panel", 12, false, func(s *sim) string {
		if !s.m.trying() {
			return "there is none"
		}
		r := s.m.over.box.Rect(s.m.popupScreen())
		if r.W == 0 || r.H == 0 {
			return "it is not seen"
		}
		x, y := r.X+s.r.IntN(r.W), r.Y+s.r.IntN(r.H)
		if s.r.IntN(2) == 0 { // an arrow is seldom met
			for _, p := range s.m.screen().Places {
				if isArrow(p.Target) && s.r.IntN(2) == 0 {
					x, y = p.X, p.Y
				}
			}
		}
		s.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		s.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		return fmt.Sprintf("%d,%d", x, y)
	}},
	{"sample", 5, false, func(s *sim) string {
		if !s.m.trying() {
			return "there is no panel"
		}
		return keyOf("p")(s)
	}},
	{"edit the settings", 4, false, func(s *sim) string {
		if !s.m.trying() || s.m.inEditor() {
			return "it cannot be"
		}
		now := []string{"", "text.width = 60\n", "text.widht = 60\n"}[s.r.IntN(3)]
		s.editor.ends = []error{nil, Exited(1), errClosed}[s.r.IntN(3)]
		s.editor.do = func() {
			time.Sleep(time.Second)
			if now != "" {
				s.conf.write(now)
			}
		}
		s.keyNow("e")
		return now
	}},
	{"the config file", 3, false, func(s *sim) string {
		wait := []time.Duration{0, 100 * time.Millisecond, 3 * time.Second, 15 * time.Second}[s.r.IntN(4)]
		s.conf.waits(wait)
		var err error
		if s.r.IntN(2) == 0 {
			err = errors.New("no")
		}
		s.conf.fail(err)
		return fmt.Sprint(wait, " ", err)
	}},
	{"cell", 2, false, func(s *sim) string {
		high := 8 + 4*s.r.IntN(8)
		s.cell = image.Pt(high/2, high)
		s.send(tea.ImageSupportMsg{Protocol: s.shows.Protocol, CellWidth: s.cell.X, CellHeight: s.cell.Y})
		return fmt.Sprint(high)
	}},
	{"let go of pictures", 2, false, func(s *sim) string {
		s.easel.letGo()
		return ""
	}},
	{"lists", 4, false, keyOf("P", "ctrl+p", "f")},
	{"outline", 3, false, keyOf("o")},
	{"in a list", 14, false, func(s *sim) string {
		if s.m.over == nil && !s.m.tree.focus {
			return "there is none"
		}
		s.mayGo()
		if s.m.over != nil && s.m.over.kind == commandsPopup {
			return keyOf("down", "up", "backspace", "esc")(s)
		}
		if !s.m.writing() && s.r.IntN(3) == 0 {
			return keyOf("/", "j", "k", "backspace")(s)
		}
		return keyOf("down", "down", "up", "enter", "enter", "left", "right", "right", "backspace", "esc", "ctrl+o", "ctrl+x")(s)
	}},
	{"bookmark", 6, false, keyOf("m", "m", "'")},
	{"in the bookmarks", 8, false, func(s *sim) string {
		for i := 0; i < 5 && (s.m.over == nil || s.m.over.kind != bookmarksPopup); i++ { // else they are seldom there
			if s.m.over != nil {
				s.keyNow("esc")
			} else if !s.m.writing() {
				s.keyNow("'")
			}
			s.pass(100 * time.Millisecond)
		}
		if s.m.over == nil || s.m.over.kind != bookmarksPopup {
			return "there are none"
		}
		for range s.r.IntN(4) {
			s.keyNow("down")
		}
		s.mayGo()
		return keyOf("enter", "enter", "enter", "x", "x", "esc")(s)
	}},
	{"filter", 5, false, func(s *sim) string {
		if s.m.over == nil {
			return "there is nothing to"
		}
		if s.r.IntN(4) == 0 {
			s.send(tea.PasteMsg{Content: "n\x1b[2J"})
			return "paste"
		}
		if !s.m.writing() {
			s.keyNow("/") // else they are keys, or nothing
		}
		return keyOf("n", "e", "m", "1", ".")(s)
	}},
	{"links", 4, true, keyOf("n", "p", "enter", "t")},
	{"follow", 16, true, func(s *sim) string {
		for i := 0; i < 5 && (s.m.over != nil || s.m.trying()); i++ {
			s.keyNow("esc")
		}
		s.pass(time.Duration(s.r.IntN(300)) * time.Millisecond) // else there are seldom rows
		if s.r.IntN(3) == 0 {
			var links []draw.Place
			for _, p := range s.m.screen().Places {
				if _, ok := p.Target.(linkPlace); ok {
					links = append(links, p)
				}
			}
			if len(links) == 0 {
				return "there is none to press"
			}
			p := links[s.r.IntN(len(links))]
			s.reading, s.held = false, nil
			s.send(tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			s.reading, s.held = false, nil
			s.send(tea.MouseReleaseMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			return fmt.Sprint("press ", p.X, ",", p.Y)
		}
		s.keyNow("esc")
		for range 1 + s.r.IntN(15) {
			s.reading, s.held = false, nil // each may scroll
			s.keyNow("n")
		}
		s.reading, s.held = false, nil
		return fmt.Sprint(s.m.doc().focus.on.Link, " ", keyOf("enter", "enter", "enter", "t", "ctrl+enter")(s))
	}},
	{"another process", 6, false, func(s *sim) string {
		var paths []string
		for p := range s.folder.files {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		var pairs []string
		for range 1 + s.r.IntN(3) {
			pairs = append(pairs, paths[s.r.IntN(len(paths))], []string{"", "", "more", "code", "nothing"}[s.r.IntN(5)])
		}
		s.asks(pairs...)
		return strings.Join(pairs, " ")
	}},
	{"back and forward", 10, true, keyOf("H", "H", "H", "L", "L")},
	{"there and back", 6, true, func(s *sim) string { return s.thereAndBack() }},
	{"search", 5, true, keyOf("/")},
	{"in a search", 14, true, func(s *sim) string {
		if s.m.search == nil {
			return "there is none"
		}
		if s.r.IntN(8) == 0 {
			s.send(tea.PasteMsg{Content: []string{"kanji", "Heading\x1b[2J", "日本", strings.Repeat("no such words ", 9)}[s.r.IntN(4)]})
			return "paste"
		}
		return keyOf("a", "e", " ", "1", "t", "h", "backspace", "left", "enter", "enter", "n", "n", "n", "p", "esc")(s)
	}},
	{"edge", 2, false, func(s *sim) string {
		x := s.m.geometry().x
		if x == 0 || s.m.over != nil {
			return "there is none"
		}
		s.send(tea.MouseClickMsg{X: x - 1, Y: s.r.IntN(s.m.h), Button: tea.MouseLeft})
		return ""
	}},
	{"another file", 2, false, func(s *sim) string {
		s.edits++
		name := fmt.Sprintf("%d/new-%d.md", s.r.IntN(2), s.edits)
		s.folder.put(name, "# New\n\nWords\n")
		return name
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
		if s.r.IntN(2) == 0 {
			return "it is away"
		}
		s.send(tea.FocusMsg{})
		return ""
	}},
	{"emoji", 1, false, func(s *sim) string {
		s.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
		return ""
	}},
	{"edit", 8, false, func(s *sim) string {
		of := s.any()
		parts := strings.Split(of.file.says(), "\n\n")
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
		of.shape++
		of.write(strings.Join(parts, "\n\n"))
		return fmt.Sprintf("%s at %d, %d", what, i, s.edits)
	}},
	{"add lines", 5, false, func(s *sim) string {
		of := s.any()
		lines := strings.Split(of.file.says(), "\n")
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
		of.write(strings.Join(lines, "\n"))
		return fmt.Sprintf("%d at %d, %d", n, i, s.edits)
	}},
	{"short", 2, false, func(s *sim) string { // as long as the screen, without the blank rows at the start
		of, n := s.any(), max(s.m.geometry().room-s.r.IntN(2), 1)
		of.shape++
		of.write(strings.Repeat("- item\n", n))
		return fmt.Sprint(n)
	}},
	{"editor", 6, false, func(s *sim) string {
		s.hush.Store(int64([]time.Duration{0, 0, 150 * time.Millisecond, 500 * time.Millisecond, hushTime + time.Second}[s.r.IntN(5)]))
		what := []string{"nothing", "edit", "add lines", "short", "save", "lose"}[s.r.IntN(6)]
		ends := []error{nil, Exited(1), errClosed}[s.r.IntN(3)]
		open := time.Duration(s.r.IntN(3000)) * time.Millisecond
		s.editor.ends = ends
		s.editor.do = func() {
			time.Sleep(open)
			did := what
			if i := slices.IndexFunc(s.all, func(st step) bool { return st.name == what }); i >= 0 {
				did += " " + s.all[i].do(s)
			}
			s.did = append(s.did, "in the editor: "+did)
		}
		for i := 0; i < 30 && (s.m.over != nil || s.m.doc().coming); i++ { // else it is seldom opened
			if s.m.over != nil {
				s.keyNow("esc")
			}
			s.pass(100 * time.Millisecond)
		}
		was := s.m.inEditor()
		s.keyNow("e")
		if was || !s.m.inEditor() {
			return "it does not open"
		}
		return fmt.Sprint(what, ", ", ends)
	}},
	{"save", 1, false, func(s *sim) string { of := s.any(); of.file.write(of.file.says()); return "" }},
	{"lose", 2, false, func(s *sim) string { s.any().file.lose(errGone); return "" }},
	{"close", 1, false, func(s *sim) string { s.any().file.lose(errClosed); return "" }},
	{"back", 5, false, func(s *sim) string { s.any().file.back(); return "" }},
	{"time", 12, false, func(s *sim) string {
		d := time.Duration(s.r.IntN(400)) * time.Millisecond
		s.pass(d)
		return d.String()
	}},
}

func (of *memory) write(src string) {
	of.shapes[src] = of.shape
	of.file.write(src)
}

// keyNow presses a key, and does not wait for what comes of it.
// thereAndBack goes back and then forward, or the other way round, and looks that
// this leads to the same place of the same tab.
func (s *sim) thereAndBack() string {
	for i := 0; i < 5 && (s.m.over != nil || s.m.trying() || s.m.search != nil); i++ {
		s.keyNow("esc")
	}
	// rests waits until nothing leads elsewhere by itself
	rests := func() bool {
		for range 60 {
			s.pass(time.Second)
			d := s.m.doc()
			if !d.coming && !s.m.going(d) && d.rows != nil && d.recalling == nil && d.checking == nil && d.loading == nil && d.next == nil && d.laying == nil {
				return s.m.over == nil && !s.m.inEditor() && len(s.m.asked.wait) == 0
			}
		}
		return false
	}
	if !rests() {
		return "it does not rest"
	}
	keys := [][2]string{{"H", "L"}, {"L", "H"}}[s.r.IntN(2)]
	was := s.m.doc()
	path, src, at := was.src.Path, was.doc.Source(), was.reads(s.m) // the rows may change meanwhile, with a picture
	if from, _ := was.trail.sides(keys[0] == "L"); len(*from) == 0 {
		return "there is nothing " + keys[0]
	}
	press := func(key string) bool {
		s.reading, s.held = false, nil
		s.keyNow(key)
		s.reading, s.held = false, nil
		return rests()
	}
	if !press(keys[0]) {
		return keys[0] + ", and it does not rest"
	}
	over := s.m.doc().src.Path
	if to, _ := s.m.doc().trail.sides(keys[0] == "H"); len(*to) == 0 {
		return keys[0] + " led nowhere"
	}
	if !press(keys[1]) {
		return keys[1] + ", and it does not rest"
	}
	is := s.m.doc()
	// At the end one stays there, and a picture that is drawn meanwhile has other
	// text be the first on the screen
	same := is.reads(s.m) == at || at.end && is.reads(s.m).end
	if is.src.Path != path || is.doc.Source() == src && !same {
		s.t.Fatalf("%v leads from %+v of %s by %s to %+v of %s", keys, at, path, over, is.reads(s.m), is.src.Path)
	}
	return fmt.Sprint(keys, " by ", over)
}

func (s *sim) keyNow(name string) { s.send(tea.KeyPressMsg(keyNamed(name))) }

// tabChecks are what has to be true of the tabs, also while a document comes.
var tabChecks = []struct {
	name string
	is   func(s *sim) string // tells what is wrong
}{
	{"each document has a tab", func(s *sim) string {
		m := s.m
		if len(m.docs) != len(m.tabs.given) || !slices.Contains(m.docs, m.shown) {
			return fmt.Sprintf("%d of %d", len(m.docs), len(m.tabs.given))
		}
		for _, d := range m.docs {
			if !slices.Contains(m.tabs.given, d) {
				return "one was not given"
			}
		}
		return ""
	}},
	{"what is asked for waits no longer than it has to", func(s *sim) string {
		if len(s.m.asked.wait) > 0 && !s.m.engaged() {
			return "nothing keeps it"
		}
		open := 0
		for _, d := range s.m.docs {
			if d.closed != nil {
				open++
			}
		}
		paths := make([]string, len(s.m.docs))
		for i, d := range s.m.docs {
			paths[i] = d.src.Path
		}
		s.caller.mu.Lock()
		is := strings.Split(s.caller.shows, " ")
		s.caller.mu.Unlock()
		slices.Sort(is)
		slices.Sort(paths)
		if !slices.Equal(is, paths) {
			return fmt.Sprintf("told are %q, and there is %q", is, paths)
		}
		if waits, tabs := s.caller.counts(); waits < len(s.m.asked.wait) || tabs != open {
			return fmt.Sprintf("%d wait, and %d were told; %d tabs, and %d were told", len(s.m.asked.wait), waits, open, tabs)
		}
		return ""
	}},
	{"a file has one tab", func(s *sim) string {
		has := map[string]bool{}
		for _, d := range s.m.docs {
			if has[d.src.Path] {
				return "one has two"
			}
			has[d.src.Path] = true
		}
		return ""
	}},
	{"what is remembered has an end", func(s *sim) string {
		texts := map[*byte]int{}
		for _, d := range s.m.all() {
			if n := max(len(d.trail.back), len(d.trail.next)); n > mostPlaces {
				return fmt.Sprintf("%d places of a tab", n)
			}
			for _, b := range slices.Concat(d.trail.back, d.trail.next) {
				for ; b != nil; b = b.last {
					if b.whole {
						texts[unsafe.StringData(b.text)] = len(b.text)
					}
				}
			}
		}
		sum := 0
		for _, n := range texts {
			sum += n
		}
		if sum > mostText {
			return fmt.Sprintf("%d bytes of text", sum)
		}
		return ""
	}},
	{"what is chosen is there", func(s *sim) string {
		d := s.m.doc()
		on := d.focus.on
		if on.Block == nil || d.doc == nil {
			return ""
		}
		if d.doc.Block(on.Block.Key) != on.Block || on.Link >= len(d.doc.Links) {
			return "it is in another version"
		}
		return ""
	}},
	{"the chosen tab is seen", func(s *sim) string {
		if s.m.w < narrow {
			return "" // it has the title
		}
		r, at := s.m.tabStrip(), s.m.tabs.to
		if at < 0 || at > r.all-r.win {
			return fmt.Sprintf("the row is at %d, with %d of %d seen", at, r.win, r.all)
		}
		if off := s.m.tabs.off; off < 0 || off > r.all-r.win || off != at && !s.m.tabs.glide.next.runs() {
			return fmt.Sprintf("the row is seen at %d, and stands at %d", off, at)
		}
		if s.m.tabs.free || !s.m.hasTabs() || s.m.terminal.waits {
			return ""
		}
		start := s.m.tabStart(s.m.tabAt()) - at
		if end := start + s.m.shown.tab.size(); start < 0 || end > r.win && start > 0 {
			return fmt.Sprintf("it is at %d to %d of %d", start, end, r.win)
		}
		return ""
	}},
	{"a release is told once, and only when it may be", func(s *sim) string {
		is := s.m.news
		if s.rel.tells() > 3 {
			return fmt.Sprintf("%d were told", s.rel.tells())
		}
		if (is.net != nil) != s.m.mayAsk() {
			return "the network is not as the settings have it"
		}
		if s := s.screen(); is.net == nil && (strings.Contains(s, "v0.3.0 is out") || strings.Contains(s, "v0.4.0 is out") || strings.Contains(s, "Reading the notes of")) {
			return "it tells of one while nobody may look"
		}
		if s.m.message.news && s.m.over != nil && s.m.over.kind == whatsNewPopup {
			return "it leads to what is there"
		}
		return ""
	}},
	{"what is not shown is not read", func(s *sim) string {
		for d, of := range s.of {
			if d != s.m.sample && !of.seen && !of.listed && of.file.wasRead() > of.before {
				return "one was"
			}
		}
		return ""
	}},
	{"a file that is gone is told", func(s *sim) string {
		d := s.m.doc()
		if told, is := s.m.lost.of == d, d.lostIt() && !d.coming; told != is {
			return fmt.Sprintf("told %v, with %v", told, d.err)
		}
		return ""
	}},
	{"bookmarks are in the version that is there", func(s *sim) string {
		for _, d := range s.m.docs {
			for _, b := range d.marks {
				in := d.full()
				if in == nil && d.away != nil {
					in, _ = d.seed().Parse(s.t.Context())
				}
				if in == nil || in.Block(b.at.Key) == nil && len(in.Blocks) > 0 {
					return fmt.Sprintf("%+v of %s is not", b, d.src.Path)
				}
			}
		}
		return ""
	}},
	{"what comes is what is there", func(s *sim) string {
		d := s.m.doc()
		came := s.coming && !d.coming
		s.coming = d.coming
		if is := s.file.look(); came && !d.unsure && d.err == nil && is.Err == nil && is.Stamp.Time == s.since && d.doc.Source() != s.file.says() {
			return "it is another version"
		}
		return ""
	}},
}

// checks are what has to be true of the document on the screen whatever happens.
// To have more looked at, add a line.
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
	{"images are where their rows are", func(s *sim) string { return s.images() }},
	{"what is folded stays", func(s *sim) string {
		d := s.m.doc()
		folds := foldsOf(d)
		if s.doc != nil && d.doc.Seed() != s.doc.Seed() && d.plan == s.plan {
			for summary, open := range folds {
				if was, ok := s.folds[summary]; ok && was != open {
					return fmt.Sprintf("another version has %q open: %v", summary, open)
				}
			}
		}
		s.folds, s.plan = folds, d.plan
		return ""
	}},
	{"a search tells what is there", func(s *sim) string { return s.searched() }},
	{"what is chosen is what is copied", func(s *sim) string { return s.picked() }},
	{"what is read stays", func(s *sim) string {
		d := s.m.doc()
		s.turn()
		if s.m.selecting() { // the text may move below the mouse
			s.reading, s.held = false, nil
		}
		if s.goes || s.m.going(d) { // it is there after this message, or some later one
			s.goes = s.m.going(d)
			s.reading, s.held = false, nil
		}
		if is := s.goneTo(); is != s.match { // which it does once it is found
			s.match, s.reading, s.held = is, false, nil
		}
		if s.leads && s.of[s.m.sample] != nil {
			s.of[s.m.sample].reading = false
		}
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

// foldsOf tells what is open, by the summaries that are there once.
func foldsOf(d *document) map[string]bool {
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
	return folds
}

// going reports whether something is on its way that leads to another place.
func (m *model) going(d *document) bool {
	return d.reviving != nil || d.aim != nil || m.following.job != nil
}

// mayGo is for a step that can choose a row of a list that leads to a place.
func (s *sim) mayGo() {
	if s.m.over != nil && (s.m.over.kind == outlinePopup || s.m.over.kind == bookmarksPopup) {
		s.reading, s.held = false, nil
	}
}

// goneTo tells the match that a search is at.
func (s *sim) goneTo() string {
	is := s.m.search
	if is == nil || is.found == nil || is.at < 0 {
		return ""
	}
	return fmt.Sprintf("%q %v", is.query, is.found.hits[is.at])
}

// searched tells what is wrong with the search.
func (s *sim) searched() string {
	is, d := s.m.search, s.m.doc()
	if is == nil {
		return ""
	}
	if s.m.over != nil {
		return "it goes on below a popup"
	}
	if f := is.found; f != nil && f.of == is.of && is.job == nil {
		if f.of.doc != d.doc || f.of.rows != d.rows || f.of.query != is.query {
			return "nobody looks for what is written now"
		}
		if (is.at < 0) != (len(f.hits) == 0) || is.at >= len(f.hits) {
			return fmt.Sprintf("it is at %d of %d", is.at, len(f.hits))
		}
		for i, h := range f.hits {
			got := f.texts[h.text].Block.Text[h.from:h.to]
			if d.doc.Block(f.texts[h.text].Block.Key) != f.texts[h.text].Block {
				return "a match is in another version"
			}
			if !strings.EqualFold(got, is.query) && len(match.All(got, is.query, 1)) == 0 {
				if at, to := s.m.romaji.dict.Matcher(is.query).Next(got, 0, 1); at != 0 || to != len(got) {
					return fmt.Sprintf("%q is a match of %q", got, is.query)
				}
			}
			if i > 0 && f.hits[i-1].text == h.text && f.hits[i-1].to > h.from {
				return "two matches share a part"
			}
		}
	}
	for y, l := range s.m.screen().Lines {
		if strings.HasPrefix(ansi.Cut(l.Plain(), s.m.geometry().x, s.m.w), " / ") && y == s.m.h-s.m.geometry().below {
			return ""
		}
	}
	if g := s.m.geometry(); g.w < 4 || s.m.h <= g.above || s.m.terminal.waits {
		return ""
	}
	return "its line is not there"
}

// picked tells what is wrong with the text that is chosen.
func (s *sim) picked() string {
	d := s.m.doc()
	if s.m.drag.of != nil && (s.m.drag.of != d || s.m.over != nil) {
		return "the mouse is held on something else"
	}
	if s.m.drag.edge.runs() && !s.m.selecting() {
		return "the text goes on by itself"
	}
	if !d.pick.On() {
		return ""
	}
	if s.m.w < narrow {
		return "there is some on a narrow screen"
	}
	all := d.pick.In(d.rows)
	raw, _ := all.Copy(1 << 30)
	plain := func(s string) string { return strings.NewReplacer(" ", "", "‹", "", "›", "", "…", "").Replace(s) }
	words := ""
	for l := range strings.SplitSeq(raw, "\n") {
		words += plain(text.Code(l).String())
	}
	p := s.m.painter()
	p.of, p.chosen = d, all
	for i, r := range d.rows.Rows(d.top, d.top+s.m.geometry().room) {
		if r.Block == nil || r.Block.Kind == doc.Table && len(r.Block.Table.Rows) == 0 {
			continue
		}
		odd := slices.ContainsFunc(r.Block.Spans, func(sp doc.Span) bool { return sp.Style&doc.Math != 0 }) // drawn with other characters
		from, to := all.Of(r.Block)
		for _, run := range p.row(r).Runs() {
			if run.Ground != p.choice {
				continue
			}
			if from >= to {
				return fmt.Sprintf("row %d shows %q as chosen, and nothing of it is", d.top+i, run.Text)
			}
			if !odd && !strings.Contains(words, plain(run.Text.String())) {
				return fmt.Sprintf("row %d shows %q as chosen, and copied is\n%q", d.top+i, run.Text, raw)
			}
		}
	}
	return ""
}

// images tells what is wrong with the images on the screen.
func (s *sim) images() string {
	v, g := s.m.screen(), s.m.geometry()
	if s.shows.Protocol == tea.ImageProtocolHalfBlocks && len(s.view.Images) > 0 {
		return "a terminal that shows none is given one"
	}
	text := image.Rect(g.x, g.above, max(g.x+g.w-barCells, g.x), g.above+g.room)
	for _, r := range s.covered() {
		if !r.In(text) {
			return fmt.Sprintf("an image is on %v, and the text on %v", r, text)
		}
		if s.m.over != nil {
			if is := s.m.over.box.Rect(s.m.popupScreen()); r.Overlaps(image.Rect(is.X, is.Y, is.X+is.W, is.Y+is.H)) {
				return fmt.Sprintf("an image on %v is over the list on %v", r, is)
			}
		}
	}
	d := s.m.doc()
	if d.coming {
		if s.m.kept == nil && len(s.covered()) > 0 {
			return "an image of the document before is left"
		}
		return ""
	}
	type cell struct{ x, y int }
	blank := map[cell]bool{} // where the layout has room for a picture
	for i, r := range d.rows.Rows(d.top, d.top+g.room) {
		x := s.m.left(d.plan.width)
		for _, seg := range r.Segs {
			w := s.m.pen.Width(seg.Text)
			for n := range w {
				blank[cell{x + n, g.above + i}] = seg.Pic != nil
			}
			x += w
		}
	}
	for _, r := range s.covered() {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if !blank[cell{x, y}] {
					return fmt.Sprintf("an image is over the text at %d,%d", x, y)
				}
			}
		}
		for _, p := range v.Places {
			switch p.Target.(type) {
			case messagePlace, lostPlace:
				if r.Overlaps(image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)) {
					return "an image is over what there is to say"
				}
			}
		}
	}
	return ""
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
func (s *sim) anew() string {
	var out string
	d := s.m.doc()
	m := *s.m
	of := newDocument(d.src)
	of.doc, of.pics, of.focus = d.doc, d.pics, d.focus
	of.tab, of.pick = d.tab, d.pick
	m.tree.rows = slices.Clone(m.tree.rows)
	for i, r := range m.tree.rows {
		if r.doc == d {
			m.tree.rows[i].doc = of
		}
	}
	m.docs, m.shown = slices.Clone(m.docs), of
	m.docs[s.m.tabAt()] = of
	msg := of.layOut(&m)().(laidMsg) //nolint:errcheck // it gives no other
	msg.rows.Adopt(d.rows.State())
	msg.rows.Refresh()
	of.rows, of.plan, of.top = msg.rows, msg.job.plan, d.top
	for _, l := range m.screen().Lines {
		out += l.String() + "\n"
	}
	return out
}

// besidePanel are the steps that the panel of the settings does not get, and
// that leave the sample where it is.
var besidePanel = []string{"size", "turn the phone", "setting", "edit the settings", "the config file", "cell", "let go of pictures", "another file", "turn", "focus", "emoji", "what's new", "a release", "the network", "an hour", "edit", "add lines", "short", "save", "lose", "close", "back", "another process", "time"}

// TestSimulation has things happen at random, and looks at the screen after each.
// SIM=<seed> runs one again, and SIM=x<n> as many as that.
func TestSimulation(t *testing.T) {
	t.Parallel()
	seeds, from := 30, 1
	if s := os.Getenv("SIM"); s != "" {
		if n, ok := strings.CutPrefix(s, "x"); ok {
			seeds, _ = strconv.Atoi(n)
		} else {
			from, _ = strconv.Atoi(s)
			seeds = 1
		}
	}
	docs := []string{links + sample(t, walkthrough) + links, links + sample(t, blocks), strings.Repeat(sample(t, blocks)+"\n\n", 5) + links, "", "a\n"}
	for seed := from; seed < from+seeds; seed++ {
		open := slices.Concat(docs[seed%len(docs):], docs)[:1+seed%6]
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			simulate(t, seed, open)
		})
	}
}

// drawAny draws a picture, or fails to, after a while. The same request always
// has the same end.
func drawAny(r render.Request) (picture.State, time.Duration) {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%+v", r)
	n := int(h.Sum64() >> 8 & 0xffffff)
	wait := []time.Duration{0, 10 * time.Millisecond, time.Second, 10 * time.Second}[n%4]
	switch n / 4 % 5 {
	case 0:
		return failed(text.Const("It took too long")), wait
	case 1:
		return failed(text.Line{}), wait
	}
	if r.Kind == render.KindInlineMath {
		return drawn(r.Cell.X*(1+n/20%30), r.Cell.Y), wait
	}
	return drawn(min(1+n/20%1500, r.Max.X), min(1+n/20%977*3, r.Max.Y)), wait
}

// links lead to every kind of place there is in a simulation.
// Of each pair the first goes from the folder, and the other from one in it.
const links = "\n\n[a](0/more-0.md) [a](../0/more-0.md) [b](1/name.md#code) [b](../1/name.md#code) [c](1/more-1.md) [c](../1/more-1.md) " +
	"[d](a.md#nothing) [d](../a.md#top) [e](0/name.md#more) [e](../0/name.md#more) [f](0/more-6.md#more) [f](../0/more-6.md#more)\n\n" +
	"[gone](none.md) [web](https://example.com/a) [bad](javascript:a) [top](#top) [script](run.sh) [more](#more) [nothing](#nothing)\n\n"

func simulate(t *testing.T, seed int, open []string) {
	r := rand.New(rand.NewPCG(uint64(seed), 1)) //nolint:gosec // it is to be the same each time
	s := &sim{r: r, of: map[*document]*memory{}}
	// Drawn here, as what goes on in the background would draw them in any order
	some := func() func() time.Duration {
		d := time.Duration(r.IntN(200)) * time.Millisecond
		return func() time.Duration { return d }
	}
	lag, find, read, layout, list := some(), some(), some(), some(), some()
	if r.IntN(3) == 0 { // the file changes again before there are rows
		layout = func() time.Duration { return 2 * time.Second }
	}
	shows := []tea.ImageProtocol{tea.ImageProtocolKitty, tea.ImageProtocolKitty, tea.ImageProtocolSixel, tea.ImageProtocolHalfBlocks, tea.ImageProtocolAuto}[r.IntN(5)]
	kept := newMemory(t)
	begin(t, 40+r.IntN(100), 5+r.IntN(40), open[0], func(x setup) {
		kept.keeps(x)
		x.options.Sources[0].Dir = "/k"
		switch seed % 4 {
		case 0:
			fromSource(x)
		case 1:
			afterUpdate(x)
		case 2:
			out(x)
		}
		for i, src := range open[1:] {
			beside(fmt.Sprintf("/k/%d/%s.md", i%2, strings.Repeat("name", 1+i/2)), src)(x)
		}
		var more []string
		for i := range seed % 3 * 9 {
			more = append(more, fmt.Sprintf("%d/more-%d.md", i%2, i), []string{"# More\n\n" + open[0], "Words\n" + links, ""}[i%3])
		}
		among(more...)(x)
		calls(x)
		x.world.folder.wait = list
		for _, d := range x.world.folder.files {
			d.wait = read
		}
		x.world.lag, x.world.colors.wait, x.world.layout = lag, find, layout
		for _, d := range x.world.disks {
			d.wait = read
		}
		x.world.shows.Protocol, x.world.easel.draw = shows, drawAny
		trying(t, x.options.Live, "search.migemo_dict", "/dict")
		x.options.Romaji = func(context.Context, string) (*migemo.Dict, error) {
			time.Sleep(read())
			return migemo.Parse(kana)
		}
	}, func(x *world) {
		s.world, s.all = x, steps
		x.hushes = func() time.Duration { return time.Duration(s.hush.Load()) }
		x.m.actions[keymap.Quit] = func(*model) tea.Cmd { return nil } // the list of commands has it
		if seed%2 == 0 {
			x.m.spare = 0
		}
		s.follow()
		defer func() {
			if x.t.Failed() {
				x.t.Logf("seed %d:\n%s\n%s", seed, strings.Join(s.did[max(len(s.did)-25, 0):], "\n"), x.screen())
			}
		}()
		was := x.m.doc()
		x.each = func(msg tea.Msg) {
			if _, ok := msg.(askedMsg); ok && len(x.m.asked.wait) > 0 && x.m.doc() != was {
				x.t.Fatal("one that waits is on the screen")
			}
			was = x.m.doc()
			s.follow()
			checkScreen(x)
			for _, c := range tabChecks {
				if wrong := c.is(s); wrong != "" {
					x.t.Fatalf("%s: %s", c.name, wrong)
				}
			}
			if d := x.m.doc(); d.rows == nil || d.coming {
				if d.rows != nil && s.doc != nil && d.doc.Seed() == s.doc.Seed() { // one can go back meanwhile
					s.folds = foldsOf(d)
				}
				return
			}
			for _, c := range checks {
				if wrong := c.is(s); wrong != "" {
					x.t.Fatalf("%s: %s", c.name, wrong)
				}
			}
		}
		steps := slices.Clone(steps)
		total := 0
		for i := range steps {
			if n := steps[i].name; seed%3 == 1 && (n == "follow" || n == "back and forward" || n == "there and back") { // one does little else
				steps[i].weight *= 8
			}
			total += steps[i].weight
		}
		for range 150 {
			n := r.IntN(total)
			i := slices.IndexFunc(steps, func(st step) bool { n -= st.weight; return n < 0 })
			st := steps[i]
			s.look(st.scrolls)
			s.leads = !slices.Contains(besidePanel, st.name)
			s.did = append(s.did, st.name)
			if did := st.do(s); did != "" {
				s.did[len(s.did)-1] += ": " + did
			}
			if x.quit {
				x.t.Fatal("it quit")
			}
		}
		// In the end the screen is that of the state, however it came about
		x.settle() // an editor can take longer than a pass
		x.pass(time.Minute)
		if x.m.inEditor() || x.m.editing.stale {
			x.t.Fatal("the editor is still there")
		}
		if d, is := x.m.doc(), s.file.look(); is.Err != nil && d.err != is.Err && d.doc != nil { //nolint:errorlint // it is the very one
			x.t.Errorf("the file has %v, and the document %v", is.Err, d.err)
		}
		for _, d := range x.folder.files {
			d.back()
		}
		x.keys("esc", "esc", "esc") // out of a question, and of the lists
		x.pass(5 * time.Second)
		if x.m.news.claiming || len(x.rel.kept.right) != 0 {
			x.t.Error("the right to tell of a release is kept")
		}
		if x.m.over != nil || x.m.aside != nil || x.m.saving != nil {
			x.t.Fatal("the list, the sample or a save stays")
		}
		tried := x.m.live.Unsaved()
		for _, d := range config.All() {
			if v := d.Get(x.m.settings); v != d.Get(x.conf.is.Settings) && !slices.Contains(tried, config.Change{Name: d.Name, Value: v}) {
				x.t.Errorf("%s is %v, and neither tried nor that of the file", d.Name, v)
			}
		}
		x.m.tree.focus = false
		x.send(tea.MouseReleaseMsg{Button: tea.MouseLeft})
		x.pass(5 * time.Second)
		if waits, _ := x.caller.counts(); waits != 0 {
			x.t.Errorf("%d that were asked for are not open", waits)
		}
		for _, d := range x.m.docs {
			if !x.m.isUnread(d) {
				continue
			}
			is, marked := s.of[d].file.look(), x.m.marked(d)
			if !d.unread.known || marked == is.Same(d.unread.first) || marked && d.unread.first.Err == nil && is.Same(s.of[d].first) {
				x.t.Errorf("%s was not seen, and is marked: %v, with %v and at first %+v", d.src.Path, marked, is, d.unread)
			}
		}
		for range x.m.docs {
			x.pass(time.Minute)
			if d := x.m.doc(); d.coming || d.doc.Source() != s.file.says() || d.err != nil || d.unsure {
				x.t.Fatalf("the screen is not that of the file, with %v; it is coming: %v, and not sure: %v", d.err, d.coming, d.unsure)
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
			for _, w := range x.easel.wanted() {
				if s := x.easel.Get(w.Request); s.Old || !s.Failed && s.Size == (image.Point{}) {
					x.t.Errorf("not drawn: %+v", w.Request)
				}
			}
			if s := x.screen(); shows != tea.ImageProtocolAuto && strings.Contains(s, "Drawing…") {
				x.t.Errorf("a picture is there and not shown:\n%s", s)
			}
			if want := s.anew(); x.styles() != want {
				x.t.Errorf("drawn anew the screen is\n%s", want)
			}
			s.did = append(s.did, "the next in the end")
			x.keys("tab")
		}
		s.again()
	})
}

// again ends the program and starts it once more, which is to go on at the same
// place.
func (s *sim) again() {
	x, d := s.world, s.m.shown
	if d.rows == nil {
		x.pass(time.Minute)
	}
	if !d.learned || d.before != nil {
		return // it is empty, and what is known of it waits for its text
	}
	x.each = nil
	sources := []Source{d.src}
	for _, o := range s.m.docs {
		if o != d {
			sources = append(sources, o.src)
		}
	}
	sources[0].Heading = ""
	at, below := d.rows.PlaceAt(d.top)
	end := d.top == d.maxTop(x.m)
	if err := x.m.finishKeeping(); err != nil {
		x.t.Error(err)
	}
	if s.cell.X > 0 {
		x.shows.CellWidth, x.shows.CellHeight = s.cell.X, s.cell.Y
	}
	x.restart(sources)
	x.pass(time.Minute)
	is := x.m.shown
	p, n := is.rows.PlaceAt(is.top)
	if p.Part+at.Part > 0 { // a picture that is read once more has another size here
		p, n, at, below = doc.Place{Key: p.Key}, 0, doc.Place{Key: at.Key}, 0
	}
	if end && is.top == is.maxTop(x.m) { // and it has another height then
		p, n = at, below
	}
	if p != at || n != below {
		x.t.Errorf("opened again it is at %+v and %d, and was at %+v and %d", p, n, at, below)
	}
	if was, now := d.rows.State().Folds, is.rows.State().Folds; !maps.Equal(was, now) {
		x.t.Errorf("opened again there is folded %v, and was %v", now, was)
	}
	marks := func(d *document) []bookmark {
		out := slices.Clone(d.marks)
		for i := range out {
			out[i].mine = false
		}
		slices.SortFunc(out, func(a, b bookmark) int { return strings.Compare(a.id, b.id) })
		return out
	}
	if was, now := marks(d), marks(is); !slices.Equal(was, now) {
		x.t.Errorf("opened again the bookmarks are %v, and were %v", now, was)
	}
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
		s.reading, s.held = s.off >= 0 && !atSummary(d) && d.top >= d.rows.First() && d.top != d.maxTop(s.m), nil
	case s.held == nil:
		s.held = d.held
	case s.held != d.held:
		// Something was pressed on another screen than that of the place: it was
		// folded away, or the document had ended
		s.reading = false
	}
}
