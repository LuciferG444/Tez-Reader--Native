package main

import (
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"tezreader/art"
	"tezreader/write"
)

/* Be a Writer: the person's own novels. My novels lists them. A novel opens at
   its table of contents, and a chapter opens on the desk. */

var writing = []opt{{"writing", "Writing"}, {"idea", "Idea"}, {"hold", "On hold"}, {"finished", "Finished"}, {"dropped", "Dropped"}}

type writer struct {
	u     *ui
	list  []write.Novel
	ready bool
	n     *write.Novel // the open novel
	album art.Album

	ch   string // the open chapter, or none at the table of contents
	e    *wedit
	rev  int  // of the text, as last seen
	bad  bool // the last save failed
	kept bool // the text from before AI changes is safe

	saver struct {
		mu    sync.Mutex // held while saving, so that saves keep their order
		in    sync.Mutex
		next  *wsave
		timer *time.Timer
	}

	panel string
	pan   writerPanels
	find  bool

	grab   string // the row being moved
	grabY  float32
	grabTo int
	rows   map[string]*grabRow
}

type wsave struct {
	w, c string
	ps   []*wpara
	keep bool
}

func (u *ui) openWriter() {
	if u.r != nil {
		u.nar.stop()
		u.r.flush()
		u.r = nil
	}
	u.nv = nil
	if u.w == nil {
		u.w = &writer{u: u, rows: map[string]*grabRow{}}
	}
	u.shut()
	u.menu = nil
	u.set.Room = "writer"
	u.save()
	u.theme()
	u.w.goHome()
}

func (u *ui) leaveWriter() {
	if u.w == nil {
		return
	}
	u.w.flush(false)
	u.w = nil
	u.set.Room = ""
	u.save()
	u.theme()
}

/* ---------- the engine ---------- */

// take puts in a novel that the engine sent back.
func (w *writer) take(v write.Novel) {
	if w.n != nil && w.n.ID == v.ID && v.Edited >= w.n.Edited {
		w.n = &v
	}
}

// do changes something small in the open novel.
func (w *writer) do(path string, o obj) bool {
	o["w"] = w.n.ID
	v, err := post[write.Novel](w.u.h, "/api/w/"+path, o)
	if err != nil {
		w.u.fail(err)
		return false
	}
	w.take(v)
	return true
}

func live(n *write.Novel) (out []write.Chapter) {
	for _, c := range n.Chapters {
		if !c.Deleted {
			out = append(out, c)
		}
	}
	return
}

func (w *writer) name(id string) string {
	for i, c := range live(w.n) {
		if c.ID == id {
			if c.Title != "" {
				return c.Title
			}
			return "Chapter " + strconv.Itoa(i+1)
		}
	}
	return ""
}

func ago(ms int64) string {
	t, now := time.UnixMilli(ms), time.Now()
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	switch n := int(day(now).Sub(day(t)).Hours() / 24); {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	case n < 7:
		return fmt.Sprintf("%d days ago", n)
	}
	return t.Format("2 Jan 2006")
}

/* ---------- saving ---------- */

// changed notes the text as it is now, and saves it half a second later.
func (w *writer) changed() {
	s := &w.saver
	s.in.Lock()
	keep := s.next != nil && s.next.keep
	s.next = &wsave{w.n.ID, w.ch, w.e.d.ps, keep}
	s.in.Unlock()
	if s.timer == nil {
		s.timer = time.AfterFunc(500*time.Millisecond, func() {
			v, err := w.write()
			w.u.post(func() { s.timer = nil; w.saved(v, err) })
		})
	}
}

// write saves what is waiting. It can run beside the window.
func (w *writer) write() (*write.Novel, error) {
	s := &w.saver
	s.mu.Lock()
	defer s.mu.Unlock()
	s.in.Lock()
	x := s.next
	s.next = nil
	s.in.Unlock()
	if x == nil {
		return nil, nil
	}
	v, err := post[write.Novel](w.u.h, "/api/w/text", obj{"w": x.w, "c": x.c, "html": docHTML(x.ps), "keep": x.keep})
	if err != nil {
		s.in.Lock()
		if s.next == nil {
			s.next = x
		}
		s.in.Unlock()
	}
	return &v, err
}

func (w *writer) saved(v *write.Novel, err error) {
	if err != nil {
		if !w.bad {
			w.u.toast("This chapter could not be saved: " + err.Error() + ". Your words are kept here, and the app tries again.")
		}
		w.bad = true
		s := &w.saver
		if s.timer == nil {
			s.timer = time.AfterFunc(4*time.Second, func() {
				v, err := w.write()
				w.u.post(func() { s.timer = nil; w.saved(v, err) })
			})
		}
		return
	}
	w.bad = false
	if v != nil {
		w.take(*v)
	}
}

// flush saves at once. With keep, the text it replaces stays under Earlier
// versions.
func (w *writer) flush(keep bool) bool {
	if w.n == nil {
		return true
	}
	w.keepPerson()
	if w.e != nil && (keep || w.rev != w.e.d.rev) {
		w.rev = w.e.d.rev
		w.saver.in.Lock()
		w.saver.next = &wsave{w.n.ID, w.ch, w.e.d.ps, keep}
		w.saver.in.Unlock()
	}
	v, err := w.write()
	w.saved(v, err)
	return err == nil
}

func (w *writer) waiting() bool {
	w.saver.in.Lock()
	defer w.saver.in.Unlock()
	return w.saver.next != nil
}

/* ---------- moving around ---------- */

func (w *writer) goHome() {
	if !w.flush(false) {
		return
	}
	w.n, w.e, w.ch, w.find = nil, nil, "", false
	w.u.title("My novels")
	w.reload()
}

func (w *writer) reload() {
	bg(w.u, func() ([]write.Novel, error) { return get[[]write.Novel](w.u.h, "/api/w") }, func(l []write.Novel) {
		w.list, w.ready = l, true
		if len(l) == 0 {
			w.u.focus = "w/new"
		}
	})
}

func (w *writer) open(id string) bool {
	n, err := get[write.Novel](w.u.h, "/api/w/novel?w="+id)
	if err != nil {
		w.u.fail(err)
		w.reload()
		return false
	}
	w.n, w.e, w.ch, w.panel, w.pan = &n, nil, "", "", writerPanels{}
	w.art()
	w.contents()
	return true
}

func (w *writer) art() {
	if a, err := get[art.Album](w.u.h, "/api/art?b="+w.n.ID); err == nil {
		w.album = a
	}
}

func (w *writer) contents() {
	if !w.flush(false) {
		return
	}
	w.e, w.ch, w.find = nil, "", false
	w.u.title(w.n.Title)
	delete(w.u.lists, "w/contents")
}

func (w *writer) create(title string) {
	n, err := post[write.Novel](w.u.h, "/api/w/new", obj{"title": title, "author": w.u.set.Author})
	if err != nil {
		w.u.fail(err)
		return
	}
	w.u.shut()
	w.u.put("w/new", "")
	if w.open(n.ID) {
		w.chapter(n.Last)
	}
}

func (w *writer) chapter(id string) {
	if !w.flush(false) {
		return
	}
	v, err := get[struct{ HTML string }](w.u.h, "/api/w/text?w="+w.n.ID+"&c="+id)
	if err != nil {
		w.u.fail(err)
		return
	}
	w.ch, w.kept = id, false
	w.page(v.HTML)
	for _, c := range w.n.Chapters {
		if c.ID == id {
			w.u.put("w/title", c.Title)
		}
	}
	if w.n.Last != id {
		w.do("details", obj{"last": id})
	}
	w.u.title(w.name(id) + " - " + w.n.Title)
	w.pan.pick = nil
	w.loadReview()
	w.find = false
}

