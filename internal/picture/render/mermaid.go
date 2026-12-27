package render

import (
	_ "embed"
	"errors"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/dop251/goja"
)

// pele is the script that makes an SVG out of the text of a diagram.
//
//go:embed pele/pele.global.js
var pele string

// maxCalls is how deep the calls of the script may go.
const maxCalls = 4000

const (
	noDiagram      = Failure("Not a kind of diagram that can be drawn")
	diagramMistake = Failure("The diagram has a mistake")
	diagramSize    = Failure("The diagram is too large")
	tooDeep        = Failure("Nested too deeply")
)

// mermaid draws Mermaid diagrams. Reading the script takes far longer than a
// diagram does, so it is read once.
type mermaid struct {
	images *images
	vm     *goja.Runtime // nil until the first diagram
	render goja.Callable
	with   goja.Value // the options
}

func (m *mermaid) start() error {
	if m.vm != nil {
		return nil
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCalls)
	if _, err := vm.RunScript("pele", pele); err != nil {
		return err
	}
	render, ok := goja.AssertFunction(vm.Get("pele").ToObject(vm).Get("render"))
	if !ok {
		return errors.New("the script has no render")
	}
	// It makes boxes as wide as their text, for which it has the widths of one
	// font only
	const bold = 1
	measurer := vm.NewObject()
	if err := measurer.Set("width", func(text string, size float64, style int) float64 {
		return m.images.fonts.width(text, style&bold != 0) * size
	}); err != nil {
		return err
	}
	options := vm.NewObject()
	if err := options.Set("measurer", measurer); err != nil {
		return err
	}
	m.vm, m.render, m.with = vm, render, options
	return nil
}

func (m *mermaid) draw(r Request, source []byte) (Picture, error) {
	drawn := false
	defer func() {
		if !drawn {
			m.vm = nil // it stopped halfway, so nothing is known of its state
		}
	}()
	m.images.fonts.use(r.Fonts)
	if err := m.start(); err != nil {
		return Picture{}, err
	}
	v, err := m.render(goja.Undefined(), m.vm.ToValue(string(source)), m.with)
	if err != nil {
		if exception, ok := errors.AsType[*goja.Exception](err); ok {
			drawn = true
			return Picture{}, m.failure(exception, string(source))
		}
		if _, ok := errors.AsType[*goja.StackOverflowError](err); ok {
			return Picture{}, tooDeep
		}
		return Picture{}, err
	}
	svg := v.ToObject(m.vm).Get("svg").String()
	drawn = true
	return m.images.svg(r, []byte(paint(svg, r.Colors)))
}

// failure is what is told of an error of the script. Its message has text of
// the diagram in it, so it is not used.
func (m *mermaid) failure(e *goja.Exception, source string) Failure {
	thrown, ok := e.Value().(*goja.Object)
	if !ok {
		return diagramMistake
	}
	text := func(name string) string {
		if v := thrown.Get(name); v != nil {
			return v.String()
		}
		return ""
	}
	switch text("code") {
	case "unsupported-diagram":
		return noDiagram
	case "limit":
		if strings.Contains(text("message"), "nested") {
			return tooDeep
		}
		return diagramSize
	}
	// One at the end is told of a line after the last
	lines := strings.Count(strings.TrimRight(source, "\r\n\t "), "\n") + 1
	if n, err := strconv.Atoi(text("line")); err == nil && n > 0 {
		return Failure(fmt.Sprintf("The diagram has a mistake in line %d", min(n, lines)))
	}
	return diagramMistake
}

// paint writes colors into an SVG of the script, which has variables of CSS in
// their place. The renderer does not know those, nor color-mix. Only tags are
// looked at: a label may well be about CSS.
func paint(svg string, colors Colors) string {
	p := painter{
		"--pele-bg":          hex(colors.Back),
		"--pele-fg":          hex(colors.Text),
		"--pele-muted":       hex(colors.Muted),
		"--pele-line":        hex(colors.Line),
		"--pele-border":      hex(colors.Frame),
		"--pele-surface":     hex(colors.Surface),
		"--pele-surface-alt": hex(colors.SurfaceAlt),
	}
	var b strings.Builder
	first := true
	for {
		start := strings.IndexByte(svg, '<')
		if start < 0 {
			break
		}
		size := strings.IndexByte(svg[start:], '>')
		if size < 0 {
			break
		}
		tag := svg[start : start+size]
		if first {
			// The outermost element gives short names to the others
			first = false
			p.declare(tag)
		}
		b.WriteString(svg[:start])
		p.expand(&b, tag, 0)
		svg = svg[start+size:]
	}
	b.WriteString(svg)
	return b.String()
}

func hex(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// painter are the values of variables, by their names.
type painter map[string]string

func (p painter) declare(tag string) {
	_, style, _ := strings.Cut(tag, ` style="`)
	style, _, _ = strings.Cut(style, `"`)
	for part := range strings.SplitSeq(style, ";") {
		name, value, ok := strings.Cut(part, ":")
		if _, set := p[name]; ok && !set && strings.HasPrefix(name, "--") {
			p[name] = value
		}
	}
}

const (
	variable = "var("
	mix      = "color-mix("
)

// expand writes s with the values in the place of variables and mixtures.
// Those inside another are followed to a depth that is never needed.
func (p painter) expand(b *strings.Builder, s string, depth int) {
	for {
		at, call := strings.Index(s, variable), variable
		if i := strings.Index(s, mix); i >= 0 && (at < 0 || i < at) {
			at, call = i, mix
		}
		if at < 0 {
			break
		}
		inside, after, ok := balanced(s[at+len(call):])
		if !ok {
			break
		}
		b.WriteString(s[:at])
		s = after
		switch {
		case depth > 8:
			b.WriteString("none")
		case call == mix:
			var parts strings.Builder
			p.expand(&parts, inside, depth+1)
			b.WriteString(mixed(parts.String()))
		default:
			name, other, has := strings.Cut(inside, ",")
			value, known := p[strings.TrimSpace(name)]
			switch {
			case known:
				p.expand(b, value, depth+1)
			case has:
				p.expand(b, strings.TrimSpace(other), depth+1)
			default:
				b.WriteString("none")
			}
		}
	}
	b.WriteString(s)
}

// balanced cuts s at the parenthesis that closes one opened before it.
func balanced(s string) (inside, after string, ok bool) {
	open := 1
	for i := range len(s) {
		switch s[i] {
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return s[:i], s[i+1:], true
			}
		}
	}
	return "", "", false
}

// mixed is the color of color-mix(in srgb,#rrggbb p%,#rrggbb).
func mixed(s string) string {
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return "none"
	}
	var a, b [3]uint8
	var percent float64
	if _, err := fmt.Sscanf(parts[1], "#%02x%02x%02x %g%%", &a[0], &a[1], &a[2], &percent); err != nil {
		return "none"
	}
	if _, err := fmt.Sscanf(parts[2], "#%02x%02x%02x", &b[0], &b[1], &b[2]); err != nil {
		return "none"
	}
	f := min(max(percent/100, 0), 1)
	for i := range a {
		a[i] = uint8(math.Round(float64(a[i])*f + float64(b[i])*(1-f)))
	}
	return hex(color.RGBA{a[0], a[1], a[2], 255})
}
