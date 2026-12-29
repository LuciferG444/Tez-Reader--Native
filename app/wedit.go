package main

import (
	"image"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

/* The page on which a chapter is written. */

type wset struct {
	p    *setPara
	note int   // number of the first footnote
	disp []int // place of each letter in the text as shown, when they differ
}

func (s *wset) out(i int) int {
	if s.disp == nil {
		return i
	}
	return s.disp[min(i, len(s.disp)-1)]
}

func (s *wset) in(i int) int {
	if s.disp == nil {
		return i
	}
	for k, d := range s.disp {
		if d >= i {
			return k
		}
	}
	return len(s.disp) - 1
}

type wshown struct {
	p   int
	r   image.Rectangle // of the text
	set *wset
}

type wedit struct {
	u       *ui
	d       *doc
	picture func(id string) (src string, size image.Point, caption string)
	press   func(at pos) bool // a click on a picture or footnote
	menu    func()
	names   map[string]bool // that are spelled right; nil turns spelling off
	calm    bool            // focus mode: only this paragraph in full ink
	image   func()          // pastes a picture, if one was copied
	marks   map[int]bool    // paragraphs with a suggestion
	finds   []found
	findAt  int

	list    widget.List
	set     typeset
	sets    map[*wpara]*wset
	vis     []wshown
	heights map[int]int
	view    image.Point
	left    int

	tag      bool
	eol      bool
	goal     int // where up and down aim at, or -1
	show     int // frames in which the caret is brought into view
	blink    time.Time
	want     bool // the keyboard, in the next frame
	paste    bool
	focused  bool
	dragging bool
	clicks   int
	clickAt  time.Time
	pressAt  image.Point
	typed    time.Time
	seen     layout.Position
	cursor   pointer.Cursor

	comp     key.Range
	snipFrom int
	snipTo   int
	snip     key.Snippet
	selSent  key.SelectionCmd
}

func newEdit(u *ui, src string) *wedit {
	e := &wedit{u: u, d: newDoc(src), sets: map[*wpara]*wset{}, heights: map[int]int{}, goal: -1, blink: time.Now(), comp: key.Range{Start: -1, End: -1}}
	e.list.Axis = layout.Vertical
	return e
}

// did is called after each change or move by the person.
func (e *wedit) did() { e.show, e.goal, e.eol, e.blink = 4, -1, false, time.Now() }

func (e *wedit) focus() { e.want = true }

/* ---------- keys ---------- */

func (e *wedit) keys(gtx C) {
	if e.want {
		e.want = false
		gtx.Execute(key.FocusCmd{Tag: e})
	}
	if e.paste {
		e.paste = false
		gtx.Execute(clipboard.ReadCmd{Tag: e})
	}
	k := func(n key.Name, need, may key.Modifiers) event.Filter {
		return key.Filter{Focus: e, Name: n, Required: need, Optional: may}
	}
	const cmd, shift = key.ModShortcut, key.ModShift
	fs := []event.Filter{key.FocusFilter{Target: e}, transfer.TargetFilter{Target: e, Type: "application/text"}}
	for _, n := range []key.Name{key.NameEnter, key.NameReturn} {
		fs = append(fs, k(n, 0, shift))
	}
	for _, n := range []key.Name{"Z", "V"} {
		fs = append(fs, k(n, cmd, shift))
	}
	for _, n := range []key.Name{"Y", "X", "C", "A", "B", "I", "U"} {
		fs = append(fs, k(n, cmd, 0))
	}
	fs = append(fs, k("X", cmd|shift, 0), k("N", cmd|shift, 0))
	for _, n := range []key.Name{key.NameDeleteBackward, key.NameDeleteForward, key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow} {
		fs = append(fs, k(n, 0, cmd|shift))
	}
	// The system counts letters as it sent them. A changed letter shifts the rest.
	shiftBy := 0
	for {
		ev, ok := gtx.Event(fs...)
		if !ok {
			break
		}
		switch v := ev.(type) {
		case key.FocusEvent:
			e.focused = v.Focus
			e.blink = gtx.Now
			e.comp = key.Range{Start: -1, End: -1}
			e.snip, e.selSent = key.Snippet{}, key.SelectionCmd{}
			if v.Focus {
				gtx.Execute(key.SoftKeyboardCmd{Show: true})
			}
		case key.CompositionEvent:
			e.comp = key.Range(v)
		case key.SnippetEvent:
			e.snipFrom, e.snipTo = min(v.Start, v.End), max(v.Start, v.End)
		case key.SelectionEvent:
			e.d.set(e.d.at(v.Start+shiftBy), e.d.at(v.End+shiftBy))
			e.did()
		case key.EditEvent:
			from, to := min(v.Range.Start, v.Range.End), max(v.Range.Start, v.Range.End)
			a, b := e.d.sel()
			if pa, pb := e.d.at(from+shiftBy), e.d.at(to+shiftBy); pa != a || pb != b {
				style := e.d.style
				e.d.a, e.d.b = pa, pb
				e.d.style = style
			}
			t := v.Text
			if !e.u.set.Plain && e.comp.Start < 0 {
				t = e.d.smart(t)
			}
			// Undo takes back a word or a burst of typing at a time.
			if t == " " || gtx.Now.Sub(e.typed) > 1500*time.Millisecond {
				e.d.kind = ""
			}
			e.typed = gtx.Now
			if t != "" || from != to {
				e.d.insert(t, "type")
			}
			shiftBy = e.d.flat(e.d.b) - (from + len([]rune(v.Text)))
			e.did()
		case transfer.DataEvent:
			if b, err := io.ReadAll(v.Open()); err == nil && len(b) > 0 {
				e.pasted(string(b))
			}
		case key.Event:
			if v.State == key.Press {
				e.key(v)
				shiftBy = 0
			}
		}
	}
	e.focused = gtx.Focused(e)
	if e.focused {
		e.u.typing = true
	}
}

func (e *wedit) pasted(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if e.u.mine != nil && s == e.u.mineText && e.u.w.n != nil && e.u.mineOf == e.u.w.n.ID {
		e.d.paste(e.u.mine)
	} else {
		var l []string // empty lines only separate paragraphs
		for _, x := range strings.Split(s, "\n") {
			if x = strings.TrimSpace(x); x != "" {
				l = append(l, x)
			}
		}
		if len(l) == 1 && !strings.Contains(s, "\n") {
			l[0] = s
		}
		if len(l) == 0 {
			return
		}
		e.d.insert(strings.Join(l, "\n"), "")
	}
	e.did()
}

func (e *wedit) copy(cut bool) {
	if !e.d.has() {
		return
	}
	e.u.mine = e.d.copied()
	e.u.mineText = plainOf(e.u.mine)
	if e.u.w.n != nil {
		e.u.mineOf = e.u.w.n.ID
	}
	e.u.ai.copied = e.u.mineText
	if cut {
		e.d.erase(-1, false)
		e.did()
	}
}

func (e *wedit) undo() {
	if e.d.back(&e.d.undo, &e.d.redo) {
		e.did()
	}
}

func (e *wedit) redo() {
	if e.d.back(&e.d.redo, &e.d.undo) {
		e.did()
	}
}

func (e *wedit) key(k key.Event) {
	d := e.d
	word, more := k.Modifiers.Contain(key.ModShortcut), k.Modifiers.Contain(key.ModShift)
	to := func(p pos) {
		a := d.a
		if !more {
			a = p
		}
		d.set(a, p)
	}
	switch k.Name {
	case key.NameEnter, key.NameReturn:
		if more {
			d.paste([]*wpara{{tag: "p", t: []ch{{r: '\n', s: d.now()}}}})
		} else {
			d.enter()
		}
	case key.NameDeleteBackward:
		d.erase(-1, word)
	case key.NameDeleteForward:
		d.erase(1, word)
	case "Z":
		if more {
			e.redo()
		} else {
			e.undo()
		}
	case "Y":
		e.redo()
	case "V":
		e.paste = true
		if e.image != nil {
			e.image()
		}
		e.u.wake()
		return
	case "C":
		e.copy(false)
		return
	case "X":
		if more {
			d.toggle(strike)
		} else {
			e.copy(true)
		}
	case "A":
		d.set(pos{}, pos{len(d.ps), 1 << 30})
		return
	case "B":
		d.toggle(bold)
	case "I":
		d.toggle(ital)
	case "U":
		d.toggle(under)
	case "N":
		e.u.w.footnote(-1, 0)
		return
	case key.NameLeftArrow, key.NameRightArrow:
		dir := 1
		if k.Name == key.NameLeftArrow {
			dir = -1
		}
		if d.has() && !more && !word {
			a, b := d.sel()
			if dir < 0 {
				b = a
			}
			to(b)
		} else {
			to(d.step(d.b, dir, word))
		}
	case key.NameUpArrow, key.NameDownArrow, key.NamePageUp, key.NamePageDown:
		n := 1
		if k.Name == key.NamePageUp || k.Name == key.NamePageDown {
			n = max(1, int(float32(e.view.Y)/(e.set.Size*e.set.Lead))-3)
		}
		if k.Name == key.NameUpArrow || k.Name == key.NamePageUp {
			n = -n
		}
		goal := e.goal
		p, eol, x := e.lines(d.b, n, goal)
		to(p)
		e.did()
		e.eol, e.goal = eol, x
		return
	case key.NameHome, key.NameEnd:
		end := k.Name == key.NameEnd
		switch {
		case word && end:
			to(pos{len(d.ps), 1 << 30})
		case word:
			to(pos{})
		default:
			s := e.setOf(d.b.p)
			if s == nil {
				break
			}
			_, l := s.p.caret(s.out(d.b.i), e.eol, text.Start)
			i := s.p.lines[l].a
			if end {
				i = s.p.lines[l].b
			}
			to(pos{d.b.p, s.in(i)})
			e.did()
			e.eol = end
			return
		}
	}
	e.did()
}

// lines moves the caret up or down by lines.
func (e *wedit) lines(at pos, n, goal int) (pos, bool, int) {
	d := e.d
	s := e.setOf(at.p)
	l := 0
	if s != nil {
		var x int
		x, l = s.p.caret(s.out(at.i), e.eol, e.align(d.ps[at.p]))
		if goal < 0 {
			goal = x + e.indent(d.ps[at.p])
		}
	}
	goal = max(goal, 0)
	for ; n != 0; n -= sign(n) {
		l += sign(n)
		if s != nil && l >= 0 && l < len(s.p.lines) {
			continue
		}
		p := at.p + sign(n)
		if p < 0 {
			return pos{}, false, goal
		}
		if p >= len(d.ps) {
			return d.fix(pos{len(d.ps), 1 << 30}), false, goal
		}
		at.p = p
		s, l = e.setOf(p), 0
		if s != nil && n < 0 {
			l = len(s.p.lines) - 1
		}
	}
	if s == nil {
		return pos{at.p, 0}, false, goal
	}
	line := s.p.lines[l]
	i, _ := s.p.index(image.Pt(goal-e.indent(d.ps[at.p]), line.top+line.h/2))
	return d.fix(pos{at.p, s.in(i)}), i == line.b, goal
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

/* ---------- setting the text ---------- */

func (e *wedit) align(w *wpara) text.Alignment {
	if w.center {
		return text.Middle
	}
	return text.Start
}

func (e *wedit) indent(w *wpara) int {
	switch w.tag {
	case "blockquote", "ul", "ol":
		return int(e.set.Size * 1.5)
	}
	return 0
}

func (w *wpara) notes() (n int) {
	for _, c := range w.t {
		if c.note != "" {
			n++
		}
	}
	return
}

// spans is the paragraph as it is shown, with numbers for its footnotes.
func (w *wpara) spans(first int) (out []span, disp []int) {
	n := 0
	for i, c := range w.t {
		l := look{Bold: c.s&bold != 0 || w.tag == "h2", Ital: c.s&ital != 0, Under: c.s&under != 0, Strike: c.s&strike != 0}
		s := string(c.r)
		if c.note != "" {
			if disp == nil {
				for k := range i {
					disp = append(disp, k)
				}
			}
			s, l = strconv.Itoa(first), look{Rise: 1, Bold: true, Tone: toneNote}
			first++
		}
		if disp != nil {
			disp = append(disp, n)
		}
		n += len([]rune(s))
		if k := len(out) - 1; k >= 0 && out[k].look == l {
			out[k].Text += s
		} else {
			out = append(out, span{s, l})
		}
	}
	if disp != nil {
		disp = append(disp, n)
	}
	return
}

func (e *wedit) setOf(p int) *wset {
	w := e.d.ps[p]
	if w.solid() || e.set.Width == 0 {
		return nil
	}
	first := 1
	if w.notes() > 0 {
		for _, x := range e.d.ps[:p] {
			first += x.notes()
		}
	}
	if s := e.sets[w]; s != nil && s.note == first {
		return s
	}
	b := &block{Align: e.align(w)}
	s := &wset{note: first}
	b.Spans, s.disp = w.spans(first)
	if w.tag == "h2" {
		b.Head = 3
	}
	t := e.set
	t.Width -= e.indent(w)
	s.p = t.set(e.u.th.Shaper, b)
	if len(e.sets) > 600 {
		clear(e.sets)
	}
	e.sets[w] = s
	return s
}

/* ---------- pointer ---------- */

func (e *wedit) hit(q image.Point) (pos, bool, bool) {
	if len(e.vis) == 0 {
		return pos{}, false, false
	}
	v := e.vis[0]
	for _, x := range e.vis {
		if q.Y >= x.r.Min.Y {
			v = x
		}
	}
	if v.set == nil {
		return pos{v.p, 0}, false, q.In(v.r)
	}
	in := q.Sub(v.r.Min)
	i, on := v.set.p.index(in)
	eol := false
	for k, l := range v.set.p.lines {
		if in.Y >= l.top && in.Y < l.top+l.h && k < len(v.set.p.lines)-1 {
			eol = i == l.b
		}
	}
	return pos{v.p, v.set.in(i)}, eol, on && q.In(v.r)
}

func (e *wedit) pointer(gtx C) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &e.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Move | pointer.Cancel})
		if !ok {
			return
		}
		p, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		q := p.Position.Round()
		head := len(e.vis) > 0 && e.vis[0].p == 0 && q.Y < e.vis[0].r.Min.Y-gtx.Dp(6)
		switch p.Kind {
		case pointer.Press:
			if q.X > e.view.X-gtx.Dp(14) || head || len(e.vis) == 0 || q.Y > e.vis[len(e.vis)-1].r.Max.Y+gtx.Dp(400) {
				continue
			}
			at, eol, on := e.hit(q)
			e.focus()
			if p.Buttons == pointer.ButtonSecondary {
				a, b := e.d.sel()
				if !e.d.has() || at.less(a) || b.less(at) {
					e.d.set(at, at)
				}
				if e.menu != nil {
					e.u.post(e.menu)
				}
				continue
			}
			if p.Buttons != pointer.ButtonPrimary {
				continue
			}
			if gtx.Now.Sub(e.clickAt) < 400*time.Millisecond && abs(q.X-e.pressAt.X)+abs(q.Y-e.pressAt.Y) < gtx.Dp(8) {
				e.clicks++
			} else {
				e.clicks = 1
			}
			e.clickAt, e.pressAt, e.dragging = gtx.Now, q, true
			w := e.d.ps[at.p]
			switch {
			case p.Modifiers.Contain(key.ModShift):
				e.d.set(e.d.a, at)
			case e.clicks == 2 && on && !w.solid():
				a, b := at.i, at.i
				for a > 0 && isWord(w.t[a-1].r) {
					a--
				}
				for b < len(w.t) && isWord(w.t[b].r) {
					b++
				}
				e.d.set(pos{at.p, a}, pos{at.p, b})
			case e.clicks > 2 && !w.solid():
				e.d.set(pos{at.p, 0}, pos{at.p, len(w.t)})
			default:
				e.d.set(at, at)
				if on && e.press != nil && e.press(at) {
					e.dragging = false
				}
			}
			e.goal, e.eol, e.blink = -1, eol, gtx.Now
		case pointer.Drag:
			if !e.dragging || e.clicks > 1 || abs(q.X-e.pressAt.X)+abs(q.Y-e.pressAt.Y) < gtx.Dp(4) && !e.d.has() {
				continue
			}
			if q.Y < 0 {
				e.scroll(-gtx.Dp(16))
			} else if q.Y > e.view.Y {
				e.scroll(gtx.Dp(16))
			}
			at, eol, _ := e.hit(q)
			e.d.set(e.d.a, at)
			e.eol = eol
		case pointer.Release, pointer.Cancel:
			e.u.shutTop()
			e.dragging = false
		case pointer.Move:
			e.cursor = pointer.CursorText
			if len(e.vis) == 0 || head {
				e.cursor = pointer.CursorDefault
			}
		}
	}
}

