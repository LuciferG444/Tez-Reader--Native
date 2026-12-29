package main

import (
	"encoding/base64"
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"tezreader/art"
	"tezreader/write"
)

/* What opens beside the page while writing. */

type (
	changeEvent = widget.ChangeEvent
	submitEvent = widget.SubmitEvent
)

type suggested struct{ Old, New string }

type review struct {
	List     []suggested
	Feedback string
}

type editorJob struct {
	W      string `json:"w"`
	C      string `json:"c"`
	Status string // working, done, failed, cancelled
	Error  string
	Done   int
	Total  int
	Found  int
}

type nameIdea struct{ Name, Note string }

type writerPanels struct {
	titleRev  int
	findRev   int
	elsewhere []write.Hit

	who  *write.Character
	hits []write.Hit

	kind, sex string
	names     []nameIdea
	asking    bool

	rev    review
	revFor int // the text's revision that the marks belong to, plus one
	mode   string
	pick   []*wpara
	job    *editorJob
	poll   bool
	part   int
	parts  int
	diffs  map[suggested]*setPara
	diffW  int
	diffC  palette
	where  map[string]int // paragraphs as the AI sees them
}

func query(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v.Encode()
}

func (w *writer) openPanel(p string) {
	u, s := w.u, &w.pan
	w.keepPerson()
	w.panel = p
	if w.e != nil {
		w.e.calm = false
	}
	w.focus()
	switch p {
	case "people":
		s.who = nil
	case "names":
		if s.names == nil {
			s.kind, s.sex = "Fantasy", "any"
			w.roll()
		}
	case "pics":
		u.loadTools(false)
		w.art()
		u.put("wp/scene", w.scene())
		u.cov.bad = ""
	case "ai":
		if s.mode == "" {
			s.mode = "fix"
		}
		u.loadTools(false)
		w.loadReview()
	}
	for _, n := range w.n.Notes {
		u.put("wnote/t/"+n.ID, n.Title)
		u.put("wnote/x/"+n.ID, n.Text)
	}
}

func (w *writer) panelBody() (string, []W) {
	switch w.panel {
	case "people":
		return w.peoplePanel()
	case "notes":
		return "Notes", w.notesPanel()
	case "names":
		return "Names", w.namesPanel()
	case "pics":
		return "Pictures", w.picsPanel()
	}
	return "AI editor", w.aiPanel()
}

// slab is a card in a panel that can be clicked.
func (w *writer) slab(name string, do func(), in W) W {
	u := w.u
	edge := u.p.line
	if at(u.clicks, name).Hovered() {
		edge = u.p.accent
	}
	return box(u.p.paper, edge, 10, u.tap(name, do, pad(10, 12, 10, 12, in)))
}

// initial stands for a character without a picture.
func (w *writer) initial(s string) W {
	return func(gtx C) D {
		size := image.Pt(gtx.Dp(40), gtx.Dp(40))
		round(gtx.Ops, w.u.p.tint, size, size.X/2)
		gtx.Constraints = layout.Exact(size)
		return layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return w.u.text(s, T{size: 18, serif: true, bold: true, color: w.u.p.accent})(gtx)
		})
	}
}

func orNone(w W) W {
	if w == nil {
		return func(C) D { return D{} }
	}
	return w
}

/* ---------- characters ---------- */

var personFields = []struct {
	key, label, hint string
	tall             bool
}{
	{"name", "Name", "", false},
	{"alias", "Other names, separated by commas", "Nickname, title, false name", false},
	{"role", "Role in the story", "Example: the healer who lies", false},
	{"looks", "How they look", "Used in every picture with them", true},
	{"about", "Who they are", "Past, wants, fears, way of speaking", true},
	{"notes", "Notes to yourself", "Example: never says her real name before chapter 9", true},
}

func part(c *write.Character, k string) *string {
	return map[string]*string{"name": &c.Name, "alias": &c.Alias, "role": &c.Role, "looks": &c.Looks, "about": &c.About, "notes": &c.Notes}[k]
}

