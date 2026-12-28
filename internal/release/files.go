package release

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/babarot/teletext/internal/flock"
	"github.com/babarot/teletext/internal/whole"
)

// The files in the state directory. Losing them does little harm: a release is
// told of once more, or an update is not.
const (
	recordFile = "release.json"
	lastFile   = "last_version"
	knownFile  = "known_settings"

	// lockFile is held while some small files are written, never while the
	// network is waited for. noticeLock is held by whoever is about to tell
	// something, and is taken before the other.
	lockFile   = "release.lock"
	noticeLock = "notice.lock"
)

// maxFile is the most that is read of one of the files.
const maxFile = 64 << 10

// record is what the looks found.
type record struct {
	checked time.Time // when GitHub was last asked
	latest  Version   // the newest release it told of
	told    Version   // the last release the user was told of
}

// recordJSON is a record as it is written.
type recordJSON struct {
	Checked time.Time `json:"checked_at,omitzero"`
	Latest  string    `json:"latest,omitempty"`
	Told    string    `json:"told,omitempty"`
}

// lock is for reading and writing the files as one step.
func (c *Client) lock(ctx context.Context) (unlock func(), err error) {
	return flock.Lock(ctx, filepath.Join(c.dir, lockFile), c.lockWait)
}

// change reads the record, has edit change it, and writes it when edit says so.
// No other teletext comes between.
func (c *Client) change(ctx context.Context, edit func(*record) bool) error {
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := context.Cause(ctx); err != nil {
		return err // a lock that is free is given all the same
	}
	r, _ := c.readRecord() // one that cannot be read is replaced
	if !edit(&r) {
		return nil
	}
	return c.writeRecord(r)
}

// readRecord is the record, empty when there is none or it cannot be read.
func (c *Client) readRecord() (record, error) {
	b, err := c.read(recordFile)
	if err != nil || b == nil {
		return record{}, err
	}
	var in recordJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return record{}, fmt.Errorf("%s: %w", recordFile, err)
	}
	r := record{checked: in.Checked}
	// One that is no version is as good as none
	r.latest, _ = ParseVersion(in.Latest)
	r.told, _ = ParseVersion(in.Told)
	return r, nil
}

func (c *Client) writeRecord(r record) error {
	out := recordJSON{Checked: r.checked.UTC()}
	if !r.latest.IsZero() {
		out.Latest = r.latest.plain()
	}
	if !r.told.IsZero() {
		out.Told = r.told.plain()
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return c.write(recordFile, string(b)+"\n")
}

// readLast is the newest version whose update was told, zero without an error
// when there is no such file.
func (c *Client) readLast() (Version, error) {
	b, err := c.read(lastFile)
	if err != nil || b == nil {
		return Version{}, err
	}
	v, err := ParseVersion(strings.TrimSpace(string(b)))
	if err != nil {
		return Version{}, fmt.Errorf("%s: %w", lastFile, err)
	}
	return v, nil
}

func (c *Client) writeLast(v Version) error { return c.write(lastFile, v.plain()+"\n") }

var settingName = regexp.MustCompile(`^[a-z0-9_.-]+$`)

// readKnown are the settings that were there up to now, none when that is not
// known. A line that cannot be the name of one is left out.
func (c *Client) readKnown() ([]string, error) {
	b, err := c.read(knownFile)
	if err != nil {
		return nil, err
	}
	var out []string
	for line := range strings.Lines(string(b)) {
		if name := strings.TrimSpace(line); settingName.MatchString(name) {
			out = append(out, name)
		}
	}
	return out, nil
}

func (c *Client) writeKnown(names []string) error {
	return c.write(knownFile, strings.Join(names, "\n")+"\n")
}

func (c *Client) read(name string) ([]byte, error) {
	return whole.Read(filepath.Join(c.dir, name), maxFile)
}

func (c *Client) write(name, s string) error {
	return whole.Write(filepath.Join(c.dir, name), []byte(s))
}
