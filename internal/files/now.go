package files

import (
	"context"
	"time"
)

// glance is how long Now waits before it looks again.
const glance = 50 * time.Millisecond

// Now is what look finds at this moment, for one who cannot wait as long as Next
// does. What is not as known is looked at twice, and ok is unset when that finds
// two things: the file is being written or replaced.
func Now(ctx context.Context, look func() Found, known Found) (found Found, ok bool) {
	found = look()
	if found.Same(known) {
		return found, true
	}
	select {
	case <-time.After(glance):
	case <-ctx.Done():
		return found, false
	}
	return found, found.Same(look())
}