// page puts text on the desk.
func (w *writer) page(html string) {
	e := newEdit(w.u, html)
	w.e, w.rev = e, 0
	u := w.u
	e.image = func() {
		bg(u, clipPicture, func(d []byte) {
			if len(d) == 0 || w.e != e {
				return
			}
			p, err := post[art.Picture](u.h, "/api/art/add", obj{"b": w.n.ID, "scene": "x", "tool": "manual", "data": base64.StdEncoding.EncodeToString(d)})
			if err != nil {
				u.fail(err)
				return
			}
			w.art()
			w.pictureBox(p.ID)
		})
	}
	e.picture = func(id string) (string, image.Point, string) {
		for _, p := range w.album.Pictures {
			if p.ID == id {
				return "/art/" + w.n.ID + "/" + id, image.Pt(p.W, p.H), p.Caption
			}
		}
		return "", image.Point{}, "This picture was deleted"
	}
	e.press = func(at pos) bool {
		t := e.d.ps[at.p]
		if t.tag == "figure" {
			w.pictureBox(t.pic)
			return true
		}
		for _, i := range []int{at.i, at.i - 1} {
			if i >= 0 && i < len(t.t) && t.t[i].note != "" {
				w.footnote(at.p, i)
				return true
			}
		}
		return false
	}
	e.menu = w.openMenu
	e.focus()
}

func (w *writer) add(after string) {
	if !w.flush(false) {
		return
	}
	v, err := post[struct {
		Novel write.Novel
		C     string
	}](w.u.h, "/api/w/chapter/add", obj{"w": w.n.ID, "after": after})
	if err != nil {
		w.u.fail(err)
		return
	}
	w.take(v.Novel)
	w.chapter(v.C)
	w.u.focus = "w/title"
}

func (w *writer) drop(id string) {
	w.flush(false)
	l := live(w.n)
	i := slices.IndexFunc(l, func(c write.Chapter) bool { return c.ID == id })
	name := w.name(id)
	if !w.do("chapter", obj{"c": id, "deleted": true}) {
		return
	}
	w.u.toast(name + " was deleted. You can bring it back at the end of the table of contents.")
	if w.ch != id {
		return
	}
	w.e = nil
	switch {
	case i+1 < len(l):
		w.chapter(l[i+1].ID)
	case i > 0:
		w.chapter(l[i-1].ID)
	default:
		w.contents()
	}
}

// move puts a chapter before the one at a place in the visible list.
func (w *writer) move(id string, to int) {
	l := live(w.n)
	before := ""
	if to < len(l) {
		before = l[to].ID
	}
	if before == id {
		return
	}
	var o []string
	for _, c := range w.n.Chapters {
		if c.ID == before {
			o = append(o, id)
		}
		if c.ID != id {
			o = append(o, c.ID)
		}
	}
	if before == "" {
		o = append(o, id)
	}
	w.do("order", obj{"order": o})
}

func (w *writer) rename(id string) {
	u := w.u
	for _, c := range w.n.Chapters {
		if c.ID == id {
			u.put("w/rename", c.Title)
		}
	}
	u.focus = "w/rename"
	save := func() {
		t := u.value("w/rename")
		u.shut()
		if w.do("chapter", obj{"c": id, "title": t}) && w.ch == id {
			u.put("w/title", strings.TrimSpace(t))
		}
	}
	u.show(440, save, func() []W {
		return []W{u.h2("Name of the chapter"), u.field("w/rename", F{hint: "Without a name it is shown as its number", enter: save}), flow(8, u.btn("wr/ok", "Save", B{look: mainB}, save), u.btn("wr/no", "Cancel", B{}, u.shut))}
	})
}

func (w *writer) chapterMenu(id string) []entry {
	l := live(w.n)
	i := slices.IndexFunc(l, func(c write.Chapter) bool { return c.ID == id })
	out := []entry{{label: "Rename…", do: func() { w.rename(id) }}}
	if i > 0 {
		out = append(out, entry{label: "Move up", do: func() { w.move(id, i-1) }})
	}
	if i < len(l)-1 {
		out = append(out, entry{label: "Move down", do: func() { w.move(id, i+2) }})
	}
	if len(l) > 2 {
		out = append(out, entry{label: "Move to…", do: func() { w.moveTo(id) }})
	}
	return append(out, entry{label: "Add a chapter after this", do: func() { w.add(id) }}, entry{}, entry{label: "Delete", do: func() { w.drop(id) }})
}

func (w *writer) moveTo(id string) {
	u := w.u
	u.put("w/moveto", "")
	u.focus = "w/moveto"
	go_ := func() {
		n, err := strconv.Atoi(strings.TrimSpace(u.value("w/moveto")))
		l := live(w.n)
		if err != nil || n < 1 || n > len(l) {
			u.toast(fmt.Sprintf("Type a number from 1 to %d.", len(l)))
			return
		}
		u.shut()
		if i := slices.IndexFunc(l, func(c write.Chapter) bool { return c.ID == id }); i < n-1 {
			n++
		}
		w.move(id, n-1)
	}
	u.show(420, go_, func() []W {
		return []W{u.h2("Move " + short(w.name(id), 50)), u.labeled("New place in the list", u.field("w/moveto", F{hint: "Example: 3", width: 140, enter: go_})), flow(8, u.btn("wm/ok", "Move", B{look: mainB}, go_), u.btn("wm/no", "Cancel", B{}, u.shut))}
	})
}

/* ---------- the screens ---------- */

func (w *writer) layout(gtx C) {
	u := w.u
	calm := w.e != nil && w.e.calm
	l := []layout.FlexChild{}
	if !calm {
		l = append(l, layout.Rigid(u.topBars(u.menuBar())))
	}
	if u.full && !calm {
		l = append(l, layout.Rigid(func(gtx C) D {
			size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(topWrite))
			return D{Size: size}
		}))
	}
	body := w.homeView
	if w.e != nil {
		body = w.desk
	} else if w.n != nil {
		body = w.contentsView
	}
	l = append(l, layout.Flexed(1, body))
	if b := u.jobBar(); b != nil && !calm {
		l = append(l, layout.Rigid(u.hr()), layout.Rigid(b))
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx, l...)
	if !calm {
		u.fullTop(gtx, topWrite)
	}
	// A change on the desk is saved without asking.
	if w.e != nil && w.rev != w.e.d.rev {
		w.rev = w.e.d.rev
		w.changed()
	}
}

func (w *writer) key(k key.Event, ctrl bool) {
	u := w.u
	switch {
	case ctrl && k.Name == "F" && w.e != nil:
		w.openFind()
	case ctrl && w.e != nil && (k.Name == "+" || k.Name == "="):
		u.set.WSize = min(30, u.set.WSize+1)
		u.save()
	case ctrl && w.e != nil && k.Name == "-":
		u.set.WSize = max(14, u.set.WSize-1)
		u.save()
	case k.Name == key.NameEscape:
		switch {
		case w.find:
			w.closeFind()
		case w.panel != "":
			w.toggle(w.panel)
		case u.top.open:
			u.top.open = false
		case u.full:
			u.fullscreen()
		}
	}
}

