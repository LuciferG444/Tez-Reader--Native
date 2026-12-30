package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"math"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"tezreader/store"
)

type view struct{ kind, v string }

type library struct {
	books []store.Entry
	web   map[string]*webView // of the novels that came from a link
	cols  []string
	view  view
	ready bool
}

var statuses = []opt{{"reading", "Reading"}, {"plan", "Not started"}, {"finished", "Finished"}, {"hold", "On hold"}, {"dropped", "Dropped"}}

func statusOf(b store.Entry) string {
	switch {
	case b.Status != "":
		return b.Status
	case b.Progress.Frac >= 0.995:
		return "finished"
	case b.Progress.Frac > 0 || b.Progress.Ch > 0:
		return "reading"
	}
	return "plan"
}

func percent(b store.Entry) int {
	if b.Progress.Frac >= 0.995 {
		return 100
	}
	return int(b.Progress.Frac * 100)
}

func (l *library) in(b store.Entry, v view) bool {
	switch v.kind {
	case "status":
		return statusOf(b) == v.v
	case "col":
		return slices.Contains(b.Collections, v.v)
	}
	return true
}

var sorts = []opt{{"opened", "Last opened"}, {"title", "Title"}, {"author", "Author"}, {"progress", "Progress"}, {"rating", "Rating"}}

func (l *library) sorted(by string) []store.Entry {
	out := slices.Clone(l.books)
	low := strings.ToLower
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch by {
		case "title":
			return low(a.Title) < low(b.Title)
		case "author":
			return a.Author != "" && (b.Author == "" || low(a.Author) < low(b.Author))
		case "progress":
			return a.Progress.Frac > b.Progress.Frac
		case "rating":
			return a.Rating > b.Rating
		}
		return a.Opened > b.Opened
	})
	return out
}

func (l *library) find(id string) *store.Entry {
	for i := range l.books {
		if l.books[i].ID == id {
			return &l.books[i]
		}
	}
	return nil
}

type shelf struct {
	books []store.Entry
	web   map[string]*webView
	cols  []string
}

func (u *ui) refresh() {
	bg(u, func() (s shelf, err error) {
		type row struct {
			store.Entry
			Web *webView
		}
		var rows []row
		if rows, err = get[[]row](u.h, "/api/library"); err == nil {
			s.web = map[string]*webView{}
			for _, r := range rows {
				if s.books = append(s.books, r.Entry); r.Web != nil {
					s.web[r.ID] = r.Web
				}
			}
			s.cols, err = get[[]string](u.h, "/api/collections")
		}
		return
	}, func(s shelf) {
		u.lib.books, u.lib.web, u.lib.cols, u.lib.ready = s.books, s.web, s.cols, true
		if u.lib.view.kind == "col" && !slices.Contains(s.cols, u.lib.view.v) {
			u.lib.view = view{"all", ""}
		}
		if u.nv != nil {
			if b := u.lib.find(u.nv.v.Book.ID); b != nil {
				u.nv.v.Book, u.nv.v.Web = b, s.web[b.ID]
			}
		}
	})
}

func (u *ui) home() {
	if u.r != nil {
		u.nar.stop()
		u.r.flush()
		u.r = nil
	}
	u.nv = nil
	u.leaveWriter()
	u.title("")
	u.refresh()
}

func plural(n int, w string) string {
	if n != 1 {
		w += "s"
	}
	return number(n) + " " + w
}

func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

/* ---------- opening ---------- */

type opened struct {
	Book   *store.Entry `json:"book"`
	TOC    []tocEntry   `json:"toc"`
	Raw    []tocEntry   `json:"raw"`
	Edited []int        `json:"edited"`
	Marks  []store.Mark `json:"marks"`
	Scan   bool         `json:"scan"`
	Fixes  int          `json:"fixes"`
	Choose []string     `json:"choose"`
	Path   string       `json:"path"`
	Web    *webView     `json:"web"`
	Shift  int          `json:"shift"` // see place
	Bold   string       `json:"bold"`  // off, keep, or nothing for automatic
	Gap    string       `json:"gap"`   // which chapters seem to be missing

	Summary    string `json:"summary"`
	OwnSummary bool   `json:"ownSummary"`
	NoToc      bool   `json:"noToc"`
}

