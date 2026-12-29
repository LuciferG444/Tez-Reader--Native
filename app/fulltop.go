package main

import (
	"image"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
)

/* In full screen the bars at the top are hidden. One small button in the
   middle of the top edge brings them back. It comes up when the mouse is near
   the edge or the page moves up. */

type topState struct {
	open  bool
	until time.Time // how long the button stays after the page moved up
	h     int       // of the bars
	been  bool      // the mouse was on them, so leaving closes them
	tag   bool
}

// peek shows the button for a moment.
func (u *ui) peek() {
	if u.full {
		u.top.until = time.Now().Add(2500 * time.Millisecond)
	}
}

func (u *ui) fullTop(gtx C, bars ...W) {
	s := &u.top
	if !u.full {
		*s = topState{}
		return
	}
	still := u.menu != nil || u.dlg != nil
	if !s.open {
		s.been = false
	} else if s.h > 0 {
		if u.mouse.Y <= s.h+gtx.Dp(40) {
			s.been = true
		} else if s.been && !still {
			s.open = false
		}
	}
	full := gtx.Constraints.Max
	if s.open && len(bars) == 0 { // the page made room for them
		s.h = gtx.Dp(36)
		return
	}
	if s.open {
		m := op.Record(gtx.Ops)
		in := gtx
		in.Constraints.Min = image.Pt(full.X, 0)
		var l []layout.FlexChild
		for _, b := range bars {
			l = append(l, layout.Rigid(b), layout.Rigid(u.hr()))
		}
		d := layout.Flex{Axis: layout.Vertical}.Layout(in, l...)
		c := m.Stop()
		s.h = d.Size.Y
		size := image.Pt(full.X, s.h)
		shadow(gtx, size, 0)
		fill(gtx.Ops, u.p.bg, size)
		block_(gtx, &s.tag, size)
		c.Add(gtx.Ops)
		return
	}
	left := time.Until(s.until)
	near := u.mouse.Y < gtx.Dp(64) && u.mouse.Y >= 0
	if !near && left <= 0 {
		return
	}
	if left > 0 {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
	}
	w, h := gtx.Dp(46), gtx.Dp(32)
	t := op.Offset(image.Pt((full.X-w)/2, gtx.Dp(8))).Push(gtx.Ops)
	defer t.Pop()
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	shadow(gtx, image.Pt(w, h), 16)
	round(gtx.Ops, u.p.paper, image.Pt(w, h), h/2)
	u.btn("top/open", "Show the options", B{look: quiet, icon: func(gtx C) D {
		for i := range 3 {
			y := float32(3 + 5*i)
			stroke(gtx, u.p.ink, 1.8, f32.Pt(6, y), f32.Pt(22, y))
		}
		return D{Size: image.Pt(gtx.Dp(28), gtx.Dp(16))}
	}}, func() { s.open, s.h = true, 0 })(gtx)
}
