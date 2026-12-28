package release

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/babarot/teletext/internal/flock"
)

// Claim is the right to tell something that is to be told once, by one teletext.
// The others wait for it, and a teletext that ends loses it, so what was not told
// is still to be told by another. End it with Told or Leave.
type Claim struct {
	// Version is the one to tell of.
	Version Version
	// Told keeps that it was told, for all teletext and for ever. It takes no
	// longer than Patience.
	Told func() error
	// Leave gives the right back: it was not told.
	Leave func()
}

// ClaimUpdate is the right to tell that teletext was updated to the version that
// runs, nil when that was told or cannot be written down. settings are as for
// Started. Call it when there is room to tell it.
func (c *Client) ClaimUpdate(ctx context.Context, settings []string) (*Claim, error) {
	return c.claim(ctx, func() Version {
		if last, err := c.readLast(); err != nil || c.running.Compare(last) <= 0 {
			return Version{}
		}
		return c.running
	}, func(v Version) error {
		// Last the version: when only half of it happens, it is told once more. It
		// is written whatever comes of the settings, or it would be told each time
		err := c.learn(settings)
		if last, _ := c.readLast(); v.Compare(last) <= 0 {
			return err
		}
		return errors.Join(err, c.writeLast(v))
	})
}

// ClaimNewer is the right to tell that a newer version is out, nil when none is,
// or the newest known was told or cannot be written down. Call it when there is
// room to tell it.
func (c *Client) ClaimNewer(ctx context.Context) (*Claim, error) {
	return c.claim(ctx, func() Version {
		r, err := c.readRecord()
		if err != nil || r.latest.Compare(c.running) <= 0 || r.latest.Compare(r.told) <= 0 {
			return Version{}
		}
		return r.latest
	}, func(v Version) error {
		r, _ := c.readRecord()
		if v.Compare(r.told) <= 0 {
			return nil
		}
		r.told = v
		return c.writeRecord(r)
	})
}

// claim takes the right to tell of what is, a version, if there still is one.
func (c *Client) claim(ctx context.Context, what func() Version, keep func(Version) error) (*Claim, error) {
	if !c.TakesPart() || what().IsZero() {
		return nil, nil
	}
	unlock, err := flock.Lock(ctx, filepath.Join(c.dir, noticeLock), c.lockWait)
	if err != nil {
		return nil, err
	}
	v := what() // another may have told it meanwhile
	if v.IsZero() {
		unlock()
		return nil, nil
	}
	// Where nothing can be written it would be told each time teletext starts
	if err := c.change(ctx, func(*record) bool { return true }); err != nil {
		unlock()
		return nil, err
	}
	var once sync.Once
	return &Claim{
		Version: v,
		Told: func() (err error) {
			once.Do(func() {
				defer unlock()
				err = c.tellOthers(func() error { return keep(v) })
			})
			return err
		},
		Leave: func() { once.Do(unlock) },
	}, nil
}

// tellOthers has keep write that something was told. It is not to be stopped by
// the end of the program.
func (c *Client) tellOthers(keep func() error) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.lockWait)
	defer cancel()
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return keep()
}
