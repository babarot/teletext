package release

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"

	"github.com/babarot/teletext/internal/text"
)

// Version is the number of a release. The zero value is no version: 0.0.0 is
// what a teletext says that was built before the first release.
type Version struct{ major, minor, patch int }

var versionForm = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

// ParseVersion reads a version of three numbers, with or without a v before
// them. Any other form is an error, that of a pre-release too: nobody is to be
// sent to one. So is 0.0.0.
func ParseVersion(s string) (Version, error) {
	m := versionForm.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%.40q is not a version", s)
	}
	var n [3]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1]) // digits, and few of them
	}
	v := Version{n[0], n[1], n[2]}
	if v.IsZero() {
		return v, fmt.Errorf("%.40q is no version yet", s)
	}
	return v, nil
}

// IsZero reports whether v is no version.
func (v Version) IsZero() bool { return v == Version{} }

// Compare is negative when v is older than o, positive when it is newer, and 0
// when they are the same.
func (v Version) Compare(o Version) int {
	return cmp.Or(cmp.Compare(v.major, o.major), cmp.Compare(v.minor, o.minor), cmp.Compare(v.patch, o.patch))
}

// String is the version as its tag is called, v0.5.0.
func (v Version) String() string { return "v" + v.plain() }

// Line is String, for drawing it.
func (v Version) Line() text.Line { return text.Code(v.String()) }

// plain is the version as the files of the state directory have it, 0.5.0.
func (v Version) plain() string { return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch) }

// URL is the address of the page of the release v, or of all releases when v is
// zero.
func (v Version) URL() string {
	if v.IsZero() {
		return Page
	}
	return Page + "/tag/" + v.String()
}