func (w *writer) showPerson(c write.Character) {
	s := &w.pan
	s.who, s.hits = &c, nil
	for _, f := range personFields {
		w.u.put("wc/"+f.key, *part(&c, f.key))
	}
	if c.ID == "" {
		w.u.focus = "wc/name"
		return
	}
	w.flush(false)
	id := c.ID
	bg(w.u, func() ([]write.Hit, error) {
		return get[[]write.Hit](w.u.h, "/api/w/find?"+query("w", w.n.ID, "q", c.Name+","+c.Alias))
	}, func(l []write.Hit) {
		if s.who != nil && s.who.ID == id {
			s.hits = append([]write.Hit{}, l...)
		}
	})
}

// person opens the page of a character, or starts one.
func (w *writer) person(name string) {
	w.openPanel("people")
	for _, c := range w.n.Characters {
		for _, n := range strings.Split(c.Name+","+c.Alias, ",") {
			if strings.EqualFold(strings.TrimSpace(n), name) {
				w.showPerson(c)
				return
			}
		}
	}
	if w.do("character", obj{"character": write.Character{Name: name}}) {
		w.showPerson(w.n.Characters[len(w.n.Characters)-1])
	}
}

func (w *writer) savePerson() bool {
	c := *w.pan.who
	for _, f := range personFields {
		*part(&c, f.key) = strings.TrimSpace(w.u.value("wc/" + f.key))
	}
	if c == *w.pan.who {
		return true
	}
	if c.Name == "" || !w.do("character", obj{"character": c}) {
		return c.Name == "" && w.pan.who.ID == ""
	}
	if c.ID == "" {
		c = w.n.Characters[len(w.n.Characters)-1]
	}
	w.pan.who = &c
	return true
}

// keepPerson saves an open page before it goes away.
func (w *writer) keepPerson() {
	if w.pan.who != nil {
		w.savePerson()
	}
}

func (w *writer) peoplePanel() (string, []W) {
	u, s := w.u, &w.pan
	if s.who == nil {
		l := []W{flow(8, u.btn("wc/new", "New character", B{look: mainB}, func() { w.showPerson(write.Character{}) }))}
		for _, c := range w.n.Characters {
			var sub W
			for _, t := range []string{c.Role, c.About, c.Looks} {
				if t != "" {
					sub = u.text(t, T{size: 13, color: u.p.dim, lines: 1})
					break
				}
			}
			l = append(l, w.slab("wc/open/"+c.ID, func() { w.showPerson(c) }, func(gtx C) D {
				first := []rune(strings.ToUpper(c.Name) + "?")[0]
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(w.initial(string(first))), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Flexed(1, func(gtx C) D {
					gtx.Constraints.Min.Y = 0
					return stack(2, u.text(c.Name, T{size: 16, bold: true, serif: true, lines: 1}), sub)(gtx)
				}))
			}))
		}
		if len(w.n.Characters) == 0 {
			l = append(l, u.note("Keep a page for everyone in your novel: how they look, what they want, what they hide. You can also select a name in the text, right-click it and choose Character."))
		}
		return "Characters", l
	}
	var l []W
	for _, f := range personFields {
		x := F{hint: f.hint}
		if f.tall {
			x.tall = 76
		}
		l = append(l, u.labeled(f.label, u.field("wc/"+f.key, x)))
	}
	var rm W
	if s.who.ID != "" {
		rm = u.btn("wc/rm", "Delete", B{look: danger}, func() {
			c := *s.who
			u.confirm("Delete the page of "+c.Name+"?", "The text of your novel does not change.", "Delete", func() {
				if w.do("character/delete", obj{"id": c.ID}) {
					s.who = nil
				}
			})
		})
	}
	l = append(l, flow(8, u.btn("wc/save", "Save", B{look: mainB}, func() {
		if w.savePerson() {
			s.who = nil
		}
	}), u.btn("wc/no", "Cancel", B{}, func() { s.who = nil }), rm))
	if s.who.ID != "" && s.hits != nil {
		l = append(l, u.h3("In the text"))
		if len(s.hits) == 0 {
			l = append(l, u.note("Not in any chapter yet."))
		}
		name := s.who.Name
		for _, h := range s.hits {
			l = append(l, w.slab("wc/hit/"+h.Ch, func() {
				if h.Ch != w.ch {
					w.chapter(h.Ch)
				}
				if f := w.e.d.find(name); len(f) > 0 {
					w.e.d.set(pos{f[0].p, f[0].a}, pos{f[0].p, f[0].b})
					w.e.show = 4
				}
			}, stack(4, u.text(short(w.name(h.Ch), 30)+", "+plural(h.N, "time"), T{size: 12, bold: true, color: u.p.dim}), u.text(h.Text, T{lines: 2, serif: true}))))
		}
	}
	return "Character", l
}

