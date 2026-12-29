package main

import (
	"image"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

/* In full screen the bars at the top are hidden. A small handle in the middle
   of the top edge brings them back and hides them again. The page moves down
   to make room, so they never cover any text. The handle comes up when the
   mouse is near the edge or the page moves up. */

// These strips stay free of text, for the handle.
const (
	topRead  unit.Dp = 16
	topWrite unit.Dp = 11
)

type topState struct {
	open  bool
	until time.Time // how long the handle stays after the page moved up
	h     int       // of the bars
	been  bool      // the mouse was on them, so leaving closes them
}

// peek shows the handle for a moment.
func (u *ui) peek() {
	if u.full {
		u.top.until = time.Now().Add(2500 * time.Millisecond)
	}
}

// shutTop hides the options once this frame is done with its events.
func (u *ui) shutTop() {
	if u.top.open {
		u.later(func() { u.top.open = false })
	}
}

// topBars are the bars of a screen, or nothing while they are hidden.
func (u *ui) topBars(bars ...W) W {
	return func(gtx C) D {
		if u.full && !u.top.open {
			return D{}
		}
		var l []W
		for _, b := range bars {
			l = append(l, b, u.hr())
		}
		d := stack(0, l...)(gtx)
		u.top.h = d.Size.Y
		return d
	}
}

// fullTop draws the handle in its strip.
func (u *ui) fullTop(gtx C, strip unit.Dp) {
	s := &u.top
	if !u.full {
		*s = topState{}
		return
	}
	y := 0
	if s.open {
		y = s.h
		if u.mouse.Y <= s.h+gtx.Dp(40) {
			s.been = true
		} else if s.been && u.menu == nil && u.dlg == nil {
			u.shutTop()
		}
	} else {
		s.been = false
		left := time.Until(s.until)
		if near := u.mouse.Y < gtx.Dp(64) && u.mouse.Y >= 0; !near && left <= 0 {
			return
		}
		if left > 0 {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
		}
	}
	size := image.Pt(gtx.Dp(150), gtx.Dp(strip))
	defer op.Offset(image.Pt((gtx.Constraints.Max.X-size.X)/2, y)).Push(gtx.Ops).Pop()
	c := at(u.clicks, "top/open")
	for c.Clicked(gtx) {
		gtx.Execute(op.InvalidateCmd{})
		u.later(func() { s.open, s.been = !s.open, true })
	}
	gtx.Constraints = layout.Exact(size)
	c.Layout(gtx, func(gtx C) D {
		semantic.DescriptionOp("Show or hide the options").Add(gtx.Ops)
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		bar, ink := image.Pt(gtx.Dp(44), gtx.Dp(4)), alpha(u.p.ink, 82)
		if c.Hovered() {
			bar.X, ink = gtx.Dp(64), u.p.accent
		}
		defer op.Offset(image.Pt((size.X-bar.X)/2, (size.Y-bar.Y)/2)).Push(gtx.Ops).Pop()
		round(gtx.Ops, ink, bar, bar.Y/2)
		return D{Size: size}
	})
}
