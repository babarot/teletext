package formula

import "strings"

// functions are the commands that write their own name.
var functions = set(`arccos arcsin arctan arg cos cosh cot coth csc deg dim exp hom ker lg ln log sec sin sinh tan tanh`)

// tall are the commands of what does not fit in a line.
var tall = set(`frac dfrac tfrac cfrac genfrac binom dbinom tbinom over atop above choose brace brack
	overwithdelims atopwithdelims abovewithdelims begin end cr newline \ substack sideset stackrel buildrel
	overset underset overbrace underbrace overbracket underbracket limits displaystyle tag
	Big Bigl Bigm Bigr bigg biggl biggm biggr Bigg Biggl Biggm Biggr`)

// doubled are the letters of \mathbb that are symbols of their own, which most
// fonts have.
var doubled = map[string]string{
	"C": "ℂ", "H": "ℍ", "N": "ℕ", "P": "ℙ", "Q": "ℚ", "R": "ℝ", "Z": "ℤ",
}

type symbol struct {
	class class
	text  string
}

// symbols are the commands that stand for a character.
var symbols = symbolTable()

func symbolTable() map[string]symbol {
	out := map[string]symbol{
		// What has spaces in it, and signs, are apart from the lists below
		"{": {opening, "{"}, "}": {closing, "}"}, "|": {ordinary, "‖"},
		"%": {ordinary, "%"}, "#": {ordinary, "#"}, "&": {ordinary, "&"}, "$": {ordinary, "$"}, "_": {ordinary, "_"},
		"colon":  {comma, ":"},
		"!":      {ordinary, ""},
		"limsup": {big, "lim sup"}, "liminf": {big, "lim inf"}, "backslash": {ordinary, `\`},
	}
	for _, name := range []string{",", ";", ":", ">", " ", "\n", "\t", "quad", "qquad", "enspace", "thinspace", "medspace", "thickspace", "space", "nobreakspace"} {
		out[name] = symbol{space, " "}
	}
	for c, list := range map[class]string{
		big: `lim lim max max min min sup sup inf inf det det gcd gcd Pr Pr
			sum ∑ prod ∏ coprod ∐ int ∫ iint ∬ iiint ∭ oint ∮ bigcup ⋃ bigcap ⋂ bigvee ⋁ bigwedge ⋀
			bigoplus ⨁ bigotimes ⨂ bigsqcup ⨆`,
		ordinary: `alpha α beta β gamma γ delta δ epsilon ϵ varepsilon ε zeta ζ eta η theta θ vartheta ϑ iota ι
			kappa κ lambda λ mu μ nu ν xi ξ omicron ο pi π varpi ϖ rho ρ varrho ϱ sigma σ varsigma ς tau τ
			upsilon υ phi ϕ varphi φ chi χ psi ψ omega ω
			Gamma Γ Delta Δ Theta Θ Lambda Λ Xi Ξ Pi Π Sigma Σ Upsilon Υ Phi Φ Psi Ψ Omega Ω
			infty ∞ partial ∂ nabla ∇ hbar ℏ ell ℓ Re ℜ Im ℑ wp ℘ aleph ℵ emptyset ∅ varnothing ∅
			forall ∀ exists ∃ nexists ∄ neg ¬ lnot ¬ top ⊤ bot ⊥ angle ∠ triangle △ square □ prime ′
			circ ∘ degree ° dots … ldots … dotsc … dotso … cdots ⋯ dotsb ⋯ vdots ⋮ ddots ⋱
			vert | lvert | rvert | Vert ‖ lVert ‖ rVert ‖ checkmark ✓ dagger † ddagger ‡ S § P ¶
			clubsuit ♣ diamondsuit ♢ heartsuit ♡ spadesuit ♠ flat ♭ natural ♮ sharp ♯`,
		opening: `lbrace { langle ⟨ lfloor ⌊ lceil ⌈ lbrack [ lparen (`,
		closing: `rbrace } rangle ⟩ rfloor ⌋ rceil ⌉ rbrack ] rparen )`,
		binary: `pm ± mp ∓ times × div ÷ cdot ⋅ ast ∗ star ⋆ bullet ∙ cup ∪ cap ∩ setminus ∖ wedge ∧ land ∧
			vee ∨ lor ∨ oplus ⊕ ominus ⊖ otimes ⊗ oslash ⊘ odot ⊙ sqcup ⊔ sqcap ⊓ uplus ⊎ amalg ⨿ wr ≀ bmod mod`,
		relation: `le ≤ leq ≤ leqslant ⩽ ge ≥ geq ≥ geqslant ⩾ ne ≠ neq ≠ lt < gt > ll ≪ gg ≫ equiv ≡ sim ∼
			simeq ≃ approx ≈ cong ≅ propto ∝ prec ≺ succ ≻ preceq ⪯ succeq ⪰ doteq ≐ asymp ≍
			in ∈ notin ∉ ni ∋ subset ⊂ supset ⊃ subseteq ⊆ supseteq ⊇ subsetneq ⊊ supsetneq ⊋
			mid ∣ nmid ∤ parallel ∥ perp ⟂ vdash ⊢ dashv ⊣ models ⊨ vDash ⊨
			to → rightarrow → leftarrow ← gets ← leftrightarrow ↔ Rightarrow ⇒ Leftarrow ⇐ Leftrightarrow ⇔
			implies ⟹ impliedby ⟸ iff ⟺ mapsto ↦ longrightarrow ⟶ longleftarrow ⟵ longleftrightarrow ⟷
			Longrightarrow ⟹ Longleftarrow ⟸ Longleftrightarrow ⟺ longmapsto ⟼ hookrightarrow ↪ hookleftarrow ↩
			uparrow ↑ downarrow ↓ updownarrow ↕ Uparrow ⇑ Downarrow ⇓ nearrow ↗ searrow ↘ rightleftharpoons ⇌
			leadsto ⇝ rightsquigarrow ⇝ coloneqq ≔ therefore ∴ because ∵`,
	} {
		words := strings.Fields(list)
		for i := 0; i+1 < len(words); i += 2 {
			out[words[i]] = symbol{c, words[i+1]}
		}
	}
	return out
}

func set(names string) map[string]bool {
	out := map[string]bool{}
	for n := range strings.FieldsSeq(names) {
		out[n] = true
	}
	return out
}
