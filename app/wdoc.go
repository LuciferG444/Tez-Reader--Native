package main

import (
	"html"
	"slices"
	"strconv"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"tezreader/write"
)

/* A chapter that is being written: a list of paragraphs. A paragraph never
   changes once it is made; an edit puts a new one in its place. That makes
   undo a list of old lists. */

const (
	bold uint8 = 1 << iota
	ital
	under
	strike
)

const noteRune = '\ufffc'

type ch struct {
	r    rune
	s    uint8
	note string // of a footnote mark
}

type wpara struct {
	tag    string // p, h2, blockquote, ul, ol, hr, figure
	center bool
	pic    string // of a figure
	t      []ch
	n      int // words+1, once counted
}

type pos struct{ p, i int }

func (a pos) less(b pos) bool { return a.p < b.p || a.p == b.p && a.i < b.i }

func (w *wpara) solid() bool { return w.tag == "hr" || w.tag == "figure" }

func (w *wpara) like(t []ch) *wpara { return &wpara{tag: w.tag, center: w.center, pic: w.pic, t: t} }

// plain is the text as it is read. Footnotes are left out.
func (w *wpara) plain() string {
	var s strings.Builder
	for _, c := range w.t {
		if c.note == "" {
			s.WriteRune(c.r)
		}
	}
	return s.String()
}

func (w *wpara) words() int {
	if w.n == 0 {
		w.n = 1 + write.Count("<p>"+html.EscapeString(strings.ReplaceAll(w.plain(), "\n", " "))+"</p>")
	}
	return w.n - 1
}

func blank() *wpara { return &wpara{tag: "p"} }

func chars(s string, st uint8) []ch {
	out := make([]ch, 0, len(s))
	for _, r := range s {
		out = append(out, ch{r: r, s: st})
	}
	return out
}

/* ---------- reading and writing the file ---------- */

type wparser struct {
	out  []*wpara
	cur  *wpara
	next string // the kind of the next paragraph
}

// parseDoc reads a chapter. There is always at least one paragraph.
func parseDoc(src string) []*wpara {
	nodes, err := xhtml.ParseFragment(strings.NewReader(src), &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return []*wpara{blank()}
	}
	p := &wparser{}
	for _, n := range nodes {
		p.node(n, "p", 0)
	}
	p.end()
	if len(p.out) == 0 {
		return []*wpara{blank()}
	}
	return p.out
}

func (p *wparser) end() {
	if c := p.cur; c != nil {
		// A last line break is only there to give an empty line its height.
		if n := len(c.t); n > 0 && c.t[n-1].r == '\n' {
			c.t = c.t[:n-1]
		}
		for n := len(c.t); n > 0 && c.t[n-1].r == ' '; n-- {
			c.t = c.t[:n-1]
		}
		p.out = append(p.out, c)
		p.cur = nil
	}
}

func attrOf(n *xhtml.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func (p *wparser) add(tag string, c ch) {
	if p.cur == nil {
		p.cur = &wpara{tag: tag}
	}
	p.cur.t = append(p.cur.t, c)
}

func (p *wparser) node(n *xhtml.Node, tag string, st uint8) {
	if n.Type == xhtml.TextNode {
		for _, r := range n.Data {
			if r == '\n' || r == '\t' || r == '\r' {
				r = ' '
			}
			if r == ' ' && (p.cur == nil || len(p.cur.t) == 0 || p.cur.t[len(p.cur.t)-1].r == ' ' || p.cur.t[len(p.cur.t)-1].r == '\n') {
				continue
			}
			if r == '\u00a0' && p.cur != nil && len(p.cur.t) > 0 && p.cur.t[len(p.cur.t)-1].r == ' ' {
				r = ' ' // how two spaces are kept in the file
			}
			p.add(tag, ch{r: r, s: st})
		}
		return
	}
	if n.Type != xhtml.ElementNode {
		return
	}
	kids := func(tag string, st uint8) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.node(c, tag, st)
		}
	}
	switch n.Data {
	case "br":
		p.add(tag, ch{r: '\n', s: st})
	case "hr":
		p.end()
		p.out = append(p.out, &wpara{tag: "hr"})
	case "figure":
		p.end()
		p.out = append(p.out, &wpara{tag: "figure", pic: attrOf(n, "data-pic")})
	case "sup":
		if v := attrOf(n, "data-fn"); v != "" {
			p.add(tag, ch{r: noteRune, s: st, note: v})
		} else {
			kids(tag, st)
		}
	case "b", "strong":
		kids(tag, st|bold)
	case "i", "em":
		kids(tag, st|ital)
	case "u":
		kids(tag, st|under)
	case "s":
		kids(tag, st|strike)
	case "p", "h2", "blockquote", "li":
		t := n.Data
		if t == "li" {
			t = "ul"
			if n.Parent != nil && n.Parent.Data == "ol" {
				t = "ol"
			}
		} else if t == "p" && tag != "p" {
			t = tag // a paragraph inside a quote or list
		}
		p.end()
		from := len(p.out)
		kids(t, st)
		if p.cur == nil && len(p.out) == from {
			p.cur = &wpara{tag: t}
		}
		if p.cur != nil {
			p.cur.center = n.Data == "p" && attrOf(n, "class") == "center"
		}
		p.end()
	case "ul", "ol":
		p.end()
		kids(n.Data, st)
		p.end()
	default:
		kids(tag, st)
	}
}

