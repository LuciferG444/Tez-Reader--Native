package main

import (
	"fmt"
	"image"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"tezreader/rules"
)

/* Tidying up a novel: its chapters, title, cover and summary, lines that
   websites added, and translations that are not wanted. */

// about is a text box for the summary, with help from the AI. keep is told
// about each change.
type about struct {
	name  string
	busy  time.Time
	old   *string
	token int
}

func (u *ui) aboutField(a *about, id string, tall unit.Dp, keep func(string)) []W {
	label, gen := "Generate with AI", func() {
		a.busy = time.Now()
		a.token++
		my := a.token
		bge(u, func() (v struct{ Text, Prompt string }, err error) {
			return post[struct{ Text, Prompt string }](u.h, "/api/about?b="+id, obj{})
		}, func(v struct{ Text, Prompt string }, err error) {
			if my != a.token {
				return
			}
			a.busy = time.Time{}
			switch {
			case err != nil:
				u.fail(err)
			case v.Prompt != "":
				u.ai.copied = v.Prompt
				u.toast("Copied. Paste it into your AI chat, then paste the answer here.")
			default:
				if t := u.value(a.name); t != "" {
					a.old = &t
				}
				u.put(a.name, v.Text)
				keep(v.Text)
			}
		})
	}
	busy := !a.busy.IsZero()
	if busy {
		label = fmt.Sprintf("Writing… %d s", int(time.Since(a.busy).Seconds()))
	}
	var undo W
	if a.old != nil {
		undo = u.btn(a.name+"/undo", "Undo", B{}, func() { u.put(a.name, *a.old); keep(*a.old); a.old = nil })
	}
	return []W{u.field(a.name, F{tall: tall, change: keep}), flow(8, u.btn(a.name+"/ai", label, B{off: busy}, gen), undo, u.every(busy)),
		u.note("Generate sends only the opening chapters to your AI tool, so it uses little of your plan and does not give away the ending.")}
}

// every draws the window again each second while something is counted.
func (u *ui) every(on bool) W {
	if !on {
		return nil
	}
	return func(gtx C) D { gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)}); return D{} }
}

func (u *ui) summaryBox(v *opened) {
	id := v.Book.ID
	a := &about{name: "sum/text"}
	u.put(a.name, v.Summary)
	u.focus = a.name
	bad := ""
	save := func(t string) {
		bge(u, func() (*opened, error) { return post[*opened](u.h, "/api/refine", obj{"b": id, "about": t}) }, func(o *opened, err error) {
			if err != nil {
				bad = err.Error()
				return
			}
			u.shut()
			u.changedNovel(id, o)
		})
	}
	u.show(620, nil, func() []W {
		var own, err W
		if v.OwnSummary {
			own = u.btn("sum/own", "Use the file's own", B{}, func() { save("") })
		}
		if bad != "" {
			err = u.bad(bad)
		}
		return append(append([]W{u.h2("Summary")}, u.aboutField(a, id, 230, func(string) {})...), err,
			flow(8, u.btn("sum/save", "Save", B{look: mainB}, func() { save(u.value(a.name)) }), own, u.btn("sum/no", "Cancel", B{}, u.shut)))
	})
}

/* ---------- Refine ---------- */

type tocRow struct {
	tocEntry
	Peek string `json:"peek"`
	key  string
}

type refineView struct {
	Title, Author string
	File          struct{ Title, Author string }
	TOC           []*tocRow
	None, NoToc   bool
}

type refinePics struct {
	Pictures []string
	Own      bool
}

