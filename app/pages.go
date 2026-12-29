package main

import (
	"image"
	"image/color"
	"time"

	"gioui.org/f32"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
)

/* Reading in pages: the chapter is divided into columns that fit the window,
   and one or two of them are shown at a time. */

// seg is the part of a block that stands in one column.
type seg struct {
	i    int // block, or -1 for the notes on the chapter
	a, b int // its lines
	y, h int
}

type pager struct {
	cols   [][]seg
	n      int // columns beside each other
	first  int // the one at the left
	size   image.Point
	goal   *spot // where to go once the columns are known
	at     spot  // the first text on the page
	stay   bool  // the pages were only cut anew: at is still where the reader was
	turned time.Time
	gap    int
}

// Places before the first and after the last block.
var (
	pageTop = spot{-1, 0}
	pageEnd = spot{1 << 30, 0}
)

func (r *reader) paged() bool { return r.u.set.Mode == "pages" }

func (r *reader) go2(s spot) { r.pg.goal, r.pg.stay = &s, false }

func (g *pager) half() int { return g.gap / 2 }

// column finds the column that holds a place.
func (g *pager) column(r *reader, s spot) int {
	if s.i < 0 {
		return 0
	}
	at := len(g.cols) - 1
	for c, l := range g.cols {
		for _, x := range l {
			if x.i < s.i {
				continue
			}
			if x.i > s.i {
				return c
			}
			p := r.sets[x.i]
			if p == nil || x.b >= len(p.lines) || s.at < p.lines[x.b].a {
				return c
			}
		}
	}
	return at
}

// divide sets the chapter and cuts it into columns of one height.
func (r *reader) divide(gtx C, h int) {
	g := &r.pg
	g.cols = [][]seg{nil}
	y := 0
	put := func(s seg) {
		s.y = y
		g.cols[len(g.cols)-1] = append(g.cols[len(g.cols)-1], s)
		y += s.h
	}
	next := func() { g.cols, y = append(g.cols, nil), 0 }
	gap := int(r.set.Size * 0.85)
	m := op.Record(gtx.Ops)
	if n := r.head(gtx, 0, r.set.Width); n > gtx.Dp(27) {
		put(seg{i: -1, h: min(n, h)})
	}
	m.Stop()
	for i := range r.cur.blocks {
		b := &r.cur.blocks[i]
		switch b.Kind {
		case rule:
			s := seg{i: i, h: gap*3 + max(1, gtx.Dp(1))}
			if y > 0 && y+s.h > h {
				next()
			}
			put(s)
			continue
		case pict:
			s := r.picSize(gtx, i)
			if s.Y == 0 {
				continue
			}
			// A caption stays with its picture.
			need := s.Y
			if i+1 < len(r.cur.blocks) && r.cur.blocks[i+1].Caption {
				need += gap + r.setPara(gtx, i+1).size.Y
			}
			if y > 0 && y+need > h {
				next()
			}
			put(seg{i: i, h: s.Y})
			y += gap
			continue
		}
		p := r.setPara(gtx, i)
		n := len(p.lines)
		if n == 0 {
			continue
		}
		lh := max(1, p.lines[0].h)
		if y > 0 {
			y += r.above(b, i)
		}
		// A heading stays with the first lines below it.
		if b.Head > 0 && y > 0 && y+p.size.Y+gap+2*int(r.set.Size*r.set.Lead) > h {
			next()
		}
		for a := 0; a < n; {
			fit := (h - y) / lh
			if y > 0 && (fit < 1 || fit == 1 && n-a > 2) {
				next()
				continue
			}
			fit = min(max(1, fit), n-a)
			if n-a-fit == 1 && fit > 2 {
				fit-- // no line stands alone on the next page
			}
			put(seg{i: i, a: a, b: a + fit, h: fit * lh})
			if a += fit; a < n {
				next()
			}
		}
		y += gap
	}
}

