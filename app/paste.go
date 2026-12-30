package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"

	"tezreader/epub"
)

/* Add chapters by pasting them, or give one chapter other text. After each new
   chapter the next missing number comes by itself. */

type pasteRow struct {
	Ch     int     `json:"ch"`
	Title  string  `json:"title"`
	Num    float64 `json:"num"`
	HasNum bool    `json:"hasNum"`
	Empty  bool    `json:"empty"`
	Made   bool    `json:"made"`
	No     string  `json:"no"`
}

type pasteView struct {
	Numbered bool       `json:"numbered"`
	Missing  [][2]int   `json:"missing"`
	Next     int        `json:"next"`
	List     []pasteRow `json:"list"`
	At       int        `json:"at"`
}

// after gives the first number that is missing after n.
func (v *pasteView) after(n int) int {
	for _, m := range v.Missing {
		if m[1] > n {
			return max(m[0], n+1)
		}
	}
	return max(v.Next, n+1)
}

type paster struct {
	id      string
	title   string
	v       pasteView
	replace bool
	goes    int // the chapter before a new one without a number
	which   int // the chapter to replace
	sure    bool
	busy    bool
	undo    bool
	bad     string
	done    string
	had     string // the text before the last change
	kept    kept
	try     int
}

// kept is the pasted text with its bold and italic words: for the plain lines
// of a paragraph, the paragraph. Lines that are changed by hand become plain.
type kept struct {
	html map[string]string
	most int // lines in one paragraph
}

func (k *kept) add(body string) (lines []string) {
	doc, err := epub.ParseHTML([]byte(body))
	if err != nil {
		return nil
	}
	if k.html == nil {
		k.html, k.most = map[string]string{}, 1
	}
	b := epub.Body(doc)
	if b == nil {
		return nil
	}
	for n := b.FirstChild; n != nil; n = n.NextSibling {
		var s, t strings.Builder
		if html.Render(&s, n) != nil {
			continue
		}
		linesOf(n, &t)
		var l []string
		for _, x := range strings.Split(t.String(), "\n") {
			if x = epub.Squash(x); x != "" {
				l = append(l, x)
			}
		}
		if n.Type == html.ElementNode && n.Data == "hr" {
			l = []string{"* * *"}
		}
		if len(l) == 0 {
			continue
		}
		if n.Type == html.ElementNode {
			k.html[strings.Join(l, "\n")] = s.String()
			k.most = max(k.most, len(l))
		}
		lines = append(lines, l...)
	}
	return lines
}

func linesOf(n *html.Node, out *strings.Builder) {
	switch {
	case n.Type == html.TextNode:
		out.WriteString(strings.ReplaceAll(n.Data, "\n", " "))
	case n.Type == html.ElementNode && n.Data == "br":
		out.WriteString("\n")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		linesOf(c, out)
	}
	if n.Type == html.ElementNode {
		switch n.Data {
		case "p", "div", "li", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
			out.WriteString("\n")
		}
	}
}

// page turns the text in the box back into paragraphs.
func (k *kept) page(text string) string {
	var l []string
	for _, x := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		if x = epub.Squash(x); x != "" {
			l = append(l, x)
		}
	}
	var out strings.Builder
next:
	for i := 0; i < len(l); {
		for n := min(k.most, len(l)-i); n > 0; n-- {
			if h, ok := k.html[strings.Join(l[i:i+n], "\n")]; ok {
				out.WriteString(h)
				i += n
				continue next
			}
		}
		out.WriteString("<p>" + html.EscapeString(l[i]) + "</p>")
		i++
	}
	return out.String()
}

// came gives what one change put into a text.
func came(was, now string) string {
	a, b := []rune(was), []rune(now)
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	j := 0
	for j < len(a)-i && j < len(b)-i && a[len(a)-1-j] == b[len(b)-1-j] {
		j++
	}
	return string(b[i : len(b)-j])
}