// column centers a page of controls.
func (w *writer) column(gtx C, name string, ws ...W) D {
	u := w.u
	fill(gtx.Ops, u.p.bg, gtx.Constraints.Max)
	in := min(gtx.Dp(880), gtx.Constraints.Max.X-gtx.Dp(48))
	side := (gtx.Constraints.Max.X - in) / 2
	ls := at(u.lists, name)
	ls.Axis = layout.Vertical
	return u.list(ls).Layout(gtx, len(ws), func(gtx C, i int) D {
		if ws[i] == nil {
			return D{}
		}
		defer op.Offset(image.Pt(side, 0)).Push(gtx.Ops).Pop()
		full := gtx.Constraints.Max.X
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = in, in
		d := ws[i](gtx)
		return D{Size: image.Pt(full, d.Size.Y)}
	})
}

func (w *writer) homeView(gtx C) D {
	u := w.u
	if !w.ready {
		return D{Size: gtx.Constraints.Max}
	}
	start := func() { w.create(u.value("w/new")) }
	var sum W
	if len(w.list) > 0 {
		words := 0
		for _, n := range w.list {
			words += n.Words()
		}
		sum = u.text(plural(len(w.list), "novel")+"  ·  "+plural(words, "word"), T{color: u.p.dim})
	}
	head := pad(34, 0, 10, 0, ends(stack(4, u.text("My novels", T{size: 32, bold: true, serif: true}), sum), u.btn("w/lib", "Go to reading", B{}, u.home), func() W {
		if len(w.list) == 0 {
			return nil
		}
		return u.btn("w/make", "New novel", B{look: mainB}, func() {
			u.put("w/new", "")
			u.focus = "w/new"
			u.show(440, start, func() []W {
				return []W{u.h2("New novel"), u.labeled("Title, or a working title", u.field("w/new", F{enter: start})), flow(8, u.btn("wn/ok", "Start writing", B{look: mainB}, start), u.btn("wn/no", "Cancel", B{}, u.shut))}
			})
		})
	}()))
	if len(w.list) == 0 {
		return w.column(gtx, "w/home", head, pad(24, 0, 0, 0, wide(620, box(u.p.paper, u.p.line, 12, pad(30, 32, 32, 32, stack(16, u.text("What is your novel called?", T{size: 23, bold: true, serif: true}), u.text("You can change the title at any time. Your writing is saved on this computer as you type.", T{color: u.p.dim}),
			u.field("w/new", F{hint: "Title, or a working title", enter: start}), flow(8, u.btn("wn/ok", "Start writing", B{look: mainB}, start))))))))
	}
	l := []W{head}
	for _, s := range writing {
		first := true
		for _, n := range w.list {
			if n.Status != s.v {
				continue
			}
			if first {
				l = append(l, pad(22, 0, 8, 2, u.text(s.t, T{size: 14, bold: true, color: u.p.accent})))
				first = false
			}
			l = append(l, w.novelRow(n))
		}
	}
	return w.column(gtx, "w/home", append(l, pad(20, 0, 30, 0, flow(8, u.btn("w/folder", "Open the folder My Writing", B{look: linkB}, func() {
		bg(u, func() (none, error) { return post[none](u.h, "/api/w/show", obj{}) }, nil)
	}))))...)
}

// cloth has the colors of covers without a picture.
var cloth = []color.NRGBA{rgb(0x24407f), rgb(0x7a2436), rgb(0x2b5a55), rgb(0x5a3d73), rgb(0x7d5426), rgb(0x3c4658)}

func sum32(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

func (w *writer) coverOf(n *write.Novel, width unit.Dp) W {
	u := w.u
	return func(gtx C) D {
		s := image.Pt(gtx.Dp(width), gtx.Dp(width)*3/2)
		defer clip.UniformRRect(image.Rectangle{Max: s}, gtx.Dp(4)).Push(gtx.Ops).Pop()
		if n.Cover != "" {
			if p := u.pic.get("/art/" + n.ID + "/" + n.Cover); p.ready {
				drawFit(gtx, p, s, true)
				return D{Size: s}
			}
		}
		// A plain cloth cover with the title on it.
		fill(gtx.Ops, cloth[int(sum32(n.ID))%len(cloth)], s)
		fill(gtx.Ops, color.NRGBA{A: 46}, image.Pt(s.X/16, s.Y))
		gtx.Constraints = layout.Exact(s)
		layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			sz, in := unit.Sp(10), unit.Dp(8)
			if width > 100 {
				sz, in = 19, 16
			}
			return pad(in, in-2, in, in, u.text(n.Title, T{size: sz, bold: true, serif: true, color: rgb(0xf6f1e4), lines: 5, align: 2}))(gtx)
		})
		return D{Size: s}
	}
}

func (w *writer) novelRow(n write.Novel) W {
	u := w.u
	stats := fmt.Sprintf("%s  ·  %s  ·  changed %s", plural(len(live(&n)), "chapter"), plural(n.Words(), "word"), ago(n.Edited))
	edge := u.p.line
	if at(u.clicks, "w/open/"+n.ID).Hovered() {
		edge = u.p.accent
	}
	return pad(0, 0, 12, 0, box(u.p.paper, edge, 12, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, u.tap("w/open/"+n.ID, func() { w.open(n.ID) }, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(pad(14, 20, 14, 16, w.coverOf(&n, 64))), layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min.Y = 0
				var about W
				if n.About != "" {
					about = u.text(n.About, T{lines: 2})
				}
				return stack(6, u.text(n.Title, T{size: 20, bold: true, lines: 2, serif: true}), about, u.note(stats))(gtx)
			}))
		})), layout.Rigid(pad(0, 12, 0, 12, u.btn("w/menu/"+n.ID, "More", B{look: quiet, icon: u.dots()}, func() {
			var l []entry
			for _, s := range writing {
				l = append(l, entry{label: s.t, on: s.v == n.Status, do: func() {
					if _, err := post[write.Novel](u.h, "/api/w/details", obj{"w": n.ID, "status": s.v}); err != nil {
						u.fail(err)
					}
					w.reload()
				}})
			}
			u.open(append(l, entry{}, entry{label: "Remove from the list…", do: func() {
				u.confirm("Remove "+short(n.Title, 60)+"?", "It moves to the folder \"Removed novels\" inside My Writing. Nothing is erased.", "Remove", func() {
					if _, err := post[none](u.h, "/api/w/remove", obj{"w": n.ID}); err != nil {
						u.fail(err)
					}
					w.reload()
				})
			}}))
		}))))
	}))
}

/* ---------- the table of contents ---------- */