var styleTags = []struct {
	bit uint8
	tag string
}{{bold, "b"}, {ital, "i"}, {under, "u"}, {strike, "s"}}

// inner is the text of a paragraph with its tags. A mark stands for each
// footnote.
func (w *wpara) inner(mark func(c ch) string) string {
	var out strings.Builder
	for i := 0; i < len(w.t); {
		j := i
		for j < len(w.t) && w.t[j].s == w.t[i].s {
			j++
		}
		for _, s := range styleTags {
			if w.t[i].s&s.bit != 0 {
				out.WriteString("<" + s.tag + ">")
			}
		}
		var run strings.Builder
		for k := i; k < j; k++ {
			switch c := w.t[k]; {
			case c.note != "":
				out.WriteString(html.EscapeString(run.String()))
				run.Reset()
				out.WriteString(mark(c))
			case c.r == '\n':
				out.WriteString(html.EscapeString(run.String()))
				run.Reset()
				out.WriteString("<br>")
			case c.r == ' ' && (k == 0 || w.t[k-1].r == ' ' || w.t[k-1].r == '\n'):
				run.WriteRune('\u00a0')
			default:
				run.WriteRune(c.r)
			}
		}
		out.WriteString(html.EscapeString(run.String()))
		for _, s := range slices.Backward(styleTags) {
			if w.t[i].s&s.bit != 0 {
				out.WriteString("</" + s.tag + ">")
			}
		}
		i = j
	}
	return out.String()
}

func docHTML(ps []*wpara) string {
	if len(ps) == 1 && ps[0].tag == "p" && len(ps[0].t) == 0 {
		return ""
	}
	var s strings.Builder
	for i, w := range ps {
		in := w.inner(func(c ch) string { return `<sup data-fn="` + html.EscapeString(c.note) + `"></sup>` })
		if n := len(w.t); n == 0 || w.t[n-1].r == '\n' {
			in += "<br>"
		}
		switch w.tag {
		case "hr":
			s.WriteString("<hr>")
		case "figure":
			s.WriteString(`<figure data-pic="` + html.EscapeString(w.pic) + `"></figure>`)
		case "ul", "ol":
			if i == 0 || ps[i-1].tag != w.tag {
				s.WriteString("<" + w.tag + ">")
			}
			s.WriteString("<li>" + in + "</li>")
			if i == len(ps)-1 || ps[i+1].tag != w.tag {
				s.WriteString("</" + w.tag + ">")
			}
		default:
			c := ""
			if w.center && w.tag == "p" {
				c = ` class="center"`
			}
			s.WriteString("<" + w.tag + c + ">" + in + "</" + w.tag + ">")
		}
	}
	return s.String()
}

/* ---------- for the AI ---------- */