func (e *wedit) scroll(px int) {
	e.list.Position.BeforeEnd = true
	e.list.Position.Offset += px
}

// goTo brings a paragraph to the top part of the page.
func (e *wedit) goTo(p int) {
	e.list.Position = layout.Position{BeforeEnd: true, First: p + 1, Offset: -e.view.Y / 4}
}

/* ---------- drawing ---------- */

// sheetTop is the room above the sheet of paper on the desk.
const sheetTop unit.Dp = 22

// layout draws the page. With a side it is a sheet with that much room beside
// the text, lying on the desk. Without, the paper fills the space.
func (e *wedit) layout(gtx C, set typeset, side int, head, tail func(gtx C, left, w int) int) D {
	size := gtx.Constraints.Max
	e.view = size
	if side == 0 {
		fill(gtx.Ops, e.u.p.paper, size)
	}
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, &e.tag)
	event.Op(gtx.Ops, e)
	key.InputHintOp{Tag: e, Hint: key.HintText}.Add(gtx.Ops)
	e.cursor.Add(gtx.Ops)
	if set != e.set {
		e.set = set
		clear(e.sets)
	}
	e.pointer(gtx)
	e.keys(gtx)
	d := e.d
	left := (size.X - set.Width) / 2
	e.left = left
	n := len(d.ps) + 2
	if e.show > 0 && len(e.vis) > 0 {
		// A paragraph far away is brought in first.
		if p := d.b.p; p < e.vis[0].p || p > e.vis[len(e.vis)-1].p {
			if p < e.vis[0].p-1 || p > e.vis[len(e.vis)-1].p+1 {
				e.goTo(p)
			}
		}
	}
	text := op.Record(gtx.Ops)
	e.u.list(&e.list).Layout(gtx, n, func(gtx C, i int) D {
		gtx.Constraints = layout.Constraints{Min: image.Pt(size.X, 0), Max: image.Pt(size.X, 1<<20)}
		var h int
		if e.calm && i != d.b.p+1 && !d.has() {
			defer paint.PushOpacity(gtx.Ops, 0.5).Pop()
		}
		switch i {
		case 0:
			h = head(gtx, left, set.Width)
		case n - 1:
			h = max(tail(gtx, left, set.Width), size.Y/3)
		default:
			h = e.para(gtx, i-1, left)
		}
		e.heights[i] = h
		return D{Size: image.Pt(size.X, h)}
	})
	page := text.Stop()
	if side > 0 {
		// The sheet begins below the top of the page and has no visible end.
		r := gtx.Dp(10)
		top := -r
		if p := e.list.Position; p.First == 0 {
			top = max(top, gtx.Dp(sheetTop)-p.Offset)
		}
		t := op.Offset(image.Pt(left-side, top)).Push(gtx.Ops)
		box(e.u.p.paper, e.u.p.line, 10, func(C) D { return D{Size: image.Pt(set.Width+2*side, size.Y-top+r)} })(gtx)
		t.Pop()
	}
	page.Add(gtx.Ops)
	e.vis = e.vis[:0]
	y := -e.list.Position.Offset
	for i := e.list.Position.First; i < min(n, e.list.Position.First+max(1, e.list.Position.Count)); i++ {
		if i > 0 && i < n-1 {
			w := d.ps[i-1]
			s := wshown{p: i - 1, r: image.Rect(left, y, left+set.Width, y+e.heights[i])}
			if s.set = e.setOf(i - 1); s.set != nil {
				s.r.Min.X += e.indent(w)
				s.r.Min.Y += e.above(w, i-1)
				s.r.Max.Y = s.r.Min.Y + s.set.p.size.Y
			}
			e.vis = append(e.vis, s)
		}
		y += e.heights[i]
	}
	e.follow(gtx)
	if p := e.list.Position; e.show == 0 {
		if p.First < e.seen.First || p.First == e.seen.First && p.Offset < e.seen.Offset {
			e.u.peek()
		} else if p.First > e.seen.First || p.Offset > e.seen.Offset {
			e.u.top.open = false
		}
	}
	e.seen = e.list.Position
	e.ime(gtx)
	return D{Size: size}
}