type tocEntry struct {
	Title string `json:"title"`
	Ch    int    `json:"ch"`
	Block int    `json:"block"`
	Level int    `json:"level"`
	Frag  string `json:"frag"`
}

// opening runs work that may read a long PDF, and shows how far it is.
func (u *ui) opening(work func() (*opened, error)) {
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				o, err := get[struct{ Done, Total int64 }](u.h, "/api/opening")
				if err == nil && (o.Total < 0 || o.Done < o.Total) {
					u.post(func() {
						select {
						case <-stop:
						default:
							u.busy = "Starting the PDF reader. This takes longest the first time."
							if o.Total > 0 {
								u.busy = fmt.Sprintf("Reading the PDF: page %d of %d", o.Done, o.Total)
							}
						}
					})
				}
			}
		}
	}()
	bge(u, work, func(v *opened, err error) {
		close(stop)
		u.busy = ""
		if err != nil {
			u.fail(err)
			return
		}
		if v == nil {
			return // nothing was chosen
		}
		if len(v.Choose) > 0 {
			u.choose(v)
			return
		}
		u.novel(v, false)
	})
}

func (u *ui) pickBook() {
	u.opening(func() (*opened, error) { return post[*opened](u.h, "/api/pick", nil) })
}
func (u *ui) openBook(q obj) {
	u.shut()
	if u.r != nil {
		u.r.flush()
	}
	u.opening(func() (*opened, error) { return post[*opened](u.h, "/api/open", q) })
}

func (u *ui) choose(v *opened) {
	u.put("choose", "")
	adding := ""
	all := func() {
		adding = "Adding…"
		bge(u, func() (int, error) {
			bad := 0
			for i, n := range v.Choose {
				u.post(func() { adding = fmt.Sprintf("Adding %d of %d", i+1, len(v.Choose)) })
				if _, err := post[*opened](u.h, "/api/open", obj{"path": v.Path + "|" + n}); err != nil {
					bad++
				}
			}
			return bad, nil
		}, func(bad int, _ error) {
			u.shut()
			u.home()
			s := "Added " + plural(len(v.Choose)-bad, "novel") + "."
			if bad > 0 {
				s += fmt.Sprintf(" %d could not be read.", bad)
			}
			u.toast(s)
		})
	}
	u.show(520, nil, func() []W {
		l := []W{u.h2(plural(len(v.Choose), "novel") + " in this ZIP"), u.field("choose", F{hint: "Find a novel"})}
		if adding != "" {
			l = append(l, u.note(adding))
		} else {
			l = append(l, flow(8, u.btn("choose/all", "Add all", B{look: mainB}, all), u.btn("choose/no", "Cancel", B{}, u.shut)))
		}
		q := strings.ToLower(u.value("choose"))
		var rows []W
		for _, n := range v.Choose {
			if t := path.Base(n); strings.Contains(strings.ToLower(t), q) {
				rows = append(rows, u.btn("choose/"+n, strings.TrimSuffix(strings.TrimSuffix(t, ".epub"), ".pdf"), B{look: rowB}, func() { u.openBook(obj{"path": v.Path + "|" + n}) }))
			}
		}
		return append(l, stack(0, rows...))
	})
}

/* ---------- the shelf ---------- */

func (u *ui) libraryScreen(gtx C) {
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.menuBar()), layout.Rigid(u.hr()),
		layout.Flexed(1, func(gtx C) D {
			var l []layout.FlexChild
			if gtx.Constraints.Max.X > gtx.Dp(620) {
				l = append(l, layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(216), gtx.Constraints.Max.Y))
					fill(gtx.Ops, u.p.paper, gtx.Constraints.Max)
					return u.views()(gtx)
				}), layout.Rigid(func(gtx C) D {
					s := image.Pt(1, gtx.Constraints.Max.Y)
					fill(gtx.Ops, u.p.line, s)
					return D{Size: s}
				}))
			}
			return layout.Flex{}.Layout(gtx, append(l, layout.Flexed(1, u.shelfView()))...)
		}))
	u.statusBars(gtx)
}

