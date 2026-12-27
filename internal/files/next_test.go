package files

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/synctest"
	"time"
)

// TestNext looks at a file that is another one each time. A digit is a version,
// "x" is none, and "?" one that cannot be read.
func TestNext(t *testing.T) {
	of := func(c byte) Found {
		switch c {
		case 'x':
			return Found{Err: &fs.PathError{Op: "stat", Path: "a", Err: fs.ErrNotExist}}
		case '?':
			return Found{Err: errDirectory}
		}
		return Found{Stamp: Stamp{Size: int64(c)}}
	}
	for _, tt := range []struct {
		name  string
		known Found
		seen  string
		looks int // until it tells, or 0
	}{
		{"nothing", of('1'), "11111111", 0},
		{"a change", of('1'), "1122", 4},
		{"at once", of('1'), "22", 2},
		{"gone for a moment", of('1'), "1x1x1111", 0},
		{"gone and changed", of('1'), "1x22", 4},
		{"gone", of('1'), "1xx", 3},
		{"still gone", of('x'), "xxxxx", 0},
		{"back as it was", of('x'), "x11", 3},
		{"written on and on", of('1'), "234567899", 9},
		{"a change that is taken back", of('1'), "121211", 0},
		{"another reason", of('x'), "x??", 3},
		{"nothing is known", Found{}, "11", 2},
		{"nothing is known of what is gone", Found{}, "xx", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, end := context.WithCancel(t.Context())
				defer end()
				start, n := time.Now(), 0
				got, err := Next(ctx, func() Found {
					if n++; n > len(tt.seen) {
						end()
						return tt.known
					}
					return of(tt.seen[n-1])
				}, tt.known)
				if tt.looks == 0 {
					if !errors.Is(err, context.Canceled) {
						t.Errorf("it told of %+v, %v", got, err)
					}
					return
				}
				if want := of(tt.seen[tt.looks-1]); err != nil || n != tt.looks || !got.Same(want) {
					t.Errorf("after %d looks: %+v, %v, want %+v after %d", n, got, err, want, tt.looks)
				}
				if took := time.Since(start); took != time.Duration(tt.looks)*every {
					t.Errorf("it took %v", took)
				}
			})
		})
	}
}
