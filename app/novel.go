package main

import (
	"fmt"
	"image"
	"maps"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"tezreader/store"
)

/* The page of one novel: its cover, summary and chapters. It stands between
   the library and the text. */

type novel struct {
	v    *opened
	orig bool // the names in the file
	all  bool // the whole summary
	list widget.List
}

func (u *ui) novel(v *opened, orig bool) {
	if u.r != nil {
		u.nar.stop()
		u.r.flush()
		u.r = nil
	}
	u.leaveWriter()
	at, all := layout.Position{BeforeEnd: true}, false
	if n := u.nv; n != nil && n.v.Book.ID == v.Book.ID {
		at, all = n.list.Position, n.all
	} else {
		u.put("nv/q", "")
	}
	n := &novel{v: v, orig: orig, all: all}
	n.list.Axis, n.list.Position = layout.Vertical, at
	u.nv, u.menu, u.blur = n, nil, true
	place.set(v.Book.ID, v.Shift)
	u.title(v.Book.Title)
	u.refresh()
	if len(v.Edited) == 0 {
		return
	}
	// Translated headings are read from the chapters, so they come later.
	bg(u, func() (opened, error) { return get[opened](u.h, "/api/toc?b="+v.Book.ID) }, func(t opened) {
		if u.nv != nil && u.nv.v == v {
			v.TOC, v.Raw, v.Edited = t.TOC, t.Raw, t.Edited
		}
	})
}

// toNovel goes from the text back to the page of its novel.
func (u *ui) toNovel() {
	r := u.r
	if r == nil {
		return
	}
	r.flush()
	bg(u, func() (*opened, error) { return post[*opened](u.h, "/api/open", obj{"id": r.book.ID}) }, func(v *opened) {
		if u.r == r && v.Book != nil {
			u.novel(v, r.orig)
		}
	})
}

// changedNovel shows a change wherever the novel is on screen.
func (u *ui) changedNovel(id string, v *opened) {
	u.refresh()
	r, n := u.r, u.nv
	if (r == nil || r.book.ID != id) && (n == nil || n.v.Book.ID != id) {
		return
	}
	put := func(v *opened) {
		switch {
		case v.Book == nil:
		case r != nil && u.r == r && v.Shift != r.names.Shift:
			u.reread(v)
		case r != nil && u.r == r:
			b := *v.Book
			b.Progress = r.book.Progress
			r.names, r.book = *v, b
			r.edited = map[int]bool{}
			for _, c := range v.Edited {
				r.edited[c] = true
			}
			r.pickToc()
			r.changed()
			r.reload()
			r.refreshToc()
			u.title(b.Title)
			if r.panel != "" {
				u.loadPanel(r.panel)
			}
		case n != nil && u.nv == n:
			u.novel(v, n.orig)
		}
	}
	if v != nil {
		put(v)
		return
	}
	bg(u, func() (*opened, error) { return post[*opened](u.h, "/api/open", obj{"id": id}) }, put)
}

func (n *novel) read(u *ui, to *dest, ch int) {
	u.readAt(n.v, n.orig, ch, to)
}

func (u *ui) novelKey(k key.Event, ctrl bool) {
	n := u.nv
	step := func(d int) { n.list.Position.BeforeEnd = true; n.list.Position.Offset += d }
	switch k.Name {
	case key.NameEscape:
		if u.full {
			u.fullscreen()
		} else {
			u.home()
		}
	case key.NameReturn, key.NameEnter:
		n.read(u, nil, 0)
	case key.NameDownArrow:
		step(60)
	case key.NameUpArrow:
		step(-60)
	case key.NamePageDown, key.NameSpace:
		step(u.size.Y * 3 / 4)
	case key.NamePageUp:
		step(-u.size.Y * 3 / 4)
	case key.NameHome:
		n.list.Position = layout.Position{BeforeEnd: true}
	case key.NameEnd:
		n.list.Position = layout.Position{First: 1 << 20}
	}
}