func (u *ui) views() W {
	row := func(v view, t string) W {
		n := 0
		for _, b := range u.lib.books {
			if u.lib.in(b, v) {
				n++
			}
		}
		c := B{look: rowB, on: v == u.lib.view}
		if n > 0 {
			c.key = number(n)
		}
		return u.btn("view/"+v.kind+v.v, t, c, func() { u.lib.view = v; delete(u.lists, "shelf") })
	}
	l := []W{pad(14, 13, 8, 13, u.text("Tez Reader", T{size: 17, bold: true})), row(view{"all", ""}, "All novels"), pad(10, 0, 4, 0, u.hr())}
	for _, s := range statuses {
		l = append(l, row(view{"status", s.v}, s.t))
	}
	l = append(l, pad(16, 13, 4, 13, u.text("Collections", T{size: 12, bold: true, color: u.p.dim})))
	for _, c := range u.lib.cols {
		l = append(l, row(view{"col", c}, c))
	}
	l = append(l, u.btn("newcol", "New collection…", B{look: rowB}, func() { u.nameCollection("", nil) }), pad(16, 0, 4, 0, u.hr()))
	for _, x := range []struct{ t, p string }{{"Names…", "names"}, {"Voices…", "voice"}, {"Font and colors…", "look"}} {
		l = append(l, u.btn("side/"+x.p, x.t, B{look: rowB}, func() { u.panelOr(x.p) }))
	}
	l = append(l, u.btn("side/ai", "AI tools…", B{look: rowB}, u.toolsBox), u.btn("folder", "Library folder…", B{look: rowB}, u.folderBox))
	return u.scroll("views", 0, l...)
}

// writerBtn opens Be a Writer. Its color always differs from the app's own.
func (u *ui) writerBtn() W {
	c := "blue"
	if u.set.Color == c {
		c = "red"
	}
	p := paletteOf(u.set.Theme, c)
	return u.btn("writer", "Be a Writer", B{look: mainB, hue: &p}, u.openWriter)
}

func (u *ui) shelfView() W {
	return func(gtx C) D {
		if u.lib.ready && len(u.lib.books) == 0 {
			gtx.Constraints.Min = gtx.Constraints.Max
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return wide(430, stack(14, u.h2("Open your first novel"), u.text("Choose an EPUB, PDF or ZIP file, or drop one anywhere in this window. Your original file is never changed.", T{}), flow(8, u.btn("first", "Open book", B{look: mainB}, u.pickBook), u.btn("link", "Novel from a link", B{}, func() { u.linkBox("") })),
					pad(16, 0, 0, 0, u.hr()), u.text("Or write a novel of your own.", T{}), flow(8, u.writerBtn())))(gtx)
			})
		}
		q := strings.ToLower(strings.TrimSpace(u.value("shelf/q")))
		var list []store.Entry
		for _, b := range u.lib.sorted(u.set.Sort) {
			if u.lib.in(b, u.lib.view) && (q == "" || strings.Contains(strings.ToLower(b.Title+" "+b.Author), q)) {
				list = append(list, b)
			}
		}
		col := ""
		if u.lib.view.kind == "col" {
			col = u.lib.view.v
		}
		tools := []W{u.btn("open", "Open book", B{look: mainB}, u.pickBook), u.btn("link", "From a link", B{}, func() { u.linkBox("") }), u.field("shelf/q", F{hint: "Find a novel or author", width: 230}),
			fixed_(150, u.pick("sort", sorts, or(u.set.Sort, "opened"), func(v string) { u.set.Sort = v; u.save() }))}
		if col != "" {
			tools = append(tools, u.btn("col/add", "Add novels", B{}, func() { u.pickNovels(col) }), u.btn("col/name", "Rename", B{}, func() { u.nameCollection(col, nil) }), u.btn("col/del", "Delete", B{}, func() {
				u.confirm(`Delete "`+col+`"?`, "The novels in it stay in your library.", "Delete", func() {
					bg(u, func() (none, error) {
						return post[none](u.h, "/api/collections", obj{"old": col, "name": ""})
					}, func(none) { u.refresh() })
				})
			}))
		}
		return layout.Inset{Top: 14, Left: 20, Right: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(pad(0, 14, 0, 0, func(gtx C) D {
				return layout.Flex{}.Layout(gtx, layout.Flexed(1, flow(8, tools...)), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Rigid(u.writerBtn()))
			})), layout.Rigid(layout.Spacer{Height: 14}.Layout), layout.Flexed(1, func(gtx C) D {
				if len(list) == 0 {
					s := "No novels here yet."
					switch {
					case !u.lib.ready:
						s = ""
					case q != "":
						s = "No novel here matches your search."
					case col != "":
						s = "This collection is empty. Use Add novels to fill it."
					}
					return u.note(s)(gtx)
				}
				l := at(u.lists, "shelf")
				l.Axis = layout.Vertical
				room := gtx.Constraints.Max.X - gtx.Dp(14)
				n := max(1, (room+gtx.Dp(20))/gtx.Dp(168))
				cell := (room - (n-1)*gtx.Dp(20)) / n
				return u.list(l).Layout(gtx, (len(list)+n-1)/n, func(gtx C, i int) D {
					var ch []layout.FlexChild
					for k := range n {
						ch = append(ch, layout.Rigid(func(gtx C) D {
							gtx.Constraints = layout.Constraints{Min: image.Pt(cell, 0), Max: image.Pt(cell, 1<<20)}
							if i*n+k >= len(list) {
								return D{Size: image.Pt(cell, 0)}
							}
							return u.bookCell(list[i*n+k])(gtx)
						}))
						if k < n-1 {
							ch = append(ch, layout.Rigid(layout.Spacer{Width: 20}.Layout))
						}
					}
					return layout.Inset{Bottom: 22}.Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, ch...) })
				})
			}))
		})
	}
}

