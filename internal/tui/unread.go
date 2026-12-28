package tui

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
)

const (
	// roundEvery is how long it is from one round to the next, or longer with
	// many files: for each there is perLook. Looking at thousands of them all the
	// time would keep a processor busy while nothing happens.
	roundEvery = 500 * time.Millisecond
	perLook    = time.Millisecond
	// lookTime is how long a round waits for one file.
	lookTime = time.Second
	// mostStuck is how many looks may wait for a disk that does not answer. Each
	// keeps a thread of the system.
	mostStuck = 8
)

// unread is what the rounds know of the file of a document that was not on the
// screen yet. The file is not read for that.
type unread struct {
	first, last files.Found // as it was found at first, once known is set
	known       bool
	news        bool // it can be read, and is not as it was at first
	round       int  // the last that it was looked at in
	// again is when to look once more, without waiting for the next round, as it was
	// found to be another. Else it is zero.
	again time.Time
}

// rounds looks at the files of all documents that were not on the screen yet, one
// after the other, so that a change of them can be told. Were each looked at by
// itself, as those are that were on the screen, hundreds of tabs on a disk that
// does not answer would keep as many threads.
type rounds struct {
	mu    sync.Mutex
	docs  []*document
	turn  int      // how often docs was another
	runs  bool     // and then what is unread of a document is only for who does that
	stuck []string // the directory of each look that did not come back yet
	wake  chan struct{}
	// These are for who runs too: which round it is, and when it begins or began.
	round int
	next  time.Time
}

// roundMsg tells of the documents whose mark comes or goes.
type roundMsg struct{ news map[*document]bool }

func newRounds() *rounds { return &rounds{wake: make(chan struct{}, 1), round: 1} }

// isUnread reports whether the document is one for the rounds: it was not read,
// or as good as not, and nothing else looks at its file.
func (m *model) isUnread(d *document) bool {
	return d != m.shown && d.src.Look != nil && d.doc == nil && d.err == nil && d.loading == nil && d.looking == nil
}

