package state

import "slices"

// Change is what one teletext did. What it did not touch is not in it, and stays
// as another has written it.
type Change struct {
	Reading *Reading // or nil
	Folds   *Folds   // or nil
	Add     []Bookmark
	Remove  []string // the IDs
	Move    []Move
}

// Move is a bookmark whose document has changed.
type Move struct{ Was, Now Bookmark }

// Empty reports whether nothing was done.
func (c Change) Empty() bool {
	return c.Reading == nil && c.Folds == nil && len(c.Add) == 0 && len(c.Remove) == 0 && len(c.Move) == 0
}

// Then is the change with another one after it.
func (c Change) Then(next Change) Change {
	out := Change{c.Reading, c.Folds, slices.Clone(c.Add), slices.Clone(c.Remove), slices.Clone(c.Move)}
	if next.Reading != nil {
		out.Reading = next.Reading
	}
	if next.Folds != nil {
		out.Folds = next.Folds
	}
	for _, id := range next.Remove {
		out.Move = slices.DeleteFunc(out.Move, func(m Move) bool { return m.Was.ID == id })
		n := len(out.Add)
		if out.Add = slices.DeleteFunc(out.Add, func(b Bookmark) bool { return b.ID == id }); len(out.Add) == n {
			out.Remove = append(out.Remove, id)
		}
	}
	for _, m := range next.Move {
		if i := slices.Index(out.Add, m.Was); i >= 0 {
			out.Add[i] = m.Now
		} else if i := slices.IndexFunc(out.Move, func(o Move) bool { return o.Now == m.Was }); i >= 0 {
			out.Move[i].Now = m.Now
		} else {
			out.Move = append(out.Move, m)
		}
	}
	out.Add = append(out.Add, next.Add...)
	return out
}

// With is the record after a change.
//
// A bookmark that another teletext has moved meanwhile stays where that one put
// it: this one may have an older version of the document. And one that is gone
// was taken away by another.
func (r Record) With(c Change) Record {
	out := r
	if c.Reading != nil {
		out.Reading = c.Reading
	}
	if c.Folds != nil {
		out.Folds = c.Folds
	}
	gone := map[string]bool{}
	for _, id := range c.Remove {
		gone[id] = true
	}
	out.Bookmarks = slices.DeleteFunc(slices.Clone(r.Bookmarks), func(b Bookmark) bool { return gone[b.ID] })
	at := make(map[string]int, len(out.Bookmarks))
	for i, b := range out.Bookmarks {
		at[b.ID] = i
	}
	for _, m := range c.Move {
		if i, ok := at[m.Was.ID]; ok && out.Bookmarks[i] == m.Was {
			out.Bookmarks[i] = m.Now
		}
	}
	for _, b := range c.Add {
		if _, ok := at[b.ID]; !ok {
			at[b.ID] = len(out.Bookmarks)
			out.Bookmarks = append(out.Bookmarks, b)
		}
	}
	return out
}

func (r Record) equal(o Record) bool {
	same := r.Reading == o.Reading || r.Reading != nil && o.Reading != nil && *r.Reading == *o.Reading
	return same && r.Folds.equal(o.Folds) && slices.Equal(r.Bookmarks, o.Bookmarks)
}
