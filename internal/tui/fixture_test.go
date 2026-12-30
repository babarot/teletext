package tui

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

var update = flag.Bool("update", false, "write the expected screens again")

// world runs a model as Bubble Tea does, with a terminal that answers, in the
// bubble of synctest: its time passes only when the test lets it.
type world struct {
	restart func(sources []Source) // ends the program, and starts it with these
	t       *testing.T
	m       *model
	msgs    chan tea.Msg
	quit    bool
	view    tea.View              // the last one
	views   int                   // how many there were
	filter  func(tea.Msg) tea.Msg // or nil
	log     strings.Builder

	// What the terminal answers when it is asked for its colors, and after how
	// long. Without a background it does not answer.
	back, fore color.Color
	sixteen    [16]string
	wearing    sync.Mutex   // for the three
	listens    atomic.Bool  // whether it was asked to tell when its colors change
	asked      atomic.Int32 // how often it was asked for its background
	lag        func() time.Duration
	// layout is how long it takes until rows are there.
	layout func() time.Duration

	// shows is what the terminal says of images when it is asked. It does not
	// answer while the protocol is unset.
	shows tea.ImageSupportMsg
	easel *easel
	wall  *wall
	size  image.Point // that the last screen was drawn for, or none

	// deaf is a terminal that answers no question about its modes, and else it
	// answers after hushes.
	deaf    bool
	hushes  func() time.Duration
	noisy   atomic.Bool // whether it sends keys for the mouse and the focus
	editor  *fakeEditor
	browser *browser

	folder *folder // the files that are not open, or nil
	disk   *disk   // where the document is
	disks  []*disk // of all documents, that one the first
	conf   *configFile
	colors *finder
	rel    *releases
	caller *caller // another process, or nil

	// each is called after every message.
	each func(tea.Msg)
}

// setup is what a test changes of the world before it begins.
type setup struct {
	world   *world
	options *Options
}

// disk is a file that anyone can write to.
type disk struct {
	mu  sync.Mutex
	src string
	is  files.Found
	// torn has the next read find a version that is not whole.
	torn   bool
	closed error // no read can open it, though it is there
	reads  int
	tries  int // with those that could not open it
	looks  int
	wait   func() time.Duration // before each read
	hung   time.Time            // until when it tells nothing
	lag    time.Duration        // before each look
	busy   bool                 // it is written all the time
}

func newDisk(src string) *disk {
	return &disk{src: src, is: files.Found{Stamp: files.Stamp{Time: 1}}, wait: at0}
}

func (d *disk) look() files.Found {
	d.mu.Lock()
	hung := max(time.Until(d.hung), d.lag)
	d.mu.Unlock()
	time.Sleep(hung)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.looks++
	if d.busy {
		d.is.Stamp.Time++
	}
	return d.is
}

func (d *disk) read(ctx context.Context) (string, files.Stamp, error) {
	d.mu.Lock()
	wait := d.wait
	d.mu.Unlock()
	select {
	case <-time.After(wait()):
	case <-ctx.Done():
		return "", files.Stamp{}, ctx.Err()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tries++
	if d.closed != nil {
		return "", files.Stamp{}, d.closed
	}
	d.reads++
	if d.torn {
		d.torn = false
		return d.src[:len(d.src)/2], files.Stamp{}, nil
	}
	if d.is.Err != nil {
		return "", files.Stamp{}, d.is.Err
	}
	return d.src, d.is.Stamp, nil
}

// write has the file say src, also when it was gone.
func (d *disk) write(src string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.src, d.is = src, files.Found{Stamp: files.Stamp{Time: d.is.Stamp.Time + 1}}
}

// lose has the file be gone, or not to be read for another reason.
func (d *disk) lose(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.is.Err = err
}

// waits has each read take a while.
func (d *disk) waits(t time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.wait = func() time.Duration { return t }
}

// hangs has the disk not answer for a while.
func (d *disk) hangs(t time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.hung = time.Now().Add(t)
}

// writing has the file be written all the time, or no more.
func (d *disk) writing(is bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.busy = is
}

// back has the file that was lost be there again as it was.
func (d *disk) back() { d.lose(nil) }

func (d *disk) says() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.src
}