/* ---------- notes ---------- */

func (w *writer) notesPanel() []W {
	u := w.u
	l := []W{u.note("Plot, world, research, loose ideas. Readers never see these."), flow(8, u.btn("wnote/new", "New note", B{look: mainB}, func() {
		if w.do("note", obj{"note": write.Note{}}) {
			id := w.n.Notes[len(w.n.Notes)-1].ID
			u.put("wnote/t/"+id, "")
			u.put("wnote/x/"+id, "")
			u.focus = "wnote/t/" + id
		}
	}))}
	for _, n := range slices.Backward(w.n.Notes) {
		id := n.ID
		save := func(string) {
			w.pan.titleRev++
			my := w.pan.titleRev
			novel := w.n.ID
			time.AfterFunc(400*time.Millisecond, func() {
				u.post(func() {
					if my == w.pan.titleRev && w.n != nil && w.n.ID == novel && slices.ContainsFunc(w.n.Notes, func(x write.Note) bool { return x.ID == id }) {
						w.do("note", obj{"note": write.Note{ID: id, Title: u.value("wnote/t/" + id), Text: u.value("wnote/x/" + id)}})
					}
				})
			})
		}
		l = append(l, box(u.p.paper, u.p.line, 10, pad(12, 12, 10, 12, stack(8, u.field("wnote/t/"+id, F{hint: "Title", change: save}), u.field("wnote/x/"+id, F{tall: 110, change: save}),
			flow(8, u.btn("wnote/rm/"+id, "Delete", B{look: linkB}, func() {
				u.confirm("Delete this note?", short(n.Title+" "+n.Text, 160), "Delete", func() { w.do("note/delete", obj{"id": id}) })
			}))))))
	}
	return l
}

/* ---------- names ---------- */

func (w *writer) roll() {
	s := &w.pan
	s.names = []nameIdea{}
	for _, n := range makeNames(s.kind, s.sex, 12) {
		s.names = append(s.names, nameIdea{Name: n})
	}
}

func (w *writer) namesPanel() []W {
	u, s := w.u, &w.pan
	var kinds []opt
	for _, k := range nameKinds {
		kinds = append(kinds, opt{k.name, k.name})
	}
	person := kindOf(s.kind).person
	l := []W{u.labeled("Kind", u.pick("wn/kind", kinds, s.kind, func(v string) { s.kind = v; w.roll() }))}
	if person {
		l = append(l, u.seg("wn/sex", []opt{{"any", "Any"}, {"f", "Female"}, {"m", "Male"}}, s.sex, func(v string) { s.sex = v; w.roll() }))
	}
	l = append(l, flow(8, u.btn("wn/more", "More names", B{look: mainB}, w.roll)))
	var ideas []W
	for i, n := range s.names {
		var note, make W
		if n.Note != "" {
			note = u.note(n.Note)
		}
		k := fmt.Sprint(i)
		if person || n.Note != "" {
			make = u.btn("wn/who/"+k, "Character", B{look: linkB}, func() { w.person(n.Name) })
		}
		ideas = append(ideas, pad(9, 0, 9, 0, ends(stack(1, u.text(n.Name, T{size: 16, serif: true}), note), u.btn("wn/in/"+k, "Insert", B{look: linkB}, func() { w.e.d.insert(n.Name, ""); w.e.did(); w.focus() }), pad(0, 0, 0, 6, orNone(make)))), u.hr())
	}
	if len(ideas) > 0 {
		l = append(l, box(u.p.paper, u.p.line, 10, pad(3, 14, 3, 14, stack(0, ideas[:len(ideas)-1]...))))
	}
	label := "Ask AI"
	if s.asking {
		label = "Thinking…"
	}
	return append(l, u.h3("Ask AI for names that fit"), u.field("wn/ask", F{tall: 70, hint: "Example: an old ferryman in a river town who was once a thief"}), flow(8, u.btn("wn/go", label, B{off: s.asking}, func() {
		s.asking = true
		bge(u, func() ([]nameIdea, error) {
			return post[[]nameIdea](u.h, "/api/w/names?"+query("w", w.n.ID, "q", u.value("wn/ask")), nil)
		}, func(v []nameIdea, err error) {
			s.asking = false
			if err != nil {
				u.fail(err)
				return
			}
			s.names = v
			delete(u.lists, "w/panel/names")
		})
	})))
}

