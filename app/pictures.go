package main

import (
	"encoding/base64"
	"image"
	"net/url"
	"slices"
	"strings"

	"gioui.org/text"
	"gioui.org/unit"

	"tezreader/art"
)

/* Pictures of a novel that is read: scenes and characters drawn by an AI tool,
   or added by hand. The ones that are kept stand in the text. */

type gallery struct {
	album  art.Album
	what   string // scene or who
	blocks []int  // the scene
	ch     int
	who    string
	names  []string
	busy   bool // the look of a character is being searched
}

func (r *reader) loadArt() {
	bg(r.u, func() (art.Album, error) { return get[art.Album](r.u.h, "/api/art?b="+r.book.ID) }, func(a art.Album) {
		if r.u.r == r {
			r.setArt(a)
		}
	})
}

// setArt takes in the pictures and shows the page anew if one is on it.
func (r *reader) setArt(a art.Album) {
	on := func(a art.Album) (l []art.Picture) {
		for _, p := range a.Pictures {
			if p.Kept && p.Placed && p.Ch == r.ch {
				l = append(l, p)
			}
		}
		return
	}
	was := on(r.pics.album)
	if r.pics.album = a; a.Style != "" && r.u.set.Style == "" {
		r.u.set.Style = a.Style
	}
	if r.cur != nil && !r.orig && !slices.Equal(was, on(a)) {
		r.reload()
	}
}

// withArt puts the pictures of a chapter after their paragraphs.
func (r *reader) withArt(k chKey, c *chapter) *chapter {
	at := map[int][]art.Picture{}
	n := 0
	if !k.orig {
		for _, p := range r.pics.album.Pictures {
			if !p.Kept || !p.Placed || p.Ch != k.ch || len(c.blocks) == 0 {
				continue
			}
			i := slices.IndexFunc(c.blocks, func(b block) bool { return b.N == p.Block })
			if i < 0 {
				i = len(c.blocks) - 1
			}
			for c.blocks[i].Mark != "" && i+1 < len(c.blocks) && c.blocks[i+1].Mark != "" {
				i++ // not inside a list
			}
			at[i] = append(at[i], p)
			n++
		}
	}
	if n == 0 {
		return c
	}
	o := &chapter{src: c.src, total: c.total}
	for i, b := range c.blocks {
		o.blocks, o.cum = append(o.blocks, b), append(o.cum, c.cum[i])
		end := c.total
		if i+1 < len(c.cum) {
			end = c.cum[i+1]
		}
		l := at[i]
		slices.Reverse(l) // the newest comes first in the album
		for _, p := range l {
			o.blocks, o.cum = append(o.blocks, block{N: -1, Kind: pict, Img: "/art/" + r.book.ID + "/" + p.ID, W: p.W, H: p.H, Art: p.ID}), append(o.cum, end)
			if p.Caption != "" {
				o.blocks, o.cum = append(o.blocks, block{N: -1, Caption: true, Align: text.Middle, Spans: []span{{Text: p.Caption}}}), append(o.cum, end)
			}
		}
	}
	return o
}

// onScreen are the paragraphs in view.
func (r *reader) onScreen() (l []int) {
	for _, v := range r.vis {
		if n := r.cur.blocks[v.i].N; n >= 0 && v.c.Max.Y > 8 && v.c.Min.Y < r.view.Y {
			l = append(l, n)
		}
	}
	if l == nil {
		l = []int{r.at}
	}
	return
}

// scene chooses the paragraphs to draw and opens the panel.
func (r *reader) scene(blocks []int) {
	r.pics.what, r.pics.blocks, r.pics.ch = "scene", blocks, r.ch
	r.openPanel("art")
}