// finder finds the syntax of code: every "func" and "return" is a keyword, and
// the lines of a diff are told apart.
type finder struct {
	wait  func() time.Duration
	asked atomic.Int32 // by several documents at once
}

func (f *finder) Code(ctx context.Context, info, src string) (highlight.Code, error) {
	f.asked.Add(1)
	select {
	case <-time.After(f.wait()):
	case <-ctx.Done():
		return highlight.Code{}, ctx.Err()
	}
	var c highlight.Code
	for l := range strings.SplitSeq(src, "\n") {
		var spans []highlight.Span
		for _, w := range []string{"func", "return"} {
			if at := strings.Index(l, w); at >= 0 && (len(spans) == 0 || at >= spans[0].End) {
				spans = append(spans, highlight.Span{Start: at, End: at + len(w), Kind: highlight.Keyword})
			}
		}
		c.Lines = append(c.Lines, spans)
		mark := highlight.Same
		if info == "diff" && l != "" {
			mark = map[byte]highlight.Mark{'+': highlight.Added, '-': highlight.Removed}[l[0]]
		}
		c.Marks = append(c.Marks, mark)
	}
	return c, nil
}

// configFile is a config file that others write to and that settings are saved in.
type configFile struct {
	news chan config.File

	mu    sync.Mutex
	is    config.File
	wait  func() time.Duration // before each save
	fails error                // of a save
	saves int
	clip  string // what was copied last

	makes  int   // how often one was to be there for an editor
	unmade error // why none is
	// making and reading are how long the two take. They are set before.
	making, reading time.Duration
}

func newConfigFile() *configFile {
	return &configFile{news: make(chan config.File, 1), is: config.File{Settings: config.Default()}, wait: at0}
}

func (c *configFile) Next(ctx context.Context) (config.File, error) {
	select {
	case f := <-c.news:
		return f, nil
	case <-ctx.Done():
		return config.File{}, context.Cause(ctx)
	}
}

func (c *configFile) Save(_ context.Context, changes []config.Change) (config.File, error) {
	c.mu.Lock()
	wait := c.wait
	c.saves++
	c.mu.Unlock()
	time.Sleep(wait())
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fails != nil {
		return config.File{}, c.fails
	}
	for _, ch := range changes {
		d, _ := config.Find(ch.Name)
		if err := d.Set(&c.is.Settings, ch.Value); err != nil {
			return config.File{}, err
		}
	}
	c.is.Reading++
	return c.is, nil
}

// write has the file say src. Whoever waits is told, unless there is news that
// nobody took yet.
func (c *configFile) write(src string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.news) > 0 {
		return false
	}
	c.turn(src)
	c.news <- c.is
	return true
}

// writeUnseen is write, too short before to be looked at yet.
func (c *configFile) writeUnseen(src string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.turn(src)
}

func (c *configFile) turn(src string) {
	n := c.is.Reading + 1
	c.is = config.Parse([]byte(src))
	c.is.Reading = n
}

func (c *configFile) Path() string { return "/c/config.toml" }

func (c *configFile) Make() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.makes++
	c.mu.Unlock()
	time.Sleep(c.making)
	c.mu.Lock()
	return c.unmade
}

func (c *configFile) Read() config.File {
	time.Sleep(c.reading)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.is
}

func (c *configFile) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fails = err
}

func (c *configFile) waits(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wait = func() time.Duration { return d }
}

func (c *configFile) saved() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saves
}

// requested finds the question what a mode is.
var requested = regexp.MustCompile(`\x1b\[\?(\d+)\$p`)

func at0() time.Duration { return 0 }

