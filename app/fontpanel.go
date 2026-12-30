package main

import (
	"fmt"
	"image"
	"strconv"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"
)

/* The panel "Font and colors", and bold and italic for selected words. */

func (u *ui) fontRow(f family, now bool) W {
	name := func(gtx C) D {
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: u.p.ink}.Add(gtx.Ops)
		c := m.Stop()
		gtx.Constraints.Min.X = 0
		return widget.Label{MaxLines: 1}.Layout(gtx, u.listShaper(), font.Font{Typeface: listName(f) + ", " + uiFace}, 16, f.name, c)
	}
	var note, drop W
	if f.note != "" {
		note = u.text(f.note, T{size: 12, color: u.p.dim, lines: 1})
	}
	if f.own {
		drop = u.btn("font/x/"+f.name, "Remove this font", B{look: quiet, small: true, icon: u.cross()}, func() {
			u.confirm("Remove "+f.name+"?", "The font file you added is deleted from the app. Your own copy stays where it is.", "Remove", func() { u.dropFont(f) })
		})
	}
	id := "font/" + f.name
	return u.tap(id, func() { u.set.Font = f.name; u.look() }, func(gtx C) D {
		bg := u.p.paper
		if now || at(u.clicks, id).Hovered() {
			bg = u.p.tint
		}
		m := op.Record(gtx.Ops)
		d := pad(6, 6, 6, 10, ends(flow(8, name, note), drop))(gtx)
		c := m.Stop()
		fill(gtx.Ops, bg, d.Size)
		if now {
			fill(gtx.Ops, u.p.accent, image.Pt(gtx.Dp(3), d.Size.Y))
		}
		c.Add(gtx.Ops)
		return d
	})
}

func (u *ui) fontList() W {
	l, now := u.families(), u.fontNow().name
	return box(u.p.paper, u.p.line, 6, func(gtx C) D {
		gtx.Constraints.Max.Y = gtx.Dp(222)
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
		s, seen := u.lists["fonts"], true
		if s == nil {
			s, seen = at(u.lists, "fonts"), false
		}
		s.Axis = layout.Vertical
		if !seen { // the chosen one is in sight
			for i, f := range l {
				if f.name == now {
					s.Position = layout.Position{BeforeEnd: true, First: max(0, i-2)}
				}
			}
		}
		return u.list(s).Layout(gtx, len(l), func(gtx C, i int) D { return u.fontRow(l[i], l[i].name == now)(gtx) })
	})
}

// boldPart is about the novel on screen. The other choices are for all novels.
func (u *ui) boldPart() []W {
	r := u.r
	if r == nil {
		return nil
	}
	return []W{u.labeled("Bold text in this novel", u.seg("bold", []opt{{"", "Automatic"}, {"off", "Remove all"}, {"keep", "Keep all"}}, r.names.Bold, r.setBold)),
		u.note("Automatic takes the bold off only where a whole chapter is bold by mistake. To change single words, select them and press B or I.")}
}

func (r *reader) setBold(v string) {
	was := r.names.Bold
	r.names.Bold = v
	bge(r.u, func() (none, error) {
		return post[none](r.u.h, "/api/bold", obj{"b": r.book.ID, "bold": v})
	}, func(_ none, err error) {
		if err != nil {
			r.names.Bold = was
			r.u.fail(err)
			return
		}
		if r.u.r == r {
			r.changed()
			r.reload()
		}
	})
}

func (u *ui) resetFont() {
	s := &u.set
	s.Font, s.Size, s.Lead, s.Width, s.Weight, s.Space, s.Para, s.Indent, s.Align = defaultFont, 19, 1.7, 42, 400, 0, 0.85, 0, "start"
	delete(u.lists, "fonts")
	u.look()
}

func (u *ui) fontPart() []W {
	s := &u.set
	bar := func(name, label, val string, v *float32, lo, hi, step float32) W {
		return u.labeled(label+": "+val, u.slide(name, *v, lo, hi, step, func(x float32) { *v = x; u.look() }))
	}
	or := func(v float32, none, f string) string {
		if v > -0.001 && v < 0.001 {
			return none
		}
		return fmt.Sprintf(f, v)
	}
	thick := "bold"
	switch {
	case s.Weight < 400:
		thick = "light"
	case s.Weight < 500:
		thick = "normal"
	case s.Weight < 650:
		thick = "medium"
	}
	space := "normal"
	if s.Space < -0.001 || s.Space > 0.001 {
		space = fmt.Sprintf("%.0f%%", s.Space*100)
	}
	var width W
	if s.Mode != "pages" || s.Cols == 1 {
		width = bar("width", "Text width", fmt.Sprintf("%.0f", s.Width), &s.Width, 26, 80, 1)
	}
	l := append(u.boldPart(), u.labeled("Font", u.fontList()),
		flow(8, u.btn("font/add", "Add a font file", B{}, u.addFonts), u.btn("font/reset", "Back to normal", B{look: linkB}, u.resetFont)),
		bar("size", "Text size", fmt.Sprintf("%.0f", s.Size), &s.Size, 13, 34, 1),
		bar("weight", "Thickness", thick, &s.Weight, 300, 800, 50),
		bar("lead", "Line spacing", fmt.Sprintf("%.2f", s.Lead), &s.Lead, 1.2, 2.4, 0.05),
		bar("space", "Letter spacing", space, &s.Space, -0.02, 0.12, 0.01),
		bar("para", "Space between paragraphs", or(s.Para, "none", "%.2f"), &s.Para, 0, 2, 0.05),
		bar("indent", "First line indent", or(s.Indent, "none", "%.2f"), &s.Indent, 0, 3, 0.25), width,
		u.labeled("Alignment", u.seg("align", []opt{{"start", "Left"}, {"justify", "Both sides"}}, s.Align, func(v string) { s.Align = v; u.look() })))
	return l
}

