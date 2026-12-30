package main

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"unicode"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
	"golang.org/x/net/html"

	"tezreader/epub"
)

// A chapter becomes a list of blocks: paragraphs, headings, pictures and rules.
type kind byte

const (
	para kind = iota
	pict
	rule
)

type look struct {
	Bold, Ital, Under, Strike, Mono bool
	Rise                            int8 // 1 raised, -1 lowered
	Link                            int  // index+1 into block.Links
	Tone                            uint8
}

// Tones for the writing area.
const (
	toneNote uint8 = 1 + iota // the number of a footnote
	toneAdd
	toneCut
)

type span struct {
	Text string
	look
}

type link struct {
	Ch   int
	Frag string
	Ext  string
}

type block struct {
	N       int // the paragraph's number in the book, or -1
	Kind    kind
	Head    int // 1 to 6 for headings
	Align   text.Alignment
	Indent  int
	Quote   bool
	Edited  string // "ai" or "manual"
	Img     string
	W, H    int // of the picture
	IDs     []string
	Mark    string // list bullet or number
	Spans   []span
	Links   []link
	Art     string // a picture that was made for the novel
	Caption bool   // of the picture before it
}

func (b *block) text() string {
	var s strings.Builder
	for _, x := range b.Spans {
		s.WriteString(x.Text)
	}
	return s.String()
}

// inline gives the paragraph in the form in which edits are stored.
func (b *block) inline() string {
	var s strings.Builder
	for _, x := range b.Spans {
		t := strings.ReplaceAll(x.Text, "\n", "<br>")
		wrap := func(on bool, tag string) {
			if on {
				t = "<" + tag + ">" + t + "</" + tag + ">"
			}
		}
		wrap(x.Under, "u")
		wrap(x.Strike, "s")
		wrap(x.Rise > 0, "sup")
		wrap(x.Rise < 0, "sub")
		wrap(x.Ital, "i")
		wrap(x.Bold, "b")
		s.WriteString(t)
	}
	return s.String()
}

type inherit struct {
	look
	align  text.Alignment
	indent int
	quote  bool
	pre    bool
	mark   *string
}

type pageParser struct {
	out  []block
	ids  []string
	cur  *block
	pics []block
}

// parsePage reads the cleaned HTML that the engine gives for a chapter.
func parsePage(src string) []block {
	doc, err := epub.ParseHTML([]byte(src))
	if err != nil {
		return nil
	}
	p := &pageParser{}
	if b := epub.Body(doc); b != nil {
		p.kids(b, inherit{})
	}
	return p.out
}

func (p *pageParser) add(b block) {
	b.IDs, p.ids = append(p.ids, b.IDs...), nil
	p.out = append(p.out, b)
}

func (p *pageParser) kids(n *html.Node, in inherit) {
	num := 0
	if n.Data == "ol" {
		num, _ = strconv.Atoi(epub.Attr(n, "start"))
		if num == 0 {
			num = 1
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		x := in
		if c.Data == "li" {
			m := "•"
			if n.Data == "ol" {
				m = strconv.Itoa(num) + "."
				num++
			}
			x.mark = &m
		}
		p.node(c, x)
	}
}

func (p *pageParser) node(n *html.Node, in inherit) {
	if n.Type == html.TextNode {
		p.text(n.Data, in)
		return
	}
	if n.Type != html.ElementNode {
		return
	}
	if id := strings.TrimPrefix(epub.Attr(n, "id"), "x-"); id != "" {
		if p.cur != nil {
			p.cur.IDs = append(p.cur.IDs, id)
		} else {
			p.ids = append(p.ids, id)
		}
	}
	for _, a := range n.Attr {
		if a.Key == "hidden" {
			return
		}
	}
	head := 0
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		head = int(n.Data[1] - '0')
		in.Bold = true
	case "b", "strong", "th", "dt":
		in.Bold = true
	case "i", "em", "cite", "dfn", "var":
		in.Ital = true
	case "u", "ins":
		in.Under = true
	case "s", "strike", "del":
		in.Strike = true
	case "sup":
		in.Rise = 1
	case "sub":
		in.Rise = -1
	case "code", "kbd", "samp", "tt":
		in.Mono = true
	case "pre":
		in.Mono, in.pre = true, true
	case "blockquote":
		in.quote = true
		in.indent++
	case "ul", "ol", "dd":
		in.indent++
	case "center":
		in.align = text.Middle
	case "rt", "rp":
		return
	}
	for _, r := range strings.Split(epub.Attr(n, "style"), ";") {
		k, v, _ := strings.Cut(strings.ToLower(r), ":")
		switch v = strings.TrimSpace(v); strings.TrimSpace(k) {
		case "text-align":
			in.align = map[string]text.Alignment{"center": text.Middle, "right": text.End}[v]
		case "font-style":
			in.Ital = v != "normal"
		case "font-weight":
			w, err := strconv.Atoi(v)
			in.Bold = head > 0 || v == "bold" || v == "bolder" || err == nil && w >= 600
		}
	}
	num := epub.Attr(n, "data-b")
	if p.cur == nil && num != "" {
		b := block{N: -1, Head: head, Align: in.align, Indent: in.indent, Quote: in.quote, Edited: epub.Attr(n, "data-s")}
		b.N, _ = strconv.Atoi(num)
		if in.mark != nil {
			b.Mark, *in.mark = *in.mark, ""
		}
		p.cur = &b
		p.inside(n, in)
		p.cur = nil
		b.trim()
		if len(b.Spans) > 0 {
			p.add(b)
		}
		for _, x := range p.pics {
			p.add(x)
		}
		p.pics = nil
		return
	}
	p.inside(n, in)
}