/* ---------- pictures ---------- */

// scene is the text above the caret, to be drawn.
func (w *writer) scene() string {
	if w.e.d.has() {
		return plainOf(w.e.d.copied())
	}
	p := w.e.d.b.p
	return strings.TrimSpace(plainOf(w.e.d.ps[max(0, p-4) : p+1]))
}

func (w *writer) picsPanel() []W {
	u, s := w.u, &w.u.cov
	id := w.n.ID
	tool, cur, tools := u.drawers()
	drawing := s.job != nil && s.job.Status == "drawing"
	l := []W{flow(8, u.btn("wp/add", "Add a picture…", B{look: mainB}, func() {
		bg(u, readPicture, func(d []byte) {
			if len(d) == 0 || w.n == nil || w.n.ID != id {
				return
			}
			p, err := post[art.Picture](u.h, "/api/art/add", obj{"b": id, "scene": "x", "tool": "manual", "data": base64.StdEncoding.EncodeToString(d)})
			if err != nil {
				u.fail(err)
				return
			}
			w.art()
			w.pictureBox(p.ID)
		})
	}))}
	if len(w.album.Pictures) > 0 {
		var row []W
		for _, p := range w.album.Pictures {
			row = append(row, u.thumb("wp/pic/"+p.ID, "/art/"+id+"/"+p.ID, func() { w.pictureBox(p.ID) }))
		}
		l = append(l, flow(8, row...))
	} else {
		l = append(l, u.note("No pictures in this novel yet."))
	}
	req := func() obj {
		return obj{"b": id, "scene": u.value("wp/scene"), "extra": u.value("wp/extra"), "style": u.set.Style, "shape": "tall", "tool": tool}
	}
	l = append(l, u.h3("A picture made by AI"), u.labeled("The scene", u.field("wp/scene", F{tall: 100, hint: "What happens, where, in what light"})),
		flow(8, u.btn("wp/above", "Take the text above the cursor", B{look: linkB}, func() { u.put("wp/scene", w.scene()) })),
		u.labeled("Style", u.pick("wp/style", styles, u.set.Style, func(v string) { u.set.Style = v; u.save() })),
		u.labeled("Anything else (optional)", u.field("wp/extra", F{})),
		u.labeled("Made by", u.pick("wp/tool", tools, tool, func(v string) { u.set.Drawer = v; s.bad = ""; u.save() })))
	l = append(l, u.drawButtons("wp", tool, cur, drawing, "Make picture", "Copy the request and send it in the ChatGPT or Gemini app. Save the picture it makes, then use Add a picture above.", func() (obj, bool) {
		if strings.TrimSpace(u.value("wp/scene")) == "" {
			u.toast("Describe the scene first.")
			return nil, false
		}
		s.scene = true
		return req(), true
	})...)
	return l
}