func (u *ui) refineBox(id string) {
	busy := true
	type start struct {
		v     refineView
		op    *opened
		found bool
		pics  refinePics
	}
	u.toast("Reading the novel…")
	bge(u, func() (s start, err error) {
		if s.v, err = get[refineView](u.h, "/api/refine?b="+id); err != nil {
			return
		}
		if s.v.None {
			s.found = true
			u.post(func() {
				if busy {
					u.toast("Looking for chapters…")
				}
			})
			if s.v, err = get[refineView](u.h, "/api/refine?find&b="+id); err != nil {
				return
			}
		}
		if s.op, err = post[*opened](u.h, "/api/open", obj{"id": id}); err == nil {
			s.pics, err = get[refinePics](u.h, "/api/refine/pictures?b="+id)
		}
		return
	}, func(s start, err error) {
		busy, u.toastT = false, ""
		if err != nil {
			u.fail(err)
			return
		}
		u.refineShow(id, s.v, s.op, s.found, s.pics.Pictures, s.pics.Own)
	})
}

func (u *ui) refineShow(id string, v refineView, op_ *opened, found bool, pics []string, own bool) {
	tab, bad := "toc", ""
	var cover obj // the choice, once there is one
	src := ""     // how it looks
	dirty, tocNew, aboutNew, warned, saving := found, found, false, false, false
	touch := func() { dirty = true }
	serial := 0
	keys := func(l []*tocRow) {
		for _, t := range l {
			if t.key == "" {
				serial++
				t.key = "rf/" + strconv.Itoa(serial)
				delete(u.eds, t.key)
			}
		}
	}
	keys(v.TOC)
	u.put("rf/title", v.Title)
	u.put("rf/author", v.Author)
	u.put("rf/add", "")
	a := &about{name: "rf/about"}
	u.put(a.name, op_.Summary)
	var hit *hits
	asked, loading := 0, false
	find := func(q string) {
		asked++
		my := asked
		if q = strings.TrimSpace(q); q == "" {
			hit = nil
			return
		}
		time.AfterFunc(250*time.Millisecond, func() {
			u.post(func() {
				if my != asked {
					return
				}
				bg(u, func() (*hits, error) { return get[*hits](u.h, "/api/search?b="+id+"&q="+url.QueryEscape(q)) }, func(h *hits) {
					if my == asked {
						hit = h
					}
				})
			})
		})
	}
	load := func(q string) func() {
		return func() {
			loading = true
			bge(u, func() (refineView, error) { return get[refineView](u.h, "/api/refine?"+q+"&b="+id) }, func(x refineView, err error) {
				if loading = false; err != nil {
					bad = err.Error()
					return
				}
				v.TOC, tocNew = x.TOC, true
				keys(v.TOC)
				touch()
			})
		}
	}
	top := 0 // lines above the chapters
	add := func(x textHit) {
		for _, t := range v.TOC {
			if t.Ch == x.Ch && t.Block == x.Block {
				u.toast("This place is already in the list.")
				return
			}
		}
		line := strings.TrimSpace(x.Pre + x.Hit + x.Post)
		t := &tocRow{tocEntry: tocEntry{Title: line, Ch: x.Ch, Block: x.Block}}
		if len([]rune(line)) > 90 {
			t.Title, t.Peek = x.Hit, line
		}
		at_ := slices.IndexFunc(v.TOC, func(o *tocRow) bool { return o.Ch > t.Ch || o.Ch == t.Ch && o.Block > t.Block })
		if at_ < 0 {
			at_ = len(v.TOC)
		}
		v.TOC = slices.Insert(v.TOC, at_, t)
		keys(v.TOC)
		tocNew, hit = true, nil
		touch()
		u.put("rf/add", "")
		at(u.lists, "dialog").Position = layout.Position{BeforeEnd: true, First: max(0, top+at_-3)}
		u.focus = t.key
	}
	row := func(t *tocRow) W {
		return func(gtx C) D {
			u.put(t.key, t.Title)
			icon, side := "›", unit.Dp(0)
			if t.Level > 0 {
				icon, side = "‹", 26*unit.Dp(min(t.Level, 4))
			}
			return pad(0, 0, 0, side, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(u.btn(t.key+"/in", icon, B{look: quiet, small: true}, func() {
					if t.Level > 0 {
						t.Level = 0
					} else {
						t.Level = 1
					}
					tocNew = true
					touch()
				})), layout.Rigid(layout.Spacer{Width: 6}.Layout), layout.Flexed(3, u.field(t.key, F{change: func(s string) { t.Title, tocNew = s, true; touch() }})), layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Flexed(2, u.text(t.Peek, T{size: 12, color: u.p.dim, lines: 1})), layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(u.btn(t.key+"/x", "Take out of the list. The text stays.", B{look: quiet, icon: u.cross()}, func() {
						v.TOC = slices.DeleteFunc(v.TOC, func(o *tocRow) bool { return o == t })
						tocNew = true
						touch()
					})))
			})(gtx)
		}
	}
	chapters := func() []W {
		var l []W
		if found {
			t := "This file has no table of contents, so these chapters were found in its text. Check them, then save."
			if len(v.TOC) < 2 {
				t = "No chapter headings were found in the text. You can add chapters yourself below."
			}
			l = append(l, u.text(t, T{}))
		}
		var file W
		if !v.NoToc {
			file = u.btn("rf/file", "Use the file's own list", B{off: loading}, load("file"))
		}
		l = append(l, u.note(plural(len(v.TOC), "chapter")+" in the list. Change a name, or take out a line that is not a chapter. Beside each name you see how it starts."),
			flow(8, u.btn("rf/find", "Find chapters in the text", B{off: loading}, load("find")), file),
			u.labeled("Add a missing chapter", u.field("rf/add", F{hint: "Words at the start of the missing chapter", change: find})))
		if hit != nil {
			if len(hit.Hits) == 0 {
				l = append(l, u.note("Not in this novel."))
			}
			for i, x := range hit.Hits[:min(len(hit.Hits), 30)] {
				l = append(l, u.card(fmt.Sprintf("rf/hit/%d", i), func() { add(x) }, u.hitText(x)))
			}
		}
		top = len(l)
		for _, t := range v.TOC {
			l = append(l, row(t))
		}
		return l
	}
	setCover := func(c obj, look string) { cover, src = c, look; touch() }
	mine := func(d []byte) {
		if len(d) > 0 {
			k := fmt.Sprintf("new:%s:%d", id, time.Now().UnixNano())
			u.pic.put(k, d)
			if p := u.pic.all[k]; p == nil {
				u.toast("The picture could not be read.")
				return
			}
			setCover(obj{"data": d}, k)
		}
	}
	coverTab := func() []W {
		var ownB, more W
		if own {
			ownB = u.btn("rf/own", "Use the file's own", B{}, func() { setCover(obj{}, "") })
		}
		if len(pics) > 0 {
			var row []W
			for _, p := range pics[:min(len(pics), 12)] {
				row = append(row, u.thumb("rf/pic/"+p, "/res/"+id+"/"+p, func() { setCover(obj{"path": p}, "/res/"+id+"/"+p) }))
			}
			more = u.labeled("Pictures at the start of the book", flow(8, row...))
		}
		b := *op_.Book
		b.Title = v.Title
		pic := u.cover(b, false)
		if cover != nil {
			pic = func(gtx C) D {
				s := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.X*3/2)
				fill(gtx.Ops, u.p.tint, s)
				if src == "" {
					gtx.Constraints = layout.Exact(s)
					layout.Center.Layout(gtx, func(gtx C) D { gtx.Constraints.Min = image.Point{}; return u.note("The file's own cover")(gtx) })
				} else if p := u.pic.get(src); p.ready {
					drawFit(gtx, p, s, true)
				}
				return D{Size: s}
			}
		}
		return []W{func(gtx C) D {
			return layout.Flex{}.Layout(gtx, layout.Rigid(fixed_(200, stack(8, pic, flow(8, u.btn("rf/pick", "Choose picture…", B{}, func() { bg(u, readPicture, mine) }), ownB)))), layout.Rigid(layout.Spacer{Width: 24}.Layout),
				layout.Flexed(1, stack(14, u.labeled("Title", u.field("rf/title", F{change: func(s string) { v.Title = s; touch() }})), u.labeled("Author", u.field("rf/author", F{change: func(s string) { v.Author = s; touch() }})), more,
					u.note("You can also copy a picture and press Ctrl+V here."))))
		}}
	}
	save := func() {
		saving, bad = true, ""
		q := obj{"b": id, "title": v.Title, "author": v.Author}
		if aboutNew {
			q["about"] = u.value(a.name)
		}
		if tocNew {
			l := []tocEntry{}
			for _, t := range v.TOC {
				l = append(l, t.tocEntry)
			}
			q["toc"] = l
		}
		c := cover
		bge(u, func() (o *opened, err error) {
			if c != nil {
				c["b"] = id
				if _, err = post[none](u.h, "/api/refine/cover", c); err != nil {
					return
				}
			}
			return post[*opened](u.h, "/api/refine", q)
		}, func(o *opened, err error) {
			saving = false
			if err != nil {
				bad = err.Error()
				return
			}
			if c != nil {
				u.pic.drop("/cover/" + id)
			}
			dirty = false
			u.shut()
			u.changedNovel(id, o)
			u.toast("Saved. The original file is unchanged. Export writes this into a new EPUB.")
		})
	}
	u.show(820, nil, func() []W {
		switch tab {
		case "cover":
			return coverTab()
		case "about":
			return u.aboutField(a, id, 260, func(string) { aboutNew = true; touch() })
		}
		return chapters()
	})
	d := u.dlg
	d.head = func() W {
		return stack(12, ends(u.h2("Refine this novel"), u.btn("rf/how", "How this works", B{look: linkB}, func() { u.guideBox("Refine") })), u.seg("rf/tab", []opt{{"toc", "Chapters"}, {"cover", "Title and cover"}, {"about", "Summary"}}, tab, func(t string) { tab = t; delete(u.lists, "dialog") }))
	}
	d.foot = func() W {
		var err W
		if bad != "" {
			err = u.bad(bad)
		}
		return stack(10, err, flow(8, u.btn("rf/save", "Save", B{look: mainB, off: saving}, save), u.btn("rf/no", "Cancel", B{}, u.shut)))
	}
	// The first Esc warns, so that a long list of corrections is not lost.
	d.stay = func() bool {
		if dirty && !warned {
			warned, bad = true, "Not saved yet. Press Esc again to close without saving."
			return true
		}
		return false
	}
	d.picture = func(b []byte) {
		if tab == "cover" {
			mine(b)
		}
	}
}