func (p *pageParser) inside(n *html.Node, in inherit) {
	switch n.Data {
	case "br":
		p.raw("\n", in)
	case "hr":
		if p.cur == nil {
			p.add(block{N: -1, Kind: rule})
		}
	case "img":
		if src := epub.Attr(n, "src"); src != "" {
			b := block{N: -1, Kind: pict, Img: src, Spans: []span{{Text: epub.Attr(n, "alt")}}}
			if p.cur != nil {
				p.pics = append(p.pics, b)
			} else {
				p.add(b)
			}
		}
	case "a":
		if p.cur != nil {
			l := link{Ch: -1, Ext: epub.Attr(n, "data-ext"), Frag: epub.Attr(n, "data-frag")}
			if c := epub.Attr(n, "data-ch"); c != "" {
				l.Ch, _ = strconv.Atoi(c)
			}
			if l.Ch >= 0 || l.Ext != "" {
				p.cur.Links = append(p.cur.Links, l)
				in.Link = len(p.cur.Links)
			}
		}
		p.kids(n, in)
	default:
		p.kids(n, in)
	}
}

func (p *pageParser) raw(t string, in inherit) {
	if p.cur == nil || t == "" {
		return
	}
	if n := len(p.cur.Spans); n > 0 && p.cur.Spans[n-1].look == in.look {
		p.cur.Spans[n-1].Text += t
		return
	}
	p.cur.Spans = append(p.cur.Spans, span{t, in.look})
}

func (p *pageParser) text(t string, in inherit) {
	if p.cur == nil {
		return
	}
	if in.pre {
		p.raw(strings.ReplaceAll(strings.ReplaceAll(t, "\r", ""), "\t", "    "), in)
		return
	}
	var s strings.Builder
	last := ' '
	if n := len(p.cur.Spans); n > 0 {
		r := []rune(p.cur.Spans[n-1].Text)
		last = r[len(r)-1]
	}
	for _, r := range t {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
			if last == ' ' || last == '\n' {
				continue
			}
			r = ' '
		}
		if r == '\u00ad' || r == '\u200b' || r == '\ufeff' {
			continue
		}
		s.WriteRune(r)
		last = r
	}
	p.raw(s.String(), in)
}

func (b *block) trim() {
	for len(b.Spans) > 0 {
		l := &b.Spans[len(b.Spans)-1]
		if l.Text = strings.TrimRight(l.Text, " \n"); l.Text != "" {
			break
		}
		b.Spans = b.Spans[:len(b.Spans)-1]
	}
}

/* ---------- layout ---------- */