func (w *writer) contentsView(gtx C) D {
	u, n := w.u, w.n
	l := live(n)
	goOn := "Start writing"
	if n.Words() > 0 {
		goOn = "Continue writing"
	}
	last := n.Last
	if !slices.ContainsFunc(l, func(c write.Chapter) bool { return c.ID == last }) {
		last = ""
		if len(l) > 0 {
			last = l[len(l)-1].ID
		}
	}
	var by, about W
	if n.Author != "" {
		by = u.text("by "+n.Author, T{color: u.p.dim})
	}
	if n.About != "" {
		about = pad(4, 0, 0, 0, u.text(n.About, T{lines: 8}))
	}
	status := n.Status
	for _, s := range writing {
		if s.v == status {
			status = s.t
		}
	}
	info := stack(8, u.text(n.Title, T{size: 30, bold: true, serif: true}), by, u.note(fmt.Sprintf("%s  ·  %s  ·  %s  ·  changed %s", status, plural(len(l), "chapter"), plural(n.Words(), "word"), ago(n.Edited))), about,
		pad(12, 0, 0, 0, flow(10, u.btn("wc/go", goOn, B{look: mainB}, func() {
			if last == "" {
				w.add("")
			} else {
				w.chapter(last)
			}
		}), u.btn("wc/details", "Details…", B{}, w.details), u.btn("wc/cover", "Cover…", B{}, func() { u.coverBox(n.ID) }), u.btn("wc/export", "Export as EPUB…", B{}, w.export))))
	ws := []W{
		pad(18, 0, 10, 0, flow(8, u.btn("wc/back", "‹ My novels", B{look: quiet}, w.goHome))),
		box(u.p.paper, u.p.line, 12, pad(24, 28, 24, 24, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(func(gtx C) D {
				c := at(u.clicks, "wc/pic")
				for c.Clicked(gtx) {
					u.later(func() { u.coverBox(n.ID) })
				}
				return c.Layout(gtx, func(gtx C) D {
					pointer.CursorPointer.Add(gtx.Ops)
					return w.coverOf(n, 150)(gtx)
				})
			}), layout.Rigid(layout.Spacer{Width: 30}.Layout), layout.Flexed(1, func(gtx C) D { gtx.Constraints.Min.Y = 0; return info(gtx) }))
		})),
		pad(34, 0, 12, 2, ends(u.text("Table of contents", T{size: 22, bold: true, serif: true}), u.btn("wc/new", "New chapter", B{}, func() { w.add("") }))),
	}
	if len(l) == 0 {
		ws = append(ws, box(u.p.paper, u.p.line, 12, pad(22, 24, 22, 24, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return u.text("No chapters yet. Start writing, or add a chapter.", T{color: u.p.dim})(gtx)
		})))
	}
	for i, c := range l {
		ws = append(ws, w.row(c, i, len(l), false))
	}
	if len(l) > 1 {
		ws = append(ws, pad(12, 0, 0, 0, u.note("Drag a chapter to move it.")))
	}
	return w.column(gtx, "w/contents", append(append(ws, w.deleted()...), pad(40, 0, 0, 0, func(gtx C) D { return D{} }))...)
}

func (w *writer) deleted() (out []W) {
	u := w.u
	for _, c := range w.n.Chapters {
		if !c.Deleted {
			continue
		}
		if out == nil {
			out = append(out, pad(22, 0, 4, 10, u.text("Deleted chapters", T{size: 13, bold: true, color: u.p.dim})))
		}
		t := c.Title
		if t == "" {
			t = "No name"
		}
		out = append(out, pad(3, 4, 3, 10, ends(u.note(t+", "+plural(c.Words, "word")), u.btn("w/back/"+c.ID, "Bring back", B{look: linkB}, func() {
			w.flush(false)
			w.do("chapter", obj{"c": c.ID, "deleted": false})
		}))))
	}
	return
}

type grabRow struct {
	tag         bool
	hover, down bool
	at          float32
}

// row is one chapter in a list. A click opens it and dragging moves it.
func (w *writer) row(c write.Chapter, i, n int, small bool) W {
	u := w.u
	id := c.ID
	return func(gtx C) D {
		h := gtx.Dp(54)
		if small {
			h = gtx.Dp(40)
		}
		k := id
		if small {
			k += "/s"
		}
		s := at(w.rows, k)
		size := image.Pt(gtx.Constraints.Max.X, h)
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: &s.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
			if !ok {
				break
			}
			p, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch p.Kind {
			case pointer.Enter:
				s.hover = true
			case pointer.Leave:
				s.hover = false
			case pointer.Press:
				if p.Buttons == pointer.ButtonSecondary {
					u.post(func() { u.open(w.chapterMenu(id)) })
				} else if p.Buttons == pointer.ButtonPrimary && p.Position.X < float32(size.X-gtx.Dp(44)) { // the dots are at the end
					s.down, s.at = true, p.Position.Y
				}
			case pointer.Drag:
				if d := p.Position.Y - s.at; s.down && (w.grab == id || d > float32(gtx.Dp(7)) || d < -float32(gtx.Dp(7))) {
					if w.grab != id {
						gtx.Execute(pointer.GrabCmd{Tag: &s.tag, ID: p.PointerID})
					}
					w.grab = id
					// The place between two rows that is nearest.
					w.grabTo = max(0, min(n, i+int((p.Position.Y+float32(h)*100.5)/float32(h))-100))
				}
			case pointer.Release:
				moved := w.grab == id
				to := w.grabTo
				w.grab = ""
				if s.down && moved {
					if to != i && to != i+1 {
						u.post(func() { w.move(id, to) })
					}
				} else if s.down && p.Position.Y >= 0 && p.Position.Y < float32(h) && (id != w.ch || w.e == nil) {
					u.post(func() { w.chapter(id) })
				}
				s.down = false
			case pointer.Cancel:
				s.down, w.grab = false, ""
			}
		}
		// In the table of contents the rows make one card together. In the list
		// beside the page each has its own shape.
		shape := func(c color.NRGBA) { round(gtx.Ops, c, image.Pt(size.X, h-gtx.Dp(2)), gtx.Dp(8)) }
		if !small {
			r, one := gtx.Dp(12), max(1, gtx.Dp(1))
			part := func(c color.NRGBA, in image.Rectangle, r int) {
				x := clip.RRect{Rect: in}
				if i == 0 {
					x.NW, x.NE = r, r
				}
				if i == n-1 {
					x.SW, x.SE = r, r
				}
				paint.FillShape(gtx.Ops, c, x.Op(gtx.Ops))
			}
			in := image.Rect(one, 0, size.X-one, h-one)
			if i == 0 {
				in.Min.Y = one
			}
			part(u.p.line, image.Rectangle{Max: size}, r)
			part(u.p.paper, in, r-one)
			shape = func(c color.NRGBA) { part(c, in, r-one) }
		}
		area := clip.Rect{Max: size}.Push(gtx.Ops)
		on := small && id == w.ch
		fg := u.p.ink
		switch {
		case w.grab == id:
			shape(alpha(u.p.accent, 50))
		case on:
			shape(u.p.tint)
			fg = u.p.accent
		case s.hover && w.grab == "":
			shape(alpha(u.p.accent, 18))
		}
		event.Op(gtx.Ops, &s.tag)
		if w.grab == id {
			pointer.CursorGrabbing.Add(gtx.Ops)
		} else {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		gtx.Constraints = layout.Exact(size)
		words := c.Words
		if on {
			words = w.e.d.words()
		}
		sub := unit.Sp(13)
		count := plural(words, "word")
		if small {
			count, sub = number(words), 12
		}
		var num W
		if !small {
			num = fixed_(40, func(gtx C) D { gtx.Constraints.Min.Y = 0; return u.text(strconv.Itoa(i+1), T{color: u.p.dim})(gtx) })
		}
		cs := []layout.FlexChild{}
		if num != nil {
			cs = append(cs, layout.Rigid(num))
		}
		cs = append(cs, layout.Flexed(1, func(gtx C) D {
			gtx.Constraints.Min.Y = 0
			t := T{bold: on, color: fg, lines: 1}
			if !small {
				t.size, t.serif = 17, true
			}
			return u.text(w.name(id), t)(gtx)
		}),
			layout.Rigid(pad(0, 4, 0, 10, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return u.text(count, T{size: sub, color: u.p.dim, lines: 1})(gtx)
			})),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return u.btn("w/dots/"+k, "Rename, move or delete", B{look: quiet, icon: u.dots()}, func() { u.open(w.chapterMenu(id)) })(gtx)
			}))
		left, right := unit.Dp(20), unit.Dp(10)
		if small {
			left, right = 12, 2
			gtx.Constraints = layout.Exact(size.Sub(image.Pt(0, gtx.Dp(2))))
		} else if id == w.n.Last && n > 1 {
			cs = slices.Insert(cs, len(cs)-2, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return box(u.p.tint, color.NRGBA{}, 10, pad(2, 9, 2, 9, u.text("You were here", T{size: 12, color: u.p.accent, lines: 1})))(gtx)
			}))
		}
		pad(0, right, 0, left, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, cs...)
		})(gtx)
		area.Pop()
		if w.grab != "" && (w.grabTo == i || w.grabTo == i+1 && i == n-1) {
			y := -gtx.Dp(1)
			if w.grabTo != i {
				y = h - gtx.Dp(1)
			}
			m := op.Record(gtx.Ops)
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			fill(gtx.Ops, u.p.accent, image.Pt(size.X, gtx.Dp(3)))
			t.Pop()
			op.Defer(gtx.Ops, m.Stop())
		}
		return D{Size: size}
	}
}

