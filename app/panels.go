package main

import (
	"fmt"
	"io"
	"math"
	"net/url"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"image"
	"image/color"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"tezreader/ai"
	"tezreader/rules"
	"tezreader/store"
)

type nameHit struct {
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Like  []string `json:"like"`
}

type textHit struct {
	Ch    int    `json:"ch"`
	Block int    `json:"block"`
	Pre   string `json:"pre"`
	Hit   string `json:"hit"`
	Post  string `json:"post"`
}

type hits struct {
	Hits     []textHit `json:"hits"`
	Total    int       `json:"total"`
	Chapters int       `json:"chapters"`
}

// panelData is what the panels have loaded.
type panelData struct {
	q      string
	hits   *hits
	asked  int
	rules  []rules.Rule
	found  []nameHit
	aiName map[string]string
	nameOK bool
	nameE  string
}

// look applies a change of the page's appearance.
func (u *ui) look() {
	u.set.fix()
	u.save()
	u.theme()
}

// setMode changes between scrolling and pages, at the same place in the text.
func (u *ui) setMode(mode string, cols int) {
	to := spot{-1, 0}
	if r := u.r; r != nil && len(r.vis) > 0 {
		to = spot{r.vis[0].i, 0}
		for _, v := range r.vis {
			if v.c.Dy() > 0 {
				to.i = v.i
				break
			}
		}
	}
	u.set.Mode, u.set.Cols = mode, cols
	u.look()
	if u.r != nil && u.r.cur != nil {
		if u.r.go_(to.i); to.i <= 0 {
			u.r.goTop()
		}
	}
}

func (u *ui) loadPanel(n string) {
	switch n {
	case "names":
		u.loadNames()
	case "ai":
		u.loadTools(false)
	case "voice":
		u.nar.load()
	case "art":
		u.loadTools(false)
		if r := u.r; r != nil {
			u.put("pa/who", r.pics.who)
			u.put("pa/look", r.pics.album.Looks[r.pics.who])
			bge(u, func() ([]struct{ Name string }, error) {
				return get[[]struct{ Name string }](u.h, "/api/cast?b="+r.book.ID)
			}, func(l []struct{ Name string }, _ error) {
				r.pics.names = nil
				for _, x := range l {
					r.pics.names = append(r.pics.names, x.Name)
				}
			})
		}
	case "search":
		u.put("search", u.pd.q)
	case "notes":
		if u.r != nil {
			if b := u.lib.find(u.r.book.ID); b != nil {
				u.put("ownnote", b.Note)
			}
		}
	}
}

func (u *ui) panel(n string) (string, []W) {
	switch n {
	case "look":
		return "Appearance", u.lookPanel()
	case "search":
		return "Search", u.searchPanel()
	case "names":
		return "Names and words", u.namesPanel()
	case "notes":
		return "Bookmarks and notes", u.notesPanel()
	case "ai":
		return "AI", u.aiPanel()
	case "art":
		return "Pictures", u.artPanel()
	case "voice":
		return "Voices", u.nar.panel()
	}
	return "", nil
}

/* ---------- appearance ---------- */

var papers = []opt{{"#ffffff", "White"}, {"#fbf5e6", "Cream"}, {"#f0e2c4", "Sepia"}, {"#dcebdc", "Green"}, {"#d9dbda", "Light gray"}, {"#4a4d4c", "Gray"}, {"#17202e", "Dark blue"}, {"#000000", "Black"}}
var inks = []opt{{"#000000", "Black"}, {"#3a3d3c", "Dark gray"}, {"#4b3520", "Brown"}, {"#1d3557", "Dark blue"}, {"#c4c8c6", "Light gray"}, {"#ffffff", "White"}, {"#f0c27a", "Amber"}, {"#a8d5a2", "Light green"}}

func readingFonts() []opt {
	if runtime.GOOS == "windows" {
		return []opt{{"Literata", "Literata"}, {"Georgia", "Georgia"}, {"Cambria", "Cambria"}, {"Sitka Text", "Sitka Text"}, {"Palatino Linotype", "Palatino Linotype"}, {"Segoe UI", "Segoe UI"}, {"Verdana", "Verdana"}, {"Nirmala UI", "Nirmala UI"}}
	}
	return []opt{{"Literata", "Literata"}, {"Noto Serif", "Noto Serif"}, {"DejaVu Serif", "DejaVu Serif"}, {"Noto Sans", "Noto Sans"}, {"DejaVu Sans", "DejaVu Sans"}}
}

const defaultFont = "Literata"

func fontOf(n string) string {
	if !slices.ContainsFunc(readingFonts(), func(o opt) bool { return o.v == n }) {
		n = defaultFont
	}
	return n + ", Literata, Nirmala UI, Noto Serif, serif"
}

func (u *ui) swatches(name string, l []opt, val string, now color.NRGBA, on func(string)) W {
	var ws []W
	for _, o := range l {
		c, _ := hex(o.v)
		ws = append(ws, func(gtx C) D {
			b := at(u.clicks, name+"/"+o.v)
			for b.Clicked(gtx) {
				gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
				on(o.v)
			}
			return b.Layout(gtx, func(gtx C) D {
				pointer.CursorPointer.Add(gtx.Ops)
				line := u.p.dim
				if o.v == val {
					line = u.p.accent
				}
				s := image.Pt(gtx.Dp(26), gtx.Dp(26))
				d := box(c, line, 14, func(C) D { return D{Size: s} })(gtx)
				if o.v == val {
					layout.Inset{Top: 8, Left: 8}.Layout(gtx, func(gtx C) D {
						round(gtx.Ops, contrastOf(c), image.Pt(gtx.Dp(10), gtx.Dp(10)), gtx.Dp(5))
						return D{}
					})
				}
				return d
			})
		})
	}
	ws = append(ws, u.btn(name+"/any", "Any…", B{small: true}, func() { u.colorBox(val, now, on) }))
	if val != "" {
		ws = append(ws, u.btn(name+"/theme", "Use theme", B{look: linkB}, func() { on("") }))
	}
	return flow(5, ws...)
}