func (w *writer) pictureBox(id string) {
	u := w.u
	i := slices.IndexFunc(w.album.Pictures, func(p art.Picture) bool { return p.ID == id })
	find := func() int { return slices.IndexFunc(w.e.d.ps, func(x *wpara) bool { return x.pic == id }) }
	if i < 0 {
		u.confirm("This picture was deleted", "Take its place out of the text too?", "Take it out", func() {
			if k := find(); k >= 0 {
				w.e.d.begin("")
				w.e.d.splice(k, k+1)
				w.e.d.set(pos{k, 0}, pos{k, 0})
			}
		})
		return
	}
	p := w.album.Pictures[i]
	u.put("wp/cap", p.Caption)
	keep := func() bool {
		q := p
		q.Caption, q.Kept, q.Placed = strings.TrimSpace(u.value("wp/cap")), true, false
		a, err := post[art.Album](u.h, "/api/art/save", obj{"b": w.n.ID, "picture": q})
		if err != nil {
			u.fail(err)
			return false
		}
		w.album = a
		u.shut()
		w.focus()
		return true
	}
	u.show(640, nil, func() []W {
		if w.e == nil {
			return nil
		}
		k := find()
		var put, out, cover W
		if k < 0 {
			put = u.btn("wpb/put", "Put in the text", B{look: mainB}, func() {
				if keep() {
					w.e.d.after(&wpara{tag: "figure", pic: id})
					w.e.did()
				}
			})
		} else {
			out = u.btn("wpb/out", "Take out of the text", B{}, func() {
				if keep() {
					w.e.d.begin("")
					w.e.d.splice(k, k+1)
					w.e.d.set(pos{k, 0}, pos{k, 0})
				}
			})
		}
		if w.n.Cover != id {
			cover = u.btn("wpb/cover", "Use as cover", B{}, func() {
				if keep() && w.do("details", obj{"cover": id}) {
					u.toast("The novel has a new cover.")
				}
			})
		}
		return []W{func(gtx C) D {
			s := image.Pt(gtx.Constraints.Max.X, min(gtx.Dp(380), u.size.Y-gtx.Dp(260)))
			s.Y = max(s.Y, gtx.Dp(80))
			if x := u.pic.get("/art/" + w.n.ID + "/" + id); x.ready {
				drawFit(gtx, x, s, false)
			}
			return D{Size: s}
		}, u.labeled("Caption", u.field("wp/cap", F{hint: "No caption"})), flow(8, put, u.btn("wpb/ok", "Done", B{}, func() { keep() }), out, cover, u.btn("wpb/rm", "Delete picture", B{look: danger}, func() {
			u.confirm("Delete this picture?", "It goes out of your novel for good.", "Delete", func() {
				a, err := post[art.Album](u.h, "/api/art/delete", obj{"b": w.n.ID, "id": id})
				if err != nil {
					u.fail(err)
					return
				}
				w.album = a
				if w.n.Cover == id {
					w.do("details", obj{"cover": ""})
				}
				if k := find(); k >= 0 {
					w.e.d.begin("")
					w.e.d.splice(k, k+1)
					w.e.d.set(pos{k, 0}, pos{k, 0})
				}
			})
		}))}
	})
}

/* ---------- the AI editor ---------- */

var editModes = []opt{{"fix", "Fix mistakes"}, {"improve", "Improve writing"}, {"shorten", "Tighten"}, {"custom", "My request"}, {"feedback", "Feedback only"}}

func (w *writer) loadReview() {
	w.pan.rev = review{}
	r, err := get[review](w.u.h, "/api/w/review?w="+w.n.ID+"&c="+w.ch)
	if err != nil {
		w.u.fail(err)
	}
	w.pan.rev, w.pan.revFor = r, 0
}

// mark finds the paragraphs that have a suggestion.
func (w *writer) mark() {
	s, e := &w.pan, w.e
	if s.revFor == e.d.rev+1 {
		return
	}
	s.revFor = e.d.rev + 1
	s.where, e.marks = map[string]int{}, map[int]bool{}
	if len(s.rev.List) == 0 {
		return
	}
	for i, p := range e.d.ps {
		if t := p.forAI(); t != "" && !p.solid() {
			if _, had := s.where[t]; !had {
				s.where[t] = i
			}
		}
	}
	for _, x := range s.rev.List {
		if i, ok := s.where[x.Old]; ok {
			e.marks[i] = true
		}
	}
}

func (w *writer) pickPart() {
	w.pan.pick = nil
	for _, i := range w.e.selected() {
		w.pan.pick = append(w.pan.pick, w.e.d.ps[i])
	}
}

func (w *writer) editBody() obj {
	s := &w.pan
	ps := s.pick
	if ps == nil {
		ps = w.e.d.ps
	}
	texts := []string{}
	for _, p := range ps {
		if !p.solid() {
			texts = append(texts, p.forAI())
		}
	}
	extra := ""
	if s.mode != "feedback" {
		extra = w.u.value("we/extra")
	}
	return obj{"w": w.n.ID, "c": w.ch, "texts": texts, "edit": obj{"mode": s.mode, "extra": extra}, "part": s.part}
}