// fakeEditor is the editor of the user. It writes to the disk of the test.
type fakeEditor struct {
	x      *world
	opened []string // path:line
	calls  atomic.Int32
	ready  func() time.Duration
	wrong  error // it cannot be opened
	window bool
	do     func() // what is done in it
	ends   error
}

func (e *fakeEditor) Open(_ context.Context, path string, line int) (Opening, error) {
	e.calls.Add(1)
	time.Sleep(e.ready())
	if e.wrong != nil {
		return Opening{}, e.wrong
	}
	e.opened = append(e.opened, fmt.Sprint(path, ":", line))
	if e.window {
		return Opening{Window: func(context.Context) error { e.do(); return e.ends }}, nil
	}
	return Opening{Terminal: e}, nil
}

func (e *fakeEditor) SetStdin(io.Reader)  {}
func (e *fakeEditor) SetStdout(io.Writer) {}
func (e *fakeEditor) SetStderr(io.Writer) {}

// Run has the terminal, which has to be quiet and empty.
func (e *fakeEditor) Run() error {
	x := e.x
	if x.listens.Load() || x.noisy.Load() {
		x.t.Error("the editor gets what the terminal sends by itself")
	}
	if _, _, n := x.wall.counts(); n != 0 || len(x.view.Images) != 0 {
		x.t.Errorf("%d and %d images are left on the screen of the editor", n, len(x.view.Images))
	}
	e.do()
	x.noisy.Store(true) // as Bubble Tea has it afterwards
	return e.ends
}

// browser is what addresses are opened in.
type browser struct {
	mu     sync.Mutex
	opened []string
	wrong  error
	slow   time.Duration
}

func (b *browser) open(_ context.Context, url string) error {
	time.Sleep(b.slow)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, url)
	return b.wrong
}

// All tests of this package run beside each other, as the time in them is not that
// of a clock. One that measures a real time, or changes what the whole process has,
// such as a variable of its environment, may not.

// in runs f with a document on a screen of w by h. It is on the screen already
// when f begins.
func in(t *testing.T, w, h int, src string, change func(setup), f func(w *world)) {
	t.Helper()
	begin(t, w, h, src, change, func(x *world) {
		x.settle()
		f(x)
	})
}

// begin is in, at the moment that the program starts.
func begin(t *testing.T, w, h int, src string, change func(setup), f func(w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		x := &world{t: t, msgs: make(chan tea.Msg, 10_000), lag: at0, layout: at0, conf: newConfigFile(), disk: newDisk(src),
			shows: tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20}, easel: newEasel(), wall: newWall(t),
			back: color.RGBA{0x1d, 0x1f, 0x21, 0xff}, fore: color.RGBA{0xc5, 0xc8, 0xc6, 0xff}, colors: &finder{wait: at0}, hushes: at0}
		x.noisy.Store(true)
		x.editor = &fakeEditor{x: x, ready: at0, do: func() {}}
		x.browser = &browser{}
		o := Options{
			OpenURL: x.browser.open,
			Sources: []Source{{Path: "/k/a.md", File: "/k/a.md", Name: text.Name("a.md"), Dir: "/docs", Read: x.disk.read, Look: x.disk.look}},
			Live:    config.NewLive(config.Default()),
			Config:  x.conf,
			Colors:  x.colors,
			Pictures: func(changed func(render.Request)) Pictures {
				x.easel.changed = changed
				return x.easel
			},
			Editor:  x.editor,
			Version: "v0.2.0",
			Out:     direct{x},
			Log:     slog.New(slog.NewJSONHandler(&x.log, nil)),
		}
		x.rel = newReleases(t)
		o.Releases, o.UpdateHint = x.rel, func() text.Line { return text.Const("update with Nix") }
		x.disks = []*disk{x.disk}
		// Most tests are of one document, and need no row that says so
		trying(t, o.Live, "tabs.show", "auto")
		if change != nil {
			change(setup{x, &o})
		}
		m, err := newModel(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		x.m = m
		x.restart = func(sources []Source) {
			x.leaves()
			end()
			time.Sleep(time.Minute) // what still goes on has to end
			for len(x.msgs) > 0 {
				<-x.msgs
			}
			o.Sources = sources
			ctx, end = context.WithCancel(t.Context())
			if x.m, err = newModel(ctx, o); err != nil {
				t.Fatal(err)
			}
			x.do(x.m.Init())
			x.msgs <- tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset}
			x.send(tea.WindowSizeMsg{Width: m.w, Height: m.h})
		}
		// All that was started has to end within the bubble, the timers too
		defer time.Sleep(time.Minute)
		defer func() { x.leaves(); end() }()
		x.do(m.Init())
		if !x.deaf {
			x.msgs <- tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset}
		}
		x.send(tea.WindowSizeMsg{Width: w, Height: h})
		f(x)
	})
}

