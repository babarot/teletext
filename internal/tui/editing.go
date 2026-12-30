package tui

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/editor"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/text"
)

const (
	// openTime is how long the disk gets to tell that a file is there.
	openTime = time.Second
	// hushTime is how long the terminal gets to answer that it is quiet, and
	// quickly is what an answer takes that is close by.
	hushTime = 3 * time.Second
	quickly  = 200 * time.Millisecond
	// restTime is how long after a question to the terminal Bubble Tea has one
	// more of its own when it gives the terminal away.
	restTime = 1100 * time.Millisecond
	// staleTime is how long what was typed for the editor can still arrive after
	// it has ended.
	staleTime = 100 * time.Millisecond
)

// Editor opens files in the editor of the user.
type Editor interface {
	// Open makes ready to open the file at a full path at a line, from 1 on. It
	// is called in the background.
	Open(ctx context.Context, path string, line int) (Opening, error)
}

// Opening is an editor that is ready to start. One of the two is set.
type Opening struct {
	// Terminal needs the terminal while it runs. Its error is an Exited, or tells
	// why it did not start.
	Terminal tea.ExecCommand
	// Window has a window of its own. It returns once that is open, or could
	// not be.
	Window func(ctx context.Context) error
}

// Exited is the error of an editor that ended with a code other than 0.
type Exited int

func (e Exited) Error() string { return exited(e).String() }

func exited(code Exited) text.Line {
	return text.Concat(text.Const("Editor exited with "), text.Int(int(code)))
}

// errand is a file to open in the editor.
type errand struct {
	path string // a full one
	line int
	// ready looks in the background whether it can be opened, and gives nothing
	// if so.
	ready func(ctx context.Context) refusal
	// make has the file be there, once it is known what opens it. It is nil for
	// one that is not to be made.
	make func() refusal
	// still tells the same right before the editor gets the terminal, by what
	// became known since. It must not wait.
	still func() refusal
	// back is called when the terminal is back, and not for an editor with a
	// window. failed tells what went wrong, or is empty. The file may have been
	// written all the same.
	back func(failed text.Line) tea.Cmd
}

// refusal is why something is not opened, or empty.
type refusal struct {
	says  text.Line
	wrong bool // it stays until the next key
}

func (r refusal) is() bool { return r.says.String() != "" }

// editing is an editor from the key that opens it until the terminal is back.
type editing struct {
	editor Editor
	gate   gate // of the calls to it
	job    *job // nil while there is none
	errand errand
	late   timer
	// run waits for the terminal to be quiet, or has it.
	run   *lent
	since time.Time    // when the terminal was asked to be
	asked ansi.DECMode // with which question
	tries int
	slow  bool // its answers take long
	held  bool // it waits until the terminal has told of images

	stale  bool // what is typed now was for the editor
	settle timer

	window *job // one with a window is on its way
}

// lent is an editor that gets the terminal. Bubble Tea runs it between two
// updates, so what it leaves here is there for the next, whichever message that
// is of: those that came meanwhile may be before the one that tells of its end.
type lent struct {
	tea.ExecCommand
	ends func() bool
	over bool
	err  error
}

// SetStdout gives it the terminal itself. An editor would find a pipe otherwise.
func (l *lent) SetStdout(out io.Writer) { l.ExecCommand.SetStdout(unwired(out)) }

// Run gives no error: with one, Bubble Tea would not tell that it could not take
// the terminal back.
func (l *lent) Run() error {
	if l.over = true; !l.ends() { // which can be decided once Bubble Tea has it
		l.err = l.ExecCommand.Run()
	}
	return nil
}

type (
	openingMsg struct {
		job     *job
		opening Opening
		refusal refusal
		err     error
	}
	windowMsg struct {
		job *job
		err error
	}
	// lentMsg tells that the terminal was given away and taken back, or that
	// one of the two failed.
	lentMsg struct{ err error }
)