// typeset is how paragraphs are set. A change of it clears the finished ones.
type typeset struct {
	Face   string
	Weight int     // of a font of the system: 300 to 900. Zero when the face has it
	Fake   [2]bool // the face has no bold or italic of its own
	Size   float32 // pixels
	Lead   float32
	Space  float32 // more room after each letter, in parts of the size
	Para   float32 // between paragraphs
	Indent float32 // of the first line
	Both   bool    // even on both sides
	Width  int
	Ink    color.NRGBA
	Link   color.NRGBA
	Cut    color.NRGBA
	Edit   bool // spaces at the end of a line keep their width
}

// glyphs of one word part or letter, with the runes it stands for.
type cluster struct {
	g          []text.Glyph
	at, n      int // runes
	x, w       fixed.Int26_6
	look       look
	rtl        bool
	drop       fixed.Int26_6 // moved up or down
	asc, desc  fixed.Int26_6
	line       int
	breakAfter bool
	space      bool
}

type line struct {
	top, h, base int
	from, to     int // clusters
	a, b         int // runes
}

type setPara struct {
	text  []rune
	size  image.Point
	cl    []cluster
	lines []line
	ops   op.Ops
	call  op.CallOp
}

// joined letters are drawn as one word and get no room between them.
func joined(r rune) bool { return r >= 0x900 && r < 0xe00 }

func hasRTL(s string) bool {
	for _, r := range s {
		if r >= 0x590 && r < 0x900 || r >= 0xfb1d && r < 0xfe00 || r >= 0xfe70 && r < 0xff00 {
			return true
		}
	}
	return false
}

func wideRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x3000 && r < 0x3040 || r >= 0xff00 && r < 0xffef
}

func (t typeset) font(l look) font.Font {
	f := font.Font{Typeface: font.Typeface(t.Face)}
	if l.Mono {
		f.Typeface = "Consolas, DejaVu Sans Mono, monospace"
	}
	if t.Weight > 0 {
		f.Weight = font.Weight(t.Weight/100*100 - 400)
	}
	if l.Bold {
		f.Weight = font.Weight(min(max(t.Weight/100*100, 400)+300, 900) - 400)
	}
	if l.Ital {
		f.Style = font.Italic
	}
	return f
}

// set lays out one paragraph. Text in one style goes through the shaper's own
// line breaking, which knows every script. Text in mixed styles is shaped piece
// by piece and broken here.
func (t typeset) set(sh *text.Shaper, b *block) *setPara {
	size := t.Size
	lead := t.Lead
	if b.Head > 0 {
		size *= []float32{1.6, 1.42, 1.24, 1.12, 1.05, 1}[b.Head-1]
		lead = min(lead, 1.35)
	}
	if t.Width < 1 {
		t.Width = 1
	}
	p := &setPara{text: []rune(b.text())}
	h := int(size*lead + 0.5)
	y, at := 0, 0
	// Forced line breaks split the paragraph into parts of their own.
	parts := [][]span{nil}
	for _, s := range b.Spans {
		for i, x := range strings.Split(s.Text, "\n") {
			if i > 0 {
				parts = append(parts, nil)
			}
			if x != "" {
				parts[len(parts)-1] = append(parts[len(parts)-1], span{x, s.look})
			}
		}
	}
	// Headings, lists, captions and centered lines keep their shape.
	plain := b.Head == 0 && b.Align == text.Start
	t.Both = t.Both && plain
	if !plain || b.Mark != "" || b.Caption {
		t.Indent = 0
	}
	for np, part := range parts {
		from := len(p.cl)
		if np > 0 {
			t.Indent = 0
		}
		n := len(p.lines)
		var all strings.Builder
		same := true
		for _, s := range part {
			all.WriteString(s.Text)
			same = same && s.look == part[0].look
		}
		if len(part) > 0 {
			if same && t.Space == 0 && t.Indent == 0 && !t.Both || hasRTL(all.String()) {
				l := part[0].look
				if !same {
					l = look{Bold: b.Head > 0}
				}
				at = p.whole(sh, t, all.String(), l, size, b.Align, at)
			} else {
				at = p.mixed(sh, t, part, size, b.Align, at)
			}
		}
		if len(p.cl) == from {
			p.lines = append(p.lines, line{from: from, to: from, a: at, b: at})
		}
		for i := n; i < len(p.lines); i++ {
			l := &p.lines[i]
			var asc, desc fixed.Int26_6
			for k := l.from; k < l.to; k++ {
				p.cl[k].line = i
				if p.cl[k].drop == 0 {
					asc, desc = max(asc, p.cl[k].asc), max(desc, p.cl[k].desc)
				}
			}
			l.top, l.h = y, h
			l.base = y + (h-(asc+desc).Ceil())/2 + asc.Ceil()
			y += h
		}
		at++ // the line break
	}
	p.size = image.Pt(t.Width, y)
	p.record(sh, t)
	return p
}

