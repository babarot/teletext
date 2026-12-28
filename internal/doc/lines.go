package doc

import "strings"

const (
	// mostLines and mostBytes are how much of two versions is compared line by
	// line, both together. One line of a larger text is as good as any other.
	mostLines, mostBytes = 200_000, 16 << 20
	// linesDeep is how often what is between two lines that were found is
	// compared once more.
	linesDeep = 8
)

// Lines are lines next to each other, from one up to another, which is not one of
// them.
type Lines struct{ From, To int }

// NewLines finds the lines of now, counted from 0, that are not in old in the same
// order. Where lines were only taken away, From and To are both the one that
// stands there now. Without ok there are too many to compare.
//
// What there is one of in both versions is found first, as much of it as is still
// in order, and then the same between those. It is not always the least that can
// have changed, but takes hardly longer than to read the two.
func NewLines(old, now string) (out []Lines, ok bool) {
	if len(old)+len(now) > mostBytes || strings.Count(old, "\n")+strings.Count(now, "\n") > mostLines {
		return nil, false
	}
	c := lineChange{old: strings.Split(old, "\n"), now: strings.Split(now, "\n")}
	c.between(0, len(c.old), 0, len(c.now), linesDeep)
	return c.out, true
}

type lineChange struct {
	old, now []string
	out      []Lines
}

// between compares the lines from a up to b with those from i up to j.
func (c *lineChange) between(a, b, i, j, deep int) {
	for a < b && i < j && c.old[a] == c.now[i] {
		a, i = a+1, i+1
	}
	for a < b && i < j && c.old[b-1] == c.now[j-1] {
		b, j = b-1, j-1
	}
	if a == b && i == j {
		return
	}
	var both [][2]int
	if a < b && i < j && deep > 0 {
		both = inSequence(c.ones(a, b, i, j))
	}
	if len(both) == 0 {
		c.out = append(c.out, Lines{i, j})
		return
	}
	for _, p := range both {
		c.between(a, p[0], i, p[1], deep-1)
		a, i = p[0]+1, p[1]+1
	}
	c.between(a, b, i, j, deep-1)
}

// ones are the lines that there is one of in both.
func (c *lineChange) ones(a, b, i, j int) [][2]int {
	type seen struct{ old, now, at int }
	all := make(map[string]*seen, j-i)
	for n := i; n < j; n++ {
		s := all[c.now[n]]
		if s == nil {
			s = &seen{at: n}
			all[c.now[n]] = s
		}
		s.now++
	}
	for n := a; n < b; n++ {
		if s := all[c.old[n]]; s != nil {
			s.old++
		}
	}
	var out [][2]int
	for n := a; n < b; n++ {
		if s := all[c.old[n]]; s != nil && s.old == 1 && s.now == 1 {
			out = append(out, [2]int{n, s.at})
		}
	}
	return out
}