/* ---------- lines that do not belong to the story ---------- */

func newCut(find string, line bool) rules.Rule {
	return rules.Rule{Find: find, Cut: true, Near: true, Line: line}
}

type cutHit struct {
	textHit
	Count int
	Para  string
}

type cutView struct {
	Total, Chapters, Kinds int
	Hits                   []cutHit
}

func (u *ui) cutBox(x rules.Rule, id string) {
	x.Global = x.Global || id == ""
	u.put("cut/text", x.Find)
	u.focus = "cut/text"
	keep := map[string]bool{}
	for _, k := range x.Keep {
		keep[k] = true
	}
	var seen *cutView
	bad, n := "", 0
	lines := func() (l []rules.Rule) {
		for _, f := range strings.Split(u.value("cut/text"), "\n") {
			if f = strings.TrimSpace(f); f == "" {
				continue
			}
			r := x
			r.Find, r.Cut, r.Whole, r.Case, r.Replace, r.Keep = f, true, false, false, "", nil
			for k := range keep {
				r.Keep = append(r.Keep, k)
			}
			slices.Sort(r.Keep)
			if len(l) > 0 {
				r.ID = ""
			}
			l = append(l, r)
		}
		return
	}
	look := func() {
		n++
		my := n
		l := lines()
		if seen = nil; len(l) == 0 || id == "" {
			return
		}
		time.AfterFunc(220*time.Millisecond, func() {
			u.post(func() {
				if my != n {
					return
				}
				bge(u, func() (*cutView, error) { return post[*cutView](u.h, "/api/cut/preview", obj{"b": id, "rules": l}) }, func(v *cutView, err error) {
					if my != n {
						return
					}
					if seen, bad = v, ""; err != nil {
						seen, bad = nil, err.Error()
					}
				})
			})
		})
	}
	type repeat struct {
		Text  string
		Count int
	}
	var rep []repeat
	ready := false
	if id != "" && x.ID == "" {
		bg(u, func() ([]repeat, error) { return get[[]repeat](u.h, "/api/repeats?b="+id) }, func(l []repeat) { rep, ready = l, true })
	}
	save := func() {
		l := lines()
		if len(l) == 0 {
			bad = "Type or choose the text to remove."
			return
		}
		bge(u, func() (v none, err error) {
			for _, r := range l {
				if v, err = post[none](u.h, "/api/rules", obj{"b": id, "rule": r}); err != nil {
					return
				}
			}
			return
		}, func(_ none, err error) {
			if err != nil {
				bad = err.Error()
				return
			}
			u.shut()
			if id != "" {
				u.changedNovel(id, nil)
			}
			u.loadNames()
			u.toast("Removed. To bring it back, open Names and turn it off there.")
		})
	}
	look()
	u.show(640, nil, func() []W {
		l := []W{u.note("Lines such as “read it on …” disappear from the text, the narrator, translation and Export. The original file is unchanged."),
			u.labeled("Text to remove, one line each", u.field("cut/text", F{tall: 66, hint: "For example: Read it on", change: func(string) { look() }})),
			u.labeled("What goes", u.seg("cut/line", []opt{{"p", "The whole paragraph it is in"}, {"w", "Only these words"}}, map[bool]string{true: "p", false: "w"}[x.Line], func(v string) { x.Line = v == "p"; look() }))}
		if id == "" {
			l = append(l, u.labeled("Where", u.note("All novels")))
		} else {
			l = append(l, u.labeled("Where", u.seg("cut/where", []opt{{"this", "This novel only"}, {"all", "All novels"}}, map[bool]string{false: "this", true: "all"}[x.Global], func(v string) { x.Global = v == "all" })))
		}
		l = append(l, u.check("cut/near", "Also match lines that differ a little", x.Near, func(v bool) { x.Near = v; look() }))
		empty := strings.TrimSpace(u.value("cut/text")) == ""
		if !empty && id == "" {
			l = append(l, u.note("Open a novel to see what would be removed there."))
		}
		if !empty && seen != nil {
			s := "This text is not in this novel."
			if seen.Total > 0 {
				s = "Found in " + plural(seen.Total, "paragraph") + " of " + plural(seen.Chapters, "chapter") + ". The marked words go. Untick a line that belongs to the story."
				if seen.Kinds > len(seen.Hits) {
					s += fmt.Sprintf(" The first %d different lines are shown.", len(seen.Hits))
				}
			}
			l = append(l, u.note(s))
			for i, h := range seen.Hits {
				var times W
				if h.Count > 1 {
					times = u.note(number(h.Count) + " times")
				}
				l = append(l, func(gtx C) D {
					return layout.Flex{}.Layout(gtx, layout.Rigid(fixed_(28, u.check(fmt.Sprintf("cut/hit/%d", i), "", !keep[h.Para], func(v bool) {
						if v {
							delete(keep, h.Para)
						} else {
							keep[h.Para] = true
						}
					}))), layout.Flexed(1, stack(1, u.hitText(h.textHit), times)))
				})
			}
		}
		if empty && id != "" && x.ID == "" {
			switch {
			case !ready:
				l = append(l, u.note("Looking for lines that repeat…"))
			case len(rep) == 0:
				l = append(l, u.note("No lines in this novel look like watermarks. You can still type one above."))
			default:
				l = append(l, u.h3("Lines that look like watermarks"), u.note("They name a website or repeat across chapters. Click one to see it first."))
				for i, r := range rep {
					l = append(l, u.card(fmt.Sprintf("cut/rep/%d", i), func() { u.put("cut/text", r.Text); u.focus = "cut/text"; look() }, u.text(r.Text, T{lines: 3}), u.text("In "+plural(r.Count, "chapter"), T{size: 12, color: u.p.dim})))
				}
			}
		}
		return l
	})
	u.dlg.head = func() W {
		if x.ID != "" {
			return u.h2("Edit removed text")
		}
		return u.h2("Remove watermarks")
	}
	u.dlg.foot = func() W {
		var err W
		if bad != "" {
			err = u.bad(bad)
		}
		label := "Remove"
		if x.ID != "" {
			label = "Save"
		}
		return stack(10, err, flow(8, u.btn("cut/save", label, B{look: mainB}, save), u.btn("cut/no", "Cancel", B{}, u.shut)))
	}
}