// forAI is a paragraph as the AI sees it: simple tags, and {{1}} for a note.
func (w *wpara) forAI() string {
	k := 0
	s := w.inner(func(ch) string { k++; return "{{" + strconv.Itoa(k) + "}}" })
	s = strings.NewReplacer("&#39;", "'", "&#34;", `"`, "&gt;", ">").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// fromAI puts such text back in the place of a paragraph.
func (w *wpara) fromAI(s string) *wpara {
	var notes []string
	for _, c := range w.t {
		if c.note != "" {
			notes = append(notes, c.note)
		}
	}
	d := parseDoc("<p>" + s + "</p>")
	var t []ch
	for i, p := range d {
		if i > 0 {
			t = append(t, ch{r: '\n'})
		}
		t = append(t, p.t...)
	}
	var out []ch
	for i := 0; i < len(t); i++ {
		if t[i].r == '{' && i+4 < len(t) && t[i+1].r == '{' {
			j, n := i+2, 0
			for j < len(t) && t[j].r >= '0' && t[j].r <= '9' && n < 1000 {
				n = n*10 + int(t[j].r-'0')
				j++
			}
			if j > i+2 && j+1 < len(t) && t[j].r == '}' && t[j+1].r == '}' {
				if n > 0 && n <= len(notes) {
					out = append(out, ch{r: noteRune, s: t[i].s, note: notes[n-1]})
				}
				i = j + 1
				continue
			}
		}
		out = append(out, t[i])
	}
	return w.like(out)
}

/* ---------- changes ---------- */

type snap struct {
	ps   []*wpara
	a, b pos
}

// doc is the text with its selection, from a to b. The caret is at b.
type doc struct {
	ps    []*wpara
	a, b  pos
	undo  []snap
	redo  []snap
	kind  string // of the last change, to undo a stretch of typing at once
	style int    // chosen for the next letters, or -1
	rev   int    // grows with each change
}

func newDoc(src string) *doc { return &doc{ps: parseDoc(src), style: -1} }

func (d *doc) sel() (pos, pos) {
	if d.b.less(d.a) {
		return d.b, d.a
	}
	return d.a, d.b
}

func (d *doc) has() bool { return d.a != d.b }

func (d *doc) set(a, b pos) {
	if a != d.a || b != d.b {
		d.kind, d.style = "", -1
	}
	d.a, d.b = d.fix(a), d.fix(b)
}

func (d *doc) fix(p pos) pos {
	p.p = max(0, min(p.p, len(d.ps)-1))
	p.i = max(0, min(p.i, len(d.ps[p.p].t)))
	return p
}

// begin keeps the text as it is now, for undo.
func (d *doc) begin(kind string) {
	d.rev++
	d.redo = nil
	if kind != "" && kind == d.kind {
		return
	}
	d.undo = append(d.undo, snap{slices.Clone(d.ps), d.a, d.b})
	if len(d.undo) > 400 {
		d.undo = d.undo[1:]
	}
	d.kind = kind
}

func (d *doc) back(from, to *[]snap) bool {
	n := len(*from)
	if n == 0 {
		return false
	}
	s := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = append(*to, snap{d.ps, d.a, d.b})
	d.ps, d.a, d.b, d.kind, d.style = s.ps, s.a, s.b, "", -1
	d.rev++
	return true
}

// splice puts paragraphs in the place of others.
func (d *doc) splice(from, to int, with ...*wpara) {
	n := make([]*wpara, 0, len(d.ps)-to+from+len(with))
	n = append(append(append(n, d.ps[:from]...), with...), d.ps[to:]...)
	if len(n) == 0 {
		n = []*wpara{blank()}
	}
	d.ps = n
}

func join(l ...[]ch) (out []ch) {
	for _, x := range l {
		out = append(out, x...)
	}
	return
}

// cut removes the text between two places and leaves the caret there.
func (d *doc) cut(a, b pos) {
	x, y := d.ps[a.p], d.ps[b.p]
	var w *wpara
	switch {
	case a.p == b.p:
		w = x.like(join(x.t[:a.i], x.t[b.i:]))
	case x.solid() && y.solid():
		w = blank()
	case x.solid(), a.i == 0 && !y.solid() && b.i < len(y.t):
		w = y.like(slices.Clone(y.t[b.i:]))
		a.i = 0
	case y.solid():
		w = x.like(slices.Clone(x.t[:a.i]))
	default:
		w = x.like(join(x.t[:a.i], y.t[b.i:]))
	}
	d.splice(a.p, b.p+1, w)
	d.a, d.b = a, a
}

// now is the style that typed letters get.
func (d *doc) now() uint8 {
	if d.style >= 0 {
		return uint8(d.style)
	}
	a, _ := d.sel()
	t := d.ps[a.p].t
	switch {
	case d.has() && a.i < len(t), a.i == 0 && len(t) > 0:
		return t[a.i].s
	case a.i > 0:
		return t[a.i-1].s
	}
	return 0
}

// insert types text in the place of the selection. Line ends make paragraphs.
func (d *doc) insert(s string, kind string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r != '\n' && unicode.IsControl(r) || r == noteRune {
			return -1
		}
		return r
	}, s)
	st := d.now()
	style := d.style
	if d.has() {
		kind = ""
	}
	if s == "" && !d.has() {
		return
	}
	d.begin(kind)
	if d.has() {
		d.cut(d.sel())
	}
	var l []*wpara
	for _, x := range strings.Split(s, "\n") {
		l = append(l, &wpara{tag: "p", t: chars(x, st)})
	}
	d.drop(l)
	d.style = style
}

