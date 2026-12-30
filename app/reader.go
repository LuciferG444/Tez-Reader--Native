package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"tezreader/art"
	"tezreader/store"
)

type chapter struct {
	blocks []block
	src    string // "ai" when a translation or another AI edit is on the page
	cum    []int  // characters before each block
	total  int
	end    int // characters up to the end of the part on the page
}

type chKey struct {
	ch   int
	orig bool
}

type spot struct{ i, at int } // block in the chapter, character in the block

func (a spot) less(b spot) bool { return a.i < b.i || a.i == b.i && a.at < b.at }

type shown struct {
	i    int             // block
	r    image.Rectangle // the whole of it
	c    image.Rectangle // the part in view
	para *setPara
}

type high struct {
	a, b int
	mark *store.Mark
}

// dest is a place to go to in a chapter.
type dest struct {
	block int
	frag  string
	end   bool
	flash bool
	nar   bool // the narrator moved the page itself
	into  int  // how far into the block: characters in pages, pixels in scrolling
}

type reader struct {
	u        *ui
	trackTag bool
	book     store.Entry
	toc      []tocEntry
	names    opened
	edited   map[int]bool
	marks    []store.Mark
	orig     bool
	seen     bool // an edit was shown, so there is something to compare
	src      string

	ch    int
	cur   *chapter // what is on the page
	full  *chapter // all of the file it is from
	parts []int
	part  int
	err   string
	token int
	cache map[chKey]*chapter
	order []chKey

	set     typeset
	sets    map[int]*setPara
	list    widget.List
	vis     []shown
	seenPos layout.Position // of the last frame
	heights map[int]int
	view    image.Point
	col     image.Rectangle // the text column in the view
	high    map[int][]high
	flash   int
	flashAt time.Time

	tag       bool
	a, b      spot
	hasSel    bool
	over      image.Rectangle // the buttons or note drawn over the page
	dragging  bool
	pressAt   image.Point
	clicks    int
	clickAt   time.Time
	tools     bool // the selection's buttons are shown
	pop       *store.Mark
	popAt     image.Rectangle
	copyNow   bool
	panel     string
	tocOpen   bool
	tocSeek   bool
	pend      *obj
	pendTimer *time.Timer
	at        int // the paragraph at the top
	pg        pager
	pics      gallery
	paste     func([]byte) // takes a pasted picture while Pictures is open
	lim       int          // the most height for a picture
	frac      float64
	after     func() // runs when the next chapter is on screen
}

// readAt opens the text, at the place of the last time or at another one.
func (u *ui) readAt(v *opened, orig bool, ch int, to *dest) {
	if u.r != nil {
		u.nar.stop()
		u.r.flush()
	}
	u.leaveWriter()
	u.nv = nil
	r := &reader{u: u, orig: orig, book: *v.Book, names: *v, toc: v.TOC, marks: v.Marks, cache: map[chKey]*chapter{}, edited: map[int]bool{}, tocOpen: u.set.TOC, tocSeek: true, flash: -1}
	for _, c := range v.Edited {
		r.edited[c] = true
	}
	r.list.Axis = layout.Vertical
	u.shut()
	u.r, u.menu = r, nil
	place.set(r.book.ID, v.Shift)
	u.pd = panelData{}
	u.title(r.book.Title)
	u.refresh()
	r.loadArt()
	r.pickToc()
	if to == nil {
		ch, to = min(r.book.Progress.Ch, r.book.Chapters-1), &dest{block: r.book.Progress.Block}
	}
	r.load(ch, *to)
	if len(r.edited) > 0 {
		r.refreshToc()
	}
	if v.Scan && r.book.Progress.Ch == 0 {
		u.toast("This PDF holds pictures of its pages, not text. You can read it, but translation, word fixes and the narrator need text.")
	}
}

func (r *reader) refreshToc() {
	bg(r.u, func() (opened, error) { return get[opened](r.u.h, "/api/toc?b="+r.book.ID) }, func(v opened) {
		if r.u.r != r {
			return
		}
		r.names.TOC, r.names.Raw, r.names.Fixes = v.TOC, v.Raw, v.Fixes
		r.edited = map[int]bool{}
		for _, c := range v.Edited {
			r.edited[c] = true
		}
		r.pickToc()
	})
}

func (r *reader) pickToc() {
	if r.toc = r.names.TOC; r.orig {
		r.toc = r.names.Raw
	}
}

/* ---------- chapters ---------- */

func (u *ui) fetchChapter(book string, k chKey) (*chapter, error) {
	p := fmt.Sprintf("/api/chapter?b=%s&ch=%d", book, k.ch)
	if k.orig {
		p += "&orig=1"
	}
	v, err := get[struct{ HTML, Src string }](u.h, p)
	if err != nil {
		return nil, err
	}
	c := &chapter{blocks: parsePage(v.HTML), src: v.Src}
	for i := range c.blocks {
		b := &c.blocks[i]
		c.cum = append(c.cum, c.total)
		if b.Kind == pict {
			c.total += 200
			// The size is read now, so the page does not jump when it is drawn.
			if d, err := ask(context.Background(), u.h, "GET", (&url.URL{Path: unescape(b.Img)}).EscapedPath(), nil); err == nil {
				if cfg, _, err := image.DecodeConfig(bytes.NewReader(d)); err == nil {
					b.W, b.H = cfg.Width, cfg.Height
				}
			}
		} else {
			c.total += len(b.text()) + 20
		}
	}
	return c, nil
}

func unescape(s string) string {
	if v, err := url.PathUnescape(s); err == nil {
		return v
	}
	return s
}

func (r *reader) keep(k chKey, c *chapter) {
	if r.cache[k] == nil {
		r.order = append(r.order, k)
	}
	r.cache[k] = c
	for len(r.order) > 9 {
		delete(r.cache, r.order[0])
		r.order = r.order[1:]
	}
}

func (r *reader) load(ch int, to dest) {
	if ch < 0 || ch >= r.book.Chapters {
		return
	}
	r.token++
	my := r.token
	k := chKey{ch, r.orig}
	if c := r.cache[k]; c != nil {
		r.show(k, c, to)
		return
	}
	bge(r.u, func() (*chapter, error) { return r.u.fetchChapter(r.book.ID, k) }, func(c *chapter, err error) {
		if r.u.r != r || my != r.token {
			return
		}
		if err != nil {
			r.ch, r.cur, r.err = ch, nil, err.Error()
			return
		}
		r.keep(k, c)
		r.show(k, c, to)
	})
}

func (r *reader) show(k chKey, c *chapter, to dest) {
	r.ch, r.full, r.err = k.ch, r.withArt(k, c), ""
	r.setParts()
	r.cut(r.partFor(to))
	if c.src != "" {
		r.src = c.src
	}
	r.place(to)
	r.markWords()
	r.tocSeek = true
	r.u.nar.pageShown(k.ch, to)
	if f := r.after; f != nil {
		r.after = nil
		f()
	}
	for _, d := range []int{1, -1} {
		n := chKey{k.ch + d, k.orig}
		if n.ch < 0 || n.ch >= r.book.Chapters || r.cache[n] != nil {
			continue
		}
		bge(r.u, func() (*chapter, error) { return r.u.fetchChapter(r.book.ID, n) }, func(c *chapter, err error) {
			if err == nil && r.u.r == r && r.cache[n] == nil && r.orig == n.orig && abs(n.ch-r.ch) <= 1 {
				r.keep(n, c)
			}
		})
	}
}

