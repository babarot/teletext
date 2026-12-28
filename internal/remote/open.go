package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"syscall"
	"time"
)

var (
	// ErrNone is for a place where no viewer listens.
	ErrNone = errors.New("no viewer listens there")
	// ErrSilent is for one where something does, and gives no answer.
	ErrSilent = errors.New("the viewer does not answer")
)

const (
	// A viewer that has many connect at once refuses some for a moment.
	callTries = 5
	callPause = 10 * time.Millisecond
)

// Open has the viewer that listens at socket open the file at a full path, and
// go to a heading of it unless that is empty. It returns once the viewer has
// taken that over, and gives up when ctx ends. The error is ErrNone, ErrSilent or
// a Refused.
func Open(ctx context.Context, socket, path, heading string) error {
	line, err := encode(request{Version: version, Open: &target{Path: []byte(path), Heading: heading}})
	if err != nil || len(line) > mostLine {
		return Refused("the path and the heading are too long")
	}
	c, err := dial(ctx, socket)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()

	_, _ = c.Write(line) // one that refuses before it has read all has answered
	got, err := readLine(c)
	var is reply
	if err != nil || json.Unmarshal(got, &is) != nil {
		return ErrSilent
	}
	if is.Refused != "" { // by whatever version
		return Refused(is.Refused)
	}
	// What is not said just so comes from no viewer, as one that sends back what
	// it gets
	if yes, err := encode(reply{Version: version}); err != nil || !bytes.Equal(got, yes) {
		return ErrSilent
	}
	return nil
}

func dial(ctx context.Context, socket string) (net.Conn, error) {
	var d net.Dialer
	for try := 1; ; try++ {
		c, err := d.DialContext(ctx, "unix", address(socket))
		switch {
		case err == nil:
			return c, nil
		case ctx.Err() != nil, errors.Is(err, syscall.EAGAIN):
			return nil, ErrSilent
		case !errors.Is(err, syscall.ECONNREFUSED) || try == callTries:
			return nil, ErrNone
		}
		select {
		case <-time.After(callPause):
		case <-ctx.Done():
			return nil, ErrSilent
		}
	}
}