func collect(sh *text.Shaper, l look, at int, f func(cluster, bool)) int {
	var c cluster
	for {
		g, ok := sh.NextGlyph()
		if !ok {
			return at
		}
		if g.Flags&text.FlagParagraphBreak != 0 {
			continue
		}
		if len(c.g) == 0 {
			c = cluster{x: g.X, look: l, asc: g.Ascent, desc: g.Descent, at: at, rtl: g.Flags&text.FlagTowardOrigin != 0}
		}
		c.g = append(c.g, g)
		c.x = min(c.x, g.X)
		c.w += g.Advance
		end := g.Flags&text.FlagLineBreak != 0
		if g.Flags&text.FlagClusterBreak != 0 || end {
			c.n = int(g.Runes)
			at += c.n
			f(c, end)
			c = cluster{}
		}
	}
}

func (p *setPara) whole(sh *text.Shaper, t typeset, s string, l look, size float32, al text.Alignment, at int) int {
	px := size
	if l.Rise != 0 {
		px *= 0.7
	}
	sh.LayoutString(text.Parameters{Font: t.font(l), PxPerEm: fixed.Int26_6(px * 64), Alignment: al, MinWidth: t.Width, MaxWidth: t.Width, LineHeight: fixed.Int26_6(px * 64), LineHeightScale: 1, DisableSpaceTrim: t.Edit, Locale: system.Locale{Direction: direction(s)}}, s)
	from := len(p.cl)
	flush := func() {
		if len(p.cl) == from {
			return
		}
		a, b := p.cl[from].at, 0
		for _, c := range p.cl[from:] {
			a, b = min(a, c.at), max(b, c.at+c.n)
		}
		p.lines = append(p.lines, line{from: from, to: len(p.cl), a: a, b: b})
		from = len(p.cl)
	}
	start := at
	// In right-to-left runs the shaper gives glyphs from left to right on the
	// screen or in reading order, depending on the run; runes follow reading order.
	at = collect(sh, l, at, func(c cluster, end bool) {
		p.cl = append(p.cl, c)
		if end {
			flush()
		}
	})
	flush()
	return max(at, start+len([]rune(s)))
}

func direction(s string) system.TextDirection {
	for _, r := range s {
		if unicode.IsLetter(r) {
			if hasRTL(string(r)) {
				return system.RTL
			}
			break
		}
	}
	return system.LTR
}

