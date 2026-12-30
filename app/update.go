package main

import (
	"fmt"
	"path"
	"strings"
)

/* Update a novel: chapters it does not have yet are added from a newer file or
   from a website, and everything done to it so far stays. */

type updateFound struct {
	Title    string   `json:"title"`
	Author   string   `json:"author"`
	Chapters int      `json:"chapters"`
	Have     int      `json:"have"`
	Doubt    string   `json:"doubt"` // why it may be another novel
	Gap      string   `json:"gap"`
	Host     string   `json:"host"`
	Walk     bool     `json:"walk"`   // the site shows no full list
	Choose   []string `json:"choose"` // the novels in a ZIP
	Path     string   `json:"path"`
	List     []struct {
		Title string `json:"title"`
		State string `json:"state"` // new, have, changed or extra
	} `json:"list"`
}

func (f *updateFound) count(state string) (n int) {
	for _, c := range f.List {
		if c.State == state {
			n++
		}
	}
	return
}

type updater struct {
	id, title string
	link      bool
	name      string // of the file that was chosen
	found     *updateFound
	pick      map[int]bool
	replace   bool
	busy, bad string
	done      string // what was changed
	undo      bool   // the old version can come back
	try       int
}

// updateBox starts an update. A file dropped on the window while it is open
// is taken as the newer one.
func (u *ui) updateBox(id string) {
	b := u.lib.find(id)
	if b == nil {
		return
	}
	s := &updater{id: id, title: b.Title}
	if w := u.webOf(id); w != nil {
		s.link = true
		u.put("up/url", w.URL)
	} else {
		u.put("up/url", "")
	}
	if r := u.r; r != nil && r.book.ID == id {
		r.flush() // the place moves along when a chapter goes before it
	}
	u.show(600, nil, func() []W { return u.updateBody(s) })
	u.dlg.head = func() W {
		return ends(u.h2("Update novel"), u.btn("up/how", "How this works", B{look: linkB}, func() { u.guideBox("Update novel") }))
	}
	u.dlg.foot = func() W { return u.updateFoot(s) }
	u.dlg.file = func(p string) { s.link = false; u.updateLook(s, "/api/update/file", obj{"b": id, "path": p}, p) }
	u.dlg.gone = func() { s.try++ }
	bge(u, func() (v struct{ Undo bool }, err error) { return get[struct{ Undo bool }](u.h, "/api/update?b="+id) }, func(v struct{ Undo bool }, err error) { s.undo = err == nil && v.Undo })
}

func (u *ui) updateLook(s *updater, route string, q obj, name string) {
	if s.busy != "" {
		return
	}
	s.try++
	my := s.try
	s.busy, s.bad, s.found, s.done = "Comparing the chapters…", "", nil, ""
	s.name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	bge(u, func() (*updateFound, error) { return post[*updateFound](u.h, route, q) }, func(v *updateFound, err error) {
		if my != s.try {
			return
		}
		s.busy = ""
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		s.found, s.pick, s.replace = v, map[int]bool{}, false
		for i, c := range v.List {
			if c.State == "new" && v.Doubt == "" || v.Walk && i == 0 {
				s.pick[i] = true
			}
		}
	})
}

func (u *ui) updateFile(s *updater) {
	bg(u, pickOpen, func(p string) {
		if p != "" && u.dlg != nil {
			u.updateLook(s, "/api/update/file", obj{"b": s.id, "path": p}, p)
		}
	})
}

func (u *ui) updateLink(s *updater) {
	if link := strings.TrimSpace(u.value("up/url")); link != "" {
		u.updateLook(s, "/api/update/link", obj{"b": s.id, "url": link}, link)
	}
}