// caret gives the place of the caret on the page.
func (e *wedit) caret() (image.Rectangle, bool) {
	for _, v := range e.vis {
		if v.p != e.d.b.p {
			continue
		}
		if v.set == nil {
			return v.r, true
		}
		x, l := v.set.p.caret(v.set.out(e.d.b.i), e.eol, e.align(e.d.ps[v.p]))
		q := v.set.p.lines[l]
		return image.Rect(x, q.top, x+1, q.top+q.h).Add(v.r.Min), true
	}
	return image.Rectangle{}, false
}

func (e *wedit) follow(gtx C) {
	if e.show == 0 {
		return
	}
	e.show--
	r, ok := e.caret()
	if !ok {
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	top, end := gtx.Dp(28), e.view.Y-gtx.Dp(44)
	if e.calm { // the line stays near the middle
		top, end = e.view.Y*38/100, e.view.Y*60/100
	}
	if r.Dy() > end-top {
		r.Max.Y = r.Min.Y + end - top
	}
	switch {
	case r.Min.Y < top:
		e.scroll(r.Min.Y - top)
	case r.Max.Y > end:
		e.scroll(r.Max.Y - end)
	default:
		e.show = 0
		return
	}
	gtx.Execute(op.InvalidateCmd{})
}

// ime tells the system where the caret is and which words are around it.
func (e *wedit) ime(gtx C) {
	if !e.focused {
		return
	}
	r, _ := e.caret()
	asc := float32(r.Dy()) * 0.75
	c := key.SelectionCmd{Tag: e, Range: key.Range{Start: e.d.flat(e.d.a), End: e.d.flat(e.d.b)}, Caret: key.Caret{Pos: f32.Pt(float32(r.Min.X), float32(r.Min.Y)+asc), Ascent: asc, Descent: float32(r.Dy()) - asc}}
	if c != e.selSent {
		e.selSent = c
		gtx.Execute(c)
	}
	a, b := e.d.at(e.snipFrom), e.d.at(e.snipTo)
	was := *e.d
	was.a, was.b = a, b
	var s []string
	for _, w := range was.copied() {
		t := make([]rune, len(w.t))
		for i, c := range w.t {
			t[i] = c.r
		}
		s = append(s, string(t))
	}
	sn := key.Snippet{Range: key.Range{Start: e.d.flat(a), End: e.d.flat(b)}, Text: strings.Join(s, "\n")}
	if sn != e.snip {
		e.snip = sn
		gtx.Execute(key.SnippetCmd{Tag: e, Snippet: sn})
	}
}

func (e *wedit) above(w *wpara, p int) int {
	if w.tag == "h2" && p > 0 {
		return int(e.set.Size * 1.1)
	}
	return 0
}

func (e *wedit) para(gtx C, i, left int) int {
	u, w := e.u, e.d.ps[i]
	gap := int(e.set.Size * 0.85)
	a, b := e.d.sel()
	picked := e.d.has() && a.p <= i && i <= b.p
	hue := alpha(u.p.accent, 70)
	ring := func(s image.Point) { // around a picture or scene break with the caret
		if picked || !e.d.has() && e.d.b.p == i && e.focused {
			t := op.Offset(image.Pt(-gtx.Dp(6), -gtx.Dp(6))).Push(gtx.Ops)
			round(gtx.Ops, hue, s.Add(image.Pt(gtx.Dp(12), gtx.Dp(12))), gtx.Dp(6))
			t.Pop()
		}
	}
	switch w.tag {
	case "hr":
		s := e.set
		p := s.set(u.th.Shaper, &block{Align: text.Middle, Spans: []span{{Text: "*   *   *"}}})
		defer op.Offset(image.Pt(left, gap/2)).Push(gtx.Ops).Pop()
		ring(p.size)
		p.call.Add(gtx.Ops)
		return p.size.Y + gap*2
	case "figure":
		src, dim, cap := "", image.Pt(300, 200), ""
		if e.picture != nil {
			src, dim, cap = e.picture(w.pic)
		}
		if dim.X <= 0 || dim.Y <= 0 {
			dim = image.Pt(300, 200)
		}
		s := image.Pt(min(e.set.Width, gtx.Dp(420)), 0)
		if s.Y = s.X * dim.Y / dim.X; s.Y > gtx.Dp(460) {
			s.X, s.Y = max(1, gtx.Dp(460)*dim.X/dim.Y), gtx.Dp(460)
		}
		t := op.Offset(image.Pt(left+(e.set.Width-s.X)/2, gtx.Dp(8))).Push(gtx.Ops)
		ring(s)
		if p := u.pic.get(src); src != "" && p.ready {
			drawFit(gtx, p, s, false)
		} else {
			fill(gtx.Ops, u.p.tint, s)
		}
		t.Pop()
		h := s.Y + gtx.Dp(8)
		if cap != "" {
			defer op.Offset(image.Pt(left, h+gtx.Dp(4))).Push(gtx.Ops).Pop()
			in := gtx
			in.Constraints = layout.Constraints{Min: image.Pt(e.set.Width, 0), Max: image.Pt(e.set.Width, 1<<20)}
			h += gtx.Dp(4) + u.text(cap, T{size: 13, color: alpha(e.set.Ink, 170), align: text.Middle})(in).Size.Y
		}
		return h + gap
	}
	s := e.setOf(i)
	up := e.above(w, i)
	ind := e.indent(w)
	defer op.Offset(image.Pt(left+ind, up)).Push(gtx.Ops).Pop()
	h := s.p.size.Y
	if e.marks[i] {
		t := op.Offset(image.Pt(-ind-gtx.Dp(14), 0)).Push(gtx.Ops)
		round(gtx.Ops, u.p.star, image.Pt(gtx.Dp(3), h), gtx.Dp(1))
		t.Pop()
	}
	switch w.tag {
	case "blockquote":
		t := op.Offset(image.Pt(-gtx.Dp(16), 0)).Push(gtx.Ops)
		round(gtx.Ops, alpha(e.set.Ink, 60), image.Pt(gtx.Dp(3), h), gtx.Dp(1))
		t.Pop()
	case "ul", "ol":
		m := "•"
		if w.tag == "ol" {
			k := i
			for k > 0 && e.d.ps[k-1].tag == "ol" {
				k--
			}
			m = strconv.Itoa(i-k+1) + "."
		}
		t := e.set
		t.Width = ind
		p := t.set(u.th.Shaper, &block{Align: text.End, Spans: []span{{Text: m}}})
		o := op.Offset(image.Pt(-ind-gtx.Dp(8), 0)).Push(gtx.Ops)
		p.call.Add(gtx.Ops)
		o.Pop()
	}
	mark := func(a, b int, c color.NRGBA) {
		for _, q := range s.p.rects(s.out(a), s.out(b)) {
			t := op.Offset(q.Min).Push(gtx.Ops)
			fill(gtx.Ops, c, q.Size())
			t.Pop()
		}
	}
	for k, f := range e.finds {
		if f.p == i {
			c := alpha(u.p.star, 80)
			if k == e.findAt {
				c = alpha(u.p.star, 170)
			}
			mark(f.a, f.b, c)
		}
	}
	if picked {
		x, y := 0, len(w.t)
		if i == a.p {
			x = a.i
		}
		if i == b.p {
			y = b.i
		}
		mark(x, y, hue)
		if x == len(w.t) && i < b.p { // an empty line, or only the line end
			px, l := s.p.caret(s.out(x), true, e.align(w))
			t := op.Offset(image.Pt(px, s.p.lines[l].top)).Push(gtx.Ops)
			fill(gtx.Ops, hue, image.Pt(gtx.Dp(6), s.p.lines[l].h))
			t.Pop()
		}
	}
	s.p.call.Add(gtx.Ops)
	for _, x := range e.misspelled(i) {
		for _, q := range s.p.rects(s.out(x.a), s.out(x.b)) {
			wave(gtx, q, e)
		}
	}
	if e.comp.Start >= 0 { // letters that an input method is still putting together
		if x, y := e.d.at(e.comp.Start), e.d.at(e.comp.End); x.p == i && y.p == i {
			for _, q := range s.p.rects(s.out(x.i), s.out(y.i)) {
				t := op.Offset(image.Pt(q.Min.X, q.Max.Y-gtx.Dp(4))).Push(gtx.Ops)
				fill(gtx.Ops, e.set.Ink, image.Pt(q.Dx(), max(1, gtx.Dp(1))))
				t.Pop()
			}
		}
	}
	if i == e.d.b.p && e.focused {
		const beat = 530 * time.Millisecond
		k := gtx.Now.Sub(e.blink) / beat
		if k%2 == 0 {
			x, l := s.p.caret(s.out(e.d.b.i), e.eol, e.align(w))
			q := s.p.lines[l]
			o := min(q.h, int(e.set.Size*1.35))
			t := op.Offset(image.Pt(x-gtx.Dp(1)/2, q.top+(q.h-o)/2)).Push(gtx.Ops)
			fill(gtx.Ops, e.set.Ink, image.Pt(max(1, gtx.Dp(2)), o))
			t.Pop()
		}
		gtx.Execute(op.InvalidateCmd{At: e.blink.Add((k + 1) * beat)})
	}
	return up + h + gap
}

// ps gives the paragraphs that the selection touches.
func (e *wedit) selected() []int {
	if !e.d.has() {
		return nil
	}
	a, b := e.d.sel()
	var l []int
	for i := a.p; i <= b.p; i++ {
		l = append(l, i)
	}
	return l
}