func (r *reader) clear() { r.sets, r.heights, r.pg.cols = map[int]*setPara{}, map[int]int{}, nil }

// reset sets the page again after a change of its looks, at the same place.
func (r *reader) reset() { r.set = typeset{} }

// The list holds the notes for the chapter, then the blocks, then the end.
func (r *reader) place(to dest) {
	r.goTop()
	if to.end {
		r.list.Position.First = len(r.cur.blocks) + 1
		r.go2(pageEnd)
		return
	}
	i := -1
	if to.frag != "" {
		for k, b := range r.cur.blocks {
			for _, id := range b.IDs {
				if id == to.frag {
					i = k
				}
			}
			if i >= 0 {
				break
			}
		}
	} else if to.block > 0 || to.flash || to.into > 0 {
		i = r.find(to.block)
	}
	if i > 0 || i == 0 && (to.flash || to.into > 0) {
		if r.go_(i); to.into > 0 {
			r.list.Position.Offset = to.into
			r.go2(spot{i, to.into})
		}
	}
	if to.flash && i >= 0 {
		r.flash, r.flashAt = i, time.Now()
	}
}

func (r *reader) go_(i int) {
	r.list.Position = layout.Position{BeforeEnd: true, First: i + 1}
	r.go2(spot{i, 0})
}

func (r *reader) goTop() {
	r.list.Position = layout.Position{BeforeEnd: true}
	r.go2(pageTop)
}

// find gives the block that holds a paragraph, or the next one there is.
func (r *reader) find(n int) int {
	if r.cur == nil {
		return -1
	}
	for i, b := range r.cur.blocks {
		if b.N >= n {
			return i
		}
	}
	return -1
}

func (r *reader) reload() {
	to := dest{block: r.at}
	if r.cur != nil {
		i, into := r.list.Position.First-1, r.list.Position.Offset
		if r.paged() {
			i, into = r.pg.at.i, r.pg.at.at
		}
		if i >= 0 && i < len(r.cur.blocks) && r.cur.blocks[i].N >= 0 {
			to = dest{block: r.cur.blocks[i].N, into: into}
		}
	}
	r.load(r.ch, to)
}

// changed forgets chapters whose text is no longer the same.
func (r *reader) changed(chs ...int) {
	r.u.nar.stale = true
	for k := range r.cache {
		hit := len(chs) == 0
		for _, c := range chs {
			hit = hit || c == k.ch
		}
		if hit && !k.orig {
			delete(r.cache, k)
			for i, o := range r.order {
				if o == k {
					r.order = append(r.order[:i:i], r.order[i+1:]...)
					break
				}
			}
		}
	}
}

func (r *reader) atEnd() bool {
	if r.paged() {
		return r.pg.first+r.pg.n >= len(r.pg.cols)
	}
	return r.cur != nil && r.list.Position.First+r.list.Position.Count >= len(r.cur.blocks)+2 && r.list.Position.OffsetLast >= 0
}
func (r *reader) atTop() bool { return r.list.Position.First == 0 && r.list.Position.Offset <= 0 }

func (r *reader) turn(d int) {
	r.u.nar.hold = time.Now().Add(8 * time.Second)
	r.tools, r.pop = false, nil
	switch {
	case r.paged():
		r.flip(d)
	case d > 0 && r.atEnd():
		r.onward()
	case d < 0 && r.atTop():
		r.back()
	default:
		r.scroll(d * (r.view.Y - int(r.set.Size*r.set.Lead*1.5)))
	}
}

func (r *reader) scroll(px int) {
	r.list.Position.BeforeEnd = true
	r.list.Position.Offset += px
}

func (r *reader) tocAt(ch, block int) int {
	at := -1
	for i, t := range r.toc {
		if t.Ch < ch || t.Ch == ch && t.Block <= block {
			at = i
		} else if t.Ch > ch {
			break
		}
	}
	return at
}

func (r *reader) titleOf(ch, block int) string {
	if i := r.tocAt(ch, max(block, 0)); i >= 0 {
		return r.toc[i].Title
	}
	return fmt.Sprintf("Section %d", ch+1)
}

// chapterBy goes to the next or previous chapter, which may be in the same file.
func (r *reader) chapterBy(d int) {
	i := r.tocAt(r.ch, r.at)
	if n := i + d; n >= 0 && n < len(r.toc) && r.toc[n].Ch == r.ch && (r.toc[n].Block > 0 || i >= 0 && r.toc[i].Block > 0) {
		if r.cur != nil {
			r.showPart(dest{block: r.toc[n].Block})
			r.u.nar.partShown(r.ch, r.toc[n].Block)
		}
		return
	}
	if d < 0 && i >= 0 && r.toc[i].Block > 0 && r.cur != nil {
		r.showPart(dest{})
		r.u.nar.partShown(r.ch, 0)
		return
	}
	r.load(r.ch+d, dest{})
}

/* ---------- progress ---------- */

func (r *reader) moved() {
	if r.cur == nil || len(r.vis) == 0 {
		return
	}
	at, i := r.at, r.vis[0].i
	for _, v := range r.vis {
		if n := r.cur.blocks[v.i].N; n >= 0 && v.c.Max.Y > 8 {
			at, i = n, v.i
			break
		}
	}
	f := 1.0
	if r.atEnd() && r.cur.total > 0 {
		f = float64(r.cur.end) / float64(r.cur.total)
	} else if r.cur.total > 0 {
		f = float64(r.cur.cum[i]) / float64(r.cur.total)
		for _, v := range r.vis {
			if v.i == i && v.r.Dy() > 0 && v.r.Min.Y < v.c.Min.Y {
				f += float64(v.c.Min.Y-v.r.Min.Y) / float64(v.r.Dy()) * float64(len(r.cur.blocks[i].text())+20) / float64(r.cur.total)
			}
		}
	}
	f = (float64(r.ch) + min(f, 1)) / float64(max(r.book.Chapters, 1))
	if at == r.at && f == r.frac && r.pend == nil {
		return
	}
	if r.at != at {
		r.tocSeek = r.tocSeek || r.tocAt(r.ch, r.at) != r.tocAt(r.ch, at)
	}
	if at == r.at && f == r.frac {
		return
	}
	r.at, r.frac = at, f
	r.pend = &obj{"b": r.book.ID, "ch": r.ch, "block": at, "frac": f, "shift": r.names.Shift}
	if r.pendTimer == nil {
		r.pendTimer = time.AfterFunc(700*time.Millisecond, func() { r.u.post(func() { r.pendTimer = nil; r.flushSoon() }) })
	}
}

func (r *reader) flushSoon() {
	if p := r.pend; p != nil {
		r.pend = nil
		go func() { _, _ = post[none](r.u.h, "/api/progress", *p) }()
	}
}

// flush saves the place at once. It is used when the novel closes.
func (r *reader) flush() {
	if p := r.pend; p != nil {
		r.pend = nil
		_, _ = post[none](r.u.h, "/api/progress", *p)
	}
}