// inEditor reports whether an editor is opened or open that needs the terminal,
// and the screen is not there to be changed.
func (m *model) inEditor() bool { return m.editing.job != nil }

// openEditor opens a file, unless one is being opened.
func (m *model) openEditor(e errand) tea.Cmd {
	is := &m.editing
	if is.editor == nil || is.job != nil || is.window != nil {
		return nil
	}
	j := m.newJob()
	is.job, is.errand = j, e
	m.unpick()
	return tea.Batch(
		m.background(func() tea.Msg {
			if r := e.ready(j.ctx); r.is() {
				return openingMsg{job: j, refusal: r}
			}
			leave, ok := is.gate.enter(j.ctx)
			if !ok { // it was given up meanwhile
				return nil
			}
			defer leave()
			opening, err := is.editor.Open(j.ctx, e.path, e.line)
			if err == nil && e.make != nil && j.ctx.Err() == nil {
				if r := e.make(); r.is() {
					return openingMsg{job: j, refusal: r}
				}
			}
			return openingMsg{job: j, opening: opening, err: err}
		}),
		is.late.after(openTime, func() tea.Cmd {
			giveUp(&is.job)
			return m.refuse(refusal{text.Const("Cannot edit, the file does not answer"), true})
		}),
	)
}

func (m *model) refuse(r refusal) tea.Cmd {
	if r.wrong {
		m.warn(aboutEditor, r.says)
		return nil
	}
	return m.say(r.says)
}

func (m *model) onOpening(msg openingMsg) tea.Cmd {
	is := &m.editing
	if msg.job != is.job {
		return nil
	}
	is.late.stop()
	switch {
	case msg.refusal.is():
		giveUp(&is.job)
		return m.refuse(msg.refusal)
	case msg.err != nil:
		giveUp(&is.job)
		return m.refuse(refusal{m.cannotOpen(msg.err), true})
	case msg.opening.Window != nil:
		giveUp(&is.job)
		j := m.newJob()
		is.window = j
		return m.background(func() tea.Msg { return windowMsg{j, msg.opening.Window(j.ctx)} })
	}
	return m.hush(msg.opening.Terminal)
}

func (m *model) onWindow(msg windowMsg) tea.Cmd {
	if msg.job != m.editing.window {
		return nil
	}
	giveUp(&m.editing.window)
	if msg.err != nil {
		return m.refuse(refusal{m.cannotOpen(msg.err), true})
	}
	return m.say(text.Const("Opened in the editor"))
}

func (m *model) cannotOpen(err error) text.Line {
	if errors.Is(err, editor.ErrNone) {
		return text.Const("No editor is set (set $EDITOR, or open.editor in config.toml)")
	}
	m.log.Warn("cannot open the editor", logging.KeyError, err)
	return text.Concat(text.Const("Cannot open the editor: "), text.Clean(err.Error()).Line())
}

// questions are modes that every terminal which tells of modes knows. An answer
// names the mode, so with another one each time it is not taken for that to a
// question before, which can still come once that was given up. Answers come in
// the order of the questions.
var questions = []ansi.DECMode{2031, 1004, 1002, 1006}

const (
	// quiet has the terminal send nothing by itself, and noisy has it do again
	// what Bubble Tea believes it does.
	quiet = stopListening + ansi.ResetModeMouseButtonEvent + ansi.ResetModeMouseExtSgr + ansi.ResetModeFocusEvent
	noisy = ansi.SetModeMouseButtonEvent + ansi.SetModeMouseExtSgr + ansi.SetModeFocusEvent
)

