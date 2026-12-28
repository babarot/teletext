package layout

import (
	"context"
	"testing"

	"github.com/babarot/teletext/internal/doc"
)

// FuzzLayout looks for a document that breaks what is true of all of them. how
// picks the settings, one after the other.
func FuzzLayout(f *testing.F) {
	for _, src := range texts {
		f.Add(src, uint8(40), uint32(0))
		f.Add(src, uint8(21), uint32(0x5a5a5a5a))
	}
	f.Add(read(f, "testdata/blocks.md"), uint8(60), uint32(0x12345678))
	f.Fuzz(func(t *testing.T, src string, width uint8, how uint32) {
		if len(src) > 2_500 {
			return
		}
		pick := func(n uint32) uint8 {
			got := how % n
			how /= n
			return uint8(got)
		}
		o := Options{
			Width: int(width), Pen: cellPen{}, Formula: formula,
			Spacing: Spacing(pick(3)), Headings: Headings(pick(4)), HeadingRules: pick(2) > 0, URLs: pick(2) > 0,
			Frame: Frame(pick(4)), Numbers: pick(2) > 0, Cut: pick(2) > 0,
			Table: TableFrame(pick(3)), Details: Start(pick(3)), Front: Front(pick(3)),
		}
		drawn := Drawn{Stage: Stage(pick(3)), Cols: int(pick(3)) * 30, Rows: int(pick(3))}
		o.Picture = func(Ask) Drawn { return drawn }
		d, err := doc.Parse(context.Background(), src)
		if err != nil {
			t.Skip()
		}
		l, err := New(context.Background(), d, o)
		if err != nil {
			t.Fatal(err)
		}
		check(t, l)
		checkChosen(t, l, uint64(how))

		// After any change it is what it would be when made again.
		for b := range d.All() {
			l.Fold(b, !l.Open(b))
		}
		drawn = Drawn{Stage: Ready, Cols: 7, Rows: 1 + len(src)%3}
		l.Refresh()
		again, err := New(context.Background(), d, o)
		if err != nil {
			t.Fatal(err)
		}
		again.Adopt(l.State())
		same(t, l, again)
		l.Shift(8)
		check(t, l)
		checkChosen(t, l, uint64(how))
	})
}