// novelItems are what can be done with a novel, for menus.
func (u *ui) novelItems(id string) []entry {
	l := []entry{{label: "Edit details…", do: func() { u.details(id) }}, {label: "Cover…", do: func() { u.coverBox(id) }}, {label: "Refine…", do: func() { u.refineBox(id) }}, {label: "Update novel…", do: func() { u.updateBox(id) }}, {label: "Paste chapters…", do: func() { u.pasteBox(id, false, 0) }},
		{label: "Remove watermarks…", do: func() { u.cutBox(newCut("", true), id) }}, {label: "Remove translation…", do: func() { u.dropBox(id) }}, {}}
	if w := u.webMenu(id); w != nil {
		l = append(append(l, w...), entry{})
	}
	l = append(l, entry{label: "Export as EPUB…", do: func() { u.export(id) }}, entry{label: "Open the novel's folder", do: func() { u.showFolder(id) }}, entry{})
	return append(l, entry{label: "Remove from library…", do: func() {
		if b := u.lib.find(id); b != nil {
			u.remove(*b)
		}
	}})
}

/* ---------- the screen ---------- */

func (u *ui) novelScreen(gtx C) {
	n := u.nv
	v, b := n.v, *n.v.Book
	toc := v.TOC
	if n.orig {
		toc = v.Raw
	}
	if len(toc) == 0 {
		toc = make([]tocEntry, b.Chapters)
		for i := range toc {
			toc[i] = tocEntry{Title: fmt.Sprintf("Section %d", i+1), Ch: i}
		}
	}
	started, done := b.Progress.Ch > 0 || b.Progress.Frac > 0, b.Progress.Frac >= 0.995
	now := -1
	if started {
		for i, t := range toc {
			if t.Ch < b.Progress.Ch || t.Ch == b.Progress.Ch && t.Block <= b.Progress.Block {
				now = i
			}
		}
	}
	edited := map[int]bool{}
	for _, c := range v.Edited {
		edited[c] = true
	}
	q := strings.ToLower(strings.TrimSpace(u.value("nv/q")))
	if len(toc) <= 12 {
		q = ""
	}
	var rows []int
	for i, t := range toc {
		if q == "" || strings.Contains(strings.ToLower(t.Title), q) {
			rows = append(rows, i)
		}
	}
	if u.set.LastFirst {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	both := len(v.Raw) != len(v.TOC)
	for i := range v.Raw {
		both = both || v.Raw[i].Title != v.TOC[i].Title
	}
	var sw W
	if both {
		label := "Edited"
		if len(v.Edited) > 0 {
			label = "Translated"
		}
		sw = flow(4, u.btn("nv/o", "Original", B{small: true, on: n.orig}, func() { n.orig = true }), u.btn("nv/n", label, B{small: true, on: !n.orig}, func() { n.orig = false }))
	}
	bar := func(gtx C) D {
		return pad(5, 8, 5, 8, ends(flow(2, u.btn("nv/lib", "‹ Library", B{look: quiet}, u.home)), sw, u.btn("nv/look", "Font", B{look: quiet}, func() { u.panelOr("look") }), u.btn("nv/more", "Options", B{look: quiet, icon: u.dots()}, func() { u.open(u.novelItems(b.ID)) })))(gtx)
	}
	var hint W
	if v.NoToc && b.Chapters > 0 {
		hint = pad(0, 0, 10, 0, flow(8, u.note("This file has no table of contents, so the parts have no names."), u.btn("nv/find", "Find the chapters", B{look: linkB}, func() { u.refineBox(b.ID) })))
	}
	var tools W
	if len(toc) > 12 {
		tools = flow(8, fixed_(220, u.field("nv/q", F{hint: "Find a chapter"})), u.btn("nv/last", "Last chapter first", B{on: u.set.LastFirst}, func() { u.set.LastFirst = !u.set.LastFirst; u.save() }))
	}
	head := pad(34, 0, 10, 0, stack(0, hint, ends(u.text("Chapters", T{size: 17, bold: true}), tools)))
	row := func(i int) W {
		t := toc[i]
		here, read := i == now && !done, done || i < now
		c, side := u.p.ink, ""
		switch {
		case here:
			c, side = u.p.accent, "You are here"
		case read:
			c, side = u.p.dim, "Read"
		}
		var ed, sd W
		one := (i == 0 || toc[i-1].Ch != t.Ch) && (i == len(toc)-1 || toc[i+1].Ch != t.Ch)
		if edited[t.Ch] && one && !n.orig {
			ed = u.text("Edited", T{size: 12, color: u.p.dim})
		}
		if side != "" {
			sd = u.text(side, T{size: 12, color: c, bold: here})
		}
		name := fmt.Sprintf("nv/ch/%d", i)
		return u.tap(name, func() { n.read(u, &dest{block: t.Block, frag: t.Frag}, t.Ch) }, func(gtx C) D {
			bg := u.p.bg
			if here || at(u.clicks, name).Hovered() {
				bg = u.p.tint
			}
			m := op.Record(gtx.Ops)
			d := stack(0, pad(10, 12, 10, 12+unit.Dp(min(t.Level, 6))*16, ends(u.text(t.Title, T{color: c, bold: here, lines: 1}), ed, sd)), u.hr())(gtx)
			call := m.Stop()
			fill(gtx.Ops, bg, image.Pt(d.Size.X, d.Size.Y-1))
			call.Add(gtx.Ops)
			return d
		})
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(u.menuBar()), layout.Rigid(u.hr()), layout.Rigid(bar), layout.Rigid(u.hr()), layout.Flexed(1, func(gtx C) D {
		w := min(gtx.Dp(980), gtx.Constraints.Max.X-gtx.Dp(44))
		left := (gtx.Constraints.Max.X - w) / 2
		return u.list(&n.list).Layout(gtx, max(1, len(rows))+2, func(gtx C, i int) D {
			full := gtx.Constraints.Max.X
			defer op.Offset(image.Pt(left, 0)).Push(gtx.Ops).Pop()
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			var d D
			switch {
			case i == 0:
				d = u.novelTop(n, b, len(toc), now, started)(gtx)
			case i == 1:
				d = head(gtx)
			case len(rows) == 0:
				d = u.note("No chapter has this in its title.")(gtx)
			case i == len(rows)+1:
				d = pad(0, 0, 40, 0, row(rows[i-2]))(gtx)
			default:
				d = row(rows[i-2])(gtx)
			}
			return D{Size: image.Pt(full, d.Size.Y)}
		})
	}))
	u.statusBars(gtx)
}

func (u *ui) novelTop(n *novel, b store.Entry, count, now int, started bool) W {
	v := n.v
	return func(gtx C) D {
		side, gap := gtx.Dp(220), gtx.Dp(34)
		if gtx.Constraints.Max.X < gtx.Dp(640) {
			side, gap = gtx.Dp(140), gtx.Dp(20)
		}
		st := statusOf(b)
		name := ""
		for _, s := range statuses {
			if s.v == st {
				name = s.t
			}
		}
		many := count > b.Chapters // several chapters in one file
		of, k := b.Chapters, b.Progress.Ch+1
		if many {
			of, k = count, max(now, 0)+1
		}
		where := plural(of, "chapter")
		if started {
			where = fmt.Sprintf("Chapter %s of %s, %d%%", number(k), number(of), percent(b))
		}
		var stars, by, bar, again, note W
		if b.Rating > 0 {
			stars = u.stars("", b.Rating, nil)
		}
		if b.Author != "" {
			by = u.text(b.Author, T{size: 15, color: u.p.dim})
		}
		label := "Start reading"
		if started {
			label = "Continue reading"
			bar = pad(0, 0, 4, 0, wide(420, u.progress(float32(percent(b))/100, 4)))
			again = u.btn("nv/again", "Read from the start", B{}, func() { n.read(u, &dest{}, 0) })
		}
		if b.Note != "" {
			note = pad(12, 0, 0, 0, stack(6, u.text("Your notes", T{size: 16, bold: true}), u.text(b.Note, T{})))
		}
		cover := "Add a cover"
		if b.Cover {
			cover = "Change cover"
		}
		about := stack(10, stack(4, u.text(b.Title, T{size: 27, bold: true, serif: true}), by),
			flow(14, u.text(name, T{size: 13, color: u.p.accent, bold: true}), u.text(where, T{size: 13, color: u.p.dim}), stars), bar,
			flow(8, u.btn("nv/go", label, B{look: mainB}, func() { n.read(u, nil, 0) }), again, u.btn("nv/edit", "Edit details", B{}, func() { u.details(b.ID) }), u.btn("nv/refine", "Refine", B{}, func() { u.refineBox(b.ID) }), u.btn("nv/update", "Update novel", B{}, func() { u.updateBox(b.ID) }), u.btn("nv/paste", "Paste chapters", B{}, func() { u.pasteBox(b.ID, false, 0) })), u.gap(v),
			u.webLine("nv/web", b.ID), pad(12, 0, 0, 0, u.summary(n, v)), note)
		return pad(28, 0, 0, 0, func(gtx C) D {
			return layout.Flex{}.Layout(gtx, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = side, side
				return stack(8, u.cover(b, false), u.btn("nv/cover", cover, B{}, func() { u.coverBox(b.ID) }))(gtx)
			}), layout.Rigid(func(C) D { return D{Size: image.Pt(gap, 0)} }), layout.Flexed(1, about))
		})(gtx)
	}
}