func (p *setPara) mixed(sh *text.Shaper, t typeset, part []span, size float32, al text.Alignment, at int) int {
	first := len(p.cl)
	for _, s := range part {
		px := size
		var drop fixed.Int26_6
		if s.Rise != 0 {
			px *= 0.7
			drop = fixed.Int26_6(size * 64 * -0.35 * float32(s.Rise))
			if s.Rise < 0 {
				drop = fixed.Int26_6(size * 64 * 0.15)
			}
		}
		sh.LayoutString(text.Parameters{Font: t.font(s.look), PxPerEm: fixed.Int26_6(px * 64), MaxWidth: 1 << 24, LineHeight: fixed.Int26_6(px * 64), LineHeightScale: 1, DisableSpaceTrim: true}, s.Text)
		at = collect(sh, s.look, at, func(c cluster, _ bool) {
			c.drop = drop
			if t.Space != 0 && c.at < len(p.text) && !joined(p.text[c.at]) {
				c.w += fixed.Int26_6(px * 64 * t.Space)
			}
			p.cl = append(p.cl, c)
		})
	}
	cl := p.cl[first:]
	for i := range cl {
		c := &cl[i]
		if c.at+c.n > len(p.text) || c.n == 0 {
			continue
		}
		r := p.text[c.at+c.n-1]
		c.space = r == ' '
		c.breakAfter = c.space || r == '-' || r == '—' || r == '–' || r == '/'
		if i+1 < len(cl) && cl[i+1].at < len(p.text) {
			q := p.text[cl[i+1].at]
			if (wideRune(r) || wideRune(q)) && !unicode.In(q, unicode.Po, unicode.Pe, unicode.Pf) && !unicode.In(r, unicode.Ps, unicode.Pi) {
				c.breakAfter = true
			}
		}
	}
	full := fixed.I(t.Width)
	for from := 0; from < len(cl); {
		room, in := full, fixed.Int26_6(0)
		if from == 0 && t.Indent > 0 {
			in = min(fixed.Int26_6(size*64*t.Indent), full/2)
			room -= in
		}
		var w fixed.Int26_6
		last, to := -1, from
		for ; to < len(cl); to++ {
			if w += cl[to].w; w > room && !cl[to].space && to > from {
				break
			}
			if cl[to].breakAfter {
				last = to
			}
		}
		if to < len(cl) && last >= from {
			to = last + 1
		}
		w = 0
		for i := from; i < to; i++ {
			w += cl[i].w
		}
		vis, last := w, to
		for ; last > from && cl[last-1].space; last-- {
			vis -= cl[last-1].w
		}
		if t.Both && to < len(cl) && vis < room {
			n := 0
			for _, c := range cl[from:last] {
				if c.space {
					n++
				}
			}
			// The room that is left goes between the words. A line with few
			// words and much room stays as it is.
			if n > 0 && (room-vis)/fixed.Int26_6(n) < fixed.Int26_6(size*256) {
				for i := from; i < last; i++ {
					if cl[i].space {
						more := (room - vis) / fixed.Int26_6(n)
						cl[i].w, vis, n = cl[i].w+more, vis+more, n-1
					}
				}
			}
		}
		x := in
		switch al {
		case text.Middle:
			x = (room - vis) / 2
		case text.End:
			x = room - vis
		}
		for i := from; i < to; i++ {
			d := x - cl[i].x
			for k := range cl[i].g {
				cl[i].g[k].X += d
			}
			cl[i].x = x
			x += cl[i].w
		}
		p.lines = append(p.lines, line{from: first + from, to: first + to, a: cl[from].at, b: cl[to-1].at + cl[to-1].n})
		from = to
	}
	return at
}

func fl(x fixed.Int26_6) float32 { return float32(x) / 64 }

// record draws the paragraph once. Later frames replay it.
func (p *setPara) record(sh *text.Shaper, t typeset) {
	m := op.Record(&p.ops)
	for _, l := range p.lines {
		for i := l.from; i < l.to; {
			j := i
			var gs []text.Glyph
			for ; j < l.to && p.cl[j].look == p.cl[i].look && len(gs) < 40; j++ {
				gs = append(gs, p.cl[j].g...)
			}
			c := p.cl[i]
			ink := t.Ink
			switch {
			case c.look.Tone == toneCut:
				ink = t.Cut
			case c.look.Link > 0 || c.look.Tone > 0:
				ink = t.Link
			}
			if len(gs) > 0 {
				y := float32(l.base) + fl(c.drop)
				af := f32.AffineId()
				if t.Fake[1] && c.look.Ital && !c.look.Mono {
					af = af.Shear(f32.Pt(0, 0), -0.2, 0)
				}
				tr := op.Affine(af.Offset(f32.Pt(fl(gs[0].X), y))).Push(&p.ops)
				path := sh.Shape(gs)
				o := clip.Outline{Path: path}.Op().Push(&p.ops)
				paint.ColorOp{Color: ink}.Add(&p.ops)
				paint.PaintOp{}.Add(&p.ops)
				o.Pop()
				if t.Fake[0] && c.look.Bold && !c.look.Mono {
					paint.FillShape(&p.ops, ink, clip.Stroke{Path: path, Width: t.Size / 24}.Op())
				}
				if b := sh.Bitmaps(gs); b != (op.CallOp{}) {
					b.Add(&p.ops)
				}
				tr.Pop()
				if c.look.Under || c.look.Strike || c.look.Link > 0 {
					e := p.cl[j-1]
					at := l.base + max(2, l.h/16)
					if c.look.Strike {
						at = l.base - int(t.Size*0.28)
					}
					paint.FillShape(&p.ops, ink, clip.Rect{Min: image.Pt(c.x.Floor(), at), Max: image.Pt((e.x + e.w).Ceil(), at+max(1, int(t.Size/18)))}.Op())
				}
			}
			i = j
		}
	}
	p.call = m.Stop()
}

