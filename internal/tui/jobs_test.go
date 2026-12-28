package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestJobsEnd has each job let go of its context once it is done. Those that do
// not are kept until the program ends.
func TestJobsEnd(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, "# A\n\n```go\nfunc a\n```\n", nil, func(x *world) {
		d := x.m.shown
		done := func(what string, j *job) {
			t.Helper()
			if j == nil {
				t.Fatalf("no %s has begun", what)
			}
			if x.pass(5 * time.Second); j.ctx.Err() == nil {
				t.Errorf("a %s that is done keeps its context", what)
			}
		}
		x.do(d.check(x.m))
		done("check", d.checking)
		x.do(d.open(x.m))
		done("reading", d.loading)
		j := d.looking
		x.disk.write("# B\n\n```go\nfunc b\n```\n")
		done("look", j)
		x.send(tea.WindowSizeMsg{Width: 70, Height: 20})
		if d.laying == nil {
			t.Fatal("no layout has begun")
		}
		done("layout", d.laying.job)
		clear(d.found)
		x.do(d.findSyntax(x.m))
		if d.finding == nil {
			t.Fatal("no search for the syntax has begun")
		}
		done("search for the syntax", d.finding.job)
	})
	slow, _ := dictionaries(nil) // which there is none of
	in(t, 80, 20, "# A\n", slow, func(x *world) {
		x.send(tea.KeyPressMsg{Code: '/', Text: "/"})
		x.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
		read, sought := x.m.romaji.reading, x.m.search.job
		if read == nil || sought == nil {
			t.Fatalf("the dictionary is read: %v, and it is searched: %v", read != nil, sought != nil)
		}
		if x.pass(5 * time.Second); read.ctx.Err() == nil {
			t.Error("the dictionary that is read keeps its context")
		}
		if sought.ctx.Err() == nil {
			t.Error("a search that is done keeps its context")
		}
	})
}