/* ---------- notes on words ---------- */

func (r *reader) markWords() {
	r.high = map[int][]high{}
	if r.cur == nil {
		return
	}
	for k := range r.marks {
		m := &r.marks[k]
		if m.Ch != r.ch || m.Block < 0 || m.Note == "" {
			continue
		}
		i := r.find(m.Block)
		if i < 0 || r.cur.blocks[i].N != m.Block {
			continue
		}
		q := []rune(strings.TrimSpace(strings.TrimSuffix(m.Quote, "…")))
		for first := true; len(q) > 0 && i < len(r.cur.blocks); i, first = i+1, false {
			b := &r.cur.blocks[i]
			if b.Kind != para {
				continue
			}
			t := flat([]rune(b.text()))
			a, e, rest := match(t, q, m.At, first)
			if a < 0 {
				if first { // edited away: the whole paragraph, so the note is not lost
					r.high[i] = append(r.high[i], high{0, len(t), m})
				}
				break
			}
			r.high[i] = append(r.high[i], high{a, e, m})
			q = rest
		}
		if len(q) > 0 && m.Quote == "" {
			r.high[i] = append(r.high[i], high{0, 1 << 20, m})
		}
	}
}

// flat turns line breaks into spaces. Positions stay the same.
func flat(t []rune) []rune {
	for i, c := range t {
		if c == '\n' || c == '\u00a0' {
			t[i] = ' '
		}
	}
	return t
}

// match finds a quote in a paragraph, nearest to a position. A quote that
// goes on in the next paragraph gives the rest of its words back.
func match(t, q []rune, at int, first bool) (a, b int, rest []rune) {
	same := func(i int, n int) bool {
		for k := range n {
			if t[i+k] != q[k] {
				return false
			}
		}
		return true
	}
	a = -1
	for i := 0; i+len(q) <= len(t); i++ {
		if (a < 0 || abs(i-at) < abs(a-at)) && same(i, len(q)) {
			a = i
		}
	}
	if a >= 0 {
		return a, a + len(q), nil
	}
	from, to := 0, 0
	if first {
		to = len(t) - 1
	}
	for i := from; i <= to; i++ {
		n := len(t) - i
		if n > 0 && n < len(q) && same(i, n) {
			rest = q[n:]
			for len(rest) > 0 && unicode.IsSpace(rest[0]) {
				rest = rest[1:]
			}
			return i, len(t), rest
		}
	}
	return -1, 0, nil
}

func (r *reader) setMarks(m []store.Mark) {
	r.marks = m
	r.pop = nil
	r.markWords()
}

func (r *reader) here() *store.Mark {
	for i := range r.marks {
		if m := &r.marks[i]; m.Ch == r.ch && m.Note == "" {
			for _, v := range r.vis {
				if r.cur.blocks[v.i].N == m.Block {
					return m
				}
			}
		}
	}
	return nil
}

func (r *reader) bookmark() {
	if r.cur == nil {
		return
	}
	if m := r.here(); m != nil {
		r.deleteMark(m.ID, "Bookmark removed.")
		return
	}
	q := ""
	if i := r.find(r.at); i >= 0 {
		q = short(strings.Join(strings.Fields(r.cur.blocks[i].text()), " "), 160)
	}
	r.putMark(store.Mark{Ch: r.ch, Block: r.at, Quote: q}, "Bookmarked.")
}

func (r *reader) putMark(m store.Mark, said string) {
	bg(r.u, func() ([]store.Mark, error) {
		return post[[]store.Mark](r.u.h, "/api/marks", obj{"b": r.book.ID, "mark": m})
	}, func(l []store.Mark) { r.setMarks(l); r.u.toast(said) })
}

func (r *reader) deleteMark(id, said string) {
	bg(r.u, func() ([]store.Mark, error) {
		return post[[]store.Mark](r.u.h, "/api/marks/delete", obj{"b": r.book.ID, "id": id})
	}, func(l []store.Mark) { r.setMarks(l); r.u.toast(said) })
}

func (r *reader) editNote(m store.Mark) {
	u := r.u
	u.put("notetext", m.Note)
	u.focus = "notetext"
	save := func() {
		if m.Note = u.value("notetext"); strings.TrimSpace(m.Note) == "" && m.ID == "" {
			return
		}
		u.shut()
		r.hasSel = false
		r.putMark(m, "")
	}
	u.show(480, nil, func() []W {
		t := "Note"
		if m.Block < 0 {
			t = "Note for this chapter"
		}
		var q W
		if m.Quote != "" {
			q = u.text(short(m.Quote, 200), T{italic: true, color: u.p.dim})
		}
		return []W{u.h2(t), q, u.field("notetext", F{tall: 130}), flow(8, u.btn("n/save", "Save", B{look: mainB}, save), u.btn("n/no", "Cancel", B{}, u.shut))}
	})
}

/* ---------- selected text ---------- */

func (r *reader) ends() (a, b spot) {
	if r.b.less(r.a) {
		return r.b, r.a
	}
	return r.a, r.b
}

// selected gives the selected words, the paragraphs they are in, and where
// they start.
func (r *reader) selected() (txt string, blocks []int, at int) {
	if !r.hasSel || r.cur == nil {
		return
	}
	a, b := r.ends()
	var parts []string
	for i := a.i; i <= b.i && i < len(r.cur.blocks); i++ {
		x := &r.cur.blocks[i]
		if x.Kind != para {
			continue
		}
		t := []rune(x.text())
		from, to := 0, len(t)
		if i == a.i {
			from = min(a.at, len(t))
		}
		if i == b.i {
			to = min(b.at, len(t))
		}
		if from >= to {
			continue
		}
		for from < to && unicode.IsSpace(t[from]) {
			from++
		}
		if len(blocks) == 0 {
			at = from
		}
		parts = append(parts, strings.TrimSpace(string(t[from:to])))
		if x.N >= 0 {
			blocks = append(blocks, x.N)
		}
	}
	return strings.Join(parts, "\n"), blocks, at
}

func (r *reader) hit(q image.Point) (spot, *shown, bool) {
	if len(r.vis) == 0 {
		return spot{}, nil, false
	}
	best := &r.vis[0]
	for i := range r.vis {
		v := &r.vis[i]
		if v.para == nil {
			continue
		}
		if v.c.Min.X-r.pg.half() > q.X && r.paged() {
			break // in the column to the right
		}
		if best.para == nil || q.Y >= v.c.Min.Y || v.c.Max.X+r.pg.half() < q.X && r.paged() {
			best = v
		}
	}
	if best.para == nil {
		return spot{}, nil, false
	}
	in := q.In(best.c)
	if r.paged() {
		q.Y = max(best.c.Min.Y, min(q.Y, best.c.Max.Y-1))
	}
	at, on := best.para.index(q.Sub(best.r.Min))
	return spot{best.i, at}, best, on && in
}