func (w *writer) export() {
	w.flush(false)
	bg(w.u, func() (*struct{ Path string }, error) {
		return post[*struct{ Path string }](w.u.h, "/api/w/export", obj{"w": w.n.ID})
	}, func(v *struct{ Path string }) {
		if v != nil {
			w.u.toast("Saved as " + v.Path)
		}
	})
}

func (w *writer) details() {
	u, n := w.u, *w.n
	u.put("wd/title", n.Title)
	u.put("wd/author", n.Author)
	u.put("wd/about", n.About)
	u.put("wd/goal", strconv.Itoa(n.Goal))
	done := func() {
		g, _ := strconv.Atoi(strings.TrimSpace(u.value("wd/goal")))
		a := strings.TrimSpace(u.value("wd/author"))
		if w.do("details", obj{"title": u.value("wd/title"), "author": a, "about": u.value("wd/about"), "goal": g}) {
			if a != "" {
				u.set.Author = a
				u.save()
			}
			u.shut()
		}
	}
	u.show(520, nil, func() []W {
		if w.n == nil {
			return nil
		}
		return []W{u.h2("Details"), u.labeled("Title", u.field("wd/title", F{})), u.labeled("Author name", u.field("wd/author", F{})),
			u.labeled("Status", u.seg("wd/st", writing, w.n.Status, func(v string) { w.do("details", obj{"status": v}) })),
			u.labeled("What it is about", u.field("wd/about", F{tall: 90, hint: "A few lines. The AI editor and the name ideas use this too."})),
			u.labeled("Goal: words a day (0 for none)", u.field("wd/goal", F{width: 110})),
			flow(8, u.btn("wd/ok", "Done", B{look: mainB}, done), u.btn("wd/folder", "Open its folder", B{}, func() {
				bg(u, func() (none, error) { return post[none](u.h, "/api/w/show", obj{"w": n.ID}) }, nil)
			}), u.btn("wd/no", "Cancel", B{}, u.shut))}
	})
}

/* ---------- the desk ---------- */

var writerTabs = []opt{{"people", "Characters"}, {"notes", "Notes"}, {"names", "Names"}, {"pics", "Pictures"}, {"ai", "AI editor"}}

func (w *writer) toggle(p string) {
	if w.panel == p {
		p = ""
	}
	w.openPanel(p)
}

// focusMode leaves only the page.
func (w *writer) focusMode(on bool) {
	if w.e == nil {
		return
	}
	if w.e.calm = on; on {
		w.closeFind()
		w.panel = ""
		w.e.did()
	}
	w.focus()
}

func (w *writer) calmDesk(gtx C) D {
	u := w.u
	d := w.paper(gtx)
	gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
	var bad W
	if w.bad {
		bad = u.bad("Not saved")
	}
	layout.NE.Layout(gtx, pad(10, 22, 0, 0, flow(10, bad, u.btn("w/leave", "Leave focus", B{look: quiet, small: true, key: "F9"}, func() { w.focusMode(false) }))))
	return d
}

func (w *writer) desk(gtx C) D {
	u := w.u
	if w.e != nil && w.e.calm {
		return w.calmDesk(gtx)
	}
	line := layout.Rigid(func(gtx C) D {
		s := image.Pt(1, gtx.Constraints.Max.Y)
		fill(gtx.Ops, u.p.line, s)
		return D{Size: s}
	})
	side := func(x unit.Dp, v W) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(x), gtx.Constraints.Max.Y))
			fill(gtx.Ops, u.p.bg, gtx.Constraints.Max)
			v(gtx)
			return D{Size: gtx.Constraints.Max}
		})
	}
	l := []layout.FlexChild{layout.Rigid(w.bar), layout.Rigid(u.hr()), layout.Rigid(w.tools), layout.Rigid(u.hr())}
	if w.find {
		l = append(l, layout.Rigid(w.findBar), layout.Rigid(u.hr()))
	}
	l = append(l, layout.Flexed(1, func(gtx C) D {
		var c []layout.FlexChild
		room := gtx.Constraints.Max.X
		if !u.set.NoList && (room > gtx.Dp(900) || w.panel == "" && room > gtx.Dp(600)) {
			c = append(c, side(256, w.sideList), line)
		}
		c = append(c, layout.Flexed(1, w.paper))
		if w.panel != "" && w.e != nil {
			c = append(c, line, side(372, func(gtx C) D {
				t, ws := w.panelBody()
				return pad(16, 6, 10, 20, u.scroll("w/panel/"+w.panel, 16, append([]W{ends(u.text(t, T{size: 21, bold: true, serif: true}), u.btn("wp/x", "Close", B{look: quiet, icon: u.cross()}, func() { w.toggle(w.panel) }))}, ws...)...))(gtx)
			}))
		}
		return layout.Flex{}.Layout(gtx, c...)
	}), layout.Rigid(u.hr()), layout.Rigid(w.status))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, l...)
}

func (w *writer) bar(gtx C) D {
	u := w.u
	var tabs []W
	if gtx.Constraints.Max.X < gtx.Dp(1090) {
		tabs = append(tabs, u.btn("wb/more", "More", B{look: quiet, icon: u.dots()}, func() {
			var l []entry
			for _, t := range writerTabs {
				l = append(l, entry{label: t.t, on: w.panel == t.v, do: func() { w.toggle(t.v) }})
			}
			u.open(l)
		}))
	} else {
		for _, t := range writerTabs {
			tabs = append(tabs, u.btn("wb/"+t.v, t.t, B{look: quiet, on: w.panel == t.v}, func() { w.toggle(t.v) }))
		}
	}
	rec := op.Record(gtx.Ops)
	d := pad(8, 12, 8, 12, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.btn("wb/back", "‹ Table of contents", B{look: quiet}, w.contents)),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(u.btn("wb/list", "Chapters", B{look: quiet, on: !u.set.NoList}, func() { u.set.NoList = !u.set.NoList; u.save(); w.focus() })),
			layout.Flexed(1, pad(0, 10, 0, 10, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.text(w.n.Title, T{size: 15, serif: true, color: u.p.dim, lines: 1, align: 2})(gtx)
			})),
			layout.Rigid(flow(4, append(tabs, u.btn("wb/focus", "Focus", B{look: quiet}, func() { w.focusMode(true) }), u.btn("wb/export", "Export", B{look: quiet}, w.export))...)))
	})(gtx)
	c := rec.Stop()
	fill(gtx.Ops, u.p.paper, d.Size)
	c.Add(gtx.Ops)
	return d
}

