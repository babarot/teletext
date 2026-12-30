package tui

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/migemo"
)

// kana is a small dictionary.
const kana = "せってい\t設定\nかんじ\t漢字\t感じ\nけんさく\t検索\n"

// dictionaries has the settings name one of these, each of which takes a second to be
// read, and gives those that were opened.
func dictionaries(says map[string]string) (func(setup), *[]string) {
	opened := new([]string)
	return func(s setup) {
		with(s.world.t, "search.migemo_dict", "/dict")(s)
		s.options.Romaji = func(ctx context.Context, path string) (*migemo.Dict, error) {
			*opened = append(*opened, path)
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			src, ok := says[path]
			if !ok {
				return nil, &fs.PathError{Op: "stat", Path: path, Err: errors.New("no such\x1b file")}
			}
			return migemo.Parse(src)
		}
	}, opened
}

func TestFilterByRomaji(t *testing.T) {
	t.Parallel()
	dict, opened := dictionaries(map[string]string{"/dict": kana})
	in(t, 100, 30, "# The start\n", all(kelp(), dict), func(x *world) {
		x.keys("ctrl+p")
		x.pass(5 * time.Second)
		if len(*opened) > 0 {
			t.Error("the dictionary is read before anything is looked for")
		}
		x.types("settei")
		x.has("No matches")
		x.pass(time.Second) // and once it is there the list has more
		x.has("設定.md", "1/7")
		x.keys("enter")
		x.isOpen("a.md [設定.md]")
		x.keys("ctrl+p")
		x.types("kanji")
		if len(*opened) != 1 {
			t.Errorf("it is read again: %q", *opened)
		}
	})
}

func TestFilterWithoutDictionary(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", kelp(), func(x *world) {
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("settei")
		x.pass(time.Second)
		x.has("No matches")
		x.hasNot("Romaji")
	})
}

// TestNoDictionary tells once that the one of the settings cannot be used, for as
// long as one types.
func TestNoDictionary(t *testing.T) {
	t.Parallel()
	dict, opened := dictionaries(nil)
	in(t, 100, 30, "# The start\n", all(kelp(), dict), func(x *world) {
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("se")
		x.pass(time.Second)
		x.has("Romaji search is off: no such")
		x.types("tt")
		x.keys("down")
		x.has("Romaji search is off: no such")
		x.keys("esc")
		x.hasNot("Romaji")
		x.keys("ctrl+p")
		x.types("set")
		x.pass(time.Second)
		x.hasNot("Romaji")
		x.has("settle.md")
		if len(*opened) != 1 {
			t.Errorf("it is tried again: %q", *opened)
		}
	})
}

func TestDictionaryChanges(t *testing.T) {
	t.Parallel()
	dict, _ := dictionaries(map[string]string{"/dict": kana, "/other": "せっていちょう\t設\n"})
	in(t, 100, 30, "# The start\n", all(kelp(), func(s setup) {
		dict(s)
		s.options.Live = config.NewLive(config.Default())
	}), func(x *world) {
		x.sets("search.migemo_dict = '/gone'\n")
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("settei")
		x.sets("search.migemo_dict = '/dict'\n") // while the one before is read
		x.pass(time.Second)
		x.has("設定.md")
		x.hasNot("Romaji")
		x.sets("")
		x.has("No matches")
		x.sets("search.migemo_dict = '/other'\n")
		x.pass(time.Second)
		x.has("設定.md")
	})
}