func (r *reader) pointer(gtx C) {
	cur := pointer.CursorDefault
	wheel := pointer.ScrollRange{}
	if r.paged() {
		wheel = pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}
	}
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &r.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Move | pointer.Cancel | pointer.Scroll, ScrollY: wheel})
		if !ok {
			break
		}
		p, ok := e.(pointer.Event)
		if !ok || r.cur == nil {
			continue
		}
		q := p.Position.Round()
		switch p.Kind {
		case pointer.Scroll:
			if r.paged() && !p.Modifiers.Contain(key.ModCtrl) {
				r.wheel(p.Scroll.Y)
			}
		case pointer.Press:
			if p.Buttons != pointer.ButtonPrimary || !r.paged() && q.X > r.view.X-gtx.Dp(14) || q.In(r.over) {
				continue
			}
			gtx.Execute(key.FocusCmd{Tag: &r.u.keyTag})
			s, _, on := r.hit(q)
			if gtx.Now.Sub(r.clickAt) < 400*time.Millisecond && abs(q.X-r.pressAt.X)+abs(q.Y-r.pressAt.Y) < gtx.Dp(8) {
				r.clicks++
			} else {
				r.clicks = 1
			}
			r.clickAt, r.pressAt = gtx.Now, q
			r.tools, r.pop = false, nil
			if p.Modifiers.Contain(key.ModShift) && r.hasSel {
				r.b, r.dragging = s, true
				continue
			}
			r.a, r.b, r.hasSel = s, s, false
			r.dragging = true
			if sp := r.sets[s.i]; sp != nil && r.clicks > 1 && on {
				a, b := sp.word(s.at)
				if r.clicks > 2 {
					a, b = 0, len(sp.text)
				}
				r.a.at, r.b.at, r.hasSel = a, b, a < b
			}
		case pointer.Drag:
			if !r.dragging || r.clicks > 1 {
				continue
			}
			if abs(q.X-r.pressAt.X)+abs(q.Y-r.pressAt.Y) < gtx.Dp(4) && !r.hasSel {
				continue
			}
			if r.paged() {
			} else if q.Y < 0 {
				r.scroll(-gtx.Dp(16))
			} else if q.Y > r.view.Y {
				r.scroll(gtx.Dp(16))
			}
			if s, v, _ := r.hit(q); v != nil {
				r.b, r.hasSel = s, s != r.a
			}
		case pointer.Release:
			r.u.shutTop()
			if !r.dragging {
				continue
			}
			r.dragging = false
			if r.hasSel {
				t, _, _ := r.selected()
				r.hasSel = t != ""
				r.tools = r.hasSel
				continue
			}
			if r.clicks == 1 {
				r.click(q)
			}
		case pointer.Cancel:
			r.dragging = false
		case pointer.Move:
			if s, v, on := r.hit(q); on {
				cur = pointer.CursorText
				if v.para.linkAt(q.Sub(v.r.Min)) > 0 || r.noteAt(s) != nil {
					cur = pointer.CursorPointer
				}
			}
			r.cursor(cur)
		}
	}
	cursorNow.Add(gtx.Ops)
}

var cursorNow = pointer.CursorDefault

func (r *reader) cursor(c pointer.Cursor) { cursorNow = c }

func (r *reader) noteAt(s spot) *high {
	for k, h := range r.high[s.i] {
		if s.at >= h.a && s.at < h.b {
			return &r.high[s.i][k]
		}
	}
	return nil
}

func (r *reader) click(q image.Point) {
	for _, v := range r.vis {
		if v.para == nil && r.cur.blocks[v.i].Art != "" && q.In(v.c) {
			r.pictureBox(r.cur.blocks[v.i].Art)
			return
		}
	}
	s, v, on := r.hit(q)
	if !on {
		return
	}
	if n := v.para.linkAt(q.Sub(v.r.Min)); n > 0 {
		l := r.cur.blocks[v.i].Links[n-1]
		if l.Ext != "" {
			bg(r.u, func() (none, error) { return post[none](r.u.h, "/api/browse", obj{"url": l.Ext}) }, nil)
		} else {
			r.load(l.Ch, dest{frag: l.Frag})
		}
		return
	}
	if h := r.noteAt(s); h != nil {
		r.pop = h.mark
		r.popAt = image.Rectangle{Min: q, Max: q}
		for _, b := range v.para.rects(h.a, h.b) {
			r.popAt = b.Add(v.r.Min)
		}
	}
}

/* ---------- keys ---------- */

func (r *reader) press(gtx C, k key.Event, ctrl bool) {
	u := r.u
	if ctrl {
		switch k.Name {
		case "F":
			if r.panel != "search" {
				r.togglePanel("search")
			}
			u.focus = "search"
		case "+", "=":
			r.zoom(1)
		case "-":
			r.zoom(-1)
		case key.NameRightArrow:
			r.chapterBy(1)
		case key.NameLeftArrow:
			r.chapterBy(-1)
		case "B":
			r.format(false)
		case "I":
			r.format(true)
		case "C":
			r.copyNow = true
		case "V":
			if r.panel == "art" && r.paste != nil {
				u.pastePicture(r.paste)
			}
		}
		return
	}
	switch k.Name {
	case key.NameEscape:
		switch {
		case r.tools || r.pop != nil || r.hasSel:
			r.tools, r.pop, r.hasSel = false, nil, false
		case r.panel != "":
			r.togglePanel(r.panel)
		case u.top.open:
			u.top.open = false
		case u.full:
			u.fullscreen()
		default:
			u.home()
		}
	case key.NameRightArrow, key.NamePageDown:
		r.turn(1)
	case key.NameLeftArrow, key.NamePageUp:
		r.turn(-1)
	case key.NameSpace:
		if k.Modifiers.Contain(key.ModShift) {
			r.turn(-1)
		} else {
			r.turn(1)
		}
	case key.NameDownArrow:
		if r.paged() {
			r.turn(1)
		} else {
			r.scroll(gtx.Dp(60))
		}
	case key.NameUpArrow:
		if r.paged() {
			r.turn(-1)
		} else {
			r.scroll(-gtx.Dp(60))
		}
	case key.NameHome:
		r.goTop()
	case key.NameEnd:
		if r.cur != nil {
			r.place(dest{end: true})
		}
	case "H":
		u.toNovel()
	case "O":
		r.switchText(!r.orig)
	case "F":
		r.togglePanel("look")
	case "C":
		r.toggleToc()
	case "B":
		r.bookmark()
	case "M":
		r.togglePanel("notes")
	case "N":
		r.togglePanel("names")
	case "A":
		r.togglePanel("ai")
	case "I":
		r.togglePanel("art")
	case "L":
		u.nar.toggle()
	case "S":
		u.nar.skip(1)
	case "W":
		u.nar.skip(-1)
	}
}

func (r *reader) zoom(d float32) {
	r.u.set.Size = max(12, min(40, r.u.set.Size+d))
	r.u.look()
}

func (r *reader) toggleToc() {
	r.tocOpen = !r.tocOpen
	r.u.set.TOC, r.tocSeek = r.tocOpen, true
	r.u.save()
}

func (r *reader) switchText(orig bool) {
	if orig == r.orig || !r.canSwitch() {
		return
	}
	r.orig = orig
	r.pickToc()
	r.reload()
	r.u.nar.revoice()
}

func (r *reader) canSwitch() bool {
	return len(r.edited) > 0 || r.names.Fixes > 0 || r.orig || slices.ContainsFunc(r.pics.album.Pictures, func(p art.Picture) bool { return p.Kept && p.Placed })
}

