package draw

import (
	"image/color"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/tui/theme"
)

func TestBar(t *testing.T) {
	th := &theme.Theme{Thumb: red, Track: color.RGBA{0, 0xff, 0, 0xff}, Page: theme.Fill{Ground: color.RGBA{0, 0, 0xff, 0xff}}, Back: color.RGBA{0, 0, 0xff, 0xff}}
	for _, tt := range []struct {
		b    Bar
		want string
	}{
		{Bar{0, 6, 6}, "      "},
		{Bar{0, 6, 0}, "      "},
		{Bar{0, 0, 9}, ""},
		{Bar{0, 1, 9}, "┃"},
		{Bar{8, 2, 9}, "┃┃"},
		{Bar{0, 3, 9}, "┃┃│"},
		{Bar{6, 3, 9}, "│┃┃"},
		{Bar{0, 7, 14}, "┃┃┃┃│││"},
		{Bar{7, 7, 14}, "│││┃┃┃┃"},
		{Bar{0, 10, 1000}, "┃┃││││││││"},
		{Bar{1, 10, 1000}, "│┃┃│││││││"}, // not at the start any more
		{Bar{989, 10, 1000}, "│││││││┃┃│"},
		{Bar{990, 10, 1000}, "││││││││┃┃"},
	} {
		var got strings.Builder
		for y := range tt.b.Room {
			got.WriteString(tt.b.Cell(y, th, 0).Plain())
		}
		if got.String() != tt.want {
			t.Errorf("%+v = %q, want %q", tt.b, got.String(), tt.want)
		}
	}
	// It fades into what is behind it
	b := Bar{0, 7, 14}
	for _, tt := range []struct {
		y     int
		faded float64
		want  color.Color
	}{{0, 0, th.Thumb}, {6, 0, th.Track}, {0, 1, th.Back}, {6, 1, th.Back}, {0, 0.6, color.RGBA{102, 0, 153, 0xff}}} {
		r := b.Cell(tt.y, th, tt.faded).Runs()[0]
		if r.Ink != tt.want || r.Ground != th.Page.Ground {
			t.Errorf("row %d, faded by %v, is %v on %v, want %v", tt.y, tt.faded, r.Ink, r.Ground, tt.want)
		}
	}
}

func TestBarPress(t *testing.T) {
	b := Bar{Top: 40, Room: 20, Total: 120} // the thumb takes 3 of 20
	for _, tt := range []struct{ y, want int }{{0, 0}, {19, 100}, {-5, 0}, {99, 100}} {
		if got := b.Press(tt.y, &Grip{}); got != tt.want {
			t.Errorf("Press(%d) = %d, want %d", tt.y, got, tt.want)
		}
	}
	// The middle of the thumb goes to where the track is pressed, and the thumb
	// itself stays where it is.
	at, _ := b.thumb()
	for y := 2; y < 18; y++ {
		from, size := Bar{b.Press(y, &Grip{}), b.Room, b.Total}.thumb()
		want := y - size/2
		if y >= at && y < at+size {
			want = at
		}
		if from != want {
			t.Errorf("Press(%d) has the thumb begin at %d, want %d", y, from, want)
		}
	}
	grip := &Grip{}
	if got := (Bar{Top: 0, Room: 5, Total: 3}).Press(4, grip); got != 0 || grip.Held() {
		t.Errorf("a bar with nothing to scroll goes to %d, held %v", got, grip.Held())
	}
}

// TestGrip drags the thumb by each part of it, of bars of every kind.
func TestGrip(t *testing.T) {
	for _, total := range []int{4, 5, 7, 12, 40, 1_000, 200_000} {
		for room := 1; room < min(total, 40); room++ {
			last := total - room
			for _, top := range []int{0, 1, last / 3, last - 1, last} {
				b := Bar{Top: top, Room: room, Total: total}
				from, size := b.thumb()
				span := room - size
				for part := range size {
					grip := &Grip{}
					press := func(y int) int {
						b.Top = b.Press(y, grip)
						return b.Top
					}
					y := from + part
					if got := press(y); got != top || !grip.Held() {
						t.Fatalf("%+v pressed on the thumb goes to %d, held %v", b, got, grip.Held())
					}
					before := -1
					for to := y - from - 3; to <= y+span-from+3; to++ {
						got := press(to)
						if got < before || got > last {
							t.Fatalf("%+v dragged from %d to %d is at %d, after %d", b, y, to, got, before)
						}
						before = got
						now, _ := b.thumb()
						if want := from + to - y; want > 0 && want < span && now != want {
							t.Fatalf("%+v dragged from %d to %d has the thumb at %d, not %d", b, y, to, now, want)
						}
					}
					if before != last {
						t.Errorf("%+v dragged down ends at %d", b, before)
					}
					if got := press(-1_000); got != 0 {
						t.Errorf("%+v dragged up ends at %d", b, got)
					}
					if got := press(y); got != top {
						t.Errorf("%+v is at %d back where it was pressed at %d", b, got, top)
					}
				}
			}
		}
	}
	// On the track the thumb comes to the mouse, and is held there.
	b, grip := Bar{Top: 40, Room: 20, Total: 120}, &Grip{}
	b.Top = b.Press(12, grip)
	was, _ := b.thumb()
	b.Top = b.Press(14, grip)
	if now, _ := b.thumb(); now != was+2 {
		t.Errorf("two rows down the thumb went from %d to %d", was, now)
	}
	// When what is behind it or the bar has another length, the text stays, and
	// the thumb is held anew where the mouse is.
	for _, other := range []Bar{{Room: 20, Total: 90}, {Room: 12, Total: 90}, {Room: 12, Total: 500}} {
		other.Top = min(b.Top, other.last())
		b = other
		if got := b.Press(3, grip); got != b.Top || !grip.Held() {
			t.Errorf("%+v goes to %d, held %v", b, got, grip.Held())
		}
		if got := b.Press(1_000, grip); got != b.last() {
			t.Errorf("%+v dragged down ends at %d", b, got)
		}
	}
}