// do runs a command in the background, and those it gives.
func (x *world) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() { x.took(cmd()) }()
}

func (x *world) took(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
		return
	case tea.RawMsg:
		raw := fmt.Sprint(msg.Msg)
		for mode, is := range map[string]*atomic.Bool{"2031": &x.listens, "1004": &x.noisy} {
			if strings.Contains(raw, "\x1b[?"+mode+"h") {
				is.Store(true)
			}
			if strings.Contains(raw, "\x1b[?"+mode+"l") {
				is.Store(false)
			}
		}
		if m := requested.FindStringSubmatch(raw); m != nil && !x.deaf {
			time.Sleep(x.hushes())
			n, err := strconv.Atoi(m[1])
			if err != nil {
				x.t.Error(err)
			}
			x.msgs <- tea.ModeReportMsg{Mode: ansi.DECMode(n), Value: ansi.ModeReset}
		}
		for i, c := range x.worn().sixteen {
			if c != "" && strings.Contains(fmt.Sprint(msg.Msg), fmt.Sprintf("\x1b]4;%d;?\x07", i)) {
				x.msgs <- uv.UnknownOscEvent(fmt.Sprintf("\x1b]4;%d;%s\x1b\\", i, c))
			}
		}
		return
	case tea.BatchMsg:
		for _, c := range msg {
			x.do(c)
		}
		return
	}
	v := reflect.ValueOf(msg)
	switch v.Type() {
	case reflect.TypeOf(tea.SetClipboard("")()):
		x.conf.mu.Lock()
		x.conf.clip = v.String()
		x.conf.mu.Unlock()
	case reflect.TypeOf(tea.RequestBackgroundColor()):
		x.asked.Add(1)
		if is := x.worn().back; is != nil {
			time.Sleep(x.lag())
			x.msgs <- tea.BackgroundColorMsg{Color: is}
		}
	case reflect.TypeOf(tea.RequestForegroundColor()):
		if is := x.worn(); is.back != nil {
			x.msgs <- tea.ForegroundColorMsg{Color: is.fore}
		}
	case reflect.TypeOf(tea.RequestImageSupport()):
		if x.shows.Protocol != tea.ImageProtocolAuto {
			x.msgs <- x.shows
		}
	case reflect.TypeOf(tea.Sequence(tea.Quit, tea.Quit)()):
		for i := range v.Len() {
			if c, ok := reflect.TypeAssert[tea.Cmd](v.Index(i)); ok && c != nil {
				x.took(c())
			}
		}
	case reflect.TypeFor[laidMsg]():
		time.Sleep(x.layout())
		x.msgs <- msg
	default:
		x.msgs <- msg
	}
}

// direct is the terminal for what is written past Bubble Tea.
type direct struct{ x *world }