func (r *reader) togglePanel(n string) {
	r.u.top.open = false
	if r.panel == n {
		r.panel, r.u.blur = "", true
		return
	}
	r.panel = n
	delete(r.u.lists, "panel")
	r.u.loadPanel(n)
	if n == "search" {
		r.u.focus = "search"
	}
}

/* ---------- the screen ---------- */

func (r *reader) layout(gtx C) {
	u := r.u
	top := []layout.FlexChild{layout.Rigid(u.topBars(u.menuBar(), r.bar))}
	top = append(top, layout.Flexed(1, func(gtx C) D {
		var l []layout.FlexChild
		line := layout.Rigid(func(gtx C) D {
			s := image.Pt(1, gtx.Constraints.Max.Y)
			fill(gtx.Ops, u.p.line, s)
			return D{Size: s}
		})
		side := func(w unit.Dp, x W) layout.FlexChild {
			return layout.Rigid(func(gtx C) D {
				gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(w), gtx.Constraints.Max.Y))
				fill(gtx.Ops, u.p.paper, gtx.Constraints.Max)
				x(gtx)
				return D{Size: gtx.Constraints.Max}
			})
		}
		room := gtx.Constraints.Max.X
		if r.tocOpen && (room > gtx.Dp(900) || r.panel == "" && room > gtx.Dp(560)) {
			l = append(l, side(280, r.tocView), line)
		}
		page := r.page
		if u.full {
			page = func(gtx C) D {
				paper, _ := r.colors()
				size, strip := gtx.Constraints.Max, gtx.Dp(topRead)
				fill(gtx.Ops, paper, size)
				defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
				defer op.Offset(image.Pt(0, strip)).Push(gtx.Ops).Pop()
				gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-strip))
				r.page(gtx)
				return D{Size: size}
			}
		}
		l = append(l, layout.Flexed(1, page))
		if r.panel != "" {
			l = append(l, line, side(360, func(gtx C) D {
				t, ws := u.panel(r.panel)
				return pad(16, 4, 10, 18, u.scroll("panel", 14, append([]W{ends(u.h2(t), u.btn("panel/x", "Close", B{look: quiet, icon: u.cross()}, func() { r.togglePanel(r.panel) }))}, ws...)...))(gtx)
			}))
		}
		return layout.Flex{}.Layout(gtx, l...)
	}))
	if b := u.nar.bar(); b != nil {
		top = append(top, layout.Rigid(u.hr()), layout.Rigid(b))
	}
	if b := u.jobBar(); b != nil {
		top = append(top, layout.Rigid(u.hr()), layout.Rigid(b))
	}
	top = append(top, layout.Rigid(u.hr()), layout.Rigid(r.foot))
	layout.Flex{Axis: layout.Vertical}.Layout(gtx, top...)
	u.fullTop(gtx, topRead)
}

func (r *reader) bar(gtx C) D {
	u := r.u
	fill(gtx.Ops, u.p.paper, image.Pt(gtx.Constraints.Max.X, gtx.Dp(44)))
	b := func(name, label string) W {
		return u.btn("top/"+name, label, B{look: quiet, on: r.panel == name}, func() { r.togglePanel(name) })
	}
	small := gtx.Constraints.Max.X < gtx.Dp(1060)
	title := r.book.Title
	if i := r.tocAt(r.ch, r.at); i >= 0 {
		title += "  ·  " + r.toc[i].Title
	}
	var sw W
	if r.canSwitch() {
		now := "Edited"
		if r.src == "ai" {
			now = "Translated"
		}
		sw = flow(4, u.btn("sw/o", "Original", B{small: true, on: r.orig}, func() { r.switchText(true) }), u.btn("sw/n", now, B{small: true, on: !r.orig}, func() { r.switchText(false) }))
	}
	l := []W{sw, u.btn("top/mark", "Bookmark this place", B{look: quiet, icon: u.flag(r.cur != nil && r.here() != nil)}, r.bookmark), u.btn("top/listen", "Listen", B{look: quiet, on: u.nar.on}, u.nar.toggle)}
	if small {
		l = append(l, u.btn("top/more", "More", B{look: quiet, icon: u.dots()}, func() {
			var e []entry
			for _, o := range []opt{{"search", "Search"}, {"names", "Names and words"}, {"notes", "Bookmarks and notes"}, {"ai", "AI"}, {"art", "Pictures"}, {"look", "Font and colors"}, {"voice", "Voices"}} {
				e = append(e, entry{label: o.t, on: r.panel == o.v, do: func() { r.togglePanel(o.v) }})
			}
			u.open(e)
		}))
	} else {
		l = append(l, b("search", "Search"), b("names", "Names"), b("notes", "Notes"), b("ai", "AI"), b("art", "Pictures"), b("look", "Font"))
	}
	d := pad(5, 8, 5, 8, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.btn("top/lib", "‹ Library", B{look: quiet}, u.home)),
			layout.Rigid(u.btn("top/toc", "Chapters", B{look: quiet, on: r.tocOpen}, r.toggleToc)),
			layout.Flexed(1, pad(0, 12, 0, 12, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				c := u.p.dim
				if at(u.clicks, "top/novel").Hovered() {
					c = u.p.accent
				}
				return u.tap("top/novel", u.toNovel, pad(6, 0, 6, 0, u.text(title, T{color: c, lines: 1, align: 2})))(gtx)
			})),
			layout.Rigid(flow(2, l...)))
	})(gtx)
	return d
}

// track shows how far the novel is read. A click goes to that part.
func (r *reader) track(gtx C) D {
	u := r.u
	w := gtx.Constraints.Max.X
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &r.trackTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := e.(pointer.Event); ok && e.Buttons == pointer.ButtonPrimary && w > 0 {
			f := e.Position.X / float32(w) * float32(r.book.Chapters)
			ch := max(0, min(r.book.Chapters-1, int(f)))
			gtx.Execute(op.InvalidateCmd{})
			u.later(func() {
				if ch == r.ch && r.cur != nil && len(r.parts) > 1 { // to a chapter in the same file
					k := 0
					for k+1 < len(r.parts) && float32(r.full.cum[r.parts[k+1]]) <= (f-float32(ch))*float32(r.full.total) {
						k++
					}
					r.step(k, dest{})
					return
				}
				r.load(ch, dest{})
			})
		}
	}
	s := image.Pt(w, gtx.Dp(24))
	defer clip.Rect{Max: s}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &r.trackTag)
	pointer.CursorPointer.Add(gtx.Ops)
	defer op.Offset(image.Pt(0, gtx.Dp(10))).Push(gtx.Ops).Pop()
	u.progress(float32(r.frac), 4)(gtx)
	return D{Size: s}
}

func (r *reader) foot(gtx C) D {
	u := r.u
	fill(gtx.Ops, u.p.paper, image.Pt(gtx.Constraints.Max.X, gtx.Dp(38)))
	i := r.tocAt(r.ch, r.at)
	at, of := r.ch+1, r.book.Chapters
	if len(r.parts) > 1 && len(r.toc) > of {
		at, of = max(i, 0)+1, len(r.toc)
	}
	return pad(3, 8, 3, 8, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.btn("foot/prev", "‹ Previous", B{look: quiet, off: r.ch == 0 && i < 1}, func() { r.chapterBy(-1) })),
			layout.Flexed(1, pad(0, 14, 0, 14, r.track)),
			layout.Rigid(u.text(fmt.Sprintf("%s / %s  ·  %.1f%%", number(at), number(of), r.frac*100), T{size: 13, color: u.p.dim})),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(u.btn("foot/next", "Next ›", B{look: quiet, off: r.ch >= r.book.Chapters-1 && i >= len(r.toc)-1}, func() { r.chapterBy(1) })))
	})(gtx)
}