// drop puts paragraphs in at the caret. The first and last join the text
// around them.
func (d *doc) drop(l []*wpara) {
	at := d.b
	w := d.ps[at.p]
	if w.solid() {
		d.splice(at.p+1, at.p+1, l...)
		d.b = pos{at.p + len(l), len(l[len(l)-1].t)}
		d.a = d.b
		return
	}
	last := l[len(l)-1]
	end := pos{at.p + len(l) - 1, len(last.t)}
	if len(l) == 1 && !last.solid() {
		end.i += at.i
		if len(w.t) == 0 && last.tag != "p" {
			w = last.like(nil)
		}
		d.splice(at.p, at.p+1, w.like(join(w.t[:at.i], last.t, w.t[at.i:])))
	} else {
		n := slices.Clone(l)
		if !n[0].solid() {
			f := w
			if at.i == 0 {
				f = n[0]
			}
			n[0] = f.like(join(w.t[:at.i], n[0].t))
		} else if at.i > 0 {
			n = append([]*wpara{w.like(slices.Clone(w.t[:at.i]))}, n...)
			end.p++
		}
		if rest := w.t[at.i:]; len(rest) > 0 {
			if k := len(n) - 1; n[k].solid() {
				n = append(n, w.like(slices.Clone(rest)))
				end = pos{at.p + len(n) - 1, 0}
			} else {
				n[k] = n[k].like(join(n[k].t, rest))
			}
		}
		d.splice(at.p, at.p+1, n...)
	}
	d.a, d.b = end, end
}

func (d *doc) paste(l []*wpara) {
	d.begin("")
	if d.has() {
		d.cut(d.sel())
	}
	d.drop(l)
}

// copied gives the selected part.
func (d *doc) copied() (out []*wpara) {
	a, b := d.sel()
	for p := a.p; p <= b.p; p++ {
		w := d.ps[p]
		x, y := 0, len(w.t)
		if p == a.p {
			x = a.i
		}
		if p == b.p {
			y = b.i
		}
		out = append(out, w.like(slices.Clone(w.t[x:y])))
	}
	return
}

func plainOf(l []*wpara) string {
	var s []string
	for _, w := range l {
		if w.tag == "hr" {
			s = append(s, "* * *")
		} else if w.tag != "figure" {
			s = append(s, w.plain())
		}
	}
	return strings.Join(s, "\n")
}

// enter starts a new paragraph.
func (d *doc) enter() {
	d.begin("")
	st := d.now()
	if d.has() {
		d.cut(d.sel())
	}
	at := d.b
	w := d.ps[at.p]
	switch {
	case w.solid():
		d.splice(at.p+1, at.p+1, blank())
	case len(w.t) == 0 && w.tag != "p": // twice Enter ends a list or quote
		d.splice(at.p, at.p+1, blank())
		d.a, d.b = pos{at.p, 0}, pos{at.p, 0}
		return
	default:
		rest := w.like(slices.Clone(w.t[at.i:]))
		if w.tag == "h2" && at.i == len(w.t) {
			rest = blank()
			st = 0
		}
		d.splice(at.p, at.p+1, w.like(slices.Clone(w.t[:at.i])), rest)
	}
	d.b = pos{at.p + 1, 0}
	d.a = d.b
	if len(d.ps[d.b.p].t) == 0 {
		d.style = int(st)
	}
}

