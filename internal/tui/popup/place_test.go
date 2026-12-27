package popup

import "testing"

func TestPlace(t *testing.T) {
	for _, tt := range []struct {
		name string
		w, h int
		side int
		spot Spot
		need int
		full bool
		want Rect
	}{
		{"one row", 146, 41, 0, Middle, 3, false, Rect{29, 19, 88, 3}},
		{"some", 146, 41, 0, Middle, 14, false, Rect{29, 13, 88, 14}},
		{"as many as fit", 146, 41, 0, Middle, 27, false, Rect{29, 7, 88, 27}},
		{"one too many", 146, 41, 0, Middle, 28, false, Rect{29, 7, 88, 27}},
		{"all there is", 146, 41, 0, Middle, Every, false, Rect{29, 7, 88, 27}},
		{"a low screen", 146, 12, 0, Middle, Every, false, Rect{29, 1, 88, 10}},
		{"hardly any rows", 146, 5, 0, Middle, Every, false, Rect{29, 1, 88, 4}},
		{"one row of a screen", 146, 1, 0, Middle, Every, false, Rect{29, 1, 88, 0}},
		{"no rows", 146, 0, 0, Middle, Every, false, Rect{29, 0, 88, 0}},
		{"not as wide", 90, 41, 0, Middle, 3, false, Rect{4, 19, 82, 3}},
		{"below the button", 146, 41, 0, UnderButton, 9, false, Rect{1, 1, 88, 9}},
		{"below the button, too many", 146, 41, 0, UnderButton, Every, false, Rect{1, 1, 88, 33}},
		{"below the button, a low screen", 146, 12, 0, UnderButton, Every, false, Rect{1, 1, 88, 10}},
		{"beside a column", 146, 41, 31, UnderButton, 9, false, Rect{32, 1, 88, 9}},
		{"beside a wide column", 100, 41, 50, UnderButton, 9, false, Rect{11, 1, 88, 9}},
		{"below the button, one row of a screen", 146, 1, 0, UnderButton, 9, false, Rect{1, 1, 88, 0}},
		{"at the left", 146, 41, 0, LeftEdge, 3, false, Rect{0, 1, 88, 40}},
		{"at the right", 146, 41, 0, RightEdge, 9, false, Rect{56, 2, 88, 9}},
		{"at the right, too many", 146, 41, 0, RightEdge, Every, false, Rect{56, 2, 88, 38}},
		{"at the right, no rows", 146, 0, 0, RightEdge, 9, false, Rect{56, 0, 88, 0}},
		{"a sheet", 50, 40, 0, Middle, 3, false, Rect{0, 18, 50, 22}},
		{"a full one", 50, 40, 0, Middle, 3, true, Rect{0, 2, 50, 38}},
		{"any is a sheet", 71, 40, 0, LeftEdge, 3, false, Rect{0, 18, 71, 22}},
		{"a low sheet", 50, 3, 0, UnderButton, 3, false, Rect{0, 2, 50, 1}},
		{"no rows for a sheet", 50, 1, 0, Middle, 3, true, Rect{0, 1, 50, 0}},
	} {
		if got := place(Screen{W: tt.w, H: tt.h, Side: tt.side}, tt.spot, 88, tt.need, tt.full); got != tt.want {
			t.Errorf("%s: at %v, not at %v", tt.name, got, tt.want)
		}
	}
}
