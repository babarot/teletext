package tui

import (
	"context"
	_ "embed" // for the sample
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// The sample is a document that comes with the program and has all that the
// settings change. It is no tab, and none of the lists has it.
var (
	//go:embed sample/sample.md
	sampleText string
	//go:embed sample/picture.svg
	samplePicture string
)

func newSample() *document {
	return newDocument(Source{
		Name:   text.Const("Sample"),
		Images: map[string]string{"picture.svg": samplePicture},
		Read:   func(context.Context) (string, files.Stamp, error) { return sampleText, files.Stamp{}, nil },
	})
}

// samplePart is the heading of the sample below which one sees what a setting
// does, and empty for the start.
func samplePart(setting string) string {
	return map[string]string{
		"text.headings": "sample-heading", "code.frame": "code", "code.numbers": "code", "code.wrap": "code", "table.frame": "table",
		"details.start": "details", "images.size": "diagram", "end_space": "end",
	}[setting]
}

// sampleAt has the sample be read where a setting shows, once it is there.
func (m *model) sampleAt(setting string) {
	d, part := m.sample, samplePart(setting)
	if d.rows == nil {
		d.src.Heading = part
		return
	}
	d.held = &spot{head: true}
	if p, ok := d.doc.Target(part); ok && part != "" {
		d.held = &spot{at: p}
	}
	d.settle(m)
}

// toggleSample shows the sample in the place of the document, or that again.
func (p *panel) toggleSample(setting string) {
	m := p.m
	if p.sample = !p.sample; !p.sample {
		return
	}
	if m.sample == nil {
		m.sample = newSample()
	}
	m.sampleAt(setting)
}

// setSample has the document be on the screen that the panel asks for, and that
// of the tab without a panel, however it was closed.
func (m *model) setSample() tea.Cmd {
	var wants bool
	open := m.trying()
	if open {
		p, _ := m.over.box.Popup().(*panel)
		wants = p.sample
	}
	var cmd tea.Cmd
	switch {
	case wants && m.aside == nil:
		cmd = m.bring(m.sample, func() { m.aside = m.sample })
	case !wants && m.aside != nil:
		cmd = m.bring(m.shown, func() { m.aside = nil })
	}
	if !open && m.sample != nil {
		m.sample.drop()
		m.sample = nil
	}
	return cmd
}

// all are the documents that have rows, or may get some.
func (m *model) all() []*document {
	if m.aside == nil {
		return m.docs
	}
	return append(slices.Clone(m.docs), m.aside)
}