func (u *ui) artPanel() []W {
	r := u.r
	if r == nil {
		return nil
	}
	g, s, id := &r.pics, &u.cov, r.book.ID
	if g.what == "" {
		g.what = "scene"
	}
	if g.what == "scene" && g.blocks == nil && r.cur != nil {
		g.blocks, g.ch = r.onScreen(), r.ch
	}
	tool, cur, tools := u.drawers()
	drawing := s.job != nil && s.job.Status == "drawing"
	l := []W{u.seg("pa/what", []opt{{"scene", "A scene"}, {"who", "A character"}}, g.what, func(v string) { g.what, g.blocks = v, nil })}
	if g.what == "scene" {
		words := ""
		if c := r.cache[chKey{g.ch, r.orig}]; c != nil {
			for _, b := range c.blocks {
				if b.N >= 0 && slices.Contains(g.blocks, b.N) {
					words += " " + b.text()
				}
			}
		}
		words = strings.Join(strings.Fields(words), " ")
		l = append(l, box(u.p.bg, u.p.line, 6, pad(9, 11, 9, 11, u.text(short(or(words, r.titleOf(g.ch, 0)), 260), T{size: 13}))),
			u.btn("pa/now", "Use the text on screen now", B{look: linkB}, func() { g.blocks, g.ch = r.onScreen(), r.ch }),
			u.note("For another scene, select its words in the novel and choose Picture."))
	} else {
		choose := func(n string) {
			g.who = strings.TrimSpace(n)
			u.put("pa/who", g.who)
			u.put("pa/look", g.album.Looks[g.who])
		}
		var names []opt
		seen := map[string]bool{}
		for n := range g.album.Looks {
			names, seen[n] = append(names, opt{n, n}), true
		}
		slices.SortFunc(names, func(a, b opt) int { return strings.Compare(a.t, b.t) })
		for _, n := range g.names {
			if !seen[n] {
				names = append(names, opt{n, n})
			}
		}
		var pick W
		if len(names) > 0 {
			pick = u.pick("pa/names", append([]opt{{"", "Choose a name"}}, names...), g.who, choose)
		}
		l = append(l, u.labeled("Character", stack(6, pick, u.field("pa/who", F{hint: "Or type a name", change: func(t string) { g.who = strings.TrimSpace(t); u.put("pa/look", g.album.Looks[g.who]) }}))))
		if who := g.who; who != "" {
			keep := func(t string) {
				bg(u, func() (art.Album, error) {
					return post[art.Album](u.h, "/api/art/look", obj{"b": id, "who": who, "text": t})
				}, func(a art.Album) {
					if u.r == r {
						r.setArt(a)
					}
				})
			}
			label := "Find it in the novel with AI"
			if g.busy {
				label = "Reading the novel…"
			}
			l = append(l, u.labeled("How "+who+" looks", u.field("pa/look", F{tall: 90, hint: "Example: about 17, slim, long black hair tied back, grey eyes, plain blue robe", change: keep})),
				flow(8, u.btn("pa/find", label, B{off: g.busy}, func() {
					g.busy = true
					bge(u, func() (v struct{ Text string }, err error) {
						return post[struct{ Text string }](u.h, "/api/art/find?b="+id+"&who="+url.QueryEscape(who), obj{})
					}, func(v struct{ Text string }, err error) {
						if g.busy = false; err != nil {
							u.fail(err)
							return
						}
						if g.who == who {
							u.put("pa/look", v.Text)
						}
						keep(v.Text)
					})
				})), u.note("This description is used in every picture with "+who+", so they look the same each time."))
		}
	}
	shape := or(u.set.Shape, "tall")
	l = append(l, u.labeled("Style", u.pick("pa/style", styles, u.set.Style, func(v string) { u.set.Style = v; u.save() })),
		u.labeled("Shape", u.seg("pa/shape", []opt{{"tall", "Tall"}, {"wide", "Wide"}, {"square", "Square"}}, shape, func(v string) { u.set.Shape = v; u.save() })),
		u.labeled("Anything else (optional)", u.field("pa/extra", F{tall: 44, hint: "Example: at night, seen from behind"})),
		u.labeled("Made by", u.pick("pa/tool", tools, tool, func(v string) { u.set.Drawer = v; s.bad = ""; u.save() })))
	req := func() (obj, bool) {
		q := obj{"b": id, "who": "", "ch": g.ch, "blocks": g.blocks, "extra": u.value("pa/extra"), "style": u.set.Style, "shape": shape, "tool": tool}
		if g.what == "who" {
			if g.who == "" {
				u.toast("Choose a character first.")
				return nil, false
			}
			q["who"], q["ch"], q["blocks"] = g.who, r.ch, []int{}
		}
		return q, true
	}
	l = append(l, u.drawButtons("pa", tool, cur, drawing, "Make picture", "Copy the request and send it in the ChatGPT or Gemini app. When the picture is ready, copy it there and press Ctrl+V here, or save it and choose the file.", func() (obj, bool) {
		s.scene = true
		return req()
	})...)
	add := func(d []byte) {
		if len(d) == 0 {
			return
		}
		tool = "manual"
		q, ok := req()
		if !ok {
			return
		}
		q["data"] = base64.StdEncoding.EncodeToString(d)
		bg(u, func() (art.Picture, error) { return post[art.Picture](u.h, "/api/art/add", q) }, func(p art.Picture) { r.gotPicture(p.ID) })
	}
	r.paste = add
	l = append(l, flow(8, u.btn("pa/file", "Choose picture file…", B{}, func() { bg(u, readPicture, add) })), u.h3("Pictures of this novel"))
	if len(g.album.Pictures) == 0 {
		return append(l, u.note("None yet. Pictures you keep are stored in this novel's folder and go into the EPUB when you use Export."))
	}
	var row []W
	for _, p := range g.album.Pictures {
		row = append(row, fixed_(96, stack(3, u.shot("pa/pic/"+p.ID, "/art/"+id+"/"+p.ID, 96, 120, func() { r.pictureBox(p.ID) }), u.text(map[bool]string{true: or(p.Caption, r.titleOf(p.Ch, p.Block)), false: "Not kept yet"}[p.Kept], T{size: 11, color: u.p.dim, lines: 1}))))
	}
	return append(l, flow(8, row...))
}

