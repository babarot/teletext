package doc

import (
	"runtime"
	"strings"
	"testing"
)

// TestSize compares what is told of the memory with what is taken. It runs beside
// no other test, as they would be counted.
func TestSize(t *testing.T) {
	heap := func() int {
		runtime.GC()
		runtime.GC()
		var is runtime.MemStats
		runtime.ReadMemStats(&is)
		return int(is.HeapAlloc)
	}
	for name, part := range map[string]string{
		"text":  "Some words that are **strong**, a `code` and [a link](to.md).\n\n",
		"long":  strings.Repeat("Words after words. ", 300) + "\n\n",
		"items": "- [one](one.md)\n- two\n  - three\n\n",
		"table": "| a | b | c |\n|---|---|---|\n" + strings.Repeat("| one | two words | three |\n", 40) + "\n",
		"code":  "```go\n" + strings.Repeat("\tx := y\n", 20) + "```\n\n",
	} {
		src := strings.Repeat(part, 1<<20/len(part))
		was := heap()
		d, err := Parse(t.Context(), src)
		if err != nil {
			t.Fatal(err)
		}
		takes := heap() - was
		if is := float64(d.Size()) / float64(takes); is < 0.5 || is > 2 {
			t.Errorf("%s: %d bytes are told, and it takes %d", name, d.Size(), takes)
		}
		runtime.KeepAlive(d)
		runtime.KeepAlive(src)
	}
}