func (a direct) Write(b []byte) (int, error) {
	raw := string(b)
	if strings.Contains(raw, "\x1b_G") || strings.Contains(raw, "\x1b[?1049") || strings.Contains(raw, "\x1b[2J") {
		_, _ = a.x.wall.Write(b)
		return len(b), nil
	}
	go func() { // it takes its time to answer
		a.x.took(tea.RawMsg{Msg: raw})
		if strings.Contains(raw, ansi.RequestForegroundColor) {
			a.x.took(tea.RequestForegroundColor())
		}
		if strings.Contains(raw, ansi.RequestBackgroundColor) {
			a.x.took(tea.RequestBackgroundColor())
		}
	}()
	return len(b), nil
}

// send gives the model a message.
func (x *world) send(msg tea.Msg) {
	if _, ok := msg.(tea.QuitMsg); ok {
		x.quit = true
		return
	}
	if x.filter != nil && msg != nil {
		if msg = x.filter(msg); msg == nil {
			return
		}
	}
	if _, ok := msg.(tea.BatchMsg); ok { // Bubble Tea runs it, and draws nothing
		x.took(msg)
		return
	}
	exec := fmt.Sprintf("%T", msg) == "tea.execMsg"
	if exec { // Bubble Tea does nothing else meanwhile
		x.leaves()
		if err := x.m.editing.run.Run(); err != nil {
			x.t.Errorf("Bubble Tea is told of %v", err)
		}
	}
	_, cmd := x.m.Update(msg)
	x.do(cmd)
	x.view = x.m.View() // as Bubble Tea does after each
	x.writes()
	x.views++
	if exec {
		x.msgs <- lentMsg{}
	}
	if x.each != nil {
		x.each(msg)
	}
}

// writes gives the terminal what Bubble Tea does with a screen, as far as images care.
func (x *world) writes() {
	was := x.size
	if x.size = image.Pt(x.m.w, x.m.h); x.size == was {
		return
	}
	raw := ansi.EraseEntireScreen
	if was == (image.Point{}) {
		raw = ansi.SetModeAltScreenSaveCursor + raw
	}
	_, _ = x.m.out.Write([]byte(raw))
}

// leaves gives the terminal away.
func (x *world) leaves() {
	if x.size != (image.Point{}) {
		x.size = image.Point{}
		_, _ = x.m.out.Write([]byte(ansi.ResetModeAltScreenSaveCursor))
	}
}

// hurries has what the user does go the way that it goes in the program, where not
// each of it has a screen of its own.
func (x *world) hurries() {
	x.m.rush.send = func(msg tea.Msg) { x.msgs <- msg }
	x.filter = func(msg tea.Msg) tea.Msg { return x.m.rush.filter(x.m, msg) }
}

// settle has all that needs no time happen.
func (x *world) settle() {
	for {
		synctest.Wait()
		select {
		case msg := <-x.msgs:
			x.send(msg)
		default:
			return
		}
	}
}

// pass lets time pass, and what happens in it happen in its order.
func (x *world) pass(d time.Duration) {
	over := time.After(d)
	for {
		x.settle()
		select {
		case msg := <-x.msgs:
			x.send(msg)
		case <-over:
			x.settle()
			return
		}
	}
}