func (u *ui) updateBody(s *updater) []W {
	l := []W{u.text(s.title, T{bold: true, lines: 2})}
	if s.done != "" {
		return append(l, u.text(s.done, T{}), u.note("Your place, notes, bookmarks, name fixes, edits and translations are still there."))
	}
	l = append(l, u.seg("up/from", []opt{{"file", "From a newer file"}, {"link", "From a link"}}, map[bool]string{false: "file", true: "link"}[s.link], func(v string) {
		if s.busy == "" {
			s.link, s.found, s.bad = v == "link", nil, ""
		}
	}))
	main := s.found == nil
	look := func(b B) B {
		if b.off = s.busy != ""; main {
			b.look = mainB
		}
		return b
	}
	if s.link {
		l = append(l, u.note("Paste the address of the novel's page, the one that lists its chapters, or of the first chapter you need. After this, new chapters are added from there when they come out."),
			ends(u.field("up/url", F{hint: "https://…", enter: func() { u.updateLink(s) }}), u.btn("up/find", "Find new chapters", look(B{}), func() { u.updateLink(s) })))
	} else {
		label := "Choose file…"
		if s.found != nil {
			label = "Choose another file…"
		}
		l = append(l, u.note("Choose an EPUB, PDF or ZIP that has more chapters, or drop it here. Only the chapters you do not have are added."), flow(8, u.btn("up/pick", label, look(B{}), func() { u.updateFile(s) })))
	}
	if s.busy != "" {
		l = append(l, u.note(s.busy))
	}
	if s.bad != "" {
		l = append(l, u.bad(s.bad))
	}
	if f := s.found; f != nil {
		l = append(l, u.hr())
		if len(f.Choose) > 0 {
			l = append(l, u.text("This ZIP holds several novels. Which one is the newer version?", T{}))
			for i, n := range f.Choose {
				l = append(l, u.card(fmt.Sprintf("up/zip/%d", i), func() {
					p := f.Path + "|" + n
					u.updateLook(s, "/api/update/file", obj{"b": s.id, "path": p}, n)
				}, u.text(path.Base(n), T{lines: 2})))
			}
			return l
		}
		l = append(l, u.updateList(s)...)
	}
	return l
}

func (u *ui) updateList(s *updater) []W {
	f := s.found
	fresh, changed, extra := f.count("new"), f.count("changed"), f.count("extra")
	name := f.Title
	if name == "" {
		name = s.name
	}
	if f.Walk {
		return []W{u.text("From "+f.Host, T{bold: true}), u.note(f.Host + " does not show a full list, so the chapters are followed one by one from this one. The ones you have already are skipped, and the others go to their place.")}
	}
	have := fmt.Sprintf("%s, and you already have %s of them.", plural(f.Chapters, "chapter"), number(f.Have))
	if f.Doubt != "" {
		have = plural(f.Chapters, "chapter")
	}
	l := []W{stack(3, u.text(name, T{bold: true, lines: 2}), u.note(have))}
	if f.Doubt != "" {
		l = append(l, u.bad(f.Doubt))
	}
	if f.Gap != "" {
		l = append(l, u.bad(f.Gap))
	}
	if changed > 0 {
		l = append(l, u.check("up/replace", "Also take the new text of "+plural(changed, "chapter")+" that changed. Chapters you edited, translated or marked stay as they are.", s.replace, func(v bool) { s.replace = v }))
	}
	if fresh+extra == 0 {
		if changed == 0 {
			t := "There is nothing new here. Your novel already has all of these chapters."
			if s.link {
				t += " You can still use this link for the ones that come out later."
			}
			l = append(l, u.text(t, T{}))
		}
		return l
	}
	all := func(on bool) func() {
		return func() {
			clear(s.pick)
			for i, c := range f.List {
				if on && c.State == "new" {
					s.pick[i] = true
				}
			}
		}
	}
	l = append(l, ends(u.h3("New chapters"), flow(8, u.btn("up/all", "All", B{look: linkB}, all(true)), u.btn("up/none", "None", B{look: linkB}, all(false)))))
	for i, c := range f.List {
		if c.State != "new" && c.State != "extra" {
			continue
		}
		t := c.Title
		if t == "" {
			t = fmt.Sprintf("Chapter %d", i+1)
		}
		if c.State == "extra" {
			t += "  (not a chapter)"
		}
		l = append(l, u.check(fmt.Sprintf("up/c/%d", i), t, s.pick[i], func(v bool) {
			if delete(s.pick, i); v {
				s.pick[i] = true
			}
		}))
	}
	return l
}