// rects covers the runes from a to b.
func (p *setPara) rects(a, b int) (out []image.Rectangle) {
	for _, l := range p.lines {
		if b <= l.a || a >= l.b {
			continue
		}
		var r image.Rectangle
		for _, c := range p.cl[l.from:l.to] {
			if c.at+c.n <= a || c.at >= b {
				continue
			}
			x := image.Rect(c.x.Floor(), l.top, (c.x + c.w).Ceil(), l.top+l.h)
			if r.Empty() {
				r = x
			} else {
				r = r.Union(x)
			}
		}
		if !r.Empty() {
			out = append(out, r)
		}
	}
	return
}

// index gives the rune nearest to a point, and whether the point is on text.
func (p *setPara) index(q image.Point) (int, bool) {
	if len(p.lines) == 0 {
		return 0, false
	}
	k := 0
	for k < len(p.lines)-1 && q.Y >= p.lines[k].top+p.lines[k].h {
		k++
	}
	l := p.lines[k]
	if l.from == l.to {
		return l.a, false
	}
	best, dist := l.a, 1<<30
	on := false
	for _, c := range p.cl[l.from:l.to] {
		x0, x1 := c.x.Floor(), (c.x + c.w).Ceil()
		left, right := c.at, c.at+c.n
		if c.rtl {
			left, right = right, left
		}
		if q.X >= x0 && q.X < x1 {
			on = q.Y >= 0 && q.Y < p.size.Y
		}
		if d := abs(q.X - x0); d < dist {
			best, dist = left, d
		}
		if d := abs(q.X - x1); d < dist {
			best, dist = right, d
		}
	}
	// The end of a wrapped line and the start of the next are one place.
	return min(best, l.b), on
}

// caret gives the place of the caret before a rune: how far from the left, and
// in which line. The end of a wrapped line and the start of the next are the
// same rune; eol chooses the end.
func (p *setPara) caret(i int, eol bool, al text.Alignment) (int, int) {
	if len(p.lines) == 0 {
		return 0, 0
	}
	k := 0
	for k < len(p.lines)-1 && (i > p.lines[k].b || i == p.lines[k].b && p.lines[k+1].a == i && !eol) {
		k++
	}
	l := p.lines[k]
	if l.from == l.to {
		if al == text.Middle {
			return p.size.X / 2, k
		}
		return 0, k
	}
	var end cluster
	for n, c := range p.cl[l.from:l.to] {
		if i >= c.at && i < c.at+c.n {
			f := fl(c.w) * float32(i-c.at) / float32(c.n)
			if c.rtl {
				f = fl(c.w) - f
			}
			return min(int(fl(c.x)+f), p.size.X), k
		}
		if n == 0 || c.at > end.at {
			end = c
		}
	}
	if end.rtl {
		return end.x.Floor(), k
	}
	return min((end.x + end.w).Ceil(), p.size.X), k
}

func (p *setPara) linkAt(q image.Point) int {
	for _, l := range p.lines {
		if q.Y < l.top || q.Y >= l.top+l.h {
			continue
		}
		for _, c := range p.cl[l.from:l.to] {
			if q.X >= c.x.Floor() && q.X < (c.x+c.w).Ceil() {
				return c.look.Link
			}
		}
	}
	return 0
}

func abs(x int) int { return max(x, -x) }

// word gives the word around a rune.
func (p *setPara) word(i int) (int, int) {
	in := func(k int) bool {
		if k < 0 || k >= len(p.text) {
			return false
		}
		r := p.text[k]
		return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || (r == '\'' || r == '’' || r == '-') && k > 0 && k+1 < len(p.text) && unicode.IsLetter(p.text[k-1]) && unicode.IsLetter(p.text[k+1])
	}
	if !in(i) && in(i-1) {
		i--
	}
	if !in(i) {
		return i, min(i+1, len(p.text))
	}
	a, b := i, i+1
	for in(a - 1) {
		a--
	}
	for in(b) {
		b++
	}
	return a, b
}