// gotPicture shows a picture that was just made or added.
func (r *reader) gotPicture(id string) {
	u := r.u
	bg(u, func() (art.Album, error) { return get[art.Album](u.h, "/api/art?b="+r.book.ID) }, func(a art.Album) {
		if u.r != r {
			return
		}
		r.setArt(a)
		if u.dlg != nil || u.was {
			u.toast("Your picture is ready in Pictures.")
			return
		}
		r.pictureBox(id)
	})
}

func (r *reader) pictureBox(id string) {
	u := r.u
	i := slices.IndexFunc(r.pics.album.Pictures, func(p art.Picture) bool { return p.ID == id })
	if i < 0 {
		return
	}
	p := r.pics.album.Pictures[i]
	u.put("pic/cap", p.Caption)
	send := func(path string, q obj) {
		q["b"] = r.book.ID
		bg(u, func() (art.Album, error) { return post[art.Album](u.h, path, q) }, func(a art.Album) {
			u.shut()
			if u.r == r {
				r.setArt(a)
			}
		})
	}
	save := func(change func(*art.Picture)) {
		q := p
		q.Caption = strings.TrimSpace(u.value("pic/cap"))
		change(&q)
		send("/api/art/save", obj{"picture": q})
	}
	here := func() {
		save(func(q *art.Picture) { q.Kept, q.Placed, q.Ch, q.Block = true, true, r.ch, r.at })
	}
	u.show(720, nil, func() []W {
		where := "Not shown in a chapter."
		if p.Placed {
			where = "Place: " + r.titleOf(p.Ch, p.Block)
		}
		var first, move, hide W
		keep := func() { save(func(q *art.Picture) { q.Kept = true }) }
		switch {
		case !p.Kept && p.Placed:
			first = u.btn("pic/keep", "Keep in the novel", B{look: mainB}, keep)
		case !p.Kept:
			first = u.btn("pic/keep", "Keep", B{look: mainB}, keep)
		default:
			first = u.btn("pic/save", "Save", B{look: mainB}, keep)
		}
		if !p.Placed {
			move = u.btn("pic/here", "Put on this page", B{}, here)
		} else if p.Kept {
			move = u.btn("pic/here", "Move to this page", B{}, here)
			hide = u.btn("pic/hide", "Hide from chapter", B{}, func() { save(func(q *art.Picture) { q.Placed = false }) })
		}
		del := u.btn("pic/del", "Discard", B{look: danger}, func() { send("/api/art/delete", obj{"id": id}) })
		if p.Kept {
			del = u.btn("pic/del", "Delete…", B{look: danger}, func() {
				u.confirm("Delete this picture?", "It goes out of the novel for good.", "Delete", func() { send("/api/art/delete", obj{"id": id}) })
			})
		}
		return []W{func(gtx C) D {
			s := image.Pt(gtx.Constraints.Max.X, max(gtx.Dp(90), min(gtx.Dp(460), u.size.Y-gtx.Dp(300))))
			if x := u.pic.get("/art/" + r.book.ID + "/" + id); x.ready {
				drawFit(gtx, x, s, false)
			}
			return D{Size: s}
		}, u.labeled("Caption", u.field("pic/cap", F{hint: "No caption"})), u.note(where),
			flow(8, first, move, hide, u.btn("pic/cover", "Use as cover", B{}, func() {
				save(func(q *art.Picture) { q.Kept = true })
				u.setCover(r.book.ID, obj{"art": id}, "The novel has a new cover.")
			}), del, u.btn("pic/x", "Close", B{}, u.shut))}
	})
}

// shot is a picture of a chosen size that can be clicked.
func (u *ui) shot(name, src string, w, h unit.Dp, do func()) W {
	return u.tap(name, do, func(gtx C) D {
		s := image.Pt(gtx.Dp(w), gtx.Dp(h))
		round(gtx.Ops, u.p.tint, s, gtx.Dp(4))
		if p := u.pic.get(src); p.ready {
			drawFit(gtx, p, s, true)
		}
		if at(u.clicks, name).Hovered() {
			fill(gtx.Ops, alpha(u.p.accent, 60), s)
		}
		return D{Size: s}
	})
}

/* ---------- a picture from the clipboard ---------- */

func (u *ui) pastePicture(do func([]byte)) {
	bg(u, clipPicture, func(d []byte) {
		if len(d) == 0 {
			u.toast("There is no picture to paste. Copy one first.")
			return
		}
		do(d)
	})
}
