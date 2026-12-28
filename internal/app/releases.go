package app

import (
	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/version"
)

// releases is what this build knows about the releases. state is the state
// directory.
func (b Build) releases(state string) *release.Client {
	o := release.Options{Dir: state, Running: version.Version, Released: version.IsRelease(), Changelog: b.Changelog}
	if as := b.as; as != nil {
		o.Running, o.Released, o.Site, o.Files = as.version, true, as.site, as.files
	}
	return release.New(o)
}

// shown is the version as the screen has it.
func (b Build) shown() string {
	if b.as != nil {
		return "v" + b.as.version
	}
	return version.Shown()
}