/* ---------- translations that are not wanted ---------- */

func (u *ui) dropBox(id string) {
	b := u.lib.find(id)
	if b == nil {
		return
	}
	scope, ch := "all", 0
	if u.r != nil && u.r.book.ID == id {
		scope, ch = "ch", u.r.ch
	}
	hand, my := false, 0
	u.put("drop/from", "1")
	u.put("drop/to", strconv.Itoa(b.Chapters))
	type found struct {
		Paras, Hand, Chapters int
		Back                  bool
	}
	var v *found
	req := func(do bool) obj {
		from, to := 0, b.Chapters
		switch scope {
		case "ch":
			from, to = ch, ch
		case "range":
			num := func(k string) int {
				n, _ := strconv.Atoi(strings.TrimSpace(u.value(k)))
				return max(1, min(b.Chapters, n)) - 1
			}
			from, to = num("drop/from"), num("drop/to")
		}
		return obj{"b": id, "from": from, "to": to, "hand": hand, "do": do}
	}
	look := func() {
		my++
		n, q := my, req(false)
		bg(u, func() (*found, error) { return post[*found](u.h, "/api/translation", q) }, func(x *found) {
			if n == my {
				v = x
			}
		})
	}
	act := func(path string, q obj, said string) {
		bg(u, func() (none, error) { return post[none](u.h, path, q) }, func(none) {
			u.shut()
			u.changedNovel(id, nil)
			u.toast(said)
		})
	}
	look()
	u.show(500, nil, func() []W {
		opts := []opt{{"range", "Some chapters"}, {"all", "Whole novel"}}
		if u.r != nil && u.r.book.ID == id {
			opts = append([]opt{{"ch", "This chapter"}}, opts...)
		}
		l := []W{u.h2("Remove translation"), u.note(b.Title), u.seg("drop/scope", opts, scope, func(s string) { scope = s; look() })}
		if scope == "range" {
			f := func(k string) W { return u.field(k, F{width: 90, change: func(string) { look() }}) }
			l = append(l, flow(8, u.text("Chapter", T{}), f("drop/from"), u.text("to", T{}), f("drop/to")))
		}
		if v == nil {
			return append(l, u.note("Looking…"))
		}
		s, label, all := "There is no translation here.", "Remove", v.Paras
		if hand {
			all += v.Hand
		}
		if v.Paras > 0 {
			s = plural(v.Paras, "translated paragraph") + " in " + plural(v.Chapters, "chapter") + ". They go back to the original text."
		} else if v.Hand > 0 {
			s = "Only paragraphs that you corrected by hand are still translated."
		}
		if all > 0 {
			label = "Remove from " + plural(v.Chapters, "chapter")
		}
		l = append(l, u.text(s, T{}))
		if v.Hand > 0 {
			l = append(l, u.check("drop/hand", "Also remove "+plural(v.Hand, "translated paragraph")+" that you corrected by hand", hand, func(x bool) { hand = x; look() }))
		}
		var back W
		if v.Back {
			back = u.btn("drop/back", "Put back the last removed", B{}, func() { act("/api/translation/back", obj{"b": id}, "The translation is back.") })
		}
		return append(l, u.note("Your other hand edits, word fixes and notes stay. The last translation you remove can be put back from here."),
			flow(8, u.btn("drop/do", label, B{look: mainB, off: all == 0}, func() { act("/api/translation", req(true), "Translation removed.") }), back, u.btn("drop/no", "Cancel", B{}, u.shut)))
	})
}
