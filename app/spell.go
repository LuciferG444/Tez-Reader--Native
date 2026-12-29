package main

import (
	"image"
	"slices"
	"strings"
	"unicode"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

/* Spelling at the desk. The words come from the checker that is part of
   Windows, in the language of the computer. A word is asked about once. */

type speller struct {
	known map[string]bool // true for a word that looks wrong
	next  []string
	busy  bool
}

type wordAt struct {
	a, b int
	s    string
}

// wordsOf lists the words that can be checked: Latin letters, with no digits.
func wordsOf(t []ch) (l []wordAt) {
	for i := 0; i < len(t); {
		if !isWord(t[i].r) {
			i++
			continue
		}
		a := i
		for i < len(t) && isWord(t[i].r) {
			i++
		}
		b := i
		quote := func(r rune) bool { return r == '\'' || r == '’' }
		for a < b && quote(t[a].r) {
			a++
		}
		for a < b && quote(t[b-1].r) {
			b--
		}
		var s strings.Builder
		ok := b-a > 1
		for _, c := range t[a:b] {
			switch {
			case quote(c.r):
				s.WriteByte('\'')
			case unicode.Is(unicode.Latin, c.r) || unicode.IsMark(c.r):
				s.WriteRune(c.r)
			default:
				ok = false
			}
		}
		if ok {
			l = append(l, wordAt{a, b, s.String()})
		}
	}
	return
}

// wrong tells if a word looks misspelled. A new word is looked up behind the
// page, and counts as right until then.
func (u *ui) wrong(s string) bool {
	k := &u.spell
	if bad, ok := k.known[s]; ok {
		return bad
	}
	if k.known == nil {
		k.known = map[string]bool{}
	}
	k.known[s] = false
	k.next = append(k.next, s)
	if !k.busy {
		k.busy = true
		u.later(u.lookUp)
	}
	return false
}

func (u *ui) lookUp() {
	k := &u.spell
	l := k.next
	if len(l) == 0 {
		k.busy = false
		return
	}
	k.next = nil
	bge(u, func() ([]string, error) { return sysSpell(l) }, func(bad []string, err error) {
		for _, s := range bad {
			k.known[s] = true
		}
		if err != nil { // this computer has no checker for its language
			k.next = nil
		}
		u.lookUp()
	})
}

// names are the words of the characters, which no dictionary has.
func (w *writer) names() map[string]bool {
	m := map[string]bool{}
	for _, c := range w.n.Characters {
		for _, s := range strings.FieldsFunc(c.Name+" "+c.Alias, func(r rune) bool { return !isWord(r) }) {
			m[strings.ToLower(s)] = true
		}
	}
	return m
}

func (e *wedit) misspelled(i int) (l []wordAt) {
	if e.names == nil {
		return
	}
	for _, x := range wordsOf(e.d.ps[i].t) {
		// The word being written is left alone.
		if e.focused && e.d.b.p == i && e.d.b.i == x.b && e.d.b.i == len(e.d.ps[i].t) {
			continue
		}
		s := strings.TrimSuffix(strings.ToLower(x.s), "'s")
		if !e.names[s] && e.u.wrong(x.s) {
			l = append(l, x)
		}
	}
	return
}

// wave underlines a word.
func wave(gtx C, r image.Rectangle, e *wedit) {
	defer op.Offset(image.Pt(r.Min.X, r.Max.Y-gtx.Dp(3))).Push(gtx.Ops).Pop()
	h, w := float32(gtx.Dp(2)), float32(r.Dx())
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(0, h))
	up := true
	for x := h; x < w; x += h {
		y := h
		if up {
			y = 0
		}
		up = !up
		p.LineTo(f32.Pt(x, y))
	}
	paint.FillShape(gtx.Ops, e.u.p.err, clip.Stroke{Path: p.End(), Width: gtx.Metric.PxPerDp * 1.1}.Op())
}

// openMenu shows the menu of the desk, with better spellings on top.
func (w *writer) openMenu() {
	u, e := w.u, w.e
	rest := w.editMenu()
	at := e.d.b
	if e.d.has() {
		u.open(rest)
		return
	}
	i := slices.IndexFunc(e.misspelled(at.p), func(x wordAt) bool { return x.a <= at.i && at.i <= x.b })
	if i < 0 {
		u.open(rest)
		return
	}
	x := e.misspelled(at.p)[i]
	rev := e.d.rev
	bge(u, func() ([]string, error) { return sysSuggest(x.s) }, func(l []string, _ error) {
		if w.e != e || e.d.rev != rev {
			return
		}
		var m []entry
		for _, s := range l[:min(6, len(l))] {
			m = append(m, entry{label: s, do: func() {
				if w.e != e || e.d.rev != rev {
					return
				}
				e.focus()
				e.d.set(pos{at.p, x.a}, pos{at.p, x.b})
				e.d.insert(s, "")
				e.did()
			}})
		}
		if m == nil {
			m = []entry{{label: "No suggestions"}}
		}
		m = append(m, entry{}, entry{label: "Add “" + short(x.s, 24) + "” to the dictionary", do: func() {
			u.spell.known[x.s] = false
			e.focus()
			bg(u, func() (none, error) { return none{}, sysLearn(x.s) }, func(none) {})
		}}, entry{label: "Ignore it for now", do: func() { u.spell.known[x.s] = false; e.focus() }}, entry{})
		u.open(append(m, rest...))
	})
}