func (u *ui) pasteBox(id string, replace bool, ch int) {
	if r := u.r; r != nil && r.book.ID == id {
		r.flush()
	}
	bg(u, func() (pasteView, error) { return get[pasteView](u.h, "/api/chapters?b="+id) }, func(v pasteView) {
		s := &paster{id: id, v: v, replace: replace, goes: -1}
		if b := u.lib.find(id); b != nil {
			s.title = b.Title
		}
		if n := len(v.List); n > 0 {
			s.goes, s.which = v.List[n-1].Ch, v.List[0].Ch
		}
		for _, c := range v.List {
			if c.Ch <= ch {
				s.which = c.Ch
			}
		}
		u.put("pc/title", "")
		u.put("pc/text", "")
		u.pasteNum(s, 0)
		u.show(720, nil, func() []W { return u.pasteBody(s) })
		u.dlg.head = func() W {
			return ends(u.h2("Paste chapters"), u.btn("pc/how", "How this works", B{look: linkB}, func() { u.guideBox("Add or replace a chapter by pasting") }))
		}
		u.dlg.foot = func() W { return u.pasteFoot(s) }
		u.dlg.gone = func() { s.try++ }
		u.focus = "pc/text"
	})
}

func (u *ui) pasteNum(s *paster, after int) {
	if s.v.Numbered {
		u.put("pc/num", strconv.Itoa(s.v.after(after)))
	} else {
		u.put("pc/num", "")
	}
}

// pasteNumber reads the field. ok is false when it is empty, and bad when it
// holds something else than a number.
func (u *ui) pasteNumber() (n float64, ok, bad bool) {
	t := strings.ReplaceAll(strings.TrimSpace(u.value("pc/num")), ",", ".")
	if t == "" {
		return 0, false, false
	}
	n, err := strconv.ParseFloat(t, 64)
	if err != nil || n < 0 || n > 1e6 {
		return 0, false, true
	}
	return n, true, false
}

