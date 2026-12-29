package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op/paint"

	"tezreader/store"
)

/* Novels from a link: getting one, and adding the chapters that come out
   later. */

// webView is what the engine tells about a novel that came from a link.
type webView struct {
	URL, Host           string
	Wait, Fresh         int
	Walk, Paused, Going bool // Walk: how many wait is not known
	Checked             int64
	Err                 string
}

type webNow struct {
	ID, Title, State string // State is look or get
	Done, Total      int    // Total is 0 when the site does not say
	Book             bool   // it can be opened already
}

type webStatus struct {
	Now   *webNow
	Queue []string
	Last  struct {
		N              int
		ID, Title, Err string
		Added          int
		Auto, First    bool
	}
	Rev, Found int
	Mode       string
}

// webFound is what a link leads to.
type webFound struct {
	URL, Host, Title, Author, Cover, Have string
	Walk                                  bool
	Chapters                              []string
}

type webState struct {
	st    webStatus
	known bool
	timer *time.Timer
	busy  bool
	again bool

	stop  context.CancelFunc // while a link is looked at
	found *webFound
	bad   string
	from  int
	opts  []opt // the chapters to start with
	going bool

	tag   bool // takes a link pasted in the library
	paste bool
}

func (u *ui) webOf(id string) *webView {
	if u.r != nil && u.r.book.ID == id {
		return u.r.names.Web
	}
	if u.nv != nil && u.nv.v.Book.ID == id && u.lib.web[id] == nil {
		return u.nv.v.Web
	}
	return u.lib.web[id]
}

func sentence(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + strings.TrimSuffix(s[1:], ".") + "."
}

/* ---------- following the work ---------- */

// lookWeb asks what is being fetched, and asks again after a while.
func (u *ui) lookWeb() {
	s := &u.web
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.busy {
		s.again = true
		return
	}
	s.busy = true
	bge(u, func() (webStatus, error) { return get[webStatus](u.h, "/api/web/status") }, func(v webStatus, err error) {
		s.busy = false
		if err == nil {
			was, first := s.st, !s.known
			s.st, s.known = v, true
			if !first && v.Rev != was.Rev {
				u.webFresh()
			}
			if !first && v.Last.N != was.Last.N {
				u.webSaid()
			}
		}
		if s.again {
			s.again = false
			u.lookWeb()
			return
		}
		d := 20 * time.Second
		if v.Now != nil || s.stop != nil {
			d = 1200 * time.Millisecond
		}
		s.timer = time.AfterFunc(d, func() { u.post(u.lookWeb) })
	})
}

// webSaid tells how the last work ended.
func (u *ui) webSaid() {
	l := u.web.st.Last
	switch {
	case l.Err != "" && !l.Auto && l.Added > 0:
		u.toast(fmt.Sprintf("Added %s to %s, then stopped: %s.", plural(l.Added, "chapter"), l.Title, strings.TrimSuffix(l.Err, ".")))
	case l.Err != "" && !l.Auto:
		u.toast(l.Title + ": " + strings.TrimSuffix(l.Err, ".") + ".")
	case l.Added > 0 && l.First:
		u.toast(fmt.Sprintf("%s is ready, with %s.", l.Title, plural(l.Added, "chapter")))
	case l.Added > 0:
		u.toast(plural(l.Added, "new chapter") + " in " + l.Title + ".")
	case !l.Auto && l.Err == "" && len(u.web.st.Queue) == 0 && u.web.st.Now == nil:
		u.toast("No new chapters yet.")
	}
}