func (r *reader) tocView(gtx C) D {
	u := r.u
	q := strings.ToLower(strings.TrimSpace(u.value("tocq")))
	var rows []int
	now, sel := r.tocAt(r.ch, r.at), 0
	for i, t := range r.toc {
		if q == "" || strings.Contains(strings.ToLower(t.Title), q) {
			if i == now {
				sel = len(rows)
			}
			rows = append(rows, i)
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(pad(10, 12, 10, 12, u.field("tocq", F{hint: "Find a chapter"}))), layout.Flexed(1, func(gtx C) D {
		l := at(u.lists, "toc")
		l.Axis = layout.Vertical
		if r.tocSeek && q == "" {
			r.tocSeek = false
			if sel < l.Position.First+1 || sel > l.Position.First+l.Position.Count-3 {
				l.Position = layout.Position{BeforeEnd: true, First: max(0, sel-6)}
			}
		}
		if len(rows) == 0 {
			s := "This novel has no table of contents."
			if q != "" {
				s = "No chapter matches."
			}
			return pad(4, 12, 0, 14, u.note(s))(gtx)
		}
		return u.list(l).Layout(gtx, len(rows), func(gtx C, i int) D {
			t := r.toc[rows[i]]
			ind := unit.Dp(min(t.Level, 4)) * 12
			return u.tocRow(fmt.Sprintf("toc/%d", rows[i]), t.Title, ind, rows[i] == now, r.edited[t.Ch] && !r.orig, func() {
				u.blur = true // the keys go to the page again
				if t.Ch == r.ch && r.cur != nil {
					if t.Block > 0 {
						r.showPart(dest{block: t.Block})
						r.u.nar.partShown(r.ch, t.Block)
						return
					}
				}
				r.load(t.Ch, dest{block: t.Block, frag: t.Frag})
			})(gtx)
		})
	}))
}

func (k *kit) tocRow(name, label string, ind unit.Dp, on, edited bool, do func()) W {
	return func(gtx C) D {
		c := at(k.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			k.later(do)
		}
		return c.Layout(gtx, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			bg, fg := color.NRGBA{}, k.p.ink
			if c.Hovered() {
				bg = alpha(k.p.dim, 30)
			}
			if on {
				bg, fg = k.p.tint, k.p.accent
			}
			return box(bg, color.NRGBA{}, 0, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				d := pad(7, 14, 7, 14+ind, k.text(label, T{bold: on, color: fg, lines: 1}))(gtx)
				if edited {
					r := gtx.Dp(5)
					t := op.Offset(image.Pt(gtx.Dp(5), (d.Size.Y-r)/2)).Push(gtx.Ops)
					round(gtx.Ops, k.p.accent, image.Pt(r, r), r/2)
					t.Pop()
				}
				return d
			})(gtx)
		})
	}
}

/* ---------- the page ---------- */

func (r *reader) colors() (paper, ink color.NRGBA) {
	paper, ink = r.u.p.paper, r.u.p.ink
	if c, ok := hex(r.u.set.Paper); ok {
		paper = c
	}
	if c, ok := hex(r.u.set.Ink); ok {
		ink = c
	}
	return
}

func hex(s string) (color.NRGBA, bool) {
	var x uint32
	if len(s) != 7 || s[0] != '#' {
		return color.NRGBA{}, false
	}
	if _, err := fmt.Sscanf(s[1:], "%06x", &x); err != nil {
		return color.NRGBA{}, false
	}
	return rgb(x), true
}

func unitOf(v float32) unit.Dp { return unit.Dp(v) }

func (r *reader) typeset(gtx C, w int, ink color.NRGBA) typeset {
	s := &r.u.set
	set := r.u.textSet(float32(gtx.Sp(unit.Sp(s.Size))), w, ink, r.u.p.accent)
	set.Space, set.Para, set.Indent, set.Both = s.Space, s.Para, s.Indent, s.Align == "justify"
	if _, own := hex(s.Paper); own {
		set.Link = ink
	}
	return set
}

func (r *reader) page(gtx C) D {
	u := r.u
	size := gtx.Constraints.Max
	paper, ink := r.colors()
	fill(gtx.Ops, paper, size)
	r.view = size
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, &r.tag)
	r.pointer(gtx)
	if r.copyNow {
		r.copyNow = false
		if t, _, _ := r.selected(); t != "" {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(t))})
			u.toast("Copied.")
		}
	}
	if r.cur == nil {
		if r.err != "" {
			return pad(40, 40, 0, 40, wide(560, u.bad(r.err)))(gtx)
		}
		return D{Size: size}
	}
	if r.paged() {
		return r.spread(gtx, ink)
	}
	side := gtx.Dp(38)
	r.lim = max(200, r.view.Y*9/10)
	w := max(gtx.Dp(120), min(gtx.Dp(unit.Dp(u.set.Width*16)), size.X-2*side))
	set := r.typeset(gtx, w, ink)
	if set != r.set {
		if r.set != (typeset{}) || r.sets == nil {
			// Same paragraph at the top after the change.
			if r.list.Position.First > 0 && r.set.Width != 0 {
				r.list.Position.Offset = 0
			}
		}
		r.set = set
		r.clear()
	}
	left := (size.X - w) / 2
	r.col = image.Rect(left, 0, left+w, size.Y)
	n := len(r.cur.blocks) + 2
	was := r.seenPos
	u.list(&r.list).Layout(gtx, n, func(gtx C, i int) D {
		gtx.Constraints = layout.Constraints{Min: image.Pt(size.X, 0), Max: image.Pt(size.X, 1<<20)}
		var h int
		switch i {
		case 0:
			h = r.head(gtx, left, w)
		case n - 1:
			h = r.tail(gtx, left, w)
		default:
			h = r.block(gtx, i-1, left)
		}
		r.heights[i] = h
		return D{Size: image.Pt(size.X, h)}
	})
	p := r.list.Position
	if p.First < was.First || p.First == was.First && p.Offset < was.Offset {
		u.peek()
	} else if p.First > was.First || p.Offset > was.Offset {
		u.top.open = false
	}
	r.seenPos = p

	// Where everything is, for the pointer.
	r.vis = r.vis[:0]
	y := -r.list.Position.Offset
	for i := r.list.Position.First; i < min(n, r.list.Position.First+max(1, r.list.Position.Count)); i++ {
		h := r.heights[i]
		if i > 0 && i < n-1 {
			b := &r.cur.blocks[i-1]
			ind := r.indent(gtx, b)
			s := shown{i: i - 1, r: image.Rect(left+ind, y, left+w, y+h), para: r.sets[i-1]}
			if s.para != nil {
				up := r.above(b, i-1)
				s.r = image.Rect(left+ind, y+up, left+w, y+up+s.para.size.Y)
			}
			s.c = s.r.Intersect(image.Rect(0, 0, size.X, 1<<20))
			r.vis = append(r.vis, s)
		}
		y += h
	}
	r.moved()
	u.nar.follow()
	r.overlays(gtx)
	return D{Size: size}
}