// erase is Backspace or Delete, for a letter or a word.
func (d *doc) erase(dir int, word bool) {
	if d.has() {
		d.begin("")
		d.cut(d.sel())
		return
	}
	at := d.b
	w := d.ps[at.p]
	kind := "erase"
	if dir < 0 && at.i == 0 || dir > 0 && at.i == len(w.t) || word || w.solid() {
		kind = ""
	}
	switch {
	case w.solid():
		d.begin(kind)
		d.splice(at.p, at.p+1)
		d.a = d.fix(pos{at.p, 0})
		if at.p > 0 && dir < 0 {
			d.a = d.fix(pos{at.p - 1, 1 << 30})
		}
		d.b = d.a
	case dir < 0 && at.i == 0:
		if w.tag == "ul" || w.tag == "ol" {
			d.begin(kind)
			d.splice(at.p, at.p+1, &wpara{tag: "p", t: w.t})
			return
		}
		if at.p == 0 {
			return
		}
		d.begin(kind)
		prev := d.ps[at.p-1]
		if prev.solid() || len(prev.t) == 0 {
			d.splice(at.p-1, at.p)
			d.a = pos{at.p - 1, 0}
			d.b = d.a
			return
		}
		d.cut(pos{at.p - 1, len(prev.t)}, at)
	case dir > 0 && at.i == len(w.t):
		if at.p == len(d.ps)-1 {
			return
		}
		d.begin(kind)
		if d.ps[at.p+1].solid() {
			d.splice(at.p+1, at.p+2)
			return
		}
		d.cut(at, pos{at.p + 1, 0})
	default:
		d.begin(kind)
		to := d.step(at, dir, word)
		if to.less(at) {
			d.cut(to, at)
		} else {
			d.cut(at, to)
		}
	}
}

func isWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '\'' || r == '’'
}

// step moves by a letter or a word.
func (d *doc) step(at pos, dir int, word bool) pos {
	t := d.ps[at.p].t
	if dir < 0 && at.i == 0 {
		if at.p > 0 {
			return pos{at.p - 1, len(d.ps[at.p-1].t)}
		}
		return at
	}
	if dir > 0 && at.i == len(t) {
		if at.p < len(d.ps)-1 {
			return pos{at.p + 1, 0}
		}
		return at
	}
	i := at.i
	if !word {
		i += dir
		// Letters made of several signs, as in Hindi, are passed at once.
		for i > 0 && i < len(t) && (unicode.IsMark(t[i].r) || t[i].r == '\u200d' || t[i-1].r == '\u200d') {
			i += dir
		}
		return pos{at.p, i}
	}
	if dir < 0 {
		for i > 0 && !isWord(t[i-1].r) {
			i--
		}
		for i > 0 && isWord(t[i-1].r) {
			i--
		}
	} else {
		for i < len(t) && isWord(t[i].r) {
			i++
		}
		for i < len(t) && !isWord(t[i].r) {
			i++
		}
	}
	return pos{at.p, i}
}

// each changes the selected part of every selected paragraph.
func (d *doc) each(f func(w *wpara, a, b int) *wpara) {
	a, b := d.sel()
	d.ps = slices.Clone(d.ps)
	for p := a.p; p <= b.p; p++ {
		x, y := 0, len(d.ps[p].t)
		if p == a.p {
			x = a.i
		}
		if p == b.p {
			y = b.i
		}
		d.ps[p] = f(d.ps[p], x, y)
	}
}

// on says whether a style is on for the selection or the next letters.
func (d *doc) on(bit uint8) bool {
	if !d.has() {
		return d.now()&bit != 0
	}
	some := false
	for _, w := range d.copied() {
		for _, c := range w.t {
			if c.s&bit == 0 && c.r != ' ' {
				return false
			}
			some = some || c.r != ' '
		}
	}
	return some
}

