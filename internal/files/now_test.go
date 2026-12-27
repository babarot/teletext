package files

import (
	"context"
	"io/fs"
	"testing"
	"testing/synctest"
	"time"
)

func TestNow(t *testing.T) {
	one, two, three := Found{Stamp: Stamp{Time: 1}}, Found{Stamp: Stamp{Time: 2}}, Found{Stamp: Stamp{Time: 3}}
	gone := Found{Err: fs.ErrNotExist}
	for _, tt := range []struct {
		name string
		sees []Found // one after the other
		want Found
		ok   bool
		took time.Duration
	}{
		{"nothing changed", []Found{one}, one, true, 0},
		{"changed", []Found{two, two}, two, true, glance},
		{"being written", []Found{two, three}, two, false, glance},
		{"being replaced", []Found{gone, two}, gone, false, glance},
		{"gone", []Found{gone, gone}, gone, true, glance},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n, start := 0, time.Now()
				got, ok := Now(t.Context(), func() Found { n++; return tt.sees[n-1] }, one)
				if !got.Same(tt.want) || ok != tt.ok || time.Since(start) != tt.took || n != len(tt.sees) {
					t.Errorf("%+v, %v after %v and %d looks", got, ok, time.Since(start), n)
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		end()
		if _, ok := Now(ctx, func() Found { return two }, one); ok {
			t.Error("it is sure without a second look")
		}
	})
}