func (w *writer) focus() {
	if w.e != nil {
		w.e.focus()
	}
}

func (w *writer) tools(gtx C) D {
	u, e := w.u, w.e
	d := e.d
	b := func(name, label string, on, off bool, do func()) W {
		return u.btn("wt/"+name, label, B{look: quiet, small: true, on: on, off: off}, func() {
			if w.e != e {
				return
			}
			e.focus()
			do()
			e.did()
		})
	}
	style := func(name, label string, t T, bit uint8) W {
		c := B{look: quiet, on: d.on(bit), icon: nil}
		c.icon = func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(12)
			x := t
			x.align = 2
			if c.on {
				x.color = u.p.accent
			}
			r := u.text(label[:1], x)(gtx)
			if bit == under || bit == strike {
				y := r.Size.Y - gtx.Dp(2)
				if bit == strike {
					y = r.Size.Y / 2
				}
				o := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
				col := x.color
				if col == (color.NRGBA{}) {
					col = u.p.ink
				}
				fill(gtx.Ops, col, image.Pt(r.Size.X, max(1, gtx.Dp(1))))
				o.Pop()
			}
			return r
		}
		return u.btn("wt/"+name, label, c, func() { e.focus(); d.toggle(bit); e.blink = time.Now() })
	}
	sep := func(gtx C) D {
		t := op.Offset(image.Pt(gtx.Dp(8), 0)).Push(gtx.Ops)
		fill(gtx.Ops, u.p.line, image.Pt(max(1, gtx.Dp(1)), gtx.Dp(20)))
		t.Pop()
		return D{Size: image.Pt(gtx.Dp(17), gtx.Dp(20))}
	}
	p := d.ps[d.b.p]
	rec := op.Record(gtx.Ops)
	in := gtx
	in.Constraints.Min = image.Point{}
	r := pad(5, 12, 5, 12, flow(2, b("undo", "Undo", false, len(d.undo) == 0, e.undo), b("redo", "Redo", false, len(d.redo) == 0, e.redo), sep,
		style("b", "Bold", T{bold: true}, bold), style("i", "Italic", T{italic: true}, ital), style("u", "Underline", T{}, under), style("s", "Strikethrough", T{}, strike), sep,
		b("h", "Heading", p.tag == "h2", false, func() { d.block("h2") }), b("q", "Quote", p.tag == "blockquote", false, func() { d.block("blockquote") }), b("c", "Center", p.center, p.tag != "p", d.centered),
		b("hr", "Scene break", false, false, func() { d.after(&wpara{tag: "hr"}) }), sep,
		b("fn", "Footnote", false, p.solid(), func() { w.footnote(-1, 0) }), b("pic", "Picture", false, false, func() { w.openPanel("pics") }), sep,
		b("find", "Find", w.find, false, w.openFind), b("look", "Aa", false, false, w.lookBox),
		u.btn("wt/more", "More tools", B{look: quiet, icon: u.dots()}, func() {
			u.open([]entry{{label: "Earlier versions…", do: w.versions}, {label: "Copy chapter", do: w.copyChapter}})
		})))(in)
	c := rec.Stop()
	defer clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, r.Size.Y)}.Push(gtx.Ops).Pop()
	fill(gtx.Ops, u.p.paper, image.Pt(gtx.Constraints.Max.X, r.Size.Y))
	defer op.Offset(image.Pt((gtx.Constraints.Max.X-r.Size.X)/2, 0)).Push(gtx.Ops).Pop()
	c.Add(gtx.Ops)
	return D{Size: image.Pt(gtx.Constraints.Max.X, r.Size.Y)}
}

func (w *writer) sideList(gtx C) D {
	u := w.u
	l := live(w.n)
	ws := []W{pad(18, 10, 10, 20, u.text(plural(len(l), "chapter"), T{size: 13, bold: true, color: u.p.dim}))}
	for i, c := range l {
		ws = append(ws, pad(0, 10, 0, 8, w.row(c, i, len(l), true)))
	}
	ws = append(ws, pad(12, 12, 0, 18, flow(8, u.btn("w/addch", "New chapter", B{small: true}, func() { w.add("") }))))
	return u.scroll("w/list", 0, append(ws, w.deleted()...)...)(gtx)
}

func (w *writer) paper(gtx C) D {
	u, e := w.u, w.e
	if e == nil {
		return D{Size: gtx.Constraints.Max}
	}
	// A sheet lies on the desk when there is room for one.
	room, side, edge := gtx.Constraints.Max.X, gtx.Dp(60), gtx.Dp(16)
	width := gtx.Dp(unit.Dp(u.set.WWidth * 16))
	switch {
	case room < gtx.Dp(480):
		side, width = 0, min(width, room-2*gtx.Dp(38))
	case room < width+2*(side+edge):
		side = max(gtx.Dp(36), (room-width)/2-edge)
		width = min(width, room-2*(side+edge))
	}
	width = max(gtx.Dp(120), width)
	set := u.textSet(float32(gtx.Sp(unit.Sp(u.set.WSize))), width, u.p.ink, u.p.accent)
	set.Cut, set.Edit = u.p.err, true
	if e.calm {
		side = 0
	}
	w.mark()
	if e.names = nil; !u.set.NoSpell {
		e.names = w.names()
	}
	return e.layout(gtx, set, side, w.titleField, w.footnotes)
}

func (w *writer) titleField(gtx C, left, width int) int {
	u := w.u
	y := gtx.Dp(sheetTop + 46)
	defer op.Offset(image.Pt(left, y)).Push(gtx.Ops).Pop()
	ed := at(u.eds, "w/title")
	ed.SingleLine, ed.Submit = true, true
	if u.focus == "w/title" {
		gtx.Execute(key.FocusCmd{Tag: ed})
		ed.SetCaret(ed.Len(), 0)
		u.focus = ""
		w.e.want = false
	}
	if _, ok := gtx.Event(key.Filter{Focus: ed, Name: key.NameDownArrow}); ok {
		w.e.focus()
	}
	id := w.ch
	for {
		ev, ok := ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case changeEvent:
			t := ed.Text()
			w.pan.titleRev++
			my := w.pan.titleRev
			time.AfterFunc(300*time.Millisecond, func() {
				u.post(func() {
					if my == w.pan.titleRev && w.n != nil {
						w.do("chapter", obj{"c": id, "title": t})
					}
				})
			})
		case submitEvent:
			w.e.d.set(pos{}, pos{})
			w.e.focus()
		}
	}
	u.typing = u.typing || gtx.Focused(ed)
	hint := ""
	for i, c := range live(w.n) {
		if c.ID == id {
			hint = "Chapter " + strconv.Itoa(i+1)
		}
	}
	th := *u.th
	th.Shaper = u.fo.sh // it knows the font of the novel
	s := material.Editor(&th, ed, hint)
	s.Font = u.textSet(0, 0, u.p.ink, u.p.ink).font(look{Bold: true})
	s.TextSize = unit.Sp(u.set.WSize * 1.6)
	s.Color, s.HintColor, s.SelectionColor = u.p.ink, alpha(u.p.dim, 150), alpha(u.p.accent, 90)
	gtx.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, gtx.Dp(200))}
	pointer.CursorText.Add(gtx.Ops)
	return y + s.Layout(gtx).Size.Y + gtx.Dp(24)
}