// hush has the terminal be quiet before the editor gets it, which would take
// what it sends for keys. What was sent before it heard of that comes before its
// answer. One that answers no such question is taken to have heard at once.
func (m *model) hush(run tea.ExecCommand) tea.Cmd {
	is := &m.editing
	is.run, is.since, is.slow = &lent{ExecCommand: run, ends: m.ends}, time.Now(), false
	m.dropMouse()
	m.pictures.leave()
	is.asked = questions[is.tries%len(questions)]
	is.tries++
	if !m.terminal.reports {
		return tea.Sequence(tea.Raw(quiet), m.lend())
	}
	return tea.Batch(tea.Raw(quiet+ansi.RequestMode(is.asked)), is.late.after(hushTime, func() tea.Cmd {
		// The answer may still come, and the editor would get it
		return m.unhush(refusal{text.Const("Cannot open the editor: the terminal does not answer"), true})
	}))
}

// unhush has the terminal be as before hush, and the editor not get it.
func (m *model) unhush(why refusal) tea.Cmd {
	is := &m.editing
	giveUp(&is.job)
	is.run, is.errand = nil, errand{}
	m.pictures.back()
	return tea.Batch(tea.Raw(noisy), m.listen(), m.ask(), m.refuse(why))
}

// hushed takes in an answer. Bubble Tea may ask a question of its own when it
// gives the terminal away, but only soon after another, and waits half a second
// for the answer. So a terminal that is slow gets a rest before.
func (m *model) hushed(mode ansi.Mode) tea.Cmd {
	is := &m.editing
	if is.run == nil || mode != is.asked || is.slow || !is.late.runs() {
		return nil
	}
	if is.late.stop(); time.Since(is.since) < quickly {
		return m.lend()
	}
	is.slow = true
	return m.rest()
}

// rest is called again when the size of the screen changes, after which Bubble
// Tea asks how large the cells are.
func (m *model) rest() tea.Cmd {
	if !m.editing.slow {
		return nil
	}
	return m.editing.late.after(restTime, func() tea.Cmd {
		m.editing.slow = false
		return m.lend()
	})
}

// lend gives the terminal to the editor. That waits until the terminal has told of
// images, as the end of the program does: the editor would get an answer.
func (m *model) lend() tea.Cmd {
	is := &m.editing
	if m.ends() { // else it would end only after the editor
		return nil
	}
	if !m.pictures.told {
		is.held = true
		return is.late.after(toldTime, func() tea.Cmd {
			m.pictures.told = true
			return m.onTold()
		})
	}
	if r := is.errand.still(); r.is() {
		return m.unhush(r)
	}
	return tea.Exec(m.editing.run, func(err error) tea.Msg { return lentMsg{err} })
}

func (m *model) onTold() tea.Cmd {
	if !m.editing.held {
		return nil
	}
	m.editing.held = false
	m.editing.late.stop()
	return tea.Sequence(tea.Raw(quiet), m.lend()) // one that tells of no modes may not have heard of it yet
}

// onLent is for a terminal that could not be given away or taken back. No key
// can be read any more then.
func (m *model) onLent(msg lentMsg) tea.Cmd {
	if msg.err == nil {
		return nil
	}
	m.log.Error("cannot lend the terminal", logging.KeyError, msg.err)
	return m.quit()
}

// takeBack is called before anything else once an editor has ended. The terminal
// has forgotten the images, may have other colors, and did not tell when the
// focus came back.
func (m *model) takeBack() tea.Cmd {
	is := &m.editing
	if is.run == nil || !is.run.over {
		return nil
	}
	err, back := is.run.err, is.errand.back
	giveUp(&is.job)
	is.run, is.errand = nil, errand{}
	is.stale = true
	m.pictures.back()
	m.terminal.forget()

	var failed text.Line
	if code, ok := errors.AsType[Exited](err); ok {
		failed = exited(code)
	} else if err != nil {
		failed = m.cannotOpen(err)
	}
	return tea.Batch(
		m.listen(), m.ask(), m.listAgain(), back(failed),
		is.settle.after(staleTime, func() tea.Cmd {
			is.stale = false
			return nil
		}),
	)
}