// goRound has the rounds be about the documents that are there now. It is called
// after everything.
func (m *model) goRound() tea.Cmd {
	if !m.up {
		return nil
	}
	r := m.rounds
	r.mu.Lock()
	defer r.mu.Unlock()
	n, same := 0, true
	for _, d := range m.docs {
		if m.isUnread(d) {
			same = same && n < len(r.docs) && r.docs[n] == d
			n++
		}
	}
	if !same || n != len(r.docs) {
		r.turn++
		r.docs = slices.DeleteFunc(slices.Clone(m.docs), func(d *document) bool { return !m.isUnread(d) })
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
	if r.runs || len(r.docs) == 0 {
		return nil
	}
	r.runs = true
	return m.background(func() tea.Msg {
		if news := r.run(m.ctx); len(news) > 0 {
			return roundMsg{news}
		}
		return nil
	})
}

func (m *model) onRound(msg roundMsg) {
	for d, is := range msg.news {
		d.fresh = is
	}
}

// run goes round until a mark comes or goes, or there is nothing to look at. Those
// that have just been opened come first, also when a round is not over.
func (r *rounds) run(ctx context.Context) map[*document]bool {
	news := map[*document]bool{}
	for {
		r.mu.Lock()
		docs, turn := r.docs, r.turn
		if len(docs) == 0 || len(news) > 0 || ctx.Err() != nil {
			r.runs = false
			r.mu.Unlock()
			return news
		}
		r.mu.Unlock()
		began := time.Now()
		all, over := !began.Before(r.next), true
		soon, rest, again := r.due(docs, all)
		for i, d := range append(soon, rest...) {
			// On a slow disk a round can take minutes, and goes on later. It gets
			// some way each time, so that it comes to its end
			stop := len(news) > 0 && time.Since(began) > roundEvery || i > len(soon) && !time.Now().Before(again)
			if stop || ctx.Err() != nil || !r.isTurn(turn) {
				over = false
				break
			}
			if r.look(ctx, d) {
				news[d] = d.unread.news
			}
			if all || !d.unread.known { // without an answer it waits for the next one
				d.unread.round = r.round
			}
			again = d.unread.sooner(again)
		}
		if all && over {
			r.round, r.next = r.round+1, time.Now().Add(max(roundEvery, time.Duration(len(docs))*perLook))
			if r.next.Before(again) {
				again = r.next
			}
		}
		if !over || len(news) > 0 {
			continue
		}
		wait := time.NewTimer(time.Until(again))
		select {
		case <-wait.C:
		case <-r.wake:
		case <-ctx.Done():
		}
		wait.Stop()
	}
}

// due are those of the documents that are to be looked at now. The new ones are soon,
// and then those to look at again, by turns with the rest that the round has not come
// to yet: files that change all the time do not keep it up. next is when there is more
// to do, as far as it is known.
func (r *rounds) due(docs []*document, all bool) (soon, rest []*document, next time.Time) {
	now := time.Now()
	next = r.next
	if all {
		next = now.Add(time.Hour) // after this round, which has no end yet
	}
	var again []*document
	for _, d := range docs {
		u := &d.unread
		switch {
		case !u.known && u.round != r.round:
			soon = append(soon, d)
		case !u.again.IsZero() && !now.Before(u.again):
			again = append(again, d)
			continue
		case all && u.round != r.round:
			rest = append(rest, d)
		}
		next = u.sooner(next)
	}
	// Who waits the longest is first, also when it was broken off before
	slices.SortStableFunc(again, func(a, b *document) int { return a.unread.again.Compare(b.unread.again) })
	for _, d := range again {
		soon = append(soon, d)
		if len(rest) > 0 {
			soon, rest = append(soon, rest[0]), rest[1:]
		}
	}
	return soon, rest, next
}

// sooner is when to look again, or t if that is before.
func (u *unread) sooner(t time.Time) time.Time {
	if !u.again.IsZero() && u.again.Before(t) {
		return u.again
	}
	return t
}

// isTurn reports whether the documents are still the same.
func (r *rounds) isTurn(n int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turn == n
}

// look looks at one file, and reports whether its mark comes or goes. As with one
// that is followed, it has to be found the same twice.
func (r *rounds) look(ctx context.Context, d *document) bool {
	now, ok := r.ask(ctx, d)
	u := &d.unread
	u.again = time.Time{}
	if !ok {
		return false
	}
	if !u.known {
		u.first, u.last, u.known = now, now, true
		return false
	}
	was := u.news
	if now.Same(u.last) {
		u.news = now.Err == nil && !now.Same(u.first)
	} else {
		u.again = time.Now().Add(roundEvery)
	}
	u.last = now
	return u.news != was
}

// ask does not wait for long. While there is no answer nothing else in the same
// directory is asked for, which would be on the same disk.
func (r *rounds) ask(ctx context.Context, d *document) (files.Found, bool) {
	dir := filepath.Dir(d.src.Path)
	r.mu.Lock()
	skip := len(r.stuck) >= mostStuck || slices.Contains(r.stuck, dir)
	r.mu.Unlock()
	if skip {
		return files.Found{}, false
	}
	done := make(chan files.Found, 1)
	over, gaveUp := false, false // under the mutex
	go func() {
		done <- d.lookAt(ctx)()
		r.mu.Lock()
		defer r.mu.Unlock()
		if over = true; gaveUp {
			i := slices.Index(r.stuck, dir)
			r.stuck = slices.Delete(r.stuck, i, i+1)
		}
	}()
	limit := time.NewTimer(lookTime)
	defer limit.Stop()
	select {
	case found := <-done:
		return found, ctx.Err() == nil
	case <-limit.C:
	case <-ctx.Done():
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !over {
		gaveUp = true
		r.stuck = append(r.stuck, dir)
	}
	return files.Found{}, false
}