// gap says which chapters are missing, until the person closes it.
func (u *ui) gap(v *opened) W {
	id, g := v.Book.ID, v.Gap
	if g == "" || u.set.Gaps[id] == g {
		return nil
	}
	return box(u.p.tint, u.p.line, 6, pad(6, 8, 6, 12, ends(u.text(g+".", T{}), u.btn("nv/gap", "Add them", B{look: mainB, small: true}, func() { u.updateBox(id) }), u.btn("nv/gapno", "Do not show this again", B{look: quiet, small: true, icon: u.cross()}, func() {
		m := maps.Clone(u.set.Gaps)
		if m == nil {
			m = map[string]string{}
		}
		m[id] = g
		u.set.Gaps = m
		u.save()
	}))))
}

func (u *ui) summary(n *novel, v *opened) W {
	h := u.text("Summary", T{size: 16, bold: true})
	edit := func() { u.summaryBox(v) }
	if strings.TrimSpace(v.Summary) == "" {
		return stack(8, h, u.note("This book file has no summary."), flow(8, u.btn("nv/sum", "Write or generate one", B{}, edit)))
	}
	var ps []string
	for _, p := range strings.Split(v.Summary, "\n") {
		if p = strings.TrimSpace(p); p != "" {
			ps = append(ps, p)
		}
	}
	return func(gtx C) D {
		var l []W
		for _, p := range ps {
			l = append(l, u.text(p, T{size: 16, serif: true}))
		}
		lim, long := gtx.Dp(176), false
		body := wide(620, func(gtx C) D {
			m := op.Record(gtx.Ops)
			d := stack(9, l...)(gtx)
			c := m.Stop()
			if long = d.Size.Y > lim+gtx.Dp(30); long && !n.all {
				d.Size.Y = lim
			}
			defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
			c.Add(gtx.Ops)
			return d
		})
		return stack(8, h, body, func(gtx C) D {
			var more W
			if long {
				t := "Show all"
				if n.all {
					t = "Show less"
				}
				more = u.btn("nv/all", t, B{look: linkB}, func() { n.all = !n.all })
			}
			return flow(16, more, u.btn("nv/sum", "Edit", B{look: linkB}, edit))(gtx)
		})(gtx)
	}
}