func light(c color.NRGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

func contrastOf(c color.NRGBA) color.NRGBA {
	if light(c) > 0.3 {
		return rgb(0)
	}
	return rgb(0xffffff)
}

func (u *ui) lookPanel() []W {
	s := &u.set
	l := []W{
		u.labeled("App color", u.colorBtns()),
		u.labeled("Light or dark", u.seg("theme", shadeNames, s.Theme, u.setShade)),
		u.labeled("Background color", u.swatches("paper", papers, s.Paper, u.p.paper, func(v string) { s.Paper = v; u.look() })),
		u.labeled("Text color", u.swatches("ink", inks, s.Ink, u.p.ink, func(v string) { s.Ink = v; u.look() })),
	}
	paper, ink := (&reader{u: u}).colors()
	a, b := light(paper), light(ink)
	if a, b = max(a, b), min(a, b); (s.Paper != "" || s.Ink != "") && (a+0.05)/(b+0.05) < 3 {
		l = append(l, u.bad("These two colors are very close, so the text may be hard to read."))
	}
	mode := []W{u.seg("mode", []opt{{"scroll", "Scroll"}, {"pages", "Pages"}}, s.Mode, func(v string) { u.setMode(v, s.Cols) })}
	width := u.labeled("Text width", u.slide("width", s.Width, 26, 80, 1, func(v float32) { s.Width = v; u.look() }))
	if s.Mode == "pages" {
		mode = append(mode, u.seg("cols", []opt{{"1", "One page"}, {"2", "Two pages"}}, strconv.Itoa(s.Cols), func(v string) { n, _ := strconv.Atoi(v); u.setMode("pages", n) }))
		if s.Cols == 2 {
			width = nil
		}
	}
	return append(l, u.labeled("Reading", stack(7, mode...)),
		u.labeled("Font", u.pick("font", readingFonts(), strings.Split(fontOf(s.Font), ",")[0], func(v string) { s.Font = v; u.look() })),
		u.labeled(fmt.Sprintf("Text size: %.0f", s.Size), u.slide("size", s.Size, 13, 34, 1, func(v float32) { s.Size = v; u.look() })),
		u.labeled(fmt.Sprintf("Line spacing: %.2f", s.Lead), u.slide("lead", s.Lead, 1.2, 2.4, 0.05, func(v float32) { s.Lead = v; u.look() })),
		width,
		u.check("marks", "Mark changed paragraphs in the margin", s.Marks, func(v bool) { s.Marks = v; u.save() }))
}

/* ---------- search ---------- */

func (u *ui) searchPanel() []W {
	r := u.r
	if r == nil {
		return nil
	}
	find := func(q string) {
		u.pd.q = q
		u.pd.asked++
		my := u.pd.asked
		if strings.TrimSpace(q) == "" {
			u.pd.hits = nil
			return
		}
		time.AfterFunc(200*time.Millisecond, func() {
			u.post(func() {
				if my != u.pd.asked {
					return
				}
				bg(u, func() (*hits, error) {
					return get[*hits](u.h, "/api/search?b="+r.book.ID+"&q="+url.QueryEscape(q))
				}, func(h *hits) {
					if my == u.pd.asked {
						u.pd.hits = h
					}
				})
			})
		})
	}
	l := []W{u.field("search", F{hint: "Word or phrase", change: find})}
	h := u.pd.hits
	if h == nil {
		return l
	}
	s := "Nothing found."
	if h.Total == 1 {
		s = "1 match"
	} else if h.Total > 1 {
		s = number(h.Total) + " matches"
		if h.Total > len(h.Hits) {
			s += fmt.Sprintf(", first %d shown", len(h.Hits))
		}
	}
	l = append(l, u.note(s))
	for i, x := range h.Hits {
		l = append(l, u.card(fmt.Sprintf("hit/%d", i), func() { r.load(x.Ch, dest{block: x.Block, flash: true}) }, u.text(r.titleOf(x.Ch, x.Block), T{size: 12, color: u.p.dim, lines: 1}), u.hitText(x)))
	}
	return l
}

// hitText shows the words found in bold, between the words around them.
func (u *ui) hitText(x textHit) W {
	return func(gtx C) D {
		b := &block{Spans: []span{{Text: "…" + x.Pre}, {Text: x.Hit, look: look{Bold: true}}, {Text: x.Post}}}
		p := typeset{Face: uiFace, Size: float32(gtx.Sp(14)), Lead: 1.4, Width: gtx.Constraints.Max.X, Ink: u.p.ink, Link: u.p.accent}.set(u.th.Shaper, b)
		p.call.Add(gtx.Ops)
		return D{Size: p.size}
	}
}

// second makes a right click on anything do something.
func (u *ui) second(name string, do func(), w W) W {
	return func(gtx C) D {
		tag := at(u.seconds, name)
		for {
			e, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
			if !ok {
				break
			}
			if e, ok := e.(pointer.Event); ok && e.Buttons == pointer.ButtonSecondary {
				gtx.Execute(op.InvalidateCmd{})
				u.later(do)
			}
		}
		d := w(gtx)
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, tag)
		return d
	}
}

