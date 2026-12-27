package tui

import (
	"context"

	"github.com/babarot/teletext/internal/files"
)

// gate lets one call at a time through to the disk that a document is on. One
// that never answers keeps the call that asked it, and to choose the document
// again and again would leave one more there each time. The others wait here
// instead, and go away once they are given up.
type gate chan struct{}

func newGate() gate { return make(gate, 1) }

// enter waits for the turn of a call. Without ok it was given up before.
func (g gate) enter(ctx context.Context) (leave func(), ok bool) {
	select {
	case g <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	}
	if ctx.Err() != nil { // both were so at once
		<-g
		return nil, false
	}
	return func() { <-g }, true
}

// readFile is src.Read, one at a time.
func (d *document) readFile(ctx context.Context) (string, files.Stamp, error) {
	leave, ok := d.gate.enter(ctx)
	if !ok {
		return "", files.Stamp{}, context.Cause(ctx)
	}
	defer leave()
	return d.src.Read(ctx)
}

// lookAt is src.Look for a job, one at a time.
func (d *document) lookAt(ctx context.Context) func() files.Found {
	return func() files.Found {
		leave, ok := d.gate.enter(ctx)
		if !ok {
			return files.Found{Err: context.Cause(ctx)}
		}
		defer leave()
		return d.src.Look()
	}
}