func or[V comparable](a, b V) V {
	var z V
	if a == z {
		return b
	}
	return a
}

func (u *ui) bookCell(b store.Entry) W {
	return func(gtx C) D {
		st, p := statusOf(b), percent(b)
		where := fmt.Sprintf("Chapter %s of %s, %d%%", number(b.Progress.Ch+1), number(b.Chapters), p)
		if b.Chapters == 1 { // one file, with any number of chapters in it
			where = fmt.Sprintf("%d%% read", p)
		}
		if st == "plan" && p == 0 {
			where = plural(b.Chapters, "chapter")
		}
		name := ""
		for _, s := range statuses {
			if s.v == st {
				name = s.t
			}
		}
		if s := u.webNew(b); s != "" {
			name = s
		}
		c := at(u.clicks, "book/"+b.ID)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			u.openBook(obj{"id": b.ID})
		}
		meta := []W{u.text(name, T{size: 12, color: u.p.accent, bold: true})}
		if b.Rating > 0 {
			meta = append(meta, u.stars("", b.Rating, nil))
		}
		return u.second("book2/"+b.ID, func() { u.open(u.bookMenu(b)) }, stack(6, func(gtx C) D {
			return c.Layout(gtx, func(gtx C) D {
				pointer.CursorPointer.Add(gtx.Ops)
				var by W
				if b.Author != "" {
					by = u.text(b.Author, T{size: 12, color: u.p.dim, lines: 1})
				}
				return stack(4, u.cover(b, c.Hovered()), u.text(b.Title, T{size: 14, bold: true, lines: 2}), by, u.progress(float32(p)/100, 3), u.text(where, T{size: 12, color: u.p.dim, lines: 1}))(gtx)
			})
		}, ends(flow(8, meta...), u.btn("dots/"+b.ID, "Options", B{look: quiet, icon: u.dots()}, func() { u.open(u.bookMenu(b)) }))))(gtx)
	}
}

func (u *ui) bookMenu(b store.Entry) []entry {
	return append([]entry{{label: "Open", do: func() { u.openBook(obj{"id": b.ID}) }}, {}}, u.novelItems(b.ID)...)
}