func (u *ui) updateFoot(s *updater) W {
	var back W
	if s.undo && s.busy == "" {
		back = u.btn("up/undo", "Put the old version back", B{}, func() {
			u.confirm("Put the old version back?", "The novel goes back to how its file was before the last update. Notes, changes and translations you made in the added chapters are deleted. The rest stays.", "Put it back", func() { u.updateUndo(s) })
		})
	}
	if s.done != "" {
		return flow(8, u.btn("up/ok", "Done", B{look: mainB}, u.shut), back)
	}
	var do W
	if f := s.found; f != nil && len(f.Choose) == 0 && s.busy == "" {
		n, label := len(s.pick), ""
		later := s.link && f.count("new") == 0 && f.Have > 0
		switch {
		case f.Walk:
			label = "Get the missing chapters"
		case n > 0:
			label = "Add " + plural(n, "chapter")
		case s.replace:
			label = "Replace " + plural(f.count("changed"), "chapter")
		case later:
			label = "Get later chapters from this link"
		case f.count("new")+f.count("extra")+f.count("changed") > 0:
			label = "Add chapters"
		}
		if label != "" {
			do = u.btn("up/go", label, B{look: mainB, off: n == 0 && !s.replace && !later}, func() { u.updateApply(s) })
		}
	}
	return flow(8, do, u.btn("up/no", "Close", B{off: s.busy == "Adding the chapters…"}, u.shut), back)
}

func (u *ui) updateApply(s *updater) {
	add := []int{}
	for i := range s.found.List {
		if s.pick[i] {
			add = append(add, i)
		}
	}
	s.busy, s.bad = "Adding the chapters…", ""
	if r := u.r; r != nil && r.book.ID == s.id {
		u.nar.stop()
		r.flush()
	}
	bge(u, func() (v struct{ Added, Replaced, Kept int }, err error) {
		return post[struct{ Added, Replaced, Kept int }](u.h, "/api/update/apply", obj{"b": s.id, "add": add, "replace": s.replace})
	}, func(v struct{ Added, Replaced, Kept int }, err error) {
		s.busy = ""
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		if s.link {
			u.shut()
			if v.Added > 0 {
				u.toast("Getting the chapters now. You can go on reading.")
			} else {
				u.toast("Later chapters will come from this link.")
			}
			u.updated(s.id)
			u.lookWeb()
			return
		}
		if v.Added > 0 {
			s.done = "Added " + plural(v.Added, "chapter") + "."
		}
		if v.Replaced > 0 {
			s.done += " Replaced the text of " + plural(v.Replaced, "chapter") + "."
		}
		if v.Kept > 0 {
			s.done += " Chapters left as they were because of your notes or changes: " + number(v.Kept) + "."
		}
		s.undo = true
		u.updated(s.id)
	})
}

func (u *ui) updateUndo(s *updater) {
	s.busy, s.bad = "Putting the old version back…", ""
	if r := u.r; r != nil && r.book.ID == s.id {
		u.nar.stop()
		r.flush()
	}
	bge(u, func() (none, error) { return post[none](u.h, "/api/update/undo", obj{"b": s.id}) }, func(_ none, err error) {
		s.busy = ""
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		u.shut()
		u.updated(s.id)
		u.toast("The old version is back.")
	})
}

// updated shows the longer novel wherever it is on screen.
func (u *ui) updated(id string) { u.changedNovel(id, nil) }

// reread loads the novel being read again, because its chapters have new
// numbers now. The dialog and the panel stay.
func (u *ui) reread(v *opened) {
	r := u.r
	d, panel := u.dlg, r.panel
	u.nar.stop()
	u.dlg, u.r = nil, nil // what r still wants to save is about the old numbers
	u.readAt(v, r.orig, 0, nil)
	if u.dlg = d; panel != "" {
		u.r.openPanel(panel)
	}
}

// placeLost runs when chapters came in before the one on screen.
func (u *ui) placeLost() {
	id := ""
	if u.r != nil {
		id = u.r.book.ID
		u.r.pend = nil
	} else if u.nv != nil {
		id = u.nv.v.Book.ID
	}
	if id != "" && !u.lost {
		u.lost = true
		bge(u, func() (*opened, error) { return post[*opened](u.h, "/api/open", obj{"id": id}) }, func(v *opened, err error) {
			if u.lost = false; err == nil {
				u.changedNovel(id, v)
			}
		})
	}
}