func (r *reader) indent(gtx C, b *block) int { return gtx.Dp(unit.Dp(26 * min(b.Indent, 5))) }

func (r *reader) above(b *block, i int) int {
	if b.Head > 0 && i > 0 {
		return int(r.set.Size * 1.1)
	}
	return 0
}

func (r *reader) head(gtx C, left, w int) int {
	y := gtx.Dp(26)
	for k := range r.marks {
		m := r.marks[k]
		if m.Ch != r.ch || m.Block >= 0 || r.part > 0 {
			continue
		}
		u := r.u
		t := op.Offset(image.Pt(left, y)).Push(gtx.Ops)
		in := gtx
		in.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, 1<<20)}
		c := at(u.clicks, "chnote/"+m.ID)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			r.editNote(m)
		}
		d := c.Layout(in, box(u.p.tint, u.p.line, 6, pad(10, 14, 10, 14, stack(3, u.text("Chapter note", T{size: 12, bold: true, color: u.p.accent}), u.text(m.Note, T{})))))
		t.Pop()
		y += d.Size.Y + gtx.Dp(12)
	}
	return y
}

func (r *reader) tail(gtx C, left, w int) int {
	b := r.u.btn("page/next", "Next chapter", B{look: mainB}, r.onward)
	if !r.more() {
		if b = r.u.webLine("page/web", r.book.ID); b == nil {
			return gtx.Dp(90)
		}
	}
	y := gtx.Dp(22)
	in := gtx
	in.Constraints = layout.Constraints{Max: image.Pt(w, 1<<20)}
	m := op.Record(gtx.Ops)
	d := b(in)
	c := m.Stop()
	defer op.Offset(image.Pt(left+(w-d.Size.X)/2, y)).Push(gtx.Ops).Pop()
	c.Add(gtx.Ops)
	return y + d.Size.Y + gtx.Dp(60)
}

// setPara gives a paragraph with its lines set.
func (r *reader) setPara(gtx C, i int) *setPara {
	p := r.sets[i]
	if p == nil {
		b := &r.cur.blocks[i]
		t := r.set
		t.Width = max(40, r.set.Width-r.indent(gtx, b))
		if b.Caption {
			t.Size *= 0.82
		}
		p = t.set(r.u.fo.sh, b)
		r.sets[i] = p
	}
	return p
}

// picSize is how large a picture is drawn. It is zero for a kind of picture
// that the app cannot draw.
func (r *reader) picSize(gtx C, i int) image.Point {
	b := &r.cur.blocks[i]
	if b.W == 0 || b.H == 0 {
		return image.Point{}
	}
	w := max(40, r.set.Width-r.indent(gtx, b))
	s := image.Pt(min(w, gtx.Dp(unit.Dp(b.W))), 0)
	lim := r.lim
	if i+1 < len(r.cur.blocks) && r.cur.blocks[i+1].Caption { // room for it below
		lim = max(lim/2, lim-int(r.set.Size*r.set.Para)-r.setPara(gtx, i+1).size.Y)
	}
	if s.Y = s.X * b.H / b.W; s.Y > lim {
		s = image.Pt(max(1, lim*b.W/b.H), lim)
	}
	return s
}

func (r *reader) block(gtx C, i, left int) int {
	u := r.u
	b := &r.cur.blocks[i]
	gap := int(r.set.Size * r.set.Para)
	ind := r.indent(gtx, b)
	switch b.Kind {
	case rule:
		s := image.Pt(r.set.Width/4, max(1, gtx.Dp(1)))
		defer op.Offset(image.Pt(left+(r.set.Width-s.X)/2, gap)).Push(gtx.Ops).Pop()
		fill(gtx.Ops, alpha(r.set.Ink, 90), s)
		return gap*3 + s.Y
	case pict:
		s := r.picSize(gtx, i)
		if s.Y == 0 {
			return 0
		}
		defer op.Offset(image.Pt(left+(r.set.Width-s.X)/2, 0)).Push(gtx.Ops).Pop()
		if p := u.pic.get(unescape(b.Img)); p.ready {
			drawFit(gtx, p, s, false)
		} else {
			fill(gtx.Ops, alpha(r.set.Ink, 14), s)
		}
		return s.Y + gap
	}
	p := r.setPara(gtx, i)
	up := r.above(b, i)
	defer op.Offset(image.Pt(left, up)).Push(gtx.Ops).Pop()
	h := p.size.Y
	if b.N >= 0 && u.nar.says(r.ch, b.N) {
		t := op.Offset(image.Pt(-gtx.Dp(12), -gtx.Dp(3))).Push(gtx.Ops)
		round(gtx.Ops, alpha(u.p.accent, 34), image.Pt(r.set.Width+gtx.Dp(24), h+gtx.Dp(6)), gtx.Dp(6))
		t.Pop()
	}
	if i == r.flash {
		if d := gtx.Now.Sub(r.flashAt); d < 2500*time.Millisecond {
			a := uint8(110 - 110*d/(2500*time.Millisecond))
			t := op.Offset(image.Pt(-gtx.Dp(12), -gtx.Dp(3))).Push(gtx.Ops)
			round(gtx.Ops, alpha(u.p.star, a), image.Pt(r.set.Width+gtx.Dp(24), h+gtx.Dp(6)), gtx.Dp(6))
			t.Pop()
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(40 * time.Millisecond)})
		} else {
			r.flash = -1
		}
	}
	bar := func(x int, c color.NRGBA) {
		t := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		round(gtx.Ops, c, image.Pt(gtx.Dp(3), h), gtx.Dp(1))
		t.Pop()
	}
	if b.Edited != "" && u.set.Marks && !r.orig {
		bar(-gtx.Dp(14), alpha(u.p.accent, 130))
	}
	for _, m := range r.marks {
		if m.Ch == r.ch && m.Note == "" && m.Block == b.N && b.N >= 0 {
			bar(-gtx.Dp(20), u.p.star)
		}
	}
	if b.Quote {
		bar(ind-gtx.Dp(16), alpha(r.set.Ink, 60))
	}
	if b.Mark != "" {
		t := r.set
		t.Width = gtx.Dp(60)
		m := t.set(u.fo.sh, &block{Spans: []span{{Text: b.Mark}}, Mark: b.Mark})
		x := 0
		if len(m.cl) > 0 {
			c := m.cl[len(m.cl)-1]
			x = (c.x + c.w).Ceil()
		}
		o := op.Offset(image.Pt(ind-x-gtx.Dp(8), 0)).Push(gtx.Ops)
		m.call.Add(gtx.Ops)
		o.Pop()
	}
	defer op.Offset(image.Pt(ind, 0)).Push(gtx.Ops).Pop()
	paint := func(a, b int, c color.NRGBA) {
		for _, q := range p.rects(a, b) {
			t := op.Offset(q.Min).Push(gtx.Ops)
			fill(gtx.Ops, c, q.Size())
			t.Pop()
		}
	}
	for _, x := range r.high[i] {
		paint(x.a, min(x.b, len(p.text)), alpha(u.p.mark, 170))
	}
	if r.hasSel {
		if a, e := r.ends(); i >= a.i && i <= e.i {
			from, to := 0, len(p.text)
			if i == a.i {
				from = a.at
			}
			if i == e.i {
				to = e.at
			}
			paint(from, to, alpha(u.p.accent, 80))
		}
	}
	p.call.Add(gtx.Ops)
	return up + h + gap
}