func (u *ui) remove(b store.Entry) {
	u.confirm("Remove this novel?", b.Title+" leaves the library list. Your edits and notes stay in its folder, and come back if you open the book again.", "Remove", func() {
		bg(u, func() (none, error) { return post[none](u.h, "/api/remove", obj{"b": b.ID}) }, func(none) {
			if u.r != nil && u.r.book.ID == b.ID {
				u.r.pend = nil
			}
			u.home()
			u.toast("Removed from the library.")
		})
	})
}

func (u *ui) showFolder(id string) {
	bg(u, func() (none, error) { return post[none](u.h, "/api/folder/show", obj{"b": id}) }, nil)
}

func (u *ui) export(id string) {
	bg(u, func() (*struct{ Path string }, error) {
		return post[*struct{ Path string }](u.h, "/api/export", obj{"b": id})
	}, func(v *struct{ Path string }) {
		if v != nil {
			u.toast("Saved to " + v.Path)
		}
	})
}

// cover draws a book's picture, cut to one shape, or its title.
func (u *ui) cover(b store.Entry, over bool) W {
	return func(gtx C) D {
		w := gtx.Constraints.Max.X
		s := image.Pt(w, w*3/2)
		r := gtx.Dp(5)
		defer clip.UniformRRect(image.Rectangle{Max: s}, r).Push(gtx.Ops).Pop()
		var p *picture
		if b.Cover {
			p = u.pic.get("/cover/" + b.ID)
		}
		if p != nil && p.ready {
			drawFit(gtx, p, s, true)
		} else {
			fill(gtx.Ops, u.p.tint, s)
			if !b.Cover || p.failed {
				gtx.Constraints = layout.Exact(s)
				layout.Center.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return pad(10, 10, 10, 10, u.text(b.Title, T{size: 15, bold: true, color: u.p.accent, lines: 6, align: 2}))(gtx)
				})
			}
		}
		if over {
			fill(gtx.Ops, alpha(u.p.accent, 40), s)
		}
		return D{Size: s}
	}
}

/* ---------- pictures ---------- */

type picture struct {
	op     paint.ImageOp
	size   image.Point
	ready  bool
	failed bool
	used   int
}

type pictures struct {
	u    *ui
	all  map[string]*picture
	tick int
}

const maxSide = 1800

// get returns a picture, loading it beside the window when it is new.
func (ps *pictures) get(src string) *picture {
	ps.tick++
	if ps.all == nil {
		ps.all = map[string]*picture{}
	}
	if p := ps.all[src]; p != nil {
		p.used = ps.tick
		return p
	}
	if len(ps.all) > 400 { // the ones not seen for longest go
		for k, p := range ps.all {
			if p.used < ps.tick-3000 {
				delete(ps.all, k)
			}
		}
	}
	p := &picture{used: ps.tick}
	ps.all[src] = p
	bge(ps.u, func() (image.Image, error) {
		slots <- struct{}{}
		defer func() { <-slots }()
		var b []byte
		var err error
		if name := strings.TrimPrefix(src, "/"); strings.HasPrefix(name, "help/") {
			b, err = helpFiles.ReadFile(name)
		} else {
			b, err = ask(context.Background(), ps.u.h, "GET", (&url.URL{Path: src}).EscapedPath(), nil)
		}
		if err != nil {
			return nil, err
		}
		return decode(b)
	}, func(m image.Image, err error) {
		if err != nil {
			p.failed = true
			return
		}
		p.op, p.size, p.ready = paint.NewImageOp(m), m.Bounds().Size(), true
	})
	return p
}

var slots = make(chan struct{}, 3)