func (d *doc) toggle(bit uint8) {
	on := d.on(bit)
	if !d.has() {
		d.style = int(d.now() ^ bit)
		return
	}
	d.begin("")
	d.each(func(w *wpara, a, b int) *wpara {
		t := slices.Clone(w.t)
		for i := a; i < b; i++ {
			if t[i].s |= bit; on {
				t[i].s &^= bit
			}
		}
		return w.like(t)
	})
}

// block makes the selected paragraphs a heading or quote, or plain again.
func (d *doc) block(tag string) {
	if d.ps[d.b.p].tag == tag {
		tag = "p"
	}
	d.begin("")
	d.each(func(w *wpara, _, _ int) *wpara {
		if w.solid() {
			return w
		}
		return &wpara{tag: tag, t: w.t}
	})
}

func (d *doc) centered() {
	to := !d.ps[d.b.p].center
	d.begin("")
	d.each(func(w *wpara, _, _ int) *wpara {
		if w.tag != "p" {
			return w
		}
		return &wpara{tag: "p", center: to, t: w.t}
	})
}

// after puts a scene break or picture below the paragraph with the caret.
func (d *doc) after(w *wpara) {
	d.begin("")
	at := d.b.p + 1
	add := []*wpara{w}
	if at == len(d.ps) {
		add = append(add, blank())
	}
	d.splice(at, at, add...)
	if d.ps[at-1].tag == "p" && len(d.ps[at-1].t) == 0 { // instead of an empty line
		d.splice(at-1, at)
		at--
	}
	d.a = d.fix(pos{at + 1, 0})
	d.b = d.a
}

// smart turns straight quotes into curly ones, and two dashes into a long one.
func (d *doc) smart(s string) string {
	a, _ := d.sel()
	before := ' '
	if a.i > 0 {
		before = d.ps[a.p].t[a.i-1].r
	}
	open := unicode.IsSpace(before) || strings.ContainsRune("([{—–“‘", before)
	switch s {
	case `"`:
		if open {
			return "“"
		}
		return "”"
	case "'":
		if open {
			return "‘"
		}
		return "’"
	case "-":
		if before == '-' && !d.has() {
			d.begin("type")
			d.a = pos{a.p, a.i - 1} // the first dash goes too
			return "—"
		}
	}
	return s
}

func (d *doc) words() (n int) {
	for _, w := range d.ps {
		n += w.words()
	}
	return
}

type found struct{ p, a, b int }

func fold(t []ch) []rune {
	out := make([]rune, len(t))
	for i, c := range t {
		switch r := unicode.ToLower(c.r); r {
		case '’', '‘':
			out[i] = '\''
		case '“', '”':
			out[i] = '"'
		case '\u00a0', '\n':
			out[i] = ' '
		default:
			out[i] = r
		}
	}
	return out
}

func (d *doc) find(q string) (out []found) {
	w := fold(chars(q, 0))
	if len(w) == 0 {
		return
	}
	for p, x := range d.ps {
		t := fold(x.t)
		for i := 0; i+len(w) <= len(t); {
			if slices.Equal(t[i:i+len(w)], w) {
				out = append(out, found{p, i, i + len(w)})
				i += len(w)
			} else {
				i++
			}
		}
	}
	return
}

// swap replaces what find gave.
func (d *doc) swap(l []found, with string) {
	if len(l) == 0 {
		return
	}
	d.begin("")
	d.ps = slices.Clone(d.ps)
	for _, f := range slices.Backward(l) {
		w := d.ps[f.p]
		d.ps[f.p] = w.like(join(w.t[:f.a], chars(with, w.t[f.a].s), w.t[f.b:]))
	}
	e := pos{l[0].p, l[0].a + len([]rune(with))}
	d.a, d.b = d.fix(e), d.fix(e)
}

// flat positions count the whole text, with one for each paragraph end. The
// keyboard of the system works with those.
func (d *doc) flat(p pos) (n int) {
	for i := range p.p {
		n += len(d.ps[i].t) + 1
	}
	return n + p.i
}

func (d *doc) at(n int) pos {
	for p, w := range d.ps {
		if n <= len(w.t) {
			return pos{p, max(n, 0)}
		}
		n -= len(w.t) + 1
	}
	return d.fix(pos{len(d.ps), 1 << 30})
}
