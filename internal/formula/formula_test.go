package formula

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestInline(t *testing.T) {
	for _, tt := range []struct {
		src, want string
		form      Form
	}{
		// Letters, numbers and signs
		{`x`, "x", Text},
		{`42`, "42", Text},
		{`3.14`, "3.14", Text},
		{`1,000`, "1,000", Text},
		{`f(x, y)`, "f(x, y)", Text},
		{`f(x,y)`, "f(x, y)", Text},
		{`x^2+y^2=z^2`, "x² + y² = z²", Text},
		{`-1`, "-1", Text},
		{`a - b`, "a - b", Text},
		{`a=-b`, "a = -b", Text},
		{`(-1)`, "(-1)", Text},
		{`x<y`, "x < y", Text},
		{`n!`, "n!", Text},
		{`a/b`, "a/b", Text},
		{`速度 = 10`, "速度 = 10", Text},
		{`f'(x)`, "f′(x)", Text},
		{`f''`, "f″", Text},
		{`{a}{b}`, "ab", Text},
		{`50\%`, "50%", Text},
		{`\{1,2\}`, "{1,2}", Text},
		{"x % a comment\n+ y", "x + y", Text},

		// Commands
		{`\alpha`, "α", Text},
		{`\alpha\beta`, "αβ", Text},
		{`2\pi r`, "2πr", Text},
		{`a \leq b`, "a ≤ b", Text},
		{`f \colon X \to Y`, "f: X → Y", Text},
		{`a \times b`, "a × b", Text},
		{`x \in \mathbb{R}`, "x ∈ ℝ", Text},
		{`\mathbb R`, "ℝ", Text},
		{`O(n \log n)`, "O(n log n)", Text},
		{`\sin(x)`, "sin(x)", Text},
		{`\log_2 n`, "log₂ n", Text},
		{`1, \ldots, n`, "1, …, n", Text},
		{`a\,b`, "a b", Text},
		{`a\quad b`, "a b", Text},
		{`a~b`, "a b", Text},
		{`\text{if } x`, "if x", Text},
		{`1\text{ }1/2`, "1 1/2", Text},
		{`1{\quad 1}/2`, "1 1/2", Text},
		{`1{\text{ }1}/2`, "1 1/2", Text},
		{`1{\,1}/2`, "1 1/2", Text},
		{`{1\,}{\,1}/2`, "1 1/2", Text},
		{`{}{\,1} + {\,1}`, "1 + 1", Text},
		{`\text{1~1/2}`, "1 1/2", Text},
		{`\operatorname{sin h}(x)`, "sinh(x)", Text},
		{`e^{\sinh(x)}`, "eˢⁱⁿʰ⁽ˣ⁾", Text},
		{`x^{\, 2 }`, "x²", Text},
		{`\mathbb{ {N} }`, "ℕ", Text},
		{"1\\text%\n{ }2", "1 2", Text},
		{"1\\text% a\n{}2", "12", Text},
		{`\text{速さ v}`, "速さ v", Text},
		{`\mathrm{km}`, "km", Text},
		{`\operatorname{rank} A`, "rank A", Text},
		{`\left( x \right)`, "(x)", Text},
		{`\left. x \right|`, "x|", Text},
		{`\sqrt{2}`, "√2", Text},
		{`\sqrt x`, "√x", Text},
		{`3\sqrt{2} + 1`, "3√2 + 1", Text},
		{`(\sqrt{2})`, "(√2)", Text},
		{`x' '`, "x″", Text},
		{`\backslash`, `\`, Text},
		{`\checkmark\dagger\sharp`, "✓†♯", Text},
		{`\limsup`, "lim sup", Text},
		{`\infty`, "∞", Text},
		{`\sum`, "∑", Text},

		// Scripts
		{`x_i`, "xᵢ", Text},
		{`x_1^2`, "x₁²", Text},
		{`x^2_1`, "x₁²", Text},
		{`x^{n+1}`, "xⁿ⁺¹", Text},
		{`a_{n-1}`, "aₙ₋₁", Text},
		{`x^ 2`, "x²", Text},
		{`{}^2`, "²", Text},
		{`90^\circ`, "90°", Text},
		{`x^\prime`, "x′", Text},

		// What only a picture can show
		{`\sqrt{2}3`, "", Picture},
		{`\sqrt{2}x`, "", Picture},
		{`{a\sqrt{2}}3`, "", Picture},
		{`\mathrm{\sqrt{2}}3`, "", Picture},
		{`\sqrt{x}^2`, "", Picture},
		{`\text{m }^2`, "", Picture},
		{`x\,^2`, "", Picture},
		{`{10^2}^3`, "", Picture},
		{`e^{\sin h(x)}`, "", Picture},
		{`x^{1\quad 2}`, "", Picture},
		{`\operatorname{a~b}`, "", Picture},
		{`\mathbb{\mathrm{R}}`, "", Picture},
		{`\mathbb{\text{R}}`, "", Picture},
		{`\sqrt{4}!`, "", Picture},
		{`\sqrt{4}\,!`, "", Picture},
		{`10^2{}^3`, "", Picture},
		{`10^2\!^3`, "", Picture},
		{`\mathrm{10^2}^3`, "", Picture},
		{`{ab_1}_2`, "", Picture},
		{`{10_2}^3`, "10₂³", Text},
		{`x~'`, "", Picture},
		{`x'\text{}'`, "", Picture},
		{`\sqrt{x}_1`, "", Picture},
		{`\sqrt{x}'`, "", Picture},
		{`\sqrt{x}(y)`, "", Picture},
		{`x_b`, "", Picture},
		{`x^\alpha`, "", Picture},
		{`x^{y^2}`, "", Picture},
		{`\sum_{i=1}^n x_i`, "", Picture},
		{`\int_0^1 f`, "", Picture},
		{`\lim_{x \to 0} f`, "", Picture},
		{`\hat{x}`, "", Picture},
		{`\mathbf{x}`, "", Picture},
		{`\mathcal{L}`, "", Picture},
		{`\mathbb{A}`, "", Picture},
		{`\sqrt{x+1}`, "", Picture},
		{`\sqrt[3]{2}`, "", Picture},
		{`\unheard`, "", Picture},
		{`\color{red} x`, "", Picture},

		// What is too tall for a line
		{`\frac{1}{2}`, "", Source},
		{`\frac12`, "", Source},
		{`x^{\frac{1}{2}}`, "", Source},
		{`\hat{x} + \dfrac{1}{2}`, "", Source},
		{`a \over b`, "", Source},
		{`\binom{n}{k}`, "", Source},
		{`\begin{pmatrix} a & b \end{pmatrix}`, "", Source},
		{`a \\ b`, "", Source},
		{`\sum\limits_{i} x`, "", Source},
		{`\overset{a}{b}`, "", Source},
		{`\Bigl( x \Bigr)`, "", Source},

		// What is no formula, and the drawing process is to say so
		{``, "", Source},
		{`  `, "", Source},
		{`{x`, "", Source},
		{`x}`, "", Source},
		{`x^`, "", Source},
		{`x^2^3`, "", Source},
		{"\xc2 \x9b", "", Source},
		{`x_1_2`, "", Source},
		{`\left( x`, "", Source},
		{`x \right)`, "", Source},
		{`a & b`, "", Source},
		{`\`, "", Source},
		{`x \text{`, "", Source},
		{strings.Repeat("{", 1000) + "x" + strings.Repeat("}", 1000), "", Source},
		{strings.Repeat(`\text{a`, 1000) + strings.Repeat("}", 1000), "", Source},
		{strings.Repeat(`\operatorname{a`, 1000) + strings.Repeat("}", 1000), "", Source},
	} {
		got, form := Inline(tt.src)
		if got != tt.want || form != tt.form {
			t.Errorf("%.60q: got %q, %v; want %q, %v", tt.src, got, form, tt.want, tt.form)
		}
	}
}

// TestSymbols checks that no name got the character of another: each has one
// character, or is a word that is written as such.
func TestSymbols(t *testing.T) {
	for name, s := range symbols {
		if utf8.RuneCountInString(s.text) == 1 || s.text == name {
			continue
		}
		switch name {
		case "!", "limsup", "liminf", "bmod":
		default:
			t.Errorf("%q is %q", name, s.text)
		}
	}
	for name := range symbols {
		if functions[name] || tall[name] {
			t.Errorf("%q is in two lists", name)
		}
	}
}

// TestTime checks that no formula takes the viewer long: that the time grows
// with the length and no faster. One eight times as long would take 64 times as
// long if it grew with the square. It is tried again when it seems to, as the
// machine may have been busy with something else.
func TestTime(t *testing.T) {
	for _, part := range []string{"x", "{", "{x}", "x^2", "x_", `\alpha`, `\text{a}`, `\text{a`, `\left(`, `\sqrt`, "%\n", " ", "'", "' ", `'\text{}`, "^", `\`} {
		took := func(n int) time.Duration {
			src := strings.Repeat(part, n)
			start := time.Now()
			Inline(src)
			return time.Since(start)
		}
		tooLong := func() bool {
			long := took(200_000)
			return long > time.Second/2 && long > 30*max(took(25_000), took(25_000))
		}
		tries := 3
		for tries > 0 && tooLong() {
			tries--
		}
		if tries == 0 {
			t.Fatalf("%q: the time grows faster than the length", part)
		}
	}
}

// digits counts the digits in s, the small ones as well.
func digits(s string) int {
	n := 0
	for _, r := range s {
		if strings.ContainsRune("0123456789⁰¹²³⁴⁵⁶⁷⁸⁹₀₁₂₃₄₅₆₇₈₉", r) {
			n++
		}
	}
	return n
}

func FuzzInline(f *testing.F) {
	for _, s := range []string{`x^2_1`, `\left(\frac{1}{2}\right)`, `\text{a{b}c}`, `\mathbb{R}'`, "\xff^\xfe", `\sqrt\sqrt2`, `\text{m }^2`, `\operatorname{a}_1\,2`, `\left(1\right)^2`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		got, form := Inline(src)
		if (form == Text) != (got != "") {
			t.Errorf("%q: %q as %v", src, got, form)
		}
		if strings.ContainsAny(got, "\n\r") {
			t.Errorf("%q: more than a line: %q", src, got)
		}
		if form == Text && !strings.Contains(src, "%") && digits(got) != digits(src) {
			t.Errorf("%q: a number got lost: %q", src, got)
		}
		for _, r := range got {
			if r < ' ' && !strings.ContainsRune(src, r) {
				t.Errorf("%q: %q was not in it", src, r)
			}
		}
	})
}