func (w *writer) decide(l []suggested, yes bool) {
	d, s := w.e.d, &w.pan
	if yes {
		// The text as it was goes to Earlier versions before the first change.
		if !w.kept {
			if !w.flush(true) {
				return
			}
			w.kept = true
		}
		w.mark()
		d.begin("")
		n := 0
		ps := slices.Clone(d.ps)
		for _, x := range l {
			if i, ok := s.where[x.Old]; ok {
				ps[i] = ps[i].fromAI(x.New)
				n++
			}
		}
		if n == 0 {
			w.u.toast("These paragraphs have changed since, so nothing was replaced.")
			return
		}
		d.ps = ps
		d.a, d.b = d.fix(d.a), d.fix(d.b)
		w.flush(false)
	}
	drop := []string{}
	for _, x := range l {
		drop = append(drop, x.Old)
	}
	r, err := post[review](w.u.h, "/api/w/review", obj{"w": w.n.ID, "c": w.ch, "drop": drop})
	if err != nil {
		w.u.fail(err)
		return
	}
	s.rev, s.revFor = r, 0
}

func (w *writer) aiPanel() []W {
	u, s := w.u, &w.pan
	for _, p := range s.pick {
		if !slices.Contains(w.e.d.ps, p) { // changed since
			s.pick = nil
			break
		}
	}
	l := []W{u.note("It suggests, you decide. Nothing in your text changes until you accept it."), u.seg("we/mode", editModes, s.mode, func(v string) { s.mode, s.part, s.parts = v, 0, 0 })}
	switch s.mode {
	case "feedback":
	case "custom":
		l = append(l, u.labeled("What should it do?", u.field("we/extra", F{tall: 70, hint: "Example: make the argument colder, with shorter lines"})))
	default:
		l = append(l, u.labeled("Extra wishes (optional)", u.field("we/extra", F{tall: 50, hint: "Example: keep British spelling"})))
	}
	if s.pick != nil {
		l = append(l, stack(3, u.note("Only the "+plural(len(s.pick), "paragraph")+" you selected."), u.btn("we/whole", "Use the whole chapter", B{look: linkB}, func() { s.pick = nil })))
	} else {
		l = append(l, u.note("The whole chapter. To use a part, select it in the text, right-click it and choose AI editor."))
	}
	var os []opt
	for _, t := range u.ai.tools {
		n := t.Name
		if !t.Found {
			n += " (not found)"
		}
		os = append(os, opt{t.ID, n})
	}
	os = append(os, opt{"+", "Set up AI tools…"})
	cur, val := u.tool(), "#"
	if cur != nil {
		val = cur.ID
	} else {
		os = append([]opt{{"#", "Choose an AI tool"}}, os...)
	}
	l = append(l, u.labeled("Tool", u.pick("we/tool", os, val, func(v string) {
		if v == "+" {
			u.toolsBox()
		} else if v != "#" {
			u.setAI(obj{"provider": v})
		}
	})))
	busy := s.job != nil && s.job.Status == "working"
	switch {
	case cur != nil && cur.ID == "manual":
		l = append(l, w.manual()...)
	case cur != nil && !cur.Found:
		l = append(l, flow(8, u.btn("we/setup", "Set it up", B{}, u.toolsBox)))
	default:
		go_ := "Read my chapter"
		if s.mode == "feedback" {
			go_ = "Get feedback"
		}
		var stop W
		if busy {
			stop = u.btn("we/stop", "Stop", B{}, func() {
				bg(u, func() (none, error) { return post[none](u.h, "/api/w/edit/cancel", obj{}) }, func(none) { w.pollEdit() })
			})
		}
		l = append(l, flow(8, u.btn("we/go", go_, B{look: mainB, off: cur == nil || busy}, func() {
			j, err := post[*editorJob](u.h, "/api/w/edit", w.editBody())
			if err != nil {
				u.fail(err)
				return
			}
			s.job = j
			w.pollEdit()
		}), stop))
	}
	switch {
	case busy:
		l = append(l, u.note(fmt.Sprintf("Reading, part %d of %d. You can keep writing.", min(s.job.Done+1, s.job.Total), s.job.Total)))
	case s.job != nil && s.job.C == w.ch && s.job.Status == "failed":
		l = append(l, u.bad(s.job.Error))
	case s.job != nil && s.job.C == w.ch && s.job.Status == "done" && s.job.Found == 0 && len(s.rev.List) == 0 && s.rev.Feedback == "":
		l = append(l, u.note("It read the text and would not change anything."))
	}
	if s.rev.Feedback != "" {
		l = append(l, u.h3("Feedback"), box(u.p.paper, u.p.line, 10, pad(12, 14, 12, 14, u.text(s.rev.Feedback, T{size: 15, serif: true}))), flow(8, u.btn("we/clear", "Clear feedback", B{look: linkB}, func() {
			if r, err := post[review](u.h, "/api/w/review", obj{"w": w.n.ID, "c": w.ch, "drop": []string{}, "feedback": true}); err == nil {
				s.rev = r
			}
		})))
	}
	if len(s.rev.List) == 0 {
		return l
	}
	w.mark()
	list := slices.Clone(s.rev.List)
	at := func(x suggested) int {
		if i, ok := s.where[x.Old]; ok {
			return i
		}
		return 1 << 30
	}
	slices.SortStableFunc(list, func(a, b suggested) int { return at(a) - at(b) })
	var can []suggested
	for _, x := range list {
		if at(x) < 1<<30 {
			can = append(can, x)
		}
	}
	l = append(l, u.h3(plural(len(list), "suggestion")), flow(8, u.btn("we/all", "Accept all", B{off: len(can) == 0}, func() { w.decide(can, true) }), u.btn("we/none", "Reject all", B{}, func() { w.decide(list, false) })))
	for i, x := range list {
		k, gone := fmt.Sprint(i), at(x) == 1<<30
		var why, show W
		if gone {
			why = u.bad("You have changed this paragraph since, so this no longer fits.")
		} else {
			show = u.btn("we/show/"+k, "Show", B{look: linkB}, func() { w.e.goTo(at(x)); w.e.d.set(pos{at(x), 0}, pos{at(x), 0}) })
		}
		l = append(l, box(u.p.paper, u.p.line, 10, pad(12, 14, 12, 14, stack(10, w.diffView(x), why, flow(8, u.btn("we/yes/"+k, "Accept", B{small: true, off: gone}, func() { w.decide([]suggested{x}, true) }), u.btn("we/not/"+k, "Reject", B{small: true}, func() { w.decide([]suggested{x}, false) }), show)))))
	}
	return l
}

