package doc

import (
	_ "embed"
	"slices"
	"strings"
	"testing"
)

// walkthrough is a document as people write them, with every kind of block
// that is common.
//
//go:embed testdata/walkthrough.md
var walkthrough string

func TestWalkthrough(t *testing.T) {
	d := mustParse(t, walkthrough)
	check(t, d)
	if whys(d) != 0 {
		t.Error("a part of it is shown as it is written")
	}
	kinds, alerts, langs, tasks := map[Kind]int{}, map[Alert]int{}, map[string]int{}, map[Task]int{}
	for b := range d.All() {
		kinds[b.Kind]++
		alerts[b.Alert]++
		tasks[b.Task]++
		if b.Kind == Code {
			langs[b.Lang]++
		}
	}
	for _, k := range []Kind{Front, Heading, Paragraph, Picture, List, Item, Code, Table, Quote, Details, Rule} {
		if kinds[k] == 0 {
			t.Errorf("there is no %s", kindNames[k])
		}
	}
	for _, a := range []Alert{Note, Tip, Important, Warning, Caution} {
		if alerts[a] != 1 {
			t.Errorf("there are %d of alert %d", alerts[a], a)
		}
	}
	for _, l := range []string{"toml", "sh", "json", "go", "diff"} {
		if langs[l] == 0 {
			t.Errorf("there is no code in %s", l)
		}
	}
	if len(langs) != 5 || tasks[Done] != 2 || tasks[Todo] != 2 || len(d.Headings) != 13 || len(d.Links) != 5 {
		t.Errorf("got %v, %v, %d headings, %d links", langs, tasks, len(d.Headings), len(d.Links))
	}

	want := "次に、遅かった要求を1つ選び、その要求が通った場所を順にたどります。The two files do not have to use the same format. どこで時間を使ったかが分かれば、直す場所も決まります。"
	if !slices.ContainsFunc(d.Blocks, func(b *Block) bool { return b.Text == want }) {
		t.Error("the lines in Japanese are not joined as they are read")
	}

	lines := strings.Split(d.Source(), "\n")
	for _, word := range []string{"1.2 million", "have to use", "Slow requests?", "rolled out", "limit = 200", "s.query", "s.Orders(ctx, ids)", "171 ms",
		"The cause", "clocks", "always was?", "--compare", "the config file", "Set a limit", "First steps"} {
		found := false
		for b := range d.All() {
			if at := strings.Index(b.Text, word); at >= 0 {
				found = true
				if line := lines[d.LineOf(Place{Key: b.Key, Off: at})-1]; !strings.Contains(line, word) {
					t.Errorf("%q is said to be on the line %q", word, line)
				}
			}
		}
		if !found {
			t.Errorf("%q is not read", word)
		}
	}
}

// TestWalkthroughChanged edits the document in a few places, as someone does
// while it is open.
func TestWalkthroughChanged(t *testing.T) {
	old := mustParse(t, walkthrough)
	now := mustParse(t, strings.NewReplacer(
		"# An example: finding", "New at the top.\n\n# An example of finding",
		"- Pages that were not slow", "- Pages that were as fast as ever\n- Something else",
		"<details>\n<summary>What if", "<details>\n<summary>Is it new?</summary>\n\nNo.\n\n</details>\n\n<details>\n<summary>What if",
	).Replace(walkthrough))
	m := checkMatch(t, old, now)
	for b := range old.All() {
		n := m.Block(b)
		switch {
		case n == nil:
			t.Errorf("%s %.40q is gone", kindNames[b.Kind], b.Text)
		case n.Text != b.Text && b.Kind != Heading && !strings.HasPrefix(b.Text, "Pages that"):
			t.Errorf("%.40q became %.40q", b.Text, n.Text)
		case n.Open != b.Open:
			t.Errorf("%.40q is folded otherwise", b.Text)
		}
	}
}