func decode(b []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 80_000_000 {
		return nil, fmt.Errorf("the picture is too large")
	}
	m, kind, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if kind == "webp" {
		fullRange(m)
	}
	w, h := cfg.Width, cfg.Height
	if s := max(w, h); s > maxSide {
		w, h = max(1, w*maxSide/s), max(1, h*maxSide/s)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(out, out.Bounds(), m, m.Bounds(), draw.Src, nil)
	return out, nil
}

// fullRange repairs the colors of a WebP picture. WebP keeps black at 16 and
// white at 235, but the decoder hands them over as if they ran from 0 to 255.
func fullRange(m image.Image) {
	var c *image.YCbCr
	switch m := m.(type) {
	case *image.YCbCr:
		c = m
	case *image.NYCbCrA:
		c = &m.YCbCr
	default:
		return
	}
	stretch := func(p []byte, from, span, to float64) {
		var t [256]byte
		for i := range t {
			t[i] = byte(max(0, min(255, math.Round((float64(i)-from)*255/span+to))))
		}
		for i, v := range p {
			p[i] = t[v]
		}
	}
	stretch(c.Y, 16, 219, 0)
	stretch(c.Cb, 128, 224, 128)
	stretch(c.Cr, 128, 224, 128)
}

// drawFit scales a picture into a box. With cut it fills the box.
func drawFit(gtx C, p *picture, box image.Point, cut bool) {
	sx, sy := float32(box.X)/float32(p.size.X), float32(box.Y)/float32(p.size.Y)
	s := min(sx, sy)
	if cut {
		s = max(sx, sy)
	}
	defer clip.Rect{Max: box}.Push(gtx.Ops).Pop()
	off := f32.Pt((float32(box.X)-float32(p.size.X)*s)/2, (float32(box.Y)-float32(p.size.Y)*s)/2)
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(s, s)).Offset(off)).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: p.size}.Push(gtx.Ops).Pop()
	p.op.Filter = paint.FilterLinear
	p.op.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

/* ---------- dialogs of the library ---------- */

func (u *ui) nameCollection(old string, then func()) {
	u.put("colname", old)
	u.focus = "colname"
	msg := ""
	save := func() {
		name := strings.Join(strings.Fields(u.value("colname")), " ")
		bge(u, func() (none, error) {
			return post[none](u.h, "/api/collections", obj{"old": old, "name": name})
		}, func(_ none, err error) {
			if err != nil {
				msg = err.Error()
				return
			}
			u.shut()
			if old != "" {
				u.lib.view = view{"col", name}
			}
			u.refresh()
			if then != nil {
				then()
			}
		})
	}
	u.show(420, nil, func() []W {
		t := "New collection"
		if old != "" {
			t = "Rename the collection"
		}
		l := []W{u.h2(t), u.field("colname", F{hint: "Name", enter: save})}
		if msg != "" {
			l = append(l, u.bad(msg))
		}
		return append(l, flow(8, u.btn("colsave", "Save", B{look: mainB, off: strings.TrimSpace(u.value("colname")) == ""}, save), u.btn("colno", "Cancel", B{}, u.shut)))
	})
}

