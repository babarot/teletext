package tui

import (
	"context"
	"log/slog"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keyhelp"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

// patience is how long nothing is said about something that takes time. Most of
// it is over sooner, and would only flicker.
const patience = 200 * time.Millisecond

// model is the whole screen. Each kind of message is taken in by the file that
// it is about; here they are only told apart.
type model struct {
	ctx      context.Context
	quits    bool // it is about to end
	rush     rush
	log      *slog.Logger
	config   Follower
	colors   Highlighter
	live     *config.Live
	settings config.Settings // those of live
	// problems are the mistakes in the config file, as of a reading of it.
	problems []config.Problem
	reading  int
	saving   *saving // or nil
	rereads  int     // how often the config file is being read after an editor
	refused  error   // why they cannot be saved, until that was read
	actions  map[keymap.Action]func(*model) tea.Cmd

	terminal terminal
	theme    theme.Theme
	pen      draw.Pen

	w, h   int
	docs   []*document // in the order of their tabs
	shown  *document   // the one of docs whose tab is chosen
	up     bool        // there was a document on the screen, or why there is none
	rounds *rounds
	leaves int // how often a document went to the back
	spare  int // mostAway
	loose  int // the bytes that were let go of, until they are given back
	// sample is there while the panel of the settings is, once it was asked for.
	// aside is what is on the screen in the place of shown: the sample, or nil.
	sample, aside *document
	kept          *kept // the text that stays there until that of shown has come
	tabs          tabs
	lost          lost

	pictures *pictures

	root  string
	disk  Disk
	shelf shelf
	tree  tree
	bulk  []*document // that were opened many at once
	over  *over       // the popup, or nil

	romaji   romaji
	search   *search // or nil
	version  text.Line
	keyFolds keyhelp.Folds // of the list of keys, also while it is closed

	news news

	asked asking

	message message
	keeping keeping
	book    book
	editing editing
	mark    mark
	press   press
	drag    dragging
	bar     bar

	out       *wire // the terminal, for what cannot wait for the renderer
	openURL   func(ctx context.Context, url string) error
	browsing  *job // an address is being opened
	following following
	places    int // how many were remembered
}

func newModel(ctx context.Context, o Options) (*model, error) {
	wrap := func(s string) string { return s }
	if uv.Environ(o.Env).Getenv("TMUX") != "" {
		wrap = ansi.TmuxPassthrough
	}
	out := newWire(o.Out, wrap)
	m := &model{
		ctx: ctx, log: o.Log, config: o.Config, colors: o.Colors,
		live: o.Live, settings: o.Live.Settings(), problems: o.Problems, actions: actions(), pictures: newPictures(out, o.Pictures),
		root: o.Root, disk: o.Disk, shelf: newShelf(), tree: newTree(), editing: editing{editor: o.Editor, gate: newGate()}, romaji: romaji{open: o.Romaji},
		version: text.Clean(o.Version).Line(), keyFolds: keyhelp.Folds{}, news: newNews(o), rounds: newRounds(), spare: mostAway,
		openURL: o.OpenURL, out: out, asked: asking{from: o.Requests}, keeping: keeping{keeper: newKeeper(o.State)},
		book: book{heads: map[string]headings{}, hung: map[string]bool{}, removed: map[string]bool{}},
	}
	if err := m.chooseTheme(); err != nil {
		return nil, err
	}
	m.relook()
	for _, s := range o.Sources {
		m.docs = append(m.docs, newDocument(s))
	}
	m.shown = m.docs[0]
	m.beginTabs()
	m.warn(aboutConfig, mistakes(o.Problems))
	return m, nil
}

// doc is the document on the screen.
func (m *model) doc() *document {
	if m.aside != nil {
		return m.aside
	}
	return m.shown
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(
		m.listen(),
		m.firstAsk(),
		m.follow(),
		tea.RequestImageSupport,
		m.awaitDrawn(true),
		m.awaitAsked(),
		m.doc().enter(m),
	)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer guard(m.log)
	began := time.Now()
	cmd := tea.Batch(m.takeBack(), m.take(msg), m.after())
	if len(m.asked.wait) > 0 && !m.engaged() { // what kept them went only then
		cmd = tea.Batch(cmd, m.after())
	}
	if _, ok := msg.(drawnMsg); ok {
		m.pictures.pace.update(began)
	}
	return m, cmd
}

// ready reports whether there is a document on the screen, or why there is none.
func (m *model) ready() bool {
	return !m.terminal.waits && (m.doc().rows != nil || m.doc().err != nil)
}

// after is called after everything that happens, and has the rest follow it. To
// call it again changes nothing.
func (m *model) after() tea.Cmd {
	sample := tea.Batch(m.setSample(), m.openAsked())
	m.arrive()
	m.takeAim()
	tabs := m.setTabs()
	asks := m.askNews()
	lists := m.setLists()
	m.askPictures()
	var first tea.Cmd
	if !m.up && m.ready() {
		m.up = true
		first = m.keeping.first.after(tidyAfter, m.tidy)
	}
	return tea.Batch(sample, first, tabs, asks, m.supplyPictures(), lists, m.goRound(), m.seek(), m.showLost(), m.showBar(), m.setDrag(), m.followNews(), m.doc().findSyntax(m), m.keepSoon(), m.lighten())
}

// take takes a message in.
func (m *model) take(msg tea.Msg) tea.Cmd {
	if m.deaf(msg) {
		return nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		var calms tea.Cmd
		if m.w > 0 && (msg.Width != m.w || msg.Height != m.h) {
			calms = m.pictures.supply.calms()
		}
		m.doc().keepPlace(m, func() { m.w, m.h = msg.Width, msg.Height })
		return tea.Batch(m.doc().layOut(m), m.rest(), calms)
	case tea.ModeReportMsg:
		return m.onMode(msg)
	case tea.BackgroundColorMsg, tea.ForegroundColorMsg, uv.UnknownOscEvent:
		return m.onColor(msg)
	case uv.DarkColorSchemeEvent:
		return m.onTurn(theme.Dark)
	case uv.LightColorSchemeEvent:
		return m.onTurn(theme.Light)
	case tea.BlurMsg:
		m.news.away = true
		m.haltDrag()
	case tea.FocusMsg:
		m.news.away = false
		// Its colors may have changed without a word, and the files too
		return tea.Batch(m.ask(), m.listAgain())
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg:
		return m.onMouse(msg)
	case tea.MouseWheelMsg:
		return m.onWheel(msg.Mouse())
	case tea.PasteMsg:
		if m.over != nil {
			m.over.box.Insert(msg.Content)
		} else if m.search != nil && m.search.typing {
			m.keySearch("", msg.Content)
		}
	case listedMsg:
		return m.onListed(msg)
	case headsMsg:
		return m.onHeads()
	case timeUpMsg:
		return onTimeUp(msg)
	case loadedMsg:
		return msg.of.onLoaded(m, msg)
	case foundMsg:
		return msg.of.onFound(m, msg)
	case roundMsg:
		m.onRound(msg)
	case nowMsg:
		return msg.of.onNow(m, msg)
	case laidMsg:
		return msg.of.onLaid(m, msg)
	case syntaxMsg:
		msg.of.onSyntax(msg)
	case tea.ImageSupportMsg:
		m.onImages(msg)
		return m.onTold()
	case drawnMsg:
		return m.onDrawn(msg)
	case suppliedMsg:
		m.onSupplied(msg)
	case pathMsg:
		return m.onPath(msg)
	case browsedMsg:
		return m.onBrowsed(msg)
	case recalledMsg:
		return msg.of.onRecalled(m, msg)
	case soughtMsg:
		m.onSought(msg)
	case romajiMsg:
		m.onRomaji(msg)
	case openingMsg:
		return m.onOpening(msg)
	case windowMsg:
		return m.onWindow(msg)
	case lentMsg:
		return m.onLent(msg)
	case configMsg:
		return tea.Batch(m.onConfig(msg.file), m.follow())
	case rereadMsg:
		return m.onReread(msg.file)
	case savedMsg:
		return m.onSaved(msg.of)
	case startedMsg:
		return m.onStarted(msg)
	case hourMsg:
		return m.onHour()
	case knownMsg:
		m.onKnown(msg)
	case claimedMsg:
		return m.onClaimed(msg)
	case notesMsg:
		m.news.notes, m.news.hasNotes = msg.notes, true
	case writtenMsg:
		return m.onWritten(msg)
	case markedMsg:
		return m.onMarked(msg)
	case aboveMsg:
		m.onAbove(msg)
	case answeredMsg:
		delete(m.book.hung, msg.path)
	case thereMsg:
		return m.onThere(msg)
	case tidiedMsg:
		m.onTidied(msg)
	case newerMsg:
		m.onNewer(msg)
	case askedMsg:
		return m.onAsked(msg)
	}
	return nil
}

// onMode takes in what the terminal answers of a mode: that it is quiet, or that
// it draws an emoji made of several as one. Bubble Tea measures that way from the
// same answers on.
func (m *model) onMode(msg tea.ModeReportMsg) tea.Cmd {
	m.terminal.reports = true
	if msg.Mode != ansi.ModeUnicodeCore {
		return m.hushed(msg.Mode)
	}
	switch msg.Value {
	case ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet:
		m.pen.Widths = ansi.GraphemeWidth
		return m.doc().layOut(m)
	}
	return nil
}

// writing reports whether something can be written now.
func (m *model) writing() bool {
	if m.over == nil {
		return m.search != nil && m.search.typing
	}
	return m.over.box.Writes(m.popupScreen())
}

// keyName is a key by its name. Several characters at once are what an input
// method wrote, and never a key, though they can be spelled as the name of one.
func (m *model) keyName(k tea.KeyPressMsg) string {
	if k.Text != "" {
		l := text.Code(k.Text)
		if size, _ := m.pen.Next(l, 0); size < len(l.String()) {
			return ""
		}
	}
	return k.String()
}

func (m *model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	name := m.keyName(msg)
	m.message.unwarn(m.writing() && name != "enter" && name != "esc")
	action, ok := m.settings.Keys.Lookup(name)
	switch {
	case action == keymap.Interrupt:
	case m.over != nil:
		return m.keyPopup(name, msg.Text)
	case m.search != nil && m.search.typing:
		return m.keySearch(name, msg.Text)
	case m.tree.focus:
		if cmd, done := m.keyTree(action, name); done {
			return cmd
		}
	}
	if do := m.actions[action]; ok && do != nil {
		return do(m)
	}
	return nil
}

// cursor is where the terminal's cursor is to be, when something can be written.
func (m *model) cursor() (x, y int, ok bool) {
	if m.over != nil {
		return m.over.box.Cursor(m.popupScreen())
	}
	return m.searchCursor()
}

func (m *model) View() tea.View {
	defer guard(m.log)
	began := time.Now()
	var b strings.Builder
	screen := m.screen()
	if m.tiled() {
		m.tile(&screen)
	}
	for i, l := range screen.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.String())
	}
	v := tea.NewView(b.String())
	if x, y, ok := m.cursor(); ok && !m.terminal.waits {
		v.Cursor = tea.NewCursor(x, y)
	}
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	// Without this a terminal may tell of < as shift and a comma.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	v.Images = m.images(screen)
	m.pictures.pace.view(began)
	m.rush.drawn()
	return v
}