// spread draws the page, or two of them.
func (r *reader) spread(gtx C, ink color.NRGBA) D {
	u, g := r.u, &r.pg
	size := gtx.Constraints.Max
	n := u.set.Cols
	if size.X < gtx.Dp(700) {
		n = 1
	}
	gap := max(gtx.Dp(64), size.X*7/100)
	if n == 1 {
		gap = max(gtx.Dp(64), size.X/10)
	}
	w := max(gtx.Dp(120), (size.X-gap*n)/n)
	if n == 1 {
		w = min(w, gtx.Dp(unitOf(u.set.Width*16)))
	}
	g.gap = gap
	side := (size.X - w*n - gap*(n-1)) / 2
	top := gtx.Dp(28)
	h := max(gtx.Dp(80), size.Y-top-gtx.Dp(24))
	r.lim = h
	set := r.typeset(gtx, w, ink)
	if set != r.set || g.size != size || g.n != n || g.cols == nil {
		if g.goal == nil && g.size != (image.Point{}) {
			g.goal, g.stay = &spot{g.at.i, g.at.at}, true
		}
		if set != r.set {
			r.set = set
			r.clear()
		}
		g.size, g.n = size, n
		r.divide(gtx, h)
	}
	if g.goal != nil {
		g.first = g.column(r, *g.goal)
		g.goal = nil
	}
	g.first = max(0, min(g.first, len(g.cols)-1)) / n * n
	r.col = image.Rect(side, 0, side+w, size.Y)
	r.vis = r.vis[:0]
	for k := range n {
		if g.first+k >= len(g.cols) {
			break
		}
		x := side + k*(w+gap)
		for _, s := range g.cols[g.first+k] {
			y := top + s.y
			c := image.Rect(x, y, x+w, y+s.h)
			if s.i < 0 {
				t := op.Offset(image.Pt(0, y-gtx.Dp(26))).Push(gtx.Ops)
				r.head(gtx, x, w)
				t.Pop()
				continue
			}
			b := &r.cur.blocks[s.i]
			v := shown{i: s.i, r: c, c: c, para: r.sets[s.i]}
			from := y
			if b.Kind == para {
				from = y - v.para.lines[s.a].top
				ind := r.indent(gtx, b)
				v.r = image.Rect(x+ind, from, x+w, from+v.para.size.Y)
				v.c.Min.X = x + ind
				from -= r.above(b, s.i)
			}
			e := gtx.Dp(3)
			area := clip.Rect(image.Rect(x-gtx.Dp(30), y-e, x+w+gtx.Dp(16), y+s.h+e)).Push(gtx.Ops)
			t := op.Offset(image.Pt(0, from)).Push(gtx.Ops)
			r.block(gtx, s.i, x)
			t.Pop()
			area.Pop()
			r.vis = append(r.vis, v)
		}
	}
	if !g.stay {
		g.at = pageTop
		if g.first > 0 && len(r.vis) > 0 {
			v := r.vis[0]
			g.at = spot{v.i, 0}
			if s := g.cols[g.first][0]; v.para != nil && s.i == v.i {
				g.at.at = v.para.lines[s.a].a
			}
		}
	}
	r.moved()
	u.nar.follow()
	r.overlays(gtx)
	return D{Size: size}
}

// flip turns one page, and at either end goes to the next chapter.
func (r *reader) flip(d int) {
	g := &r.pg
	if len(g.cols) == 0 {
		return
	}
	g.goal, g.stay = nil, false
	switch to := g.first + d*max(1, g.n); {
	case to >= len(g.cols):
		r.load(r.ch+1, dest{})
	case to < 0:
		if g.first > 0 {
			g.first = 0
		} else if r.ch > 0 {
			r.load(r.ch-1, dest{end: true})
		}
	default:
		g.first = to
	}
}

// wheel turns pages with the mouse wheel, one for each push.
func (r *reader) wheel(by float32) {
	if by < 0 {
		r.u.peek()
	} else if by > 0 {
		r.u.shutTop()
	}
	if by == 0 || time.Since(r.pg.turned) < 160*time.Millisecond {
		return
	}
	r.pg.turned = time.Now()
	r.turn(int(by / max(by, -by)))
}

/* ---------- the buttons of the window ---------- */

// winBtns stand at the right of the menu bar on every screen.
func (u *ui) winBtns() W {
	icon := func(pts ...[]f32.Point) W {
		return func(gtx C) D {
			for _, p := range pts {
				stroke(gtx, u.p.ink, 1.5, p...)
			}
			return D{Size: image.Pt(gtx.Dp(14), gtx.Dp(14))}
		}
	}
	p := f32.Pt
	b := func(name, label string, i W, do func()) W {
		return u.btn("win/"+name, label, B{look: quiet, small: true, icon: i}, do)
	}
	look := u.btn("win/look", "Theme", B{look: quiet, small: true, icon: u.themeIcon()}, func() { u.open(u.themeMenu()) })
	if !u.full {
		return flow(2, look, b("full", "Full screen (F11)", icon([]f32.Point{p(1, 5), p(1, 1), p(5, 1)}, []f32.Point{p(9, 1), p(13, 1), p(13, 5)}, []f32.Point{p(1, 9), p(1, 13), p(5, 13)}, []f32.Point{p(13, 9), p(13, 13), p(9, 13)}), u.fullscreen))
	}
	return flow(2, look, b("min", "Minimize", icon([]f32.Point{p(2, 7), p(12, 7)}), func() {
		if u.win != nil {
			go u.win.Perform(system.ActionMinimize)
		}
	}), b("full", "Leave full screen (F11)", icon([]f32.Point{p(5, 1), p(5, 5), p(1, 5)}, []f32.Point{p(9, 1), p(9, 5), p(13, 5)}, []f32.Point{p(5, 13), p(5, 9), p(1, 9)}, []f32.Point{p(9, 13), p(9, 9), p(13, 9)}), u.fullscreen),
		b("shut", "Close Tez Reader", icon([]f32.Point{p(2, 2), p(12, 12)}, []f32.Point{p(12, 2), p(2, 12)}), u.quit))
}