// overlays are the buttons beside selected words and the note that was clicked.
func (r *reader) overlays(gtx C) {
	u := r.u
	r.over = image.Rectangle{}
	put := func(near image.Rectangle, w W) {
		m := op.Record(gtx.Ops)
		in := gtx
		in.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(620), r.view.X-16), r.view.Y)}
		d := box(u.p.paper, u.p.line, 8, pad(6, 8, 6, 8, w))(in)
		c := m.Stop()
		p := image.Pt(near.Min.X+(near.Dx()-d.Size.X)/2, near.Min.Y-d.Size.Y-gtx.Dp(8))
		if p.Y < 4 {
			p.Y = near.Max.Y + gtx.Dp(8)
		}
		p.X = max(8, min(p.X, r.view.X-d.Size.X-8))
		p.Y = max(4, min(p.Y, r.view.Y-d.Size.Y-4))
		r.over = image.Rectangle{Min: p, Max: p.Add(d.Size)}
		t := op.Offset(p).Push(gtx.Ops)
		shadow(gtx, d.Size, 8)
		block_(gtx, &r.tools, d.Size)
		c.Add(gtx.Ops)
		t.Pop()
	}
	if m := r.pop; m != nil {
		put(r.popAt, wide(380, stack(8, u.text(m.Note, T{}), flow(8, u.btn("pop/edit", "Edit", B{small: true}, func() { r.pop = nil; r.editNote(*m) }), u.btn("pop/del", "Delete", B{small: true, look: danger}, func() { r.deleteMark(m.ID, "Note deleted.") }), u.btn("pop/x", "Close", B{small: true}, func() { r.pop = nil })))))
		return
	}
	if !r.tools || !r.hasSel || r.dragging {
		return
	}
	var near image.Rectangle
	a, e := r.ends()
	for _, v := range r.vis {
		if v.para == nil || v.i < a.i || v.i > e.i {
			continue
		}
		from, to := 0, len(v.para.text)
		if v.i == a.i {
			from = a.at
		}
		if v.i == e.i {
			to = e.at
		}
		for _, q := range v.para.rects(from, to) {
			near = near.Union(q.Add(v.r.Min).Intersect(v.c)) // an empty one adds nothing
		}
	}
	if near.Empty() {
		return
	}
	put(near.Intersect(image.Rectangle{Max: r.view}), r.selTools())
}

func (r *reader) selTools() W {
	u := r.u
	txt, blocks, at := r.selected()
	b := func(n, label string, do func()) W {
		return u.btn("sel/"+n, label, B{look: quiet, small: true}, func() { r.tools = false; do() })
	}
	l := []W{}
	if !r.orig && len(blocks) > 0 {
		if len([]rune(txt)) <= 80 && !strings.Contains(txt, "\n") {
			l = append(l, b("fix", "Fix word", func() { u.fixWord(newRule(txt)) }))
		}
		l = append(l, b("edit", "Edit", func() { r.editPara(blocks[0]) }),
			r.styleBtn("B", "Bold", false), r.styleBtn("I", "Italic", true),
			b("cut", "Remove", func() {
				n := len([]rune(strings.TrimSpace(r.cur.blocks[max(0, r.find(blocks[0]))].text())))
				u.cutBox(newCut(txt, len([]rune(txt))*10 >= n*8), r.book.ID)
			}),
			b("note", "Note", func() {
				r.editNote(store.Mark{Ch: r.ch, Block: blocks[0], At: at, Quote: strings.Join(strings.Fields(txt), " ")})
			}),
			b("tr", "Translate", func() { u.ai.sel = blocks; u.ai.scope = "sel"; u.set.Task = "translate"; r.openPanel("ai") }),
			b("art", "Picture", func() { r.scene(blocks) }),
			b("ai", "AI", func() { u.ai.sel = blocks; u.ai.scope = "sel"; r.openPanel("ai") }),
			b("who", "Speaker", func() { u.speaker(blocks) }))
		if r.edited[r.ch] {
			l = append(l, b("undo", "Undo changes", func() { r.undoEdits(blocks) }))
		}
	}
	if len(blocks) > 0 {
		l = append(l, b("listen", "Listen from here", func() { u.nar.start(r.ch, blocks[0]) }))
	}
	return flow(2, append(l, b("copy", "Copy", func() { r.copyNow = true }))...)
}

// styleBtn is lit when all the selected words have the style.
func (r *reader) styleBtn(letter, name string, ital bool) W {
	return r.u.btn("sel/"+name, letter, B{look: quiet, small: true, on: r.allSet(ital), bold: !ital, ital: ital}, func() { r.format(ital) })
}

func (r *reader) openPanel(n string) {
	if r.panel != n {
		r.togglePanel(n)
	}
}

// undoEdits brings back the text of the book in the selected paragraphs.
func (r *reader) undoEdits(blocks []int) {
	ch := r.ch
	bg(r.u, func() (v none, err error) {
		for _, b := range blocks {
			if v, err = post[none](r.u.h, "/api/revert", obj{"b": r.book.ID, "ch": ch, "block": b}); err != nil {
				return
			}
		}
		return
	}, func(none) {
		r.changed(ch)
		r.hasSel = false
		r.reload()
		r.refreshToc()
	})
}

// editPara changes one paragraph by hand.
func (r *reader) editPara(n int) {
	i := r.find(n)
	if i < 0 {
		return
	}
	u := r.u
	was := r.cur.blocks[i].inline()
	edited := r.cur.blocks[i].Edited != ""
	u.put("para", strings.ReplaceAll(was, "<br>", "\n"))
	u.focus = "para"
	ch := r.ch
	after := func(none) {
		r.changed(ch)
		r.edited[ch] = true
		r.hasSel = false
		r.reload()
		r.refreshToc()
	}
	save := func() {
		t := strings.ReplaceAll(strings.TrimSpace(u.value("para")), "\n", "<br>")
		u.shut()
		if t == was {
			return
		}
		bg(u, func() (none, error) {
			return post[none](u.h, "/api/edit", obj{"b": r.book.ID, "ch": ch, "block": n, "text": t})
		}, after)
	}
	u.show(680, nil, func() []W {
		var back W
		if edited {
			back = u.btn("p/back", "Back to the original", B{}, func() {
				u.shut()
				bg(u, func() (none, error) {
					return post[none](u.h, "/api/revert", obj{"b": r.book.ID, "ch": ch, "block": n})
				}, after)
			})
		}
		return []W{u.h2("Edit this paragraph"), u.field("para", F{tall: 220}), u.note("Words between <i> and </i> are italic, and between <b> and </b> bold. Your original book stays unchanged."),
			flow(8, u.btn("p/save", "Save", B{look: mainB}, save), u.btn("p/no", "Cancel", B{}, u.shut), back)}
	})
}
