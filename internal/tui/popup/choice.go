package popup

import "github.com/babarot/teletext/internal/tui/draw"

// Rows are the rows of a list.
type Rows interface {
	Len() int
	// Head reports whether row i is only to be read, and cannot be chosen.
	Head(i int) bool
	// ID is what row i is of, whatever row that comes to be. It is comparable,
	// and there is one of it.
	ID(i int) any
}

// Nearer is for rows that are only read, and that are others on a screen of
// another width.
type Nearer interface {
	// Near is the row of an id that ID gave before, or the one closest to it.
	Near(id any) int
}

// Choice is which row of a list is chosen, and which are in sight. It stays with
// what is chosen while the rows around it change. The zero value has the first
// row that can be.
type Choice struct {
	id  any
	row int // where that is, as of the last Keep
	// Sight is what is in sight.
	Sight draw.Sight
	// first is the row that was the first in sight when the rows were moved last,
	// and kept where Keep has put it since. Only for a Nearer.
	first any
	kept  int
}

// Row is the row that is chosen, or -1 when there is none.
func (c *Choice) Row() int { return c.row }

// Choose has the row of an id be chosen, from the next Keep on, and be in sight.
func (c *Choice) Choose(id any) {
	c.id = id
	c.Sight.Choose()
}

// First has the first row be chosen from the next Keep on.
func (c *Choice) First() { *c = Choice{} }

// Keep keeps to the rows as they are now, with room for some of them. When what
// was chosen is there no more, what has come to its place is.
func (c *Choice) Keep(rows Rows, room int) {
	n := rows.Len()
	if c.id == nil || c.row < 0 || c.row >= n || rows.ID(c.row) != c.id {
		at := -1
		for i := 0; c.id != nil && i < n; i++ {
			if rows.ID(i) == c.id && !rows.Head(i) {
				at = i
				break
			}
		}
		if at < 0 {
			at = nearest(rows, min(max(c.row, 0), n-1))
		}
		c.set(rows, at)
	}
	if near, ok := rows.(Nearer); ok && c.row < 0 {
		c.stay(rows, near, room)
		return
	}
	head := c.row
	switch {
	case head > 0 && nearest(rows, 0) == head:
		head = 0 // there may be more to read above the first one
	case head > 0 && rows.Head(head-1):
		head--
	}
	c.Sight.Keep(n, room, head, c.row)
}

// stay has the same be the first in sight, whatever rows there are.
func (c *Choice) stay(rows Rows, near Nearer, room int) {
	n := rows.Len()
	last := max(n-max(room, 1), 0)
	switch {
	case n == 0:
		return
	case c.first == nil || c.Sight.Top != c.kept: // it was moved
		c.first = rows.ID(min(max(c.Sight.Top, 0), last))
	}
	c.Sight.Top = min(max(near.Near(c.first), 0), last)
	c.kept = c.Sight.Top
}

func (c *Choice) set(rows Rows, at int) {
	if c.row = at; at >= 0 {
		c.id = rows.ID(at)
	}
}

// nearest is the first row from at on that can be chosen, or else the last one
// before it, or -1.
func nearest(rows Rows, at int) int {
	for i := max(at, 0); i < rows.Len(); i++ {
		if !rows.Head(i) {
			return i
		}
	}
	for i := at; i >= 0; i-- {
		if !rows.Head(i) {
			return i
		}
	}
	return -1
}

// Move goes by rows that can be chosen, and stops at the ends. Where there is
// none, all is only to be read, and it scrolls.
func (c *Choice) Move(rows Rows, by int) {
	if c.row < 0 {
		c.Sight.Move(rows.Len(), 1, c.Sight.Top+by) // Keep knows the room
		return
	}
	c.Sight.Choose()
	step := 1
	if by < 0 {
		step, by = -1, -by
	}
	at := c.row
	for i := at + step; at >= 0 && by > 0 && i >= 0 && i < rows.Len(); i += step {
		if !rows.Head(i) {
			at = i
			by--
		}
	}
	c.set(rows, at)
}