// keyNamed is a key by its name in the settings.
func keyNamed(name string) tea.Key {
	special := map[string]tea.Key{
		"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
		"space": {Code: tea.KeySpace, Text: " "}, "pgdown": {Code: tea.KeyPgDown}, "pgup": {Code: tea.KeyPgUp},
		"home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "esc": {Code: tea.KeyEscape},
		"enter": {Code: tea.KeyEnter}, "backspace": {Code: tea.KeyBackspace},
		"ctrl+u": {Code: 'u', Mod: tea.ModCtrl}, "ctrl+n": {Code: 'n', Mod: tea.ModCtrl}, "ctrl+p": {Code: 'p', Mod: tea.ModCtrl},
		"ctrl+o": {Code: 'o', Mod: tea.ModCtrl}, "ctrl+x": {Code: 'x', Mod: tea.ModCtrl},
		"ctrl+enter": {Code: tea.KeyEnter, Mod: tea.ModCtrl},
		"tab":        {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
	}
	if k, ok := special[name]; ok {
		return k
	}
	return tea.Key{Code: []rune(name)[0], Text: name}
}

// keys presses keys, by their names in the settings.
func (x *world) keys(names ...string) {
	x.t.Helper()
	for _, n := range names {
		k := keyNamed(n)
		if got := tea.KeyPressMsg(k).String(); got != n {
			x.t.Fatalf("the key %q is called %q", n, got)
		}
		x.send(tea.KeyPressMsg(k))
		x.settle()
	}
}

// ground are the colors of a terminal.
type ground struct {
	dark       bool
	back, fore color.Color
	sixteen    [16]string
}

var (
	night = ground{dark: true, back: color.RGBA{0x1d, 0x1f, 0x21, 0xff}, fore: color.RGBA{0xc5, 0xc8, 0xc6, 0xff},
		sixteen: [16]string{1: "rgb:cc/66/66", 2: "rgb:b5/bd/68", 3: "rgb:f0/c6/74", 4: "rgb:81/a2/be", 5: "rgb:b2/94/bb", 6: "rgb:8a/be/b7", 8: "rgb:96/98/96"}}
	day = ground{back: color.RGBA{0xff, 0xff, 0xff, 0xff}, fore: color.RGBA{0x24, 0x29, 0x2f, 0xff},
		sixteen: [16]string{1: "rgb:cf/22/2e", 2: "rgb:11/63/29", 3: "rgb:4d/2d/00", 4: "rgb:09/69/da", 5: "rgb:82/50/df", 6: "rgb:1b/7c/83"}} // and it does not tell of 8
)

// wears has the terminal have other colors, and tell nobody.
func (x *world) wears(g ground) {
	x.wearing.Lock()
	defer x.wearing.Unlock()
	x.back, x.fore, x.sixteen = g.back, g.fore, g.sixteen
}

// worn are the colors that it has now.
func (x *world) worn() ground {
	x.wearing.Lock()
	defer x.wearing.Unlock()
	return ground{back: x.back, fore: x.fore, sixteen: x.sixteen}
}

// tells has the terminal say that it is dark or light now, if it was asked to.
func (x *world) tells(dark bool) {
	if !x.listens.Load() {
		return
	}
	if dark {
		x.send(uv.DarkColorSchemeEvent{})
	} else {
		x.send(uv.LightColorSchemeEvent{})
	}
}

// styles is the screen as the terminal takes it.
func (x *world) styles() string {
	var b strings.Builder
	for _, l := range x.m.screen().Lines {
		b.WriteString(l.String() + "\n")
	}
	return b.String()
}

func (x *world) resize(w, h int) {
	x.send(tea.WindowSizeMsg{Width: w, Height: h})
	x.settle()
}

func (x *world) wheel(b tea.MouseButton, mod tea.KeyMod) {
	x.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: b, Mod: mod})
	x.settle()
}

func (x *world) click(col, row int) {
	x.send(tea.MouseClickMsg{X: col, Y: row, Button: tea.MouseLeft})
	x.send(tea.MouseReleaseMsg{X: col, Y: row, Button: tea.MouseLeft})
	x.settle()
}

// clickOn presses the first place where s is on the screen.
func (x *world) clickOn(s string) {
	x.t.Helper()
	for y, l := range x.lines() {
		if before, _, ok := strings.Cut(l, s); ok {
			x.click(x.m.pen.Width(text.Code(before)), y)
			return
		}
	}
	x.t.Fatalf("no %q on the screen:\n%s", s, x.screen())
}

// sets has the config file say what src does.
func (x *world) sets(src string) {
	x.t.Helper()
	if !x.conf.write(src) {
		x.t.Fatal("nobody follows the config file")
	}
	x.settle()
}