func (w *writer) footnotes(gtx C, left, width int) int {
	u := w.u
	y, k := gtx.Dp(10), 0
	gtx.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, 1<<20)}
	for p, x := range w.e.d.ps {
		for i, c := range x.t {
			if c.note == "" {
				continue
			}
			if k++; k == 1 {
				t := op.Offset(image.Pt(left, y)).Push(gtx.Ops)
				fill(gtx.Ops, u.p.line, image.Pt(width/3, 1))
				t.Pop()
				y += gtx.Dp(12)
			}
			t := op.Offset(image.Pt(left, y)).Push(gtx.Ops)
			y += u.card("w/fn/"+strconv.Itoa(k), func() { w.footnote(p, i) }, u.text(strconv.Itoa(k)+".  "+c.note, T{size: 13, color: u.p.dim}))(gtx).Size.Y
			t.Pop()
		}
	}
	return y
}

func (w *writer) status(gtx C) D {
	u := w.u
	n := w.n
	now, all := w.e.d.words(), n.Words()
	for _, c := range n.Chapters {
		if c.ID == w.ch && !c.Deleted {
			all += now - c.Words
		}
	}
	start := n.Words()
	if n.Day.Date == time.Now().Format(time.DateOnly) {
		start = n.Day.Start
	}
	today := max(0, all-start)
	saved := "Saved"
	if w.bad {
		saved = "Not saved"
	} else if w.waiting() || w.rev != w.e.d.rev {
		saved = "Saving…"
	}
	dim := T{size: 13, color: u.p.dim, lines: 1}
	goal := u.text(number(today)+" today", dim)
	if n.Goal > 0 {
		goal = flow(8, fixed_(80, u.progress(float32(today)/float32(n.Goal), 4)), u.text(fmt.Sprintf("%s of %s today", number(today), number(n.Goal)), dim))
	}
	fill(gtx.Ops, u.p.paper, image.Pt(gtx.Constraints.Max.X, gtx.Dp(38)))
	return pad(6, 14, 6, 16, ends(u.text(saved, dim), pad(0, 10, 0, 0, u.text(plural(now, "word")+" in this chapter", dim)), pad(0, 10, 0, 0, u.text(plural(all, "word")+" in the novel", dim)), pad(0, 6, 0, 0, goal), u.btn("w/details", "Details", B{look: quiet, small: true}, w.details)))(gtx)
}

/* ---------- tools ---------- */

func (w *writer) editMenu() []entry {
	e := w.e
	l := []entry{}
	if e.d.has() {
		l = append(l, entry{label: "Cut", key: "Ctrl+X", do: func() { e.focus(); e.copy(true) }}, entry{label: "Copy", key: "Ctrl+C", do: func() { e.focus(); e.copy(false) }})
	}
	l = append(l, entry{label: "Paste", key: "Ctrl+V", do: func() { e.focus(); e.paste = true }})
	if e.d.has() {
		name := strings.TrimSpace(plainOf(e.d.copied()))
		l = append(l, entry{}, entry{label: "AI editor for this part", do: func() { w.pickPart(); w.openPanel("ai") }})
		if len([]rune(name)) <= 60 && !strings.Contains(name, "\n") && name != "" {
			l = append(l, entry{label: "Character: " + short(name, 24), do: func() { w.person(name) }})
		}
	}
	return append(l, entry{}, entry{label: "Footnote…", key: "Ctrl+Shift+N", do: func() { w.footnote(-1, 0) }}, entry{label: "Scene break", do: func() { e.focus(); e.d.after(&wpara{tag: "hr"}); e.did() }})
}

// footnote writes a new note at the caret, or changes the one at a place.
func (w *writer) footnote(p, i int) {
	u, e := w.u, w.e
	fresh := p < 0
	at := e.d.b
	if fresh && e.d.ps[at.p].solid() {
		return
	}
	old := ""
	if !fresh {
		old = e.d.ps[p].t[i].note
	}
	u.put("w/note", old)
	u.focus = "w/note"
	put := func(c []ch) {
		u.shut()
		if w.e != e {
			return
		}
		e.d.begin("")
		x := e.d.ps[at.p]
		a, b := at.i, at.i
		if !fresh {
			x, a, b = e.d.ps[p], i, i+1
			at.p = p
		}
		e.d.splice(at.p, at.p+1, x.like(join(x.t[:a], c, x.t[b:])))
		e.d.a = e.d.fix(pos{at.p, a + len(c)})
		e.d.b = e.d.a
		e.focus()
		e.did()
	}
	save := func() {
		t := strings.Join(strings.Fields(u.value("w/note")), " ")
		if t == "" {
			return
		}
		st := e.d.now()
		if !fresh {
			st = e.d.ps[p].t[i].s
		}
		put([]ch{{r: noteRune, s: st, note: t}})
	}
	u.show(480, nil, func() []W {
		title, rm := "New footnote", W(nil)
		if !fresh {
			title, rm = "Footnote", u.btn("wf/rm", "Delete", B{look: danger}, func() { put(nil) })
		}
		return []W{u.h2(title), u.field("w/note", F{tall: 110}), flow(8, u.btn("wf/ok", "Save", B{look: mainB}, save), rm, u.btn("wf/no", "Cancel", B{}, func() { u.shut(); w.focus() }))}
	})
}

func (w *writer) copyChapter() {
	var notes []string
	var out []string
	for _, p := range w.e.d.ps {
		switch p.tag {
		case "figure":
			continue
		case "hr":
			out = append(out, "* * *")
			continue
		}
		var s strings.Builder
		for _, c := range p.t {
			if c.note != "" {
				notes = append(notes, c.note)
				fmt.Fprintf(&s, "[%d]", len(notes))
			} else {
				s.WriteRune(c.r)
			}
		}
		if t := strings.TrimSpace(s.String()); t != "" {
			out = append(out, t)
		}
	}
	for i, n := range notes {
		out = append(out, fmt.Sprintf("[%d] %s", i+1, n))
	}
	w.u.ai.copied = strings.Join(out, "\n\n")
	w.u.toast("Chapter copied. Paste it wherever you publish.")
}

func (w *writer) lookBox() {
	u := w.u
	u.show(440, u.shut, func() []W {
		var fs []opt
		for _, k := range shadeNames {
			fs = append(fs, opt(k))
		}
		return []W{u.h2("Page look"), u.labeled("Theme", u.seg("wl/theme", fs, u.set.Theme, u.setShade)), u.labeled("Color", u.colorBtns()),
			u.labeled(fmt.Sprintf("Text size: %.0f", u.set.WSize), u.slide("wl/size", u.set.WSize, 14, 30, 1, func(v float32) { u.set.WSize = v; u.save() })),
			u.labeled("Page width", u.slide("wl/width", u.set.WWidth, 26, 60, 1, func(v float32) { u.set.WWidth = v; u.save() })),
			u.check("wl/quotes", "Turn \"straight\" quotes into curly ones, and -- into a dash", !u.set.Plain, func(v bool) { u.set.Plain = !v; u.save() }),
			u.check("wl/spell", "Underline words that may be misspelled", !u.set.NoSpell, func(v bool) { u.set.NoSpell = !v; u.save() }),
			flow(8, u.btn("wl/ok", "Done", B{look: mainB}, func() { u.shut(); w.focus() }))}
	})
}

