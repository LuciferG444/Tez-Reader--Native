package main

import (
	"fmt"
	"image"
	"os"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"tezreader/ai"
	"tezreader/store"
)

/* The cover of a novel: a picture from the computer, one out of the book, or
   one that an AI tool draws. */

type drawJob struct {
	ID      int64
	Book    string
	Status  string // drawing, done, failed, cancelled
	Error   string
	Picture string
	Started int64
}

type coverState struct {
	book  string
	fresh string // a drawn or added picture that is not the cover yet
	bad   string
	job   *drawJob
	poll  bool
	busy  bool
	pics  struct {
		Pictures  []string
		Own, File bool
	}
}

var styles = []opt{{"", "Let the AI choose"},
	{"Japanese light novel illustration, clean line art, soft cel shading, expressive faces", "Light novel"},
	{"Korean webtoon art, crisp lines, glowing light, rich colors", "Webtoon"},
	{"painted fantasy book illustration, visible brushwork, dramatic light", "Painted fantasy"},
	{"realistic cinematic film still, natural light, fine detail", "Realistic"},
	{"black and white ink drawing, bold brush lines, strong shadows", "Ink"},
	{"loose watercolor on paper, soft edges, quiet colors", "Watercolor"}}

func (u *ui) coverBox(id string) {
	b := u.lib.find(id)
	if b == nil {
		return
	}
	s := &u.cov
	if s.book != id {
		*s = coverState{book: id, job: s.job, poll: s.poll}
		u.put("cover/extra", "")
	}
	s.bad = ""
	u.loadTools(false)
	bg(u, func() (v struct {
		Pictures  []string
		Own, File bool
	}, err error) {
		return get[struct {
			Pictures  []string
			Own, File bool
		}](u.h, "/api/refine/pictures?b="+id)
	}, func(v struct {
		Pictures  []string
		Own, File bool
	}) {
		if s.book == id {
			s.pics = v
		}
	})
	u.show(700, nil, func() []W {
		b := u.lib.find(id)
		if b == nil {
			return []W{u.note("This novel is no longer in your library."), u.btn("cv/ok", "Close", B{}, u.shut)}
		}
		return []W{u.h2("Cover of " + short(b.Title, 60)), func(gtx C) D {
			left, gap := gtx.Dp(200), gtx.Dp(22)
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Constraints{Min: image.Pt(left, 0), Max: image.Pt(left, gtx.Constraints.Max.Y)}
					return u.coverNow(*b)(gtx)
				}),
				layout.Rigid(func(gtx C) D { return D{Size: image.Pt(gap, 0)} }),
				layout.Flexed(1, stack(12, u.coverChoices(*b)...)))
		}}
	})
}

// coverNow is the cover as it is, or the new picture to decide on.
func (u *ui) coverNow(b store.Entry) W {
	s := &u.cov
	if s.fresh == "" {
		return u.cover(b, false)
	}
	return func(gtx C) D {
		size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.X*3/2)
		fill(gtx.Ops, u.p.tint, size)
		if p := u.pic.get("/art/" + b.ID + "/" + s.fresh); p.ready {
			drawFit(gtx, p, size, true)
		}
		return D{Size: size}
	}
}

// setCover stores a cover. An empty choice brings the file's own cover back.
func (u *ui) setCover(id string, choice obj, said string) {
	s := &u.cov
	s.busy, s.bad = true, ""
	choice["b"] = id
	bge(u, func() (none, error) { return post[none](u.h, "/api/refine/cover", choice) }, func(_ none, err error) {
		s.busy = false
		if err != nil {
			s.bad = err.Error()
			return
		}
		if s.book == id {
			s.fresh = ""
			s.pics.Own = len(choice) > 1
		}
		u.pic.drop("/cover/" + id)
		u.refresh()
		u.toast(said)
	})
}