func (x *world) lines() []string {
	var out []string
	for _, l := range x.m.screen().Lines {
		out = append(out, l.Plain())
	}
	return out
}

// tabRow is the first line from the tabs on.
func (x *world) tabRow() string {
	l := x.lines()[0]
	if _, tabs, ok := strings.Cut(l, "≡   Files "); ok {
		return strings.TrimLeft(tabs, "0123456789")[2:]
	}
	return l
}

// screen is what is seen, without the blanks at the end of the lines.
func (x *world) screen() string {
	var b strings.Builder
	for _, l := range x.lines() {
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}
	return b.String()
}

func (x *world) has(want ...string) {
	x.t.Helper()
	for _, s := range want {
		if !strings.Contains(x.screen(), s) {
			x.t.Errorf("no %q on the screen:\n%s", s, x.screen())
		}
	}
}

func (x *world) hasNot(dont ...string) {
	x.t.Helper()
	for _, s := range dont {
		if strings.Contains(x.screen(), s) {
			x.t.Errorf("%q is on the screen:\n%s", s, x.screen())
		}
	}
}

// trying has a setting be tried from the start.
func trying(t testing.TB, l *config.Live, name string, v any) {
	t.Helper()
	d, ok := config.Find(name)
	if !ok {
		t.Fatalf("no setting %s", name)
	}
	if err := l.Try(d, v); err != nil {
		t.Fatal(err)
	}
}

// with has settings be tried from the start: a name, a value and so on.
func with(t testing.TB, pairs ...any) func(setup) {
	return func(s setup) {
		for i := 0; i < len(pairs); i += 2 {
			trying(t, s.options.Live, pairs[i].(string), pairs[i+1]) //nolint:errcheck // a test says it rightly
		}
	}
}

// all does several of these.
func all(changes ...func(setup)) func(setup) {
	return func(s setup) {
		for _, c := range changes {
			c(s)
		}
	}
}

// shown has the row of tabs be there also for one.
func shown(s setup) { trying(s.world.t, s.options.Live, "tabs.show", "always") }

// beside has more files be open: a path, what is in it, and so on.
func beside(pairs ...string) func(setup) {
	return func(s setup) {
		for i := 0; i < len(pairs); i += 2 {
			d := newDisk(pairs[i+1])
			s.world.disks = append(s.world.disks, d)
			s.options.Sources = append(s.options.Sources, Source{
				Path: pairs[i], File: pairs[i], Name: text.Name(filepath.Base(pairs[i])), Dir: filepath.Dir(pairs[i]), Read: d.read, Look: d.look,
			})
		}
	}
}

// once is for what has no other version.
func once(src string) func(context.Context) (string, files.Stamp, error) {
	return func(context.Context) (string, files.Stamp, error) { return src, files.Stamp{}, nil }
}

func sample(t testing.TB, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const (
	walkthrough = "../doc/testdata/walkthrough.md"
	blocks      = "../layout/testdata/blocks.md"
)

// popup opens one, with something in it.
func (x *world) popup(k popupKind) {
	if d := x.m.doc(); k == bookmarksPopup && len(d.marks) == 0 {
		var holds []*doc.Block
		for b := range d.full().All() {
			if b.Holds() {
				holds = append(holds, b)
			}
		}
		for i := range 12 {
			d.marks = append(d.marks, bookmark{id: fmt.Sprint(i), made: int64(i), at: doc.Place{Key: holds[i%len(holds)].Key}, mine: true})
		}
	}
	x.do(x.m.openPopup(k))
	x.send(nil)
	x.pass(time.Second)
}

// slowly counts how often something is read, and has that take a while.
func slowly(read func(context.Context) (string, files.Stamp, error), wait time.Duration, n *int) func(context.Context) (string, files.Stamp, error) {
	return func(ctx context.Context) (string, files.Stamp, error) {
		*n++
		time.Sleep(wait)
		return read(ctx)
	}
}