func (w *writer) versions() {
	u := w.u
	w.flush(false)
	id := w.ch
	l, err := get[[]write.Version](u.h, "/api/w/versions?w="+w.n.ID+"&c="+id)
	if err != nil {
		u.fail(err)
		return
	}
	cur, html := "", ""
	var ps []*wpara
	show := func(v string) {
		x, err := get[struct{ HTML string }](u.h, "/api/w/version?w="+w.n.ID+"&c="+id+"&id="+v)
		if err != nil {
			u.fail(err)
			return
		}
		cur, html, ps = v, x.HTML, parseDoc(x.HTML)
		delete(u.lists, "w/old")
	}
	if len(l) > 0 {
		show(l[0].ID)
	}
	u.show(820, nil, func() []W {
		if len(l) == 0 {
			return []W{u.h2("Earlier versions of this chapter"), u.note("None yet. While you write, the app keeps an older version every ten minutes, and always before AI changes are accepted."), flow(8, u.btn("wv/no", "Close", B{look: mainB}, u.shut))}
		}
		var times, text []W
		for _, v := range l {
			times = append(times, u.btn("wv/"+v.ID, time.UnixMilli(v.At).Format("2 Jan, 15:04")+",  "+plural(v.Words, "word"), B{look: rowB, on: v.ID == cur}, func() { show(v.ID) }))
		}
		for _, p := range ps {
			t := p.plain()
			if p.tag == "hr" {
				t = "* * *"
			} else if p.tag == "figure" {
				t = "[Picture]"
			}
			text = append(text, u.text(t, T{size: 15, bold: p.tag == "h2"}))
		}
		return []W{u.h2("Earlier versions of this chapter"), func(gtx C) D {
			h := min(gtx.Dp(420), u.size.Y-gtx.Dp(220))
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, max(h, gtx.Dp(120))))
			return layout.Flex{}.Layout(gtx, layout.Rigid(fixed_(230, u.scroll("w/oldlist", 0, times...))), layout.Rigid(layout.Spacer{Width: 16}.Layout), layout.Flexed(1, u.scroll("w/old", 10, text...)))
		}, flow(8, u.btn("wv/ok", "Bring this one back", B{look: mainB}, func() {
			u.shut()
			if w.ch != id || !w.flush(true) {
				return
			}
			// As one change, so Undo works too.
			d := w.e.d
			d.begin("")
			d.ps = parseDoc(html)
			d.a, d.b = pos{}, pos{}
			w.e.did()
			w.flush(true)
			w.focus()
			u.toast("Brought back. The text you had until now is under Earlier versions too.")
		}), u.btn("wv/no", "Close", B{}, u.shut))}
	})
}

/* ---------- find ---------- */

func (w *writer) openFind() {
	if w.e == nil {
		return
	}
	w.e.calm = false
	if s := plainOf(w.e.d.copied()); w.e.d.has() && len(s) < 60 && !strings.Contains(s, "\n") {
		w.u.put("w/find", s)
	}
	w.find = true
	w.u.focus = "w/find"
	w.e.want = false
	w.e.findAt = 0
	w.pan.elsewhere = nil
	w.look(0, true)
}

func (w *writer) closeFind() {
	w.find = false
	w.e.finds = nil
	w.e.focus()
}

// look finds the words again and goes on by d places.
func (w *writer) look(d int, move bool) {
	e := w.e
	e.finds = e.d.find(w.u.value("w/find"))
	n := len(e.finds)
	if n == 0 {
		e.findAt = 0
		return
	}
	e.findAt = ((e.findAt+d)%n + n) % n
	if move {
		f := e.finds[e.findAt]
		e.d.set(pos{f.p, f.a}, pos{f.p, f.b})
		e.show, e.goal = 4, -1
	}
}

func (w *writer) searchOthers() {
	q := strings.TrimSpace(w.u.value("w/find"))
	w.pan.findRev++
	my, id := w.pan.findRev, w.n.ID
	if q == "" {
		w.pan.elsewhere = nil
		return
	}
	time.AfterFunc(300*time.Millisecond, func() {
		w.u.post(func() {
			if my != w.pan.findRev || w.n == nil || w.n.ID != id {
				return
			}
			w.flush(false)
			bg(w.u, func() ([]write.Hit, error) {
				return get[[]write.Hit](w.u.h, "/api/w/find?"+query("w", id, "q", strings.ReplaceAll(q, ",", " ")))
			}, func(l []write.Hit) {
				if my == w.pan.findRev {
					w.pan.elsewhere = slices.DeleteFunc(l, func(h write.Hit) bool { return h.Ch == w.ch })
				}
			})
		})
	})
}

func (w *writer) findBar(gtx C) D {
	u, e := w.u, w.e
	w.look(0, false)
	info := ""
	if u.value("w/find") != "" {
		info = "Not in this chapter"
		if n := len(e.finds); n > 0 {
			info = fmt.Sprintf("%d of %d", e.findAt+1, n)
		}
	}
	next := func(d int) func() { return func() { w.look(d, true) } }
	row := []W{fixed_(190, u.field("w/find", F{hint: "Find in this chapter", enter: next(1), change: func(string) { e.findAt = 0; w.look(0, true); w.searchOthers() }})),
		u.btn("wq/prev", "Previous", B{small: true}, next(-1)), u.btn("wq/next", "Next", B{small: true}, next(1)), fixed_(110, u.note(info)),
		fixed_(190, u.field("w/with", F{hint: "Replace with"})),
		u.btn("wq/one", "Replace", B{small: true, off: len(e.finds) == 0}, func() {
			if len(e.finds) > 0 {
				e.d.swap(e.finds[e.findAt:e.findAt+1], u.value("w/with"))
				w.look(0, true)
			}
		}), u.btn("wq/all", "Replace all", B{small: true, off: len(e.finds) == 0}, func() {
			n := len(e.finds)
			e.d.swap(e.finds, u.value("w/with"))
			w.look(0, false)
			u.toast("Replaced " + plural(n, "place") + " in this chapter. Undo brings them back.")
		}), u.btn("wq/x", "Close", B{look: quiet, icon: u.cross()}, w.closeFind)}
	for i, h := range w.pan.elsewhere {
		if i == 4 {
			break
		}
		row = append(row, u.btn("wq/ch/"+h.Ch, fmt.Sprintf("%s (%d)", short(w.name(h.Ch), 26), h.N), B{look: linkB}, func() {
			q := u.value("w/find")
			w.chapter(h.Ch)
			u.put("w/find", q)
			w.openFind()
			w.searchOthers()
		}))
	}
	m := op.Record(gtx.Ops)
	d := pad(9, 14, 9, 14, flow(8, row...))(gtx)
	c := m.Stop()
	d.Size.X = gtx.Constraints.Max.X
	fill(gtx.Ops, u.p.bg, d.Size)
	c.Add(gtx.Ops)
	return d
}

func readPicture() ([]byte, error) {
	p, err := pickPicture()
	if err != nil || p == "" {
		return nil, err
	}
	if i, err := os.Stat(p); err == nil && i.Size() > 60<<20 {
		return nil, fmt.Errorf("this picture is too large")
	}
	return os.ReadFile(p)
}