// webFresh shows chapters that came in, without moving the page being read.
func (u *ui) webFresh() {
	u.refresh()
	r := u.r
	if n := u.nv; n != nil && n.v.Web != nil {
		u.changedNovel(n.v.Book.ID, nil)
		return
	}
	if r == nil || r.names.Web == nil {
		return
	}
	bge(u, func() (*opened, error) { return post[*opened](u.h, "/api/open", obj{"id": r.book.ID}) }, func(v *opened, err error) {
		if err != nil || u.r != r || v.Book == nil {
			return
		}
		if v.Shift != r.names.Shift {
			u.reread(v)
			return
		}
		more := v.Book.Chapters != r.book.Chapters
		r.names.Web, r.book.Chapters = v.Web, v.Book.Chapters
		if more {
			// A chapter that was missing may have come in too.
			keep := chKey{r.ch, r.orig}
			for k := range r.cache {
				if k != keep {
					delete(r.cache, k)
				}
			}
			r.order = slices.DeleteFunc(r.order, func(k chKey) bool { return k != keep })
			u.nar.stale = true
			r.refreshToc()
		}
	})
}

func (u *ui) webDo(path string, q obj, said string) {
	bg(u, func() (none, error) { return post[none](u.h, path, q) }, func(none) {
		if said != "" {
			u.toast(said)
		}
		u.lookWeb()
	})
}

func (u *ui) webGet(id string)  { u.webDo("/api/web/update", obj{"b": id}, "") }
func (u *ui) webStop(id string) { u.webDo("/api/web/stop", obj{"b": id}, "") }
func (u *ui) webAll() {
	bg(u, func() (struct{ Novels int }, error) {
		return post[struct{ Novels int }](u.h, "/api/web/update", obj{})
	}, func(v struct{ Novels int }) {
		u.toast("Looking for new chapters of " + plural(v.Novels, "novel") + ".")
		u.lookWeb()
	})
}

/* ---------- a new novel from a link ---------- */

func (u *ui) linkBox(link string) {
	s := &u.web
	if s.stop != nil {
		s.stop()
	}
	s.stop, s.found, s.bad, s.from, s.going = nil, nil, "", 0, false
	u.put("web/url", link)
	u.focus = "web/url"
	look := func() { u.webFind(strings.TrimSpace(u.value("web/url"))) }
	u.show(600, nil, func() []W {
		label := "Find chapters"
		if s.stop != nil {
			if label = "Looking…"; s.st.Found > 0 {
				label = "Found " + number(s.st.Found) + " so far…"
			}
		}
		b := B{off: s.stop != nil}
		if s.found == nil {
			b.look = mainB
		}
		l := []W{u.h2("Novel from a link"), u.text("Paste the address of the novel's page, the one that lists its chapters.", T{}),
			func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, u.field("web/url", F{hint: "https://…", enter: look})), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Rigid(u.btn("web/look", label, b, look)))
			}}
		if s.bad != "" {
			l = append(l, u.bad(s.bad))
		}
		if s.found != nil {
			l = append(l, u.webOffer(s.found)...)
		}
		return append(l, u.note("Only chapters that anyone can open are fetched. Some sites do not allow apps, or do not want their novels saved, so follow the rules of the site."), flow(8, u.btn("web/close", "Close", B{}, u.shut)))
	})
	u.dlg.gone = func() {
		if s.stop != nil {
			s.stop()
			s.stop = nil
		}
	}
	if link != "" {
		look()
	}
}