// tap makes a click on anything do something. The caller shows that the
// mouse is on it.
func (u *ui) tap(name string, do func(), w W) W {
	return func(gtx C) D {
		c := at(u.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			u.later(do)
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return c.Layout(gtx, func(gtx C) D { pointer.CursorPointer.Add(gtx.Ops); return w(gtx) })
	}
}

// card is a line of a list that can be clicked.
func (u *ui) card(name string, do func(), ws ...W) W {
	return func(gtx C) D {
		c := at(u.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			u.later(do)
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return c.Layout(gtx, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			bg := color.NRGBA{}
			if c.Hovered() {
				bg = alpha(u.p.dim, 26)
			}
			return box(bg, color.NRGBA{}, 6, pad(6, 8, 6, 8, func(gtx C) D { gtx.Constraints.Min.X = gtx.Constraints.Max.X; return stack(3, ws...)(gtx) }))(gtx)
		})
	}
}

/* ---------- names and word fixes ---------- */

func (u *ui) bookID() string {
	if u.r != nil {
		return u.r.book.ID
	}
	if u.nv != nil {
		return u.nv.v.Book.ID
	}
	return ""
}

func (u *ui) loadNames() {
	id := u.bookID()
	bg(u, func() ([]rules.Rule, error) { return get[[]rules.Rule](u.h, "/api/rules?b="+id) }, func(l []rules.Rule) { u.pd.rules = l })
	if id == "" {
		return
	}
	u.pd.nameOK, u.pd.nameE = false, ""
	type names struct {
		Found []nameHit
		AI    map[string]string
	}
	bge(u, func() (names, error) { return get[names](u.h, "/api/names?b="+id) }, func(v names, err error) {
		if u.bookID() != id {
			return
		}
		u.pd.nameOK = true
		if err != nil {
			u.pd.nameE = err.Error()
			return
		}
		sort.SliceStable(v.Found, func(i, j int) bool {
			a, b := v.Found[i], v.Found[j]
			if (len(a.Like) > 0) != (len(b.Like) > 0) {
				return len(a.Like) > 0
			}
			return a.Count > b.Count
		})
		u.pd.found, u.pd.aiName = v.Found, v.AI
		for k, x := range v.AI {
			u.put("ainame/"+k, x)
		}
	})
}

func (u *ui) rulesChanged() {
	if u.r != nil {
		u.r.changed()
		u.r.reload()
		u.r.refreshToc()
	} else if u.nv != nil {
		u.changedNovel(u.nv.v.Book.ID, nil)
	}
	u.loadNames()
}

func (u *ui) namesPanel() []W {
	l := []W{flow(8, u.btn("fixnew", "Fix a word or name", B{look: mainB}, func() { u.fixWord(newRule("")) }), u.btn("cutnew", "Remove watermarks", B{}, func() { u.cutBox(newCut("", true), u.bookID()) }))}
	if len(u.pd.rules) == 0 {
		l = append(l, u.note("No fixes yet. You can also select a word while reading and choose Fix word."))
	}
	for _, x := range u.pd.rules {
		t := x.Find + " → " + or(x.Replace, "(removed)")
		if x.Cut {
			t = "Removed: “" + short(x.Find, 80) + "”"
		}
		where, c := "This novel", u.p.ink
		if x.Global {
			where = "All novels"
		}
		on := "Turn off"
		if x.Off {
			on, c = "Turn on", u.p.dim
		}
		edit := u.btn("r/e/"+x.ID, "Edit", B{look: linkB}, func() {
			if x.Cut {
				u.cutBox(x, u.bookID())
			} else {
				u.fixWord(x)
			}
		})
		l = append(l, stack(4, ends(u.text(t, T{bold: true, color: c}), u.note(where)), flow(14, edit,
			u.btn("r/o/"+x.ID, on, B{look: linkB}, func() {
				x.Off = !x.Off
				bg(u, func() (none, error) {
					return post[none](u.h, "/api/rules", obj{"b": u.bookID(), "rule": x})
				}, func(none) { u.rulesChanged() })
			}), u.btn("r/d/"+x.ID, "Delete", B{look: linkB}, func() {
				bg(u, func() (none, error) {
					return post[none](u.h, "/api/rules/delete", obj{"b": u.bookID(), "id": x.ID})
				}, func(none) { u.rulesChanged() })
			}))))
	}
	if u.r == nil {
		return l
	}
	l = append(l, u.h3("Names in this novel"))
	switch {
	case !u.pd.nameOK:
		return append(l, u.note("Reading the novel…"))
	case u.pd.nameE != "":
		return append(l, u.bad(u.pd.nameE))
	}
	l = append(l, u.note("Similar spellings are listed first. They are often the same person."), u.field("nameq", F{hint: "Filter names"}))
	q, n := strings.ToLower(u.value("nameq")), 0
	for _, x := range u.pd.found {
		if q != "" && !strings.Contains(strings.ToLower(x.Name), q) {
			continue
		}
		if n++; n > 200 {
			break
		}
		var like W
		if len(x.Like) > 0 {
			like = u.text("Looks like: "+strings.Join(x.Like, ", "), T{size: 12, color: u.p.star})
		}
		l = append(l, stack(1, ends(u.text(fmt.Sprintf("%s  (%s)", x.Name, number(x.Count)), T{}), u.btn("nm/"+x.Name, "Fix", B{look: linkB}, func() { u.fixWord(newRule(x.Name)) })), like))
	}
	if len(u.pd.aiName) > 0 {
		l = append(l, u.h3("Names the AI is using"), u.note("Collected during translation so each name stays the same in every chapter. Change one here, press Enter, and finished chapters follow."))
		var ks []string
		for k := range u.pd.aiName {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks[:min(len(ks), 300)] {
			l = append(l, stack(3, u.text(k, T{size: 12, color: u.p.dim}), u.field("ainame/"+k, F{enter: func() {
				v := u.value("ainame/" + k)
				bg(u, func() (none, error) {
					return post[none](u.h, "/api/names", obj{"b": u.bookID(), "src": k, "dst": v})
				}, func(none) { u.rulesChanged(); u.toast("Changed to " + v + ".") })
			}})))
		}
	}
	return l
}

func newRule(find string) rules.Rule {
	return rules.Rule{Find: find, Whole: true, Case: strings.ToLower(find) != find}
}

func (u *ui) fixWord(x rules.Rule) {
	if u.bookID() == "" {
		x.Global = true
	}
	u.put("fixfrom", x.Find)
	u.put("fixto", x.Replace)
	u.focus = "fixto"
	if x.Find == "" {
		u.focus = "fixfrom"
	}
	var seen *hits
	msg, n := "", 0
	id := u.bookID()
	look := func() {
		n++
		my := n
		x.Find, x.Replace = u.value("fixfrom"), u.value("fixto")
		if id == "" || strings.TrimSpace(x.Find) == "" {
			seen = nil
			return
		}
		rule := x
		time.AfterFunc(180*time.Millisecond, func() {
			u.post(func() {
				if my != n {
					return
				}
				bge(u, func() (*hits, error) {
					return post[*hits](u.h, "/api/rules/preview", obj{"b": id, "rule": rule})
				}, func(h *hits, err error) {
					if my != n {
						return
					}
					seen, msg = h, ""
					if err != nil {
						msg = err.Error()
					}
				})
			})
		})
	}
	save := func() {
		x.Find, x.Replace = u.value("fixfrom"), u.value("fixto")
		rule := x
		bge(u, func() (none, error) { return post[none](u.h, "/api/rules", obj{"b": id, "rule": rule}) }, func(_ none, err error) {
			if err != nil {
				msg = err.Error()
				return
			}
			u.shut()
			u.rulesChanged()
			if rule.Global {
				u.toast("Saved for all novels.")
			} else {
				u.toast("Saved for this novel.")
			}
		})
	}
	look()
	u.show(500, nil, func() []W {
		title, scope := "Fix a word or name", "this"
		if x.ID != "" {
			title = "Edit word fix"
		}
		if x.Global {
			scope = "all"
		}
		l := []W{u.h2(title), u.labeled("Change", u.field("fixfrom", F{change: func(string) { look() }, enter: save})), u.labeled("To", u.field("fixto", F{hint: "Leave empty to remove the word", change: func(string) { look() }, enter: save}))}
		if id != "" {
			l = append(l, u.labeled("Where", u.seg("fixwhere", []opt{{"this", "This novel only"}, {"all", "All novels"}}, scope, func(v string) { x.Global = v == "all" })))
		}
		l = append(l, u.check("fixcase", "Match capital letters exactly", x.Case, func(v bool) { x.Case = v; look() }), u.check("fixwhole", "Whole words only", x.Whole, func(v bool) { x.Whole = v; look() }))
		if seen != nil {
			s := "This word is not in this novel."
			if seen.Total > 0 {
				s = "Changes " + plural(seen.Total, "place") + " in " + plural(seen.Chapters, "chapter") + " of this novel."
			} else if x.ID != "" {
				s = "No other places in this novel still show the old word."
			}
			l = append(l, u.note(s))
			for _, h := range seen.Hits {
				l = append(l, u.hitText(h))
			}
		}
		if msg != "" {
			l = append(l, u.bad(msg))
		}
		return append(l, flow(8, u.btn("fixsave", "Save", B{look: mainB}, save), u.btn("fixno", "Cancel", B{}, u.shut)))
	})
}

/* ---------- bookmarks and notes ---------- */

func (u *ui) notesPanel() []W {
	r := u.r
	if r == nil {
		return nil
	}
	mark := "Bookmark this place"
	if r.cur != nil && r.here() != nil {
		mark = "Remove bookmark here"
	}
	l := []W{flow(8, u.btn("nt/mark", mark, B{look: mainB}, r.bookmark), u.btn("nt/ch", "Note for this chapter", B{}, func() { r.editNote(store.Mark{Ch: r.ch, Block: -1}) }))}
	item := func(m store.Mark) W {
		main, more, edit := m.Note, W(nil), "Edit"
		if m.Note == "" {
			main, edit = or(m.Quote, "Bookmark"), "Add a note"
		} else if m.Quote != "" {
			more = u.text(short(m.Quote, 120), T{size: 12, color: u.p.dim})
		}
		return stack(2, u.card("nt/go/"+m.ID, func() { r.load(m.Ch, dest{block: m.Block, flash: m.Block >= 0}) }, u.text(r.titleOf(m.Ch, m.Block), T{size: 12, color: u.p.dim, lines: 1}), u.text(main, T{lines: 6}), more),
			pad(0, 0, 0, 8, flow(14, u.btn("nt/e/"+m.ID, edit, B{look: linkB}, func() { r.editNote(m) }), u.btn("nt/d/"+m.ID, "Delete", B{look: linkB}, func() { r.deleteMark(m.ID, "Deleted.") }))))
	}
	var a, b []W
	for _, m := range r.marks {
		if m.Note == "" {
			a = append(a, item(m))
		} else {
			b = append(b, item(m))
		}
	}
	if a == nil {
		a = []W{u.note("None yet. Press B while reading to add one.")}
	}
	if b == nil {
		b = []W{u.note("None yet. Select words in the novel and choose Note. The words stay highlighted, and a click shows the note.")}
	}
	l = append(append(l, u.h3("Bookmarks")), a...)
	l = append(append(l, u.h3("Notes")), b...)
	if x := u.lib.find(r.book.ID); x != nil {
		save := func() { u.setBook(x.ID, obj{"note": u.value("ownnote")}); u.toast("Saved.") }
		l = append(l, u.h3("This novel"), u.labeled("Reading status", u.pick("nt/st", append([]opt{{"", "Automatic"}}, statuses...), x.Status, func(v string) { u.setBook(x.ID, obj{"status": v}) })),
			u.labeled("Rating", u.stars("nt/stars", x.Rating, func(n int) { u.setBook(x.ID, obj{"rating": n}) })),
			u.labeled("Your notes about this novel", u.field("ownnote", F{tall: 90})), flow(8, u.btn("nt/save", "Save notes", B{off: u.value("ownnote") == x.Note}, save)))
	}
	return l
}

/* ---------- AI ---------- */

type aiSet struct {
	Provider string            `json:"provider"`
	Models   map[string]string `json:"models"`
	HasKey   map[string]bool   `json:"hasKey"`
	Parallel int               `json:"parallel"`
}

type aiJob struct {
	ID       int64  `json:"id"`
	Book     string `json:"book"`
	Status   string `json:"status"`
	Mode     string `json:"mode"`
	Total    int    `json:"total"`
	Done     int    `json:"done"`
	Skipped  int    `json:"skipped"`
	Error    string `json:"error"`
	Changed  []int  `json:"changed"`
	Sections int    `json:"sections"`
}

type aiState struct {
	tools  []ai.Tool
	set    aiSet
	sel    []int
	scope  string
	redo   bool
	job    *aiJob
	hide   int64
	poll   bool
	seen   int
	info   string
	bad    string
	test   map[string]string
	copied string // waiting for the next frame, which can reach the clipboard
}

var langs = []string{"English", "Hindi", "Hinglish (Hindi in Latin letters)", "Spanish", "French", "German", "Portuguese", "Indonesian", "Vietnamese", "Bengali", "Tamil", "Telugu", "Marathi", "Urdu", "Arabic", "Russian", "Japanese", "Korean", "Chinese"}

func (u *ui) loadTools(fresh bool) {
	if u.r != nil && u.value("ai/from") == "" {
		u.put("ai/from", strconv.Itoa(u.r.ch+1))
		u.put("ai/to", strconv.Itoa(min(u.r.book.Chapters, u.r.ch+10)))
	}
	u.put("ai/lang", u.set.Lang)
	u.put("ai/extra", u.set.Extra)
	bg(u, func() (aiSet, error) { return get[aiSet](u.h, "/api/settings") }, func(s aiSet) {
		u.ai.set = s
		for k, v := range s.Models {
			u.put("model/"+k, v)
		}
		u.put("parallel", strconv.Itoa(s.Parallel))
	})
	if u.ai.tools == nil || fresh {
		bg(u, func() ([]ai.Tool, error) { return get[[]ai.Tool](u.h, "/api/ai/tools") }, func(t []ai.Tool) { u.ai.tools = t })
	}
}

func (u *ui) setAI(o obj) {
	bg(u, func() (none, error) { return post[none](u.h, "/api/settings", o) }, func(none) { u.loadTools(false) })
}

func (u *ui) tool() *ai.Tool {
	for i := range u.ai.tools {
		if u.ai.tools[i].ID == u.ai.set.Provider {
			return &u.ai.tools[i]
		}
	}
	return nil
}

func (u *ui) aiReq() (obj, error) {
	r, s := u.r, &u.ai
	task := obj{"mode": u.set.Task, "extra": u.set.Extra, "lang": ""}
	if u.set.Task == "translate" {
		task["lang"] = u.set.Lang
	}
	chs, blocks := []int{r.ch}, []int{}
	switch s.scope {
	case "all":
		chs = nil
		for i := range r.book.Chapters {
			chs = append(chs, i)
		}
	case "range":
		a, _ := strconv.Atoi(u.value("ai/from"))
		b, _ := strconv.Atoi(u.value("ai/to"))
		if a < 1 || b < a || b > r.book.Chapters {
			return nil, fmt.Errorf("choose chapters between 1 and %d", r.book.Chapters)
		}
		chs = nil
		for i := a; i <= b; i++ {
			chs = append(chs, i-1)
		}
	case "sel":
		blocks = s.sel
	}
	return obj{"b": r.book.ID, "task": task, "chapters": chs, "blocks": blocks, "redo": s.redo || s.scope == "sel"}, nil
}

func (u *ui) aiPanel() []W {
	r, s := u.r, &u.ai
	if r == nil {
		return nil
	}
	var os []opt
	for _, t := range s.tools {
		n := t.Name
		if !t.Found {
			n += " (not found)"
		}
		os = append(os, opt{t.ID, n})
	}
	os = append(os, opt{"+", "Set up AI tools…"})
	cur := u.tool()
	val := ""
	if cur != nil {
		val = cur.ID
	} else {
		os = append([]opt{{"#", "Choose an AI tool"}}, os...)
		val = "#"
	}
	l := []W{u.labeled("Tool", u.pick("ai/tool", os, val, func(v string) {
		if v == "+" {
			u.toolsBox()
			return
		}
		u.setAI(obj{"provider": v})
	}))}
	if cur != nil && !cur.Found {
		t := cur.Name + " is not installed on this computer."
		if cur.Kind == "local" {
			t = cur.Name + " is not running on this computer."
		}
		l = append(l, u.bad(t), flow(8, u.btn("ai/setup", "Set it up", B{}, u.toolsBox)))
	}
	l = append(l, u.labeled("What to do", u.seg("ai/task", []opt{{"translate", "Translate"}, {"fix", "Fix rough translation"}, {"custom", "Custom"}}, u.set.Task, func(v string) { u.set.Task = v; u.save() })))
	hint, label := "Example: keep honorifics like senior brother", "Extra instructions (optional)"
	switch u.set.Task {
	case "translate":
		var ls []opt
		for _, x := range langs {
			ls = append(ls, opt{x, x})
		}
		l = append(l, u.labeled("Into", ends(u.field("ai/lang", F{hint: "Language", change: func(v string) { u.set.Lang = v; u.save() }}), fixed_(96, u.pick("ai/langs", ls, "List", func(v string) { u.set.Lang = v; u.put("ai/lang", v); u.save() })))))
	case "custom":
		hint, label = "Example: make the dialogue less formal", "What should the AI change?"
	}
	l = append(l, u.labeled(label, u.field("ai/extra", F{hint: hint, tall: 70, change: func(v string) { u.set.Extra = v; u.save() }})))
	manual := cur != nil && cur.ID == "manual"
	var sc []opt
	if len(s.sel) > 0 {
		sc = append(sc, opt{"sel", plural(len(s.sel), "selected paragraph")})
	}
	sc = append(sc, opt{"ch", "This chapter"})
	if !manual {
		sc = append(sc, opt{"range", "Chapters"}, opt{"all", "Whole novel"})
	}
	if !slices.ContainsFunc(sc, func(o opt) bool { return o.v == s.scope }) {
		s.scope = "ch"
	}
	l = append(l, u.labeled("Which part", u.seg("ai/scope", sc, s.scope, func(v string) { s.scope = v })))
	switch s.scope {
	case "range":
		l = append(l, flow(8, u.field("ai/from", F{width: 80}), u.text("to", T{}), u.field("ai/to", F{width: 80})))
	case "all":
		n := "the AI"
		if cur != nil {
			n = cur.Name
		}
		l = append(l, u.note(fmt.Sprintf("All %s sections will be sent to %s. A long novel can use up a plan's limit. If it does, the work pauses, finished parts stay, and you can resume later or with another tool.", number(r.book.Chapters), n)))
	}
	if s.scope != "sel" {
		l = append(l, u.check("ai/redo", "Redo parts that are already done", s.redo, func(v bool) { s.redo = v }))
	}
	if manual {
		l = append(l, u.manual()...)
	} else {
		busy := s.job != nil && (s.job.Status == "running" || s.job.Status == "paused")
		l = append(l, flow(8, u.btn("ai/go", "Start", B{look: mainB, off: cur == nil || busy}, func() {
			q, err := u.aiReq()
			if err != nil {
				u.fail(err)
				return
			}
			bg(u, func() (none, error) { return post[none](u.h, "/api/job", q) }, func(none) { s.redo, s.seen = false, 0; u.pollJob() })
		})))
	}
	if r.edited[r.ch] {
		ch := r.ch
		l = append(l, flow(8, u.btn("ai/undo", "Undo all changes in this chapter", B{}, func() {
			u.confirm("Undo all changes in this chapter?", "The translation and your own edits in this chapter are removed. The original text comes back.", "Undo changes", func() {
				bg(u, func() (none, error) {
					return post[none](u.h, "/api/revert", obj{"b": r.book.ID, "ch": ch, "block": -1})
				}, func(none) {
					r.changed(ch)
					r.reload()
					r.refreshToc()
					u.toast("This chapter is back to the original text.")
				})
			})
		})))
	}
	return append(l, u.hr(), u.btn("ai/drop", "Remove translation…", B{look: linkB}, func() { u.dropBox(r.book.ID) }))
}

// manual is for chat apps: copy the text out, paste the reply back.
func (u *ui) manual() []W {
	r, s := u.r, &u.ai
	type prompt struct {
		Left   int
		Prompt string
	}
	req := func() (obj, error) {
		q, err := u.aiReq()
		if err == nil && s.scope != "sel" {
			q["redo"] = false
		}
		return q, err
	}
	if s.info == "" {
		s.info = "Copy the text, send it in the Claude, ChatGPT or Gemini app, then paste the reply below."
	}
	ch := r.ch
	l := []W{u.note(s.info), flow(8, u.btn("ai/copy", "Copy text for the AI", B{look: mainB}, func() {
		q, err := req()
		if err != nil {
			u.fail(err)
			return
		}
		again := s.redo && s.scope != "sel"
		bg(u, func() (p prompt, err error) {
			if again {
				if _, err = post[none](u.h, "/api/revert", obj{"b": r.book.ID, "ch": ch, "block": -1}); err != nil {
					return
				}
			}
			return post[prompt](u.h, "/api/manual/prompt", q)
		}, func(p prompt) {
			if again {
				s.redo = false
				r.changed(ch)
				r.reload()
			}
			if p.Left == 0 {
				s.info = "This part is already done."
				return
			}
			s.copied = p.Prompt
			s.info = "Copied. Paste it into your chat app."
			if p.Left > 1 {
				s.info += fmt.Sprintf(" This chapter needs %d rounds.", p.Left)
			}
		})
	})), u.field("ai/reply", F{hint: "Paste the AI's whole reply here", tall: 120})}
	if s.bad != "" {
		l = append(l, u.bad(s.bad))
	}
	return append(l, flow(8, u.btn("ai/apply", "Apply reply", B{off: strings.TrimSpace(u.value("ai/reply")) == ""}, func() {
		q, err := req()
		if err != nil {
			u.fail(err)
			return
		}
		q["reply"] = u.value("ai/reply")
		s.bad = ""
		bge(u, func() (v struct{ Applied, Left int }, err error) {
			if v, err = post[struct{ Applied, Left int }](u.h, "/api/manual/apply", q); err != nil || len(q["blocks"].([]int)) > 0 {
				return
			}
			p, err := post[prompt](u.h, "/api/manual/prompt", q)
			v.Left = p.Left
			return v, err
		}, func(v struct{ Applied, Left int }, err error) {
			if err != nil {
				s.bad = err.Error()
				return
			}
			u.put("ai/reply", "")
			s.info = "Applied " + plural(v.Applied, "paragraph") + ". This part is done."
			if v.Left > 0 {
				s.info = "Applied " + plural(v.Applied, "paragraph") + ". Copy the next part to continue."
			}
			r.changed(ch)
			r.edited[ch] = true
			r.reload()
			r.refreshToc()
		})
	})))
}

// toolsBox sets up the AI tools.
// models lets the person pick one of the models of a tool. Letters already
// typed in the field narrow a long list.
func (u *ui) models(tool string) {
	bg(u, func() ([]string, error) { return get[[]string](u.h, "/api/ai/models?p="+url.QueryEscape(tool)) }, func(all []string) {
		q := strings.ToLower(strings.TrimSpace(u.value("model/" + tool)))
		l := slices.DeleteFunc(slices.Clone(all), func(s string) bool { return !strings.Contains(strings.ToLower(s), q) })
		if len(l) == 0 || len(l) == 1 && strings.EqualFold(l[0], q) {
			l = all
		}
		if len(l) == 0 {
			u.toast("This tool named no models.")
			return
		}
		var m []entry
		for _, s := range l[:min(len(l), 40)] {
			m = append(m, entry{label: s, do: func() { u.put("model/"+tool, s) }})
		}
		if n := len(l) - len(m); n > 0 {
			m = append(m, entry{label: fmt.Sprintf("%d more. Type a part of the name first", n)})
		}
		u.open(m)
	})
}

func (u *ui) toolsBox() {
	u.loadTools(true)
	if u.ai.test == nil {
		u.ai.test = map[string]string{}
	}
	s := &u.ai
	code := func(c string) W {
		return box(u.p.bg, u.p.line, 5, pad(6, 6, 6, 10, ends(u.text(c, T{size: 13}), u.btn("copy/"+c, "Copy", B{look: linkB}, func() { s.copied = c; u.toast("Copied.") }))))
	}
	u.show(620, nil, func() []W {
		l := []W{u.h2("AI tools"), u.note("Use whichever subscription you have at the moment and switch any time. Your translations stay in the book.")}
		if s.tools == nil {
			l = append(l, u.note("Looking for the tools on this computer…"))
		}
		for _, t := range s.tools {
			state := ""
			switch {
			case s.set.Provider == t.ID:
				state = "In use"
			case t.Kind == "cli" || t.Kind == "local":
				if state = "Not found"; t.Found {
					state = "Ready"
				}
			}
			shade := u.p.accent
			if state == "Not found" {
				shade = u.p.dim
			}
			w := []W{u.hr(), ends(u.text(t.Name, T{size: 15, bold: true}), u.text(state, T{size: 13, color: shade})), u.note(t.Note)}
			if t.Kind == "cli" {
				if t.Found {
					w = append(w, u.note("Found on this computer. If the test says you are signed out, run this in "+shellName+":"))
				} else {
					w = append(w, u.note("To install, paste this in "+shellName+". Then run the second line to sign in with your subscription."), code(t.Install))
				}
				w = append(w, code(t.SignIn))
			}
			if t.Kind == "api" {
				hint := "API key"
				if s.set.HasKey[t.ID] {
					hint = "Key saved. Type to replace it"
				}
				save := func() {
					if k := u.value("key/" + t.ID); k != "" {
						u.setAI(obj{"keys": map[string]string{t.ID: k}})
						u.put("key/"+t.ID, "")
						u.toast("Key saved.")
					}
				}
				w = append(w, ends(u.field("key/"+t.ID, F{hint: hint, secret: true, enter: save}), u.btn("keysave/"+t.ID, "Save key", B{off: u.value("key/"+t.ID) == ""}, save)))
			}
			if t.Kind != "manual" {
				hint := "Model name"
				if t.Model != "" {
					hint = "Model (default " + t.Model + ")"
				} else if t.Kind == "cli" {
					hint = "Model (optional, uses the tool's default)"
				}
				var list W
				if t.Kind != "cli" {
					list = u.btn("models/"+t.ID, "List", B{off: t.Kind == "api" && !s.set.HasKey[t.ID] || t.Kind == "local" && !t.Found}, func() { u.models(t.ID) })
				}
				w = append(w, ends(u.field("model/"+t.ID, F{hint: hint}), list))
				test := func() {
					s.test[t.ID] = "Testing…"
					m := u.value("model/" + t.ID)
					bge(u, func() (v struct{ Text string }, err error) {
						if _, err = post[none](u.h, "/api/settings", obj{"models": map[string]string{t.ID: m}}); err == nil {
							v, err = post[struct{ Text string }](u.h, "/api/ai/test", obj{"provider": t.ID})
						}
						return
					}, func(v struct{ Text string }, err error) {
						if err != nil {
							s.test[t.ID] = err.Error()
							return
						}
						s.test[t.ID] = "Working. It answered: " + v.Text
					})
				}
				var out W
				if x := s.test[t.ID]; x != "" {
					out = u.note(x)
				}
				w = append(w, flow(8, u.btn("test/"+t.ID, "Test", B{off: !t.Found || s.test[t.ID] == "Testing…"}, test), out))
			}
			if s.set.Provider != t.ID {
				w = append(w, u.btn("use/"+t.ID, "Use this", B{look: linkB}, func() { u.setAI(obj{"provider": t.ID}) }))
			}
			l = append(l, stack(8, w...))
		}
		done := func() {
			m := map[string]string{}
			for _, t := range s.tools {
				m[t.ID] = u.value("model/" + t.ID)
			}
			n, _ := strconv.Atoi(u.value("parallel"))
			u.setAI(obj{"models": m, "parallel": max(1, min(n, 6))})
			u.shut()
		}
		return append(l, u.hr(), u.labeled("Chapters at the same time, 1 to 6 (higher is faster but reaches plan limits sooner)", u.field("parallel", F{width: 70})),
			flow(8, u.btn("ai/done", "Done", B{look: mainB}, done), u.btn("ai/again", "Check again", B{}, func() { s.tools = nil; u.loadTools(true) })))
	})
}

// clip hands copied text to the system. It needs a frame.
func (u *ui) clip(gtx C) {
	if t := u.ai.copied; t != "" {
		u.ai.copied = ""
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(t))})
	}
}