func (u *ui) coverChoices(b store.Entry) []W {
	s := &u.cov
	id := b.ID
	drawing := s.job != nil && s.job.Status == "drawing"
	if s.fresh != "" {
		pic := s.fresh
		l := []W{u.h3("Use this picture?"), u.note("The cover shows in your library and goes into exported copies of the novel."),
			flow(8, u.btn("cv/use", "Use as cover", B{look: mainB, off: s.busy}, func() { u.setCover(id, obj{"pic": pic}, "The novel has a new cover.") }),
				u.btn("cv/no", "Discard", B{off: s.busy}, func() {
					s.fresh = ""
					bg(u, func() (none, error) { return post[none](u.h, "/api/art/delete", obj{"b": id, "id": pic}) }, nil)
				}))}
		if s.bad != "" {
			l = append(l, u.bad(s.bad))
		}
		return l
	}
	own := W(nil)
	if s.pics.Own {
		own = u.btn("cv/own", "Use the file's own", B{off: s.busy}, func() { u.setCover(id, obj{}, "The novel has its first cover back.") })
	}
	l := []W{u.h3("Your own picture"), flow(8, u.btn("cv/file", "Choose picture…", B{look: mainB, off: s.busy}, func() {
		bg(u, func() ([]byte, error) {
			p, err := pickPicture()
			if err != nil || p == "" {
				return nil, err
			}
			if i, err := os.Stat(p); err == nil && i.Size() > 60<<20 {
				return nil, fmt.Errorf("this picture is too large")
			}
			return os.ReadFile(p)
		}, func(d []byte) {
			if len(d) > 0 {
				u.setCover(id, obj{"data": d}, "The novel has a new cover.")
			}
		})
	}), own)}
	if n := len(s.pics.Pictures); n > 0 {
		var row []W
		for _, p := range s.pics.Pictures[:min(n, 5)] {
			row = append(row, u.thumb("cv/in/"+p, "/res/"+id+"/"+p, func() { u.setCover(id, obj{"path": p}, "The novel has a new cover.") }))
		}
		l = append(l, u.labeled("Pictures at the start of the book", flow(8, row...)))
	}

	l = append(l, u.hr(), u.h3("A cover made by AI"))
	tools := []opt{}
	tool := u.set.Drawer
	var cur *ai.Tool
	for i, t := range u.ai.tools {
		if !ai.CanDraw(t.ID) {
			continue
		}
		n := t.Name
		if !t.Found {
			n += " (not found)"
		}
		tools = append(tools, opt{t.ID, n})
		if tool == "" && t.Kind == "cli" && t.Found {
			tool = t.ID
		}
		if t.ID == tool {
			cur = &u.ai.tools[i]
		}
	}
	if tool == "" || cur == nil {
		tool = "manual"
	}
	tools = append(tools, opt{"manual", "Any chat app (copy and paste)"})
	req := func() obj {
		return obj{"b": id, "cover": true, "letters": u.set.CoverTitle, "extra": u.value("cover/extra"), "style": u.set.Style, "tool": tool}
	}
	l = append(l,
		u.labeled("Style", u.pick("cv/style", styles, u.set.Style, func(v string) { u.set.Style = v; u.save() })),
		u.check("cv/title", "Write the title on the cover", u.set.CoverTitle, func(v bool) { u.set.CoverTitle = v; u.save() }),
		u.labeled("Anything else (optional)", u.field("cover/extra", F{hint: "Example: a lone swordsman above the clouds, at dawn"})),
		u.labeled("Made by", u.pick("cv/tool", tools, tool, func(v string) { u.set.Drawer = v; s.bad = ""; u.save() })))
	switch {
	case tool == "manual":
		l = append(l, u.note("Copy the request and send it in the ChatGPT or Gemini app. Save the picture it makes, then use Choose picture above."),
			flow(8, u.btn("cv/copy", "Copy request", B{}, func() {
				q := req()
				bg(u, func() (struct{ Prompt string }, error) {
					return post[struct{ Prompt string }](u.h, "/api/art/prompt", q)
				}, func(v struct{ Prompt string }) {
					u.ai.copied = v.Prompt
					u.toast("Copied. Paste it into your chat app.")
				})
			})))
	case !cur.Found:
		l = append(l, u.bad(cur.Name+" was not found on this computer."), flow(8, u.btn("cv/setup", "Set it up", B{}, u.toolsBox)))
	default:
		cost := "This uses your subscription. Pictures use up a plan's limit faster than text."
		if cur.Kind == "api" {
			cost = "This is charged to your API account."
		}
		l = append(l, u.note(cost+" The opening of the novel is sent along, so that the picture fits the story."))
		stop := W(nil)
		if drawing {
			stop = u.btn("cv/stop", "Cancel", B{}, func() {
				bg(u, func() (none, error) { return post[none](u.h, "/api/art/cancel", nil) }, func(none) { u.pollCover() })
			})
		}
		l = append(l, flow(8, u.btn("cv/make", "Make cover", B{look: mainB, off: drawing}, func() {
			q := req()
			s.bad = ""
			bge(u, func() (*drawJob, error) { return post[*drawJob](u.h, "/api/art/draw", q) }, func(j *drawJob, err error) {
				if err != nil {
					s.bad = err.Error()
					return
				}
				s.job = j
				u.pollCover()
			})
		}), stop))
		if drawing {
			l = append(l, func(gtx C) D {
				gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
				return u.note(fmt.Sprintf("Drawing, %d seconds. You can close this and keep reading.", max(0, (time.Now().UnixMilli()-s.job.Started)/1000)))(gtx)
			})
		}
	}
	if s.bad != "" {
		l = append(l, u.bad(s.bad))
	}
	return append(l, flow(8, u.btn("cv/close", "Close", B{}, u.shut)))
}

// pollCover follows the picture that is being made.
func (u *ui) pollCover() {
	s := &u.cov
	if s.poll {
		return
	}
	s.poll = true
	bge(u, func() (*drawJob, error) { return get[*drawJob](u.h, "/api/art/job") }, func(j *drawJob, err error) {
		s.poll = false
		if err != nil || j == nil {
			return
		}
		s.job = j
		switch j.Status {
		case "drawing":
			time.AfterFunc(time.Second, func() { u.post(u.pollCover) })
		case "failed":
			if s.book == j.Book {
				s.bad = j.Error
			}
			if u.dlg == nil {
				u.toast("The cover could not be made. " + j.Error)
			}
		case "done":
			if s.book != j.Book {
				*s = coverState{book: j.Book, job: j}
			}
			s.fresh = j.Picture
			if u.dlg == nil && u.lib.find(j.Book) != nil {
				u.coverBox(j.Book)
			}
		}
	})
}

// thumb is a small picture that can be chosen.
func (u *ui) thumb(name, src string, do func()) W {
	return func(gtx C) D {
		c := at(u.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{})
			do()
		}
		return c.Layout(gtx, func(gtx C) D {
			size := image.Pt(gtx.Dp(unit.Dp(56)), gtx.Dp(unit.Dp(80)))
			fill(gtx.Ops, u.p.tint, size)
			if p := u.pic.get(src); p.ready {
				drawFit(gtx, p, size, true)
			}
			if c.Hovered() {
				fill(gtx.Ops, alpha(u.p.accent, 60), size)
			}
			return D{Size: size}
		})
	}
}

// drop forgets a picture that changed.
func (ps *pictures) drop(src string) {
	for k := range ps.all {
		if k == src || strings.HasPrefix(k, src+"?") {
			delete(ps.all, k)
		}
	}
}