func (u *ui) webFind(link string) {
	s := &u.web
	if s.stop != nil || link == "" {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	s.stop, s.found, s.bad, s.from, s.st.Found = stop, nil, "", 0, 0
	time.AfterFunc(time.Second, func() { u.post(u.lookWeb) })
	bge(u, func() (*webFound, error) {
		b, err := ask(ctx, u.h, "POST", "/api/web/look?url="+url.QueryEscape(link), nil)
		if err != nil {
			return nil, err
		}
		v := new(webFound)
		if err = json.Unmarshal(b, v); err == nil && len(v.Chapters) == 0 && !v.Walk {
			err = errors.New("no chapters were found on this page")
		}
		return v, err
	}, func(v *webFound, err error) {
		if ctx.Err() != nil {
			return // the box was closed
		}
		stop()
		s.stop = nil
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		s.found, s.opts = v, nil
		for i, t := range v.Chapters {
			if t == "" {
				t = fmt.Sprintf("Chapter %d", i+1)
			}
			s.opts = append(s.opts, opt{strconv.Itoa(i), short(t, 60)})
		}
		if v.Have == "" && u.dlg != nil {
			u.dlg.enter, u.blur = u.webStart, true
		}
		u.put("web/title", v.Title)
		u.put("web/author", v.Author)
		u.pic.drop("web/cover")
		if _, data, ok := strings.Cut(v.Cover, ";base64,"); ok {
			if d, err := base64.StdEncoding.DecodeString(data); err == nil {
				u.pic.put("web/cover", d)
			}
		}
	})
}

// webOffer shows what a link leads to.
func (u *ui) webOffer(v *webFound) []W {
	s := &u.web
	n := len(v.Chapters)
	count := "From " + v.Host
	if !v.Walk {
		count = plural(n, "chapter") + " on " + v.Host
		if n > 1 {
			count += fmt.Sprintf(", from “%s” to “%s”", short(s.opts[0].t, 50), short(s.opts[n-1].t, 50))
		}
	}
	var facts []W
	if v.Have != "" {
		facts = []W{u.h3(v.Title), u.text("This novel is already in your library.", T{})}
	} else {
		facts = []W{u.labeled("Title", u.field("web/title", F{})), u.labeled("Author", u.field("web/author", F{}))}
		if !v.Walk && n > 1 {
			facts = append(facts, u.labeled("Start with", u.pick("web/from", s.opts, strconv.Itoa(s.from), func(v string) { s.from, _ = strconv.Atoi(v) })))
		}
	}
	facts = append(facts, u.note(count+"."))
	l := []W{u.hr(), func(gtx C) D {
		return layout.Flex{}.Layout(gtx, layout.Rigid(func(gtx C) D {
			size := image.Pt(gtx.Dp(110), gtx.Dp(165))
			fill(gtx.Ops, u.p.tint, size)
			if p := u.pic.all["web/cover"]; p != nil && p.ready {
				drawFit(gtx, p, size, true)
			} else {
				in := gtx
				in.Constraints = layout.Exact(size)
				layout.Center.Layout(in, func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return pad(8, 8, 8, 8, u.text(v.Title, T{size: 13, bold: true, color: u.p.accent, lines: 6, align: 2}))(gtx)
				})
			}
			return D{Size: size}
		}), layout.Rigid(layout.Spacer{Width: 18}.Layout), layout.Flexed(1, stack(10, facts...)))
	}}
	if v.Have != "" {
		return append(l, flow(8, u.btn("web/check", "Check for new chapters", B{look: mainB}, func() {
			u.shut()
			u.webGet(v.Have)
			u.openBook(obj{"id": v.Have})
		}), u.btn("web/open", "Open it", B{}, func() { u.openBook(obj{"id": v.Have}) })))
	}
	k := n - s.from
	label, how := "Get "+plural(k, "chapter"), "This takes about "+webTime(k)+", because the pages are fetched slowly to go easy on the site. You can start reading after the first few chapters."
	if v.Walk {
		label, how = "Get the novel", "This site does not show a full list, so the chapters are followed one by one from the first."
	}
	return append(l, u.note(how), flow(8, u.btn("web/start", label, B{look: mainB, off: s.going}, u.webStart)))
}

func (u *ui) webStart() {
	s := &u.web
	if s.going || s.found == nil {
		return
	}
	s.going = true
	q := obj{"url": s.found.URL, "title": u.value("web/title"), "author": u.value("web/author"), "from": s.from}
	bge(u, func() (none, error) { return post[none](u.h, "/api/web/get", q) }, func(_ none, err error) {
		s.going = false
		if err != nil {
			s.bad = sentence(err.Error())
			return
		}
		u.shut()
		u.home()
		u.lookWeb()
	})
}