func toggled(l []string, x string, on bool) []string {
	out := slices.DeleteFunc(slices.Clone(l), func(y string) bool { return x == y })
	if on {
		out = append(out, x)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func (u *ui) pickNovels(col string) {
	want := map[string]bool{}
	for _, b := range u.lib.books {
		want[b.ID] = slices.Contains(b.Collections, col)
	}
	save := func() {
		books := slices.Clone(u.lib.books)
		bg(u, func() (none, error) {
			for _, b := range books {
				if slices.Contains(b.Collections, col) != want[b.ID] {
					if _, err := post[none](u.h, "/api/book", obj{"b": b.ID, "collections": toggled(b.Collections, col, want[b.ID])}); err != nil {
						return none{}, err
					}
				}
			}
			return none{}, nil
		}, func(none) { u.refresh() })
		u.shut()
	}
	u.show(460, nil, func() []W {
		l := []W{u.h2(`Novels in "` + col + `"`), flow(8, u.btn("pn/save", "Save", B{look: mainB}, save), u.btn("pn/no", "Cancel", B{}, u.shut))}
		for _, b := range u.lib.sorted("title") {
			l = append(l, u.check("pn/"+b.ID, b.Title, want[b.ID], func(v bool) { want[b.ID] = v }))
		}
		return l
	})
}

// setBook changes what the reader noted about a novel.
func (u *ui) setBook(id string, o obj) {
	o["b"] = id
	bg(u, func() (none, error) { return post[none](u.h, "/api/book", o) }, func(none) { u.refresh() })
}

func (u *ui) details(id string) {
	b := u.lib.find(id)
	if b == nil {
		return
	}
	u.put("note/"+id, b.Note)
	u.put("addcol", "")
	done := func() {
		if n := u.value("note/" + id); n != b.Note {
			u.setBook(id, obj{"note": n})
		}
		u.shut()
	}
	add := func() {
		n := strings.Join(strings.Fields(u.value("addcol")), " ")
		if b := u.lib.find(id); n != "" && b != nil {
			u.put("addcol", "")
			u.setBook(id, obj{"collections": toggled(b.Collections, n, true)})
		}
	}
	u.show(500, nil, func() []W {
		b := u.lib.find(id)
		if b == nil {
			return []W{u.note("This novel is no longer in your library."), u.btn("d/ok", "Close", B{}, u.shut)}
		}
		var cols []W
		for _, c := range u.lib.cols {
			cols = append(cols, u.check("d/col/"+c, c, slices.Contains(b.Collections, c), func(v bool) { u.setBook(id, obj{"collections": toggled(b.Collections, c, v)}) }))
		}
		return []W{u.h2(b.Title), u.webLine("d/web", id),
			u.labeled("Reading status", u.seg("d/st", append([]opt{{"", "Automatic"}}, statuses...), b.Status, func(v string) { u.setBook(id, obj{"status": v}) })),
			u.labeled("Rating", u.stars("d/stars", b.Rating, func(n int) { u.setBook(id, obj{"rating": n}) })),
			u.labeled("Collections", stack(7, append(cols, flow(8, u.field("addcol", F{hint: "New collection name", width: 240, enter: add}), u.btn("d/add", "Add", B{}, add)))...)),
			u.labeled("Your notes about this novel", u.field("note/"+id, F{tall: 90})),
			flow(8, u.btn("d/done", "Done", B{look: mainB}, done), u.btn("d/cover", "Cover…", B{}, func() { done(); u.coverBox(id) }), u.btn("d/folder", "Open its folder", B{}, func() { u.showFolder(id) }), u.btn("d/rm", "Remove from library", B{look: danger}, func() { u.remove(*b) }))}
	})
}

func (u *ui) folderBox() {
	type folder struct {
		Path, Lost string
		Found      bool
	}
	var f folder
	var to *folder
	moving := false
	bg(u, func() (folder, error) { return get[folder](u.h, "/api/folder") }, func(v folder) { f = v })
	pickIt := func() {
		bg(u, func() (*folder, error) { return post[*folder](u.h, "/api/folder/pick", nil) }, func(v *folder) { to = v })
	}
	move := func() {
		moving = true
		bge(u, func() (none, error) { return post[none](u.h, "/api/folder/change", obj{"path": to.Path}) }, func(_ none, err error) {
			moving = false
			if err != nil {
				u.fail(err)
				return
			}
			u.shut()
			u.r = nil
			u.home()
			u.toast("The library is now in " + to.Path)
		})
	}
	u.show(540, nil, func() []W {
		if to != nil {
			title, text, yes := "Move the library here?", "Everything is copied to the new folder, and the app uses it from then on. The old folder is not deleted.", "Move"
			if to.Found {
				title, text, yes = "Use the library in this folder?", "This folder already holds a Tez Reader library. The app will show that one. Your current library stays where it is.", "Use it"
			}
			if moving {
				yes = "Working…"
			}
			return []W{u.h2(title), u.text(to.Path, T{bold: true}), u.note(text), flow(8, u.btn("f/go", yes, B{look: mainB, off: moving}, move), u.btn("f/back", "Cancel", B{off: moving}, func() { to = nil }))}
		}
		l := []W{u.h2("Library folder")}
		if f.Lost != "" {
			l = append(l, u.bad("The library was not found at "+f.Lost+". If it is on a drive, connect it and start the app again. If you moved it, choose its new place."))
		}
		return append(l, u.text(f.Path, T{bold: true}), u.note("Every novel you open gets its own folder here, with a copy of the book and your edits, notes and bookmarks. The first Tez Reader app uses the same folder, so your novels show in both."),
			flow(8, u.btn("f/open", "Open folder", B{look: mainB}, func() { u.showFolder("") }), u.btn("f/pick", "Change location", B{}, pickIt), u.btn("f/x", "Close", B{}, u.shut)))
	})
}

var _ = unit.Dp(0)