func numName(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func (s *paster) row() *pasteRow {
	for i := range s.v.List {
		if s.v.List[i].Ch == s.which {
			return &s.v.List[i]
		}
	}
	return nil
}

func (s *paster) chapters() (l []opt) {
	for _, c := range s.v.List {
		l = append(l, opt{strconv.Itoa(c.Ch), c.Title})
	}
	return l
}

func (u *ui) pasteBody(s *paster) []W {
	l := []W{u.text(s.title, T{bold: true, lines: 2}),
		u.note("Copy a chapter from a website or a document and paste it below. It goes to its place by its number, and then the next missing number comes by itself."),
		u.seg("pc/mode", []opt{{"add", "Add a new chapter"}, {"replace", "Replace a chapter"}}, map[bool]string{false: "add", true: "replace"}[s.replace], func(v string) {
			if !s.busy {
				s.replace, s.bad, s.done, s.sure = v == "replace", "", "", false
				u.put("pc/title", "")
			}
		})}
	if s.done != "" {
		var back W
		if s.undo {
			back = u.btn("pc/undo", "Undo", B{look: linkB, off: s.busy}, func() { u.pasteUndo(s) })
		}
		l = append(l, box(u.p.tint, u.p.line, 6, pad(7, 12, 7, 12, flow(10, u.text(s.done, T{}), back))))
	}
	half := func(a, b W, w float32) W { return u.halves(w, a, b) }
	hint := "Paste the text of the chapter here"
	if s.replace {
		name := ""
		c := s.row()
		if c != nil {
			name = c.Title
		}
		hint = "Paste the new text of the chapter here"
		l = append(l, half(u.labeled("Chapter", u.pick("pc/which", s.chapters(), strconv.Itoa(s.which), func(v string) { s.which, _ = strconv.Atoi(v); s.sure, s.bad = false, "" })),
			u.labeled("New title, if it changes", u.field("pc/title", F{hint: name})), 0.5))
		if c != nil && c.No != "" {
			l = append(l, u.bad(c.No))
		} else if c != nil && c.Made {
			l = append(l, u.check("pc/sure", "You made notes or changes in this chapter. Changes and translations are deleted, and notes stay as notes on the whole chapter.", s.sure, func(v bool) { s.sure = v }))
		}
	} else {
		n, ok, bad := u.pasteNumber()
		if s.v.Numbered {
			ws := []W{u.text("No chapter is missing.", T{color: u.p.dim})}
			if len(s.v.Missing) > 0 {
				ws = []W{u.text("Missing:", T{color: u.p.dim})}
			}
			chip := func(m int, t string) {
				ws = append(ws, u.btn("pc/m/"+strconv.Itoa(m), t, B{small: true, on: ok && n == float64(m)}, func() { u.put("pc/num", strconv.Itoa(m)); s.bad = ""; u.focus = "pc/text" }))
			}
			for i, m := range s.v.Missing {
				if i == 12 {
					ws = append(ws, u.note(fmt.Sprintf("and %d more", len(s.v.Missing)-12)))
					break
				}
				t := strconv.Itoa(m[0])
				if m[1] > m[0] {
					t += " to " + strconv.Itoa(m[1])
				}
				chip(m[0], t)
			}
			chip(s.v.Next, fmt.Sprintf("After the last: %d", s.v.Next))
			l = append(l, flow(6, ws...))
		}
		name := "Name of the chapter"
		if ok {
			name = "Chapter " + numName(n)
			hint = "Paste the text of chapter " + numName(n) + " here"
		}
		l = append(l, half(u.labeled("Number", u.field("pc/num", F{change: func(string) { s.bad = "" }})), u.labeled("Title, if it has one", u.field("pc/title", F{hint: name})), 0.2))
		has, prev := s.near(n, ok)
		switch {
		case bad:
			l = append(l, u.bad("The number must be a number, such as 12."))
		case has != nil:
			l = append(l, flow(6, u.bad("The novel already has chapter "+numName(n)+"."), u.btn("pc/rep", "Replace its text", B{look: linkB}, func() { s.replace, s.which, s.sure = true, has.Ch, false })))
		case prev != nil:
			l = append(l, u.note("It goes after “"+short(prev.Title, 80)+"”."))
		case !ok || !s.v.Numbered:
			l = append(l, u.labeled("Goes after", u.pick("pc/after", append([]opt{{"-1", "The start of the novel"}}, s.chapters()...), strconv.Itoa(s.goes), func(v string) { s.goes, _ = strconv.Atoi(v) })))
		}
	}
	return append(l, u.field("pc/text", F{tall: 220, hint: hint, change: func(t string) { u.pasteCame(s, t) }}))
}

// near gives the chapter that has this number already, or else the one before it.
func (s *paster) near(n float64, ok bool) (has, prev *pasteRow) {
	if !ok || !s.v.Numbered {
		return
	}
	for i := range s.v.List {
		c := &s.v.List[i]
		if c.HasNum && c.Num == n && !c.Empty {
			return c, nil
		}
		if c.HasNum && c.Num < n {
			prev = c
		}
	}
	return
}

func (u *ui) pasteFoot(s *paster) W {
	label, off := "Add this chapter", s.busy
	if s.replace {
		c := s.row()
		label, off = "Replace this chapter", off || c == nil || c.No != ""
	} else {
		n, ok, bad := u.pasteNumber()
		if ok {
			label = "Add chapter " + numName(n)
		}
		has, _ := s.near(n, ok)
		off = off || bad || has != nil
	}
	var bad W
	if s.bad != "" {
		bad = u.bad(s.bad)
	}
	return stack(8, bad, flow(8, u.btn("pc/go", label, B{look: mainB, off: off}, func() { u.pasteSend(s) }), u.btn("pc/no", "Close", B{off: s.busy}, u.shut)))
}

// pasteCame runs when the text in the box changes. Many letters at once were
// pasted: the engine then finds the title, the number and the paragraphs.
func (u *ui) pasteCame(s *paster, t string) {
	was := s.had
	s.had = t
	if s.bad != "" {
		s.bad = ""
	}
	in := came(was, t)
	if len([]rune(strings.TrimSpace(in))) < 12 {
		return
	}
	first := strings.TrimSpace(was) == ""
	s.try++
	my := s.try
	type read struct {
		Title  string  `json:"title"`
		Num    float64 `json:"num"`
		HasNum bool    `json:"hasNum"`
		HTML   string  `json:"html"`
	}
	bge(u, func() (read, error) {
		return post[read](u.h, "/api/chapters/read", obj{"html": clipHTML(in), "text": in})
	}, func(v read, err error) {
		if my != s.try || u.dlg == nil {
			return
		}
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		if first {
			s.kept = kept{}
		}
		lines := s.kept.add(v.HTML)
		if !first || u.value("pc/text") != t {
			return
		}
		text := strings.Join(lines, "\n\n")
		u.put("pc/text", text)
		at(u.eds, "pc/text").SetCaret(0, 0)
		s.had = text
		if s.replace {
			if c := s.row(); c != nil && v.HasNum && c.HasNum && c.Num != v.Num {
				s.bad = fmt.Sprintf("This text says it is chapter %s, but you are replacing chapter %s.", numName(v.Num), numName(c.Num))
				return
			}
		} else if v.HasNum { // the text knows best which chapter it is
			u.put("pc/num", numName(v.Num))
		}
		u.put("pc/title", v.Title)
	})
}

// pasted is what is known after a change: the list of chapters, and the novel,
// whose chapters may have new numbers.
type pasted struct {
	view  pasteView
	novel *opened
}

func (u *ui) pastedNow(id string, v pasteView, err error) (pasted, error) {
	if err != nil {
		return pasted{}, err
	}
	o, err := post[*opened](u.h, "/api/open", obj{"id": id})
	if err == nil {
		place.moved(id, o.Shift)
	}
	return pasted{v, o}, err
}

func (u *ui) pasteSend(s *paster) {
	text := u.value("pc/text")
	if strings.TrimSpace(text) == "" {
		s.bad, u.focus = "Paste the text of the chapter first.", "pc/text"
		return
	}
	route, title := "/api/chapters/add", strings.TrimSpace(u.value("pc/title"))
	q := obj{"b": s.id, "title": title, "html": s.kept.page(text)}
	n, ok, _ := u.pasteNumber()
	said := ""
	if s.replace {
		c := s.row()
		if c == nil {
			return
		}
		if c.Made && !s.sure {
			s.bad = "Tick the box first, because you made notes or changes in this chapter."
			return
		}
		route = "/api/chapters/replace"
		q["ch"], q["force"] = c.Ch, s.sure
		said = "Replaced “" + short(c.Title, 60) + "”."
	} else {
		q["num"], q["after"] = nil, s.goes
		if ok {
			q["num"] = n
		}
		if said = title; said == "" && ok {
			said = "Chapter " + numName(n)
		}
		said = "Added “" + short(said, 60) + "”."
	}
	if r := u.r; r != nil && r.book.ID == s.id {
		u.nar.stop()
		r.flush()
	}
	s.busy, s.bad = true, ""
	s.try++
	bge(u, func() (pasted, error) {
		v, err := post[pasteView](u.h, route, q)
		return u.pastedNow(s.id, v, err)
	}, func(p pasted, err error) {
		s.busy = false
		v := p.view
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		row := s.at()
		u.changedNovel(s.id, p.novel)
		s.v, s.undo, s.sure = v, true, false
		if s.done = said; !s.replace {
			s.goes = v.At
			if ok {
				u.pasteNum(s, int(n))
				s.done += " Next is chapter " + u.value("pc/num") + "."
			}
		} else if row < len(v.List) { // its number in the book can change
			s.which = v.List[row].Ch
		}
		u.pasteEmpty(s)
	})
}

func (s *paster) at() int {
	for i, c := range s.v.List {
		if c.Ch == s.which {
			return i
		}
	}
	return 0
}

func (u *ui) pasteEmpty(s *paster) {
	s.had, s.kept = "", kept{}
	u.put("pc/title", "")
	u.put("pc/text", "")
	u.focus = "pc/text"
}

func (u *ui) pasteUndo(s *paster) {
	s.busy, s.bad = true, ""
	if r := u.r; r != nil && r.book.ID == s.id {
		u.nar.stop()
		r.flush()
	}
	bge(u, func() (pasted, error) {
		if _, err := post[none](u.h, "/api/update/undo", obj{"b": s.id}); err != nil {
			return pasted{}, err
		}
		p, err := u.pastedNow(s.id, pasteView{}, nil)
		if err == nil {
			p.view, err = get[pasteView](u.h, "/api/chapters?b="+s.id)
		}
		return p, err
	}, func(p pasted, err error) {
		s.busy = false
		v := p.view
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		row := s.at()
		u.changedNovel(s.id, p.novel)
		s.v, s.undo, s.done, s.goes = v, false, "Taken back.", -1
		if n := len(v.List); n > 0 {
			s.goes, s.which = v.List[n-1].Ch, v.List[min(row, n-1)].Ch
		}
		u.pasteNum(s, 0)
		u.focus = "pc/text"
	})
}

// clipFragment takes the copied part out of a page as Windows keeps it.
func clipFragment(b []byte) string {
	s := strings.TrimRight(string(b), "\x00")
	num := func(k string) int {
		i := strings.Index(s, k)
		if i < 0 {
			return -1
		}
		t := s[i+len(k):]
		j := strings.IndexFunc(t, func(r rune) bool { return !unicode.IsDigit(r) })
		if j < 0 {
			return -1
		}
		n, err := strconv.Atoi(t[:j])
		if err != nil {
			return -1
		}
		return n
	}
	from, to := num("StartFragment:"), num("EndFragment:")
	if from < 0 || to > len(s) || from >= to {
		return ""
	}
	return s[from:to]
}
