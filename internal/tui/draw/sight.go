package draw

// Sight is which rows of a list are in sight, and what keeps the chosen one among
// them. The zero value shows the list from its start.
//
// It knows neither how many rows there are nor how many there is room for, as
// both change with what the list is of: each call tells it.
type Sight struct {
	// Top is the first row in sight.
	Top int
	// free is set once the rows were moved by hand, so that nothing brings the
	// chosen one back until something is chosen again.
	free bool
}

// Bar is the scrollbar of a list of n rows with room for some.
func (s *Sight) Bar(n, room int) Bar { return Bar{Top: s.Top, Room: room, Total: n} }

// Keep keeps to the n rows there are, after any change of them or of the room.
// Row at is the chosen one: it is in sight after as little scrolling as can be,
// unless the rows were moved by hand. Going up, the heading above it comes in
// sight with it, which is row head, and where there is no room for both, the row
// alone.
func (s *Sight) Keep(n, room, head, at int) {
	last := max(n-max(room, 1), 0)
	s.Top = min(max(s.Top, 0), last)
	if s.free || room <= 0 {
		return
	}
	s.Top = min(max(min(s.Top, head, at), at-room+1, 0), last)
}

// Move has the rows from top on in sight, wherever the chosen one is.
func (s *Sight) Move(n, room, top int) {
	s.free = true
	s.Top = min(max(top, 0), max(n-max(room, 1), 0))
}

// Choose tells that something was chosen, so that the next Keep brings it in
// sight again.
func (s *Sight) Choose() { s.free = false }