func webTime(chapters int) string {
	m := int(math.Ceil(float64(chapters) * 1.6 / 60))
	if m < 90 {
		return plural(m, "minute")
	}
	return plural(int(math.Round(float64(m)/60)), "hour")
}

/* ---------- a novel that came from a link ---------- */

func webAgo(t int64) string {
	switch m := int(time.Since(time.UnixMilli(t)).Minutes()); {
	case m < 2:
		return "just now"
	case m < 60:
		return plural(m, "minute") + " ago"
	case m < 1440:
		return plural(m/60, "hour") + " ago"
	default:
		return plural(m/1440, "day") + " ago"
	}
}

func (n *webNow) text() string {
	switch {
	case n.State == "look":
		return "Looking for new chapters"
	case n.Total > 0:
		return fmt.Sprintf("Getting chapter %s of %s", number(min(n.Done+1, n.Total)), number(n.Total))
	}
	return "Getting chapter " + number(n.Done+1)
}

// webAt says where the work on a novel is, or gives an empty text.
func (u *ui) webAt(id string) string {
	if n := u.web.st.Now; n != nil && n.ID == id {
		return n.text() + "…"
	}
	if slices.Contains(u.web.st.Queue, id) {
		return "Waiting for its turn…"
	}
	return ""
}

// webLine tells about a novel's site and offers what can be done.
func (u *ui) webLine(name, id string) W {
	w := u.webOf(id)
	if w == nil {
		return nil
	}
	if t := u.webAt(id); t != "" {
		return flow(10, u.text(t, T{size: 13}), u.btn(name+"/stop", "Stop", B{small: true}, func() { u.webStop(id) }))
	}
	text, label, look := "From "+w.Host+".", "Check for new chapters", plain
	if w.Checked > 0 {
		text += " Checked " + webAgo(w.Checked) + "."
	}
	if w.Wait > 0 {
		label, look = "Get them", mainB
		switch {
		case w.Walk:
			text = "More chapters are ready."
		case w.Paused:
			text = plural(w.Wait, "chapter") + " not fetched yet."
		case w.Err != "":
			text = plural(w.Wait, "chapter") + " not fetched."
		default:
			text = plural(w.Wait, "chapter") + " ready to add."
		}
		if w.Err != "" {
			label, look = "Try again", plain
		}
	}
	var bad W
	if w.Err != "" {
		bad = u.bad(sentence(w.Err))
	}
	return stack(6, flow(10, u.text(text, T{size: 13, color: u.p.dim}), u.btn(name+"/get", label, B{look: look, small: true}, func() { u.webGet(id) })), bad)
}

func (u *ui) webMenu(id string) []entry {
	w := u.webOf(id)
	if w == nil {
		return nil
	}
	first := entry{label: "Check for new chapters", do: func() { u.webGet(id) }}
	switch {
	case u.webAt(id) != "":
		first = entry{label: "Stop getting chapters", do: func() { u.webStop(id) }}
	case w.Wait > 0 && w.Walk:
		first.label = "Get more chapters"
	case w.Wait > 0:
		first.label = "Get " + plural(w.Wait, "chapter")
	}
	return []entry{first, {label: "Open its website", do: func() { u.webDo("/api/browse", obj{"url": w.URL}, "") }}, {label: "Change the link…", do: func() { u.webMove(id, w.URL) }}}
}

// webMove is for a novel that got a new address.
func (u *ui) webMove(id, link string) {
	u.put("web/move", link)
	u.focus = "web/move"
	bad := ""
	save := func() {
		q := obj{"b": id, "url": strings.TrimSpace(u.value("web/move"))}
		if q["url"] == "" {
			return
		}
		bge(u, func() (none, error) { return post[none](u.h, "/api/web/update", q) }, func(_ none, err error) {
			if err != nil {
				bad = sentence(err.Error())
				return
			}
			u.shut()
			u.lookWeb()
		})
	}
	u.show(480, nil, func() []W {
		l := []W{u.h2("Change the link"), u.note("Use this when the novel moved to a new address. The chapters you have stay as they are, and new ones are added after them."), u.field("web/move", F{enter: save})}
		if bad != "" {
			l = append(l, u.bad(bad))
		}
		return append(l, flow(8, u.btn("web/msave", "Save and check", B{look: mainB}, save), u.btn("web/mno", "Cancel", B{}, u.shut)))
	})
}