// deaf reports whether a key or the mouse was meant for the editor. While that is
// not open yet, one key ends the program all the same.
func (m *model) deaf(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" && !m.editing.stale {
			return false
		}
	case tea.MouseMsg, tea.PasteMsg:
	default:
		return false
	}
	return m.editing.stale || m.inEditor()
}

// edited is what a document knows of the editor it was opened in, until it was
// read again.
type edited struct{ failed text.Line }

// editHere opens the document on the screen at the link or toggle that is chosen,
// or at the line that is read.
func (m *model) editHere() tea.Cmd {
	d := m.doc()
	if d.coming {
		return nil
	}
	if r := d.refuses(); r.is() {
		return m.refuse(r)
	}
	if d.rows == nil { // they are on their way
		return nil
	}
	line := d.lineRead()
	if s, ok := d.chosen(m); ok {
		line = d.doc.Line(s.Block.From)
		if s.Link >= 0 {
			line = d.doc.LineOf(doc.Place{Key: s.Block.Key, Off: int(d.doc.Links[s.Link].From)})
		}
	}
	return m.edit(d, line)
}

// edit opens the document on the screen at a line.
func (m *model) edit(d *document, line int) tea.Cmd {
	return m.openEditor(errand{
		path: d.src.File, line: line,
		ready: func(ctx context.Context) refusal { return cannotEdit(d.lookAt(ctx)().Err, true) },
		still: d.refuses,
		back:  func(failed text.Line) tea.Cmd { return d.wasEdited(m, failed) },
	})
}

// refuses tells why the document cannot be edited, as far as that is known.
func (d *document) refuses() refusal {
	switch {
	case d.src.Path == "":
		return refusal{text.Const("Cannot edit standard input"), true}
	case d.src.Look == nil:
		return refusal{text.Const("Cannot edit, this can be read only once"), true}
	}
	return cannotEdit(d.err, d.doc != nil)
}

// cannotEdit is for the error of a file. An editor would make one that is not
// there, and it would be empty.
func cannotEdit(err error, was bool) refusal {
	switch {
	case err == nil:
		return refusal{}
	case !errors.Is(err, fs.ErrNotExist):
		return refusal{text.Const("Cannot edit, the file cannot be read"), true}
	case !was:
		return refusal{text.Const("Cannot edit, the file was not found"), true}
	}
	return refusal{text.Const("Cannot edit, the file was deleted"), false}
}

// lineRead is the line of the source that the first row on the screen shows.
func (d *document) lineRead() int {
	top := max(d.top, d.rows.First())
	if first := d.rows.Rows(top, top+1); len(first) > 0 && frontSummary(first[0]) {
		return d.doc.Line(first[0].Block.From)
	}
	p, _ := d.rows.PlaceAt(d.top)
	return d.doc.LineOf(p)
}

// wasEdited reads the document again, whether its file looks changed or not. One
// that has no tab any more is not read: another may have taken its place while the
// editor was on its way.
func (d *document) wasEdited(m *model, failed text.Line) tea.Cmd {
	if !slices.Contains(m.docs, d) {
		if failed.String() != "" {
			m.warn(aboutEditor, failed)
		}
		return nil
	}
	// All that is on its way is from before the editor
	d.halt()
	giveUp(&d.looking)
	d.there, d.tried = files.Found{}, false
	d.edited = &edited{failed}
	if failed.String() != "" { // to read may take long
		m.warn(aboutEditor, failed)
	}
	return tea.Batch(d.open(m), d.layOut(m), d.asks.after(checkTime, func() tea.Cmd {
		d.unsure = d.edited != nil
		return nil
	}))
}

// tellEdited says what became of the document in the editor.
func (d *document) tellEdited(m *model, says text.Line) tea.Cmd {
	failed := d.edited.failed
	d.edited = nil
	if failed.String() == "" {
		return m.say(says)
	}
	m.warn(aboutEditor, text.Concat(failed, text.Const(". "), says))
	return nil
}
