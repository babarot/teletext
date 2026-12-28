package tui

import (
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// bookmark is a place that the user wants to find again.
type bookmark struct {
	id   string
	made int64 // in milliseconds
	at   doc.Place
	// mine tells that it was added or moved here, so that it is to be written.
	mine bool
}

func (m *model) notKept(why text.Line) {
	m.warn(aboutBookmarks, text.Concat(text.Const("Bookmark not kept: "), why))
}