func (u *ui) webModeBox() {
	u.lookWeb()
	u.show(480, u.shut, func() []W {
		return []W{u.h2("New chapters"), u.text("For novels that came from a link, Tez Reader looks for new chapters twice a day while it is open.", T{}),
			u.seg("web/mode", []opt{{"add", "Add them"}, {"tell", "Only tell me"}, {"off", "Do not look"}}, u.web.st.Mode, func(v string) {
				u.web.st.Mode = v
				u.webDo("/api/web/mode", obj{"mode": v}, "")
			}),
			u.note("You can always check yourself, from the File menu or the menu of a novel. Dropped novels are left out."), flow(8, u.btn("web/mok", "Done", B{look: mainB}, u.shut))}
	})
}

// webBar shows in the library what is being fetched.
func (u *ui) webBar() W {
	n := u.web.st.Now
	if n == nil {
		return nil
	}
	var wait, read W
	if q := len(u.web.st.Queue); q > 0 {
		wait = u.note(number(q) + " more waiting")
	}
	if n.Book && n.State == "get" {
		read = u.btn("web/read", "Read now", B{small: true}, func() { u.openBook(obj{"id": n.ID}) })
	}
	return box(u.p.tint, color.NRGBA{}, 0, pad(6, 12, 6, 14, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		mid := layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, 0)} })
		if n.State == "get" && n.Total > 0 {
			mid = layout.Flexed(1, pad(0, 14, 0, 14, u.progress(float32(n.Done)/float32(n.Total), 5)))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = 0
			gtx.Constraints.Max.X = gtx.Constraints.Max.X * 3 / 5
			return u.text(n.text()+"  ·  "+n.Title, T{bold: true, lines: 1})(gtx)
		}), mid, layout.Rigid(flow(8, wait, read, u.btn("web/stop", "Stop", B{small: true}, func() { u.webStop(n.ID) }))))
	}))
}

// webNew is the sign on the shelf for chapters that came out.
func (u *ui) webNew(b store.Entry) string {
	w := u.lib.web[b.ID]
	if w == nil {
		return ""
	}
	if w.Fresh > 0 {
		return number(w.Fresh) + " new"
	}
	if w.Wait > 0 && w.Err == "" && !w.Paused && !w.Going && !w.Walk {
		return number(w.Wait) + " new"
	}
	return ""
}

/* ---------- a link pasted in the library ---------- */

var linkRE = regexp.MustCompile(`^https?://\S+$`)

func (u *ui) webPaste(gtx C) {
	s := &u.web
	event.Op(gtx.Ops, &s.tag)
	if s.paste {
		s.paste = false
		gtx.Execute(clipboard.ReadCmd{Tag: &s.tag})
	}
	for {
		e, ok := gtx.Event(transfer.TargetFilter{Target: &s.tag, Type: "application/text"})
		if !ok {
			return
		}
		if d, ok := e.(transfer.DataEvent); ok {
			r := d.Open()
			b, err := io.ReadAll(io.LimitReader(r, 4000))
			r.Close()
			if t := string(bytes.TrimSpace(b)); err == nil && linkRE.MatchString(t) && u.dlg == nil && u.r == nil && u.w == nil && u.nv == nil {
				u.linkBox(t)
			}
		}
	}
}

// put keeps a picture that is already here.
func (ps *pictures) put(src string, data []byte) {
	m, err := decode(data)
	if err != nil {
		return
	}
	if ps.all == nil {
		ps.all = map[string]*picture{}
	}
	ps.all[src] = &picture{op: paint.NewImageOp(m), size: m.Bounds().Size(), ready: true, used: ps.tick}
}