func (u *ui) pollJob() {
	if u.ai.poll {
		return
	}
	u.ai.poll = true
	bge(u, func() (*aiJob, error) { return get[*aiJob](u.h, "/api/job") }, func(j *aiJob, err error) {
		u.ai.poll = false
		if err != nil {
			return
		}
		u.ai.job = j
		if j == nil {
			return
		}
		if r := u.r; r != nil && r.book.ID == j.Book && j.Sections != u.ai.seen {
			u.ai.seen = j.Sections
			if len(j.Changed) > 0 {
				r.changed(j.Changed...)
			}
			for _, c := range j.Changed {
				r.edited[c] = true
			}
			if slices.Contains(j.Changed, r.ch) && !r.orig && !r.hasSel {
				r.reload()
			}
			if j.Status == "done" || j.Sections%5 == 0 {
				r.refreshToc()
			}
		}
		if j.Status == "running" {
			time.AfterFunc(900*time.Millisecond, func() { u.post(u.pollJob) })
		}
	})
}

// jobBar shows how far the AI is.
func (u *ui) jobBar() W {
	j := u.ai.job
	if j == nil || j.ID == u.ai.hide || j.Status == "cancelled" {
		return nil
	}
	act := func(a, label string) W {
		return u.btn("job/"+a, label, B{small: true}, func() {
			bg(u, func() (none, error) { return post[none](u.h, "/api/job/control", obj{"act": a}) }, func(none) { u.pollJob() })
		})
	}
	title := map[string]string{"translate": "Translating…", "fix": "Fixing translation…", "custom": "Editing…"}[j.Mode]
	var btns []W
	switch j.Status {
	case "running":
		btns = []W{act("pause", "Pause"), act("cancel", "Cancel")}
	case "paused":
		title = "Paused"
		btns = []W{act("resume", "Resume"), u.btn("job/tool", "Switch tool", B{small: true}, u.toolsBox), act("cancel", "Cancel")}
	default:
		title = "Finished"
		btns = []W{u.btn("job/x", "Close", B{small: true}, func() { u.ai.hide = j.ID })}
	}
	var more W
	if j.Error != "" {
		more = u.bad(j.Error)
	} else if j.Skipped > 0 {
		more = u.note(plural(j.Skipped, "paragraph") + " came back empty. Start again to retry them.")
	}
	return box(u.p.tint, color.NRGBA{}, 0, pad(6, 12, 6, 14, stack(5, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(func(gtx C) D { gtx.Constraints.Min.X = 0; return u.text(title, T{bold: true})(gtx) }), layout.Flexed(1, pad(0, 14, 0, 14, u.progress(float32(j.Done)/float32(max(j.Total, 1)), 5))),
			layout.Rigid(u.text(number(j.Done)+" of "+plural(j.Total, "section"), T{size: 13})), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Rigid(flow(6, btns...)))
	}, more)))
}

// statusBars are shown at the foot of the library.
func (u *ui) statusBars(gtx C) {
	a, b := u.webBar(), u.jobBar()
	if a != nil || b != nil {
		gtx.Constraints.Min = gtx.Constraints.Max
		layout.S.Layout(gtx, func(gtx C) D { gtx.Constraints.Min.Y = 0; return stack(0, a, b)(gtx) })
	}
}