func (w *writer) pollEdit() {
	u, s := w.u, &w.pan
	if s.poll {
		return
	}
	s.poll = true
	bge(u, func() (*editorJob, error) { return get[*editorJob](u.h, "/api/w/edit") }, func(j *editorJob, err error) {
		s.poll = false
		if err != nil || j == nil {
			return
		}
		was := s.job
		s.job = j
		if w.n != nil && w.e != nil && j.W == w.n.ID && j.C == w.ch && (was == nil || was.Done != j.Done || j.Status != "working") {
			w.loadReview()
		}
		if j.Status == "working" {
			time.AfterFunc(700*time.Millisecond, func() { u.post(w.pollEdit) })
		} else if w.panel != "ai" && j.Status == "done" {
			u.toast("The AI editor has finished. Open AI editor to see what it says.")
		}
	})
}

func (w *writer) manual() []W {
	u, s := w.u, &w.pan
	info := "Copy the text, send it in the Claude, ChatGPT or Gemini app, then paste the reply below."
	if s.parts > 1 {
		info = fmt.Sprintf("This is part %d of %d. Copy it, send it, then paste the reply below.", s.part+1, s.parts)
	}
	return []W{u.note(info), flow(8, u.btn("we/copy", "Copy text for the AI", B{look: mainB}, func() {
		v, err := post[struct {
			Prompt string
			Parts  int
		}](u.h, "/api/w/edit/prompt", w.editBody())
		if err != nil {
			u.fail(err)
			return
		}
		u.ai.copied, s.parts = v.Prompt, v.Parts
		u.toast("Copied. Paste it into your chat app.")
	})), u.field("we/reply", F{tall: 90, hint: "Paste the AI's whole reply here"}), flow(8, u.btn("we/use", "Use the reply", B{}, func() {
		b := w.editBody()
		b["reply"] = u.value("we/reply")
		v, err := post[struct{ Found int }](u.h, "/api/w/edit/apply", b)
		if err != nil {
			u.fail(err)
			return
		}
		u.put("we/reply", "")
		if s.part++; s.part >= s.parts {
			s.part = 0
		}
		w.loadReview()
		switch {
		case s.mode == "feedback":
			u.toast("Feedback added.")
		case v.Found > 0:
			u.toast(plural(v.Found, "suggestion") + " added.")
		default:
			u.toast("It would not change anything.")
		}
	}))}
}