func (u *ui) lookPanel() []W {
	s := &u.set
	l := append(u.fontPart(), u.h3("Page"))
	mode := []W{u.seg("mode", []opt{{"scroll", "Scroll"}, {"pages", "Pages"}}, s.Mode, func(v string) { u.setMode(v, s.Cols) })}
	if s.Mode == "pages" {
		mode = append(mode, u.seg("cols", []opt{{"1", "One page"}, {"2", "Two pages"}}, strconv.Itoa(s.Cols), func(v string) { n, _ := strconv.Atoi(v); u.setMode("pages", n) }))
	}
	l = append(l, u.labeled("Reading", stack(7, mode...)),
		u.labeled("App color", u.colorBtns()),
		u.labeled("Light or dark", u.seg("theme", shadeNames, s.Theme, u.setShade)),
		u.labeled("Background color", u.swatches("paper", papers, s.Paper, u.p.paper, func(v string) { s.Paper = v; u.look() })),
		u.labeled("Text color", u.swatches("ink", inks, s.Ink, u.p.ink, func(v string) { s.Ink = v; u.look() })))
	paper, ink := (&reader{u: u}).colors()
	a, b := light(paper), light(ink)
	if a, b = max(a, b), min(a, b); (s.Paper != "" || s.Ink != "") && (a+0.05)/(b+0.05) < 3 {
		l = append(l, u.bad("These two colors are very close, so the text may be hard to read."))
	}
	return append(l, u.check("marks", "Mark changed paragraphs in the margin", s.Marks, func(v bool) { s.Marks = v; u.save() }))
}

/* ---------- bold and italic by hand ---------- */

// marked goes through the selected letters of each paragraph.
func (r *reader) marked(f func(i, from, to int)) {
	if !r.hasSel || r.cur == nil {
		return
	}
	a, b := r.ends()
	for i := a.i; i <= b.i && i < len(r.cur.blocks); i++ {
		x := &r.cur.blocks[i]
		if x.Kind != para || x.N < 0 {
			continue
		}
		from, to := 0, len([]rune(x.text()))
		if i == a.i {
			from = min(a.at, to)
		}
		if i == b.i {
			to = min(b.at, to)
		}
		if from < to {
			f(i, from, to)
		}
	}
}

func has(l look, ital bool) bool {
	if ital {
		return l.Ital
	}
	return l.Bold
}

// allSet tells whether every selected letter is bold, or italic. Headings are
// always bold, so they do not count for that.
func (r *reader) allSet(ital bool) bool {
	any, all := false, true
	r.marked(func(i, from, to int) {
		b := &r.cur.blocks[i]
		if b.Head > 0 && !ital {
			return
		}
		at := 0
		for _, s := range b.Spans {
			for _, c := range s.Text {
				if at >= from && at < to && c != ' ' && c != '\n' && c != '\u00a0' {
					any = true
					all = all && has(s.look, ital)
				}
				at++
			}
		}
	})
	return any && all
}

// restyled gives a paragraph with some letters bold or italic, or not.
func (b *block) restyled(from, to int, ital, on bool) *block {
	out := *b
	out.Spans = nil
	at := 0
	for _, s := range b.Spans {
		t := []rune(s.Text)
		x, y := min(max(from-at, 0), len(t)), min(max(to-at, 0), len(t))
		for k, p := range [][]rune{t[:x], t[x:y], t[y:]} {
			l := s.look
			if b.Head > 0 {
				l.Bold = false // the heading itself is bold
			}
			if k == 1 && ital {
				l.Ital = on
			} else if k == 1 && b.Head == 0 {
				l.Bold = on
			}
			if n := len(out.Spans); n > 0 && out.Spans[n-1].look == l {
				out.Spans[n-1].Text += string(p)
			} else if len(p) > 0 {
				out.Spans = append(out.Spans, span{string(p), l})
			}
		}
		at += len(t)
	}
	return &out
}

// format makes the selected words bold or italic, or takes that off when all
// of them are. The words stay selected.
func (r *reader) format(ital bool) {
	if r.orig || r.cur == nil {
		return
	}
	on := !r.allSet(ital)
	var items []obj
	r.marked(func(i, from, to int) {
		if b := &r.cur.blocks[i]; b.Head == 0 || ital {
			items = append(items, obj{"block": b.N, "text": b.restyled(from, to, ital, on).inline()})
		}
	})
	if len(items) == 0 {
		return
	}
	ch, a, b, tools := r.ch, r.a, r.b, r.tools
	na, nb := r.cur.blocks[a.i].N, r.cur.blocks[b.i].N
	bge(r.u, func() (none, error) {
		return post[none](r.u.h, "/api/format", obj{"b": r.book.ID, "ch": ch, "items": items})
	}, func(_ none, err error) {
		if err != nil {
			r.u.fail(err)
			return
		}
		r.changed(ch)
		r.edited[ch] = true
		if r.u.r == r && r.ch == ch {
			r.after = func() {
				if a.i, b.i = r.find(na), r.find(nb); a.i >= 0 && b.i >= 0 {
					r.a, r.b, r.hasSel, r.tools = a, b, true, tools
				}
			}
			r.reload()
		}
		r.refreshToc()
	})
}