func readable(s string) string {
	var out []string
	for _, p := range parseDoc("<p>" + s + "</p>") {
		out = append(out, strings.ReplaceAll(p.plain(), "\n", " "))
	}
	t := strings.Join(out, " ")
	for i := range 40 {
		t = strings.ReplaceAll(t, fmt.Sprintf("{{%d}}", i), "")
	}
	return t
}

func chunks(s string) (out []string) {
	kind := func(r rune) int {
		switch {
		case r == ' ':
			return 0
		case isWord(r) || r == '-':
			return 1
		}
		return 2
	}
	last := -1
	for _, r := range s {
		if k := kind(r); k == last && k != 2 {
			out[len(out)-1] += string(r)
		} else {
			out, last = append(out, string(r)), k
		}
	}
	return
}

// diff gives the words cut and added between two texts.
func diff(a, b string) (out []span) {
	x, y := chunks(a), chunks(b)
	put := func(s string, l look) {
		if n := len(out) - 1; n >= 0 && out[n].look == l {
			out[n].Text += s
		} else if s != "" {
			out = append(out, span{s, l})
		}
	}
	cut, add := look{Strike: true, Tone: toneCut}, look{Under: true, Tone: toneAdd}
	if len(x)*len(y) > 4_000_000 {
		return []span{{a, cut}, {" ", look{}}, {b, add}}
	}
	n, m := len(x), len(y)
	t := make([]uint16, (n+1)*(m+1))
	at := func(i, j int) *uint16 { return &t[i*(m+1)+j] }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				*at(i, j) = *at(i+1, j+1) + 1
			} else {
				*at(i, j) = max(*at(i+1, j), *at(i, j+1))
			}
		}
	}
	var del, ins string
	end := func() {
		put(del, cut)
		put(ins, add)
		del, ins = "", ""
	}
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && x[i] == y[j]:
			// A space between two changed words belongs to the change.
			if x[i] == " " && del+ins != "" && i+1 < n && j+1 < m && x[i+1] != y[j+1] {
				del, ins = del+" ", ins+" "
			} else {
				end()
				put(x[i], look{})
			}
			i, j = i+1, j+1
		case j >= m || i < n && *at(i+1, j) >= *at(i, j+1):
			del += x[i]
			i++
		default:
			ins += y[j]
			j++
		}
	}
	end()
	return
}

func (w *writer) diffView(x suggested) W {
	s := &w.pan
	return func(gtx C) D {
		if s.diffs == nil || s.diffW != gtx.Constraints.Max.X || s.diffC != w.u.p {
			s.diffs, s.diffW, s.diffC = map[suggested]*setPara{}, gtx.Constraints.Max.X, w.u.p
		}
		p := s.diffs[x]
		if p == nil {
			t := typeset{Face: fontOf(w.u.set.Font), Size: float32(gtx.Sp(15)), Lead: 1.5, Width: s.diffW, Ink: w.u.p.ink, Link: w.u.p.accent, Cut: w.u.p.err}
			p = t.set(w.u.th.Shaper, &block{Spans: diff(readable(x.Old), readable(x.New))})
			s.diffs[x] = p
		}
		p.call.Add(gtx.Ops)
		return layout.Dimensions{Size: p.size}
	}
}
