package main

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

/* The small set of controls that every screen is made of. */

type (
	C = layout.Context
	D = layout.Dimensions
	W = layout.Widget
)

func rgb(x uint32) color.NRGBA {
	return color.NRGBA{R: uint8(x >> 16), G: uint8(x >> 8), B: uint8(x), A: 255}
}
func alpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

type palette struct {
	bg, paper, ink, dim, line, accent, on, tint, mark, err, star color.NRGBA
	dark                                                         bool
}

var themes = map[string]palette{
	"light": {rgb(0xf7f8f7), rgb(0xffffff), rgb(0x1d2321), rgb(0x5d6a65), rgb(0xdbe1de), rgb(0x0f6b57), rgb(0xffffff), rgb(0xe3f0ec), rgb(0xffe08a), rgb(0xa8321f), rgb(0xb7791f), false},
	"sepia": {rgb(0xece0c8), rgb(0xf5ecd9), rgb(0x3d3123), rgb(0x76654d), rgb(0xd9c9aa), rgb(0x8a4b17), rgb(0xffffff), rgb(0xeadabb), rgb(0xf3c969), rgb(0xa8321f), rgb(0xa8660f), false},
	"gray":  {rgb(0x3b3e3d), rgb(0x484c4a), rgb(0xe6e8e7), rgb(0xb4bab7), rgb(0x5d6260), rgb(0x8fdcc6), rgb(0x12231e), rgb(0x55605c), rgb(0x80692a), rgb(0xf2a39c), rgb(0xe9b949), true},
	"dark":  {rgb(0x181c1b), rgb(0x1f2423), rgb(0xd3dad7), rgb(0x8f9b96), rgb(0x323a38), rgb(0x6cc5ad), rgb(0x10201b), rgb(0x26352f), rgb(0x6b5a1d), rgb(0xf2a39c), rgb(0xe9b949), true},
	"black": {rgb(0x000000), rgb(0x000000), rgb(0xb9bfbc), rgb(0x7d8682), rgb(0x262b29), rgb(0x6cc5ad), rgb(0x04110d), rgb(0x14211d), rgb(0x5a4b16), rgb(0xf2a39c), rgb(0xe9b949), true},
}

// desks are the colors of Be a Writer: a cool desk, white paper and a blue
// pencil, so that writing feels like another room than reading.
var desks = map[string]palette{
	"light": {rgb(0xe9edf4), rgb(0xfdfdff), rgb(0x1b2234), rgb(0x586279), rgb(0xd0d7e4), rgb(0x2a4fc4), rgb(0xffffff), rgb(0xdfe6fa), rgb(0xffe08a), rgb(0xb9302a), rgb(0xb7791f), false},
	"sepia": {rgb(0xe9dfca), rgb(0xf9f3e6), rgb(0x33291d), rgb(0x6f604a), rgb(0xd7caaf), rgb(0x2f4fae), rgb(0xffffff), rgb(0xdcdfe6), rgb(0xf3c969), rgb(0xa8321f), rgb(0xa8660f), false},
	"gray":  {rgb(0x31353e), rgb(0x3c414c), rgb(0xe5e8f0), rgb(0xb0b7c6), rgb(0x545b6a), rgb(0xadbfff), rgb(0x0f1630), rgb(0x495372), rgb(0x80692a), rgb(0xff9f96), rgb(0xe9b949), true},
	"dark":  {rgb(0x0f131c), rgb(0x181d29), rgb(0xd3d9e6), rgb(0x8f99ae), rgb(0x2c3447), rgb(0x93abff), rgb(0x0f1630), rgb(0x232d4c), rgb(0x6b5a1d), rgb(0xff9087), rgb(0xe9b949), true},
	"black": {rgb(0x000000), rgb(0x0b0d13), rgb(0xb9c0cf), rgb(0x7f899e), rgb(0x232939), rgb(0x93abff), rgb(0x0f1630), rgb(0x192140), rgb(0x5a4b16), rgb(0xff9087), rgb(0xe9b949), true},
}

const bookFace = "Literata, Georgia, Nirmala UI, serif"

const uiFace = "Segoe UI, Inter, Nirmala UI, sans-serif"

// kit keeps the state of the controls by name, so that screens can be written
// as plain lists of controls.
type kit struct {
	th     *material.Theme
	p      palette
	clicks map[string]*widget.Clickable
	eds    map[string]*widget.Editor
	lists  map[string]*widget.List
	bars   map[string]*slider
	typing bool // a text field has the keyboard
	was    bool // the same, in the frame before
	mouse  image.Point
	focus  string // the field that gets the keyboard in the next frame
	menu   *menu
	later  func(func()) // runs a click before the next frame, as it may close what is being drawn
}

func newKit(sh *text.Shaper) *kit {
	th := material.NewTheme()
	th.Shaper = sh
	return &kit{th: th, p: themes["light"], clicks: map[string]*widget.Clickable{}, eds: map[string]*widget.Editor{}, lists: map[string]*widget.List{}, bars: map[string]*slider{}, later: func(f func()) { f() }}
}

func at[T any](m map[string]*T, k string) *T {
	v := m[k]
	if v == nil {
		v = new(T)
		m[k] = v
	}
	return v
}

/* ---------- text ---------- */

type T struct {
	size   unit.Sp
	bold   bool
	color  color.NRGBA
	lines  int
	align  text.Alignment
	italic bool
	serif  bool
}

func (k *kit) text(s string, t T) W {
	return func(gtx C) D {
		if t.size == 0 {
			t.size = 14
		}
		if t.color == (color.NRGBA{}) {
			t.color = k.p.ink
		}
		f := font.Font{Typeface: uiFace}
		if t.serif {
			f.Typeface = bookFace
		}
		if t.bold {
			f.Weight = font.Bold
		}
		if t.italic {
			f.Style = font.Italic
		}
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: t.color}.Add(gtx.Ops)
		c := m.Stop()
		return widget.Label{MaxLines: t.lines, Alignment: t.align, LineHeightScale: 1.35}.Layout(gtx, k.th.Shaper, f, t.size, s, c)
	}
}

func (k *kit) note(s string) W { return k.text(s, T{size: 13, color: k.p.dim}) }
func (k *kit) bad(s string) W  { return k.text(s, T{size: 13, color: k.p.err}) }
func (k *kit) h2(s string) W   { return k.text(s, T{size: 19, bold: true}) }
func (k *kit) h3(s string) W {
	return pad(10, 0, 0, 0, k.text(s, T{size: 15, bold: true}))
}
func (k *kit) label(s string) W { return k.text(s, T{size: 13, bold: true}) }

/* ---------- layout ---------- */

func pad(t, r, b, l unit.Dp, w W) W {
	return func(gtx C) D { return layout.Inset{Top: t, Right: r, Bottom: b, Left: l}.Layout(gtx, w) }
}

// stack puts controls below each other. Empty ones are left out.
func stack(gap unit.Dp, ws ...W) W {
	return func(gtx C) D {
		y, wide, first := 0, 0, true
		in := gtx
		in.Constraints.Min.Y = 0
		for _, w := range ws {
			if w == nil {
				continue
			}
			if !first {
				y += gtx.Dp(gap)
			}
			first = false
			in.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-y)
			t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			d := w(in)
			t.Pop()
			y += d.Size.Y
			wide = max(wide, d.Size.X)
		}
		return D{Size: gtx.Constraints.Constrain(image.Pt(wide, y))}
	}
}

// flow puts controls beside each other and goes to the next line when full.
func flow(gap unit.Dp, ws ...W) W {
	return func(gtx C) D {
		type item struct {
			call op.CallOp
			size image.Point
		}
		in := gtx
		in.Constraints.Min = image.Point{}
		g := gtx.Dp(gap)
		var row []item
		x, y, wide := 0, 0, 0
		put := func() {
			h := 0
			for _, i := range row {
				h = max(h, i.size.Y)
			}
			px := 0
			for _, i := range row {
				t := op.Offset(image.Pt(px, y+(h-i.size.Y)/2)).Push(gtx.Ops)
				i.call.Add(gtx.Ops)
				t.Pop()
				px += i.size.X + g
			}
			wide = max(wide, px-g)
			y += h
			row, x = nil, 0
		}
		for _, w := range ws {
			if w == nil {
				continue
			}
			m := op.Record(gtx.Ops)
			d := w(in)
			c := m.Stop()
			if len(row) > 0 && x+d.Size.X > gtx.Constraints.Max.X {
				put()
				y += g
			}
			row = append(row, item{c, d.Size})
			x += d.Size.X + g
		}
		if len(row) > 0 {
			put()
		}
		return D{Size: gtx.Constraints.Constrain(image.Pt(wide, y))}
	}
}

// ends puts one control at the left, taking the free space, and others at the
// right.
func ends(left W, right ...W) W {
	return func(gtx C) D {
		l := []layout.FlexChild{layout.Flexed(1, func(gtx C) D { gtx.Constraints.Min.Y = 0; return left(gtx) })}
		for _, w := range right {
			if w != nil {
				l = append(l, layout.Rigid(layout.Spacer{Width: 6}.Layout), layout.Rigid(w))
			}
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, l...)
	}
}

func wide(max unit.Dp, w W) W {
	return func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(max))
		gtx.Constraints.Min.X = min(gtx.Constraints.Min.X, gtx.Constraints.Max.X)
		return w(gtx)
	}
}

func fixed_(w unit.Dp, x W) W {
	return func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(w))
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return x(gtx)
	}
}

func fill(ops *op.Ops, c color.NRGBA, size image.Point) {
	paint.FillShape(ops, c, clip.Rect{Max: size}.Op())
}

func round(ops *op.Ops, c color.NRGBA, size image.Point, r int) {
	paint.FillShape(ops, c, clip.UniformRRect(image.Rectangle{Max: size}, r).Op(ops))
}

// box draws a control on a background with a border.
func box(bg, border color.NRGBA, r unit.Dp, w W) W {
	return func(gtx C) D {
		m := op.Record(gtx.Ops)
		d := w(gtx)
		c := m.Stop()
		if border.A > 0 {
			round(gtx.Ops, border, d.Size, gtx.Dp(r))
			t := op.Offset(image.Pt(1, 1)).Push(gtx.Ops)
			round(gtx.Ops, bg, d.Size.Sub(image.Pt(2, 2)), gtx.Dp(r)-1)
			t.Pop()
		} else if bg.A > 0 {
			round(gtx.Ops, bg, d.Size, gtx.Dp(r))
		}
		c.Add(gtx.Ops)
		return d
	}
}

func (k *kit) hr() W {
	return func(gtx C) D {
		s := image.Pt(gtx.Constraints.Max.X, 1)
		fill(gtx.Ops, k.p.line, s)
		return D{Size: s}
	}
}

// block keeps the pointer from reaching what lies below.
func block_(gtx C, tag event.Tag, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}}); !ok {
			break
		}
	}
}

// scroll is a list that scrolls when it does not fit.
func (k *kit) scroll(name string, gap unit.Dp, ws ...W) W {
	return func(gtx C) D {
		l := at(k.lists, name)
		l.Axis = layout.Vertical
		var keep []W
		for _, w := range ws {
			if w != nil {
				keep = append(keep, w)
			}
		}
		return k.list(l).Layout(gtx, len(keep), func(gtx C, i int) D {
			right := unit.Dp(12)
			if gap == 0 {
				right = 0
			}
			return layout.Inset{Bottom: gap, Right: right}.Layout(gtx, keep[i])
		})
	}
}

func (k *kit) list(l *widget.List) material.ListStyle {
	s := material.List(k.th, l)
	s.AnchorStrategy = material.Overlay
	s.Indicator.Color = alpha(k.p.dim, 110)
	s.Indicator.HoverColor = alpha(k.p.dim, 200)
	s.Indicator.MinorWidth = 7
	return s
}

/* ---------- buttons ---------- */

type look_ int

const (
	plain look_ = iota
	mainB       // the one that most people want
	quiet       // no border
	linkB       // underlined text
	rowB        // a full-width line in a list
	danger
)

type B struct {
	look  look_
	on    bool // shown as pressed
	off   bool // cannot be used
	size  unit.Sp
	icon  W
	small bool
	key   string   // shortcut shown beside the label
	hue   *palette // colors of its own for a main button
}

func (k *kit) btn(name, label string, b B, do func()) W {
	return func(gtx C) D {
		c := at(k.clicks, name)
		if b.off {
			gtx = gtx.Disabled()
		}
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			if do != nil {
				k.later(do)
			}
		}
		fg, bg, line := k.p.ink, color.NRGBA{}, k.p.line
		over := c.Hovered() && !b.off
		switch b.look {
		case mainB:
			fg, bg, line = k.p.on, k.p.accent, color.NRGBA{}
			if b.hue != nil {
				fg, bg = b.hue.on, b.hue.accent
			}
			if over {
				bg = mix(bg, k.p.ink, 40)
			}
		case quiet, rowB:
			line = color.NRGBA{}
			if over {
				bg = alpha(k.p.dim, 34)
			}
		case linkB:
			fg, line = k.p.accent, color.NRGBA{}
		case danger:
			fg, bg = k.p.err, k.p.paper
			if over {
				bg = mix(bg, k.p.dim, 28)
			}
		default:
			bg = k.p.paper
			if over {
				bg = mix(k.p.paper, k.p.dim, 28)
			}
		}
		if b.on {
			fg, bg = k.p.accent, k.p.tint
			if b.look == plain {
				line = k.p.accent
			}
		}
		if b.off {
			fg = alpha(fg, 110)
			if b.look == mainB {
				bg = alpha(bg, 110)
			}
		}
		size := b.size
		if size == 0 {
			size = 14
			if b.small || b.look == linkB {
				size = 13
			}
		}
		v, h := unit.Dp(7), unit.Dp(13)
		if b.small {
			v, h = 4, 9
		}
		if b.look == linkB {
			v, h = 2, 0
		}
		return c.Layout(gtx, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			if b.icon != nil {
				semantic.DescriptionOp(label).Add(gtx.Ops)
			}
			in := func(gtx C) D {
				if b.look == rowB {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				if b.icon != nil {
					return layout.Inset{Top: 7, Bottom: 7, Left: 9, Right: 9}.Layout(gtx, b.icon)
				}
				return layout.Inset{Top: v, Bottom: v, Left: h, Right: h}.Layout(gtx, func(gtx C) D {
					l := k.text(label, T{size: size, color: fg, bold: b.on && b.look == rowB, lines: 1})
					if b.key == "" {
						if b.look == linkB {
							gtx.Constraints.Min.X = 0
							d := l(gtx)
							y := d.Size.Y - gtx.Dp(2)
							paint.FillShape(gtx.Ops, alpha(fg, 120), clip.Rect{Min: image.Pt(0, y), Max: image.Pt(d.Size.X, y+1)}.Op())
							return d
						}
						return l(gtx)
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(l), layout.Rigid(layout.Spacer{Width: 7}.Layout), layout.Rigid(k.text(b.key, T{size: 11, color: alpha(fg, 150)})))
				})
			}
			r := unit.Dp(6)
			if b.look == rowB {
				r = 0
			}
			return box(bg, line, r, in)(gtx)
		})
	}
}

func mix(a, b color.NRGBA, n uint8) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8((int(x)*(255-int(n)) + int(y)*int(n)) / 255) }
	return color.NRGBA{R: f(a.R, b.R), G: f(a.G, b.G), B: f(a.B, b.B), A: 255}
}

type opt struct{ v, t string }

// seg is a choice between a few options that are all in view.
func (k *kit) seg(name string, opts []opt, val string, on func(string)) W {
	var l []W
	for _, o := range opts {
		l = append(l, k.btn(name+"/"+o.v, o.t, B{on: o.v == val}, func() { on(o.v) }))
	}
	return flow(6, l...)
}

func (k *kit) check(name, label string, val bool, on func(bool)) W {
	return func(gtx C) D {
		c := at(k.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			on(!val)
			val = !val
		}
		return c.Layout(gtx, func(gtx C) D {
			semantic.CheckBox.Add(gtx.Ops)
			semantic.SelectedOp(val).Add(gtx.Ops)
			semantic.DescriptionOp(label).Add(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(func(gtx C) D {
				s := image.Pt(gtx.Dp(18), gtx.Dp(18))
				bg, line := k.p.paper, k.p.dim
				if val {
					bg, line = k.p.accent, k.p.accent
				}
				box(bg, line, 4, func(C) D { return D{Size: s} })(gtx)
				if val {
					stroke(gtx, k.p.on, 2, f32.Pt(4.5, 9.5), f32.Pt(8, 13), f32.Pt(14, 5.5))
				}
				return D{Size: s}
			}), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Flexed(1, func(gtx C) D { gtx.Constraints.Min.X = 0; return k.text(label, T{})(gtx) }))
		})
	}
}

// stroke draws a line through points given in dp.
func stroke(gtx C, c color.NRGBA, w float32, pts ...f32.Point) {
	s := gtx.Metric.PxPerDp
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(pts[0].Mul(s))
	for _, q := range pts[1:] {
		p.LineTo(q.Mul(s))
	}
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: w * s}.Op())
}

func (k *kit) cross() W {
	return func(gtx C) D {
		stroke(gtx, k.p.ink, 1.8, f32.Pt(3, 3), f32.Pt(13, 13))
		stroke(gtx, k.p.ink, 1.8, f32.Pt(13, 3), f32.Pt(3, 13))
		return D{Size: image.Pt(gtx.Dp(16), gtx.Dp(16))}
	}
}

func (k *kit) dots() W {
	return func(gtx C) D {
		for i := range 3 {
			c := image.Pt(gtx.Dp(8), gtx.Dp(unit.Dp(3+5*i)))
			r := gtx.Dp(2)
			paint.FillShape(gtx.Ops, k.p.ink, clip.Ellipse{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r, r))}.Op(gtx.Ops))
		}
		return D{Size: image.Pt(gtx.Dp(16), gtx.Dp(16))}
	}
}

func (k *kit) flag(on bool) W {
	return func(gtx C) D {
		pts := []f32.Point{f32.Pt(4, 2), f32.Pt(12, 2), f32.Pt(12, 14), f32.Pt(8, 10.5), f32.Pt(4, 14), f32.Pt(4, 1.2)}
		c := k.p.ink
		if on {
			c = k.p.accent
			s := gtx.Metric.PxPerDp
			var p clip.Path
			p.Begin(gtx.Ops)
			p.MoveTo(pts[0].Mul(s))
			for _, q := range pts[1:5] {
				p.LineTo(q.Mul(s))
			}
			p.Close()
			paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
		}
		stroke(gtx, c, 1.6, pts...)
		return D{Size: image.Pt(gtx.Dp(16), gtx.Dp(16))}
	}
}

// star draws one rating star.
func star(gtx C, c color.NRGBA, size unit.Dp) D {
	s := float32(gtx.Dp(size))
	var p clip.Path
	p.Begin(gtx.Ops)
	for i, q := range [10]f32.Point{{X: .5, Y: .04}, {X: .62, Y: .36}, {X: .97, Y: .38}, {X: .7, Y: .59}, {X: .79, Y: .93}, {X: .5, Y: .74}, {X: .21, Y: .93}, {X: .3, Y: .59}, {X: .03, Y: .38}, {X: .38, Y: .36}} {
		if i == 0 {
			p.MoveTo(q.Mul(s))
		} else {
			p.LineTo(q.Mul(s))
		}
	}
	p.Close()
	paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
	return D{Size: image.Pt(int(s), int(s))}
}

func (k *kit) stars(name string, n int, on func(int)) W {
	var l []W
	for i := 1; i <= 5; i++ {
		w := func(gtx C) D {
			c := k.p.line
			if i <= n {
				c = k.p.star
			}
			if on == nil {
				return star(gtx, c, 13)
			}
			return star(gtx, c, 24)
		}
		if on != nil {
			in := w
			w = func(gtx C) D {
				c := at(k.clicks, name+"/"+string(rune('0'+i)))
				for c.Clicked(gtx) {
					gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
					if i == n {
						on(0)
					} else {
						on(i)
					}
				}
				return c.Layout(gtx, func(gtx C) D { pointer.CursorPointer.Add(gtx.Ops); return in(gtx) })
			}
		}
		l = append(l, w)
	}
	gap := unit.Dp(5)
	if on == nil {
		gap = 1
	}
	return flow(gap, l...)
}

/* ---------- text fields ---------- */

type F struct {
	hint   string
	tall   unit.Dp // more than one line
	secret bool
	enter  func()
	change func(string)
	width  unit.Dp
}

func (k *kit) field(name string, f F) W {
	return func(gtx C) D {
		e := at(k.eds, name)
		e.SingleLine, e.Submit = f.tall == 0, f.tall == 0
		if f.secret {
			e.Mask = '•'
		}
		if k.focus == name {
			gtx.Execute(key.FocusCmd{Tag: e})
			from := 0 // a short value is replaced by typing, a long text is not
			if f.tall > 0 {
				from = e.Len()
			}
			e.SetCaret(e.Len(), from)
			k.focus = ""
		}
		for {
			ev, ok := e.Update(gtx)
			if !ok {
				break
			}
			switch ev.(type) {
			case widget.ChangeEvent:
				if f.change != nil {
					f.change(e.Text())
				}
			case widget.SubmitEvent:
				if f.enter != nil {
					f.enter()
				}
			}
		}
		on := gtx.Focused(e)
		k.typing = k.typing || on
		line := k.p.line
		if on {
			line = k.p.accent
		}
		if f.width > 0 {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(f.width))
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(k.p.paper, line, 6, func(gtx C) D {
			return layout.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				if f.tall > 0 {
					gtx.Constraints.Max.Y = gtx.Dp(f.tall)
					gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				}
				s := material.Editor(k.th, e, f.hint)
				s.Font.Typeface = uiFace
				s.TextSize, s.LineHeightScale = 14, 1.35
				s.Color, s.HintColor, s.SelectionColor = k.p.ink, k.p.dim, alpha(k.p.accent, 90)
				return s.Layout(gtx)
			})
		})(gtx)
	}
}

func (k *kit) value(name string) string { return at(k.eds, name).Text() }

// put sets a field's text without a change event.
func (k *kit) put(name, s string) {
	if e := at(k.eds, name); e.Text() != s {
		e.SetText(s)
	}
}

func (k *kit) labeled(label string, w W) W { return stack(5, k.label(label), w) }

/* ---------- slider ---------- */

type slider struct {
	f    widget.Float
	init bool
}

func (k *kit) slide(name string, val, lo, hi, step float32, on func(float32)) W {
	return func(gtx C) D {
		s := at(k.bars, name)
		if !s.f.Dragging() {
			s.f.Value = (val - lo) / (hi - lo)
		}
		if s.f.Update(gtx) {
			v := lo + s.f.Value*(hi-lo)
			v = float32(int(v/step+0.5)) * step
			if v != val {
				on(v)
			}
		}
		st := material.Slider(k.th, &s.f)
		st.Color = k.p.accent
		return st.Layout(gtx)
	}
}

func (k *kit) progress(frac float32, h unit.Dp) W {
	return func(gtx C) D {
		s := image.Pt(gtx.Constraints.Max.X, gtx.Dp(h))
		round(gtx.Ops, k.p.line, s, s.Y/2)
		if frac > 0 {
			round(gtx.Ops, k.p.accent, image.Pt(max(s.Y, int(float32(s.X)*min(frac, 1))), s.Y), s.Y/2)
		}
		return D{Size: s}
	}
}

/* ---------- menus ---------- */

type entry struct {
	label, key string
	do         func() // without it, the line is a heading, or a rule if empty
	on         bool
}

type menu struct {
	at    image.Point
	items []entry
	size  image.Point
	tag   bool
	list  widget.List
}

func (k *kit) open(items []entry) { k.menu = &menu{at: k.mouse, items: items} }

// pick is a button that opens a list of options.
func (k *kit) pick(name string, opts []opt, val string, on func(string)) W {
	cur := val
	for _, o := range opts {
		if o.v == val {
			cur = o.t
		}
	}
	return func(gtx C) D {
		c := at(k.clicks, name)
		for c.Clicked(gtx) {
			gtx.Execute(op.InvalidateCmd{}) // what this changes may be drawn already
			var l []entry
			for _, o := range opts {
				if strings.HasPrefix(o.v, "#") { // a heading
					l = append(l, entry{label: o.t})
					continue
				}
				l = append(l, entry{label: o.t, on: o.v == val, do: func() { on(o.v) }})
			}
			k.open(l)
		}
		return c.Layout(gtx, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return box(k.p.paper, k.p.line, 6, pad(7, 10, 7, 10, func(gtx C) D {
				return ends(k.text(cur, T{lines: 1}), func(gtx C) D {
					stroke(gtx, k.p.dim, 1.6, f32.Pt(2, 5), f32.Pt(6, 9), f32.Pt(10, 5))
					return D{Size: image.Pt(gtx.Dp(12), gtx.Dp(14))}
				})(gtx)
			}))(gtx)
		})
	}
}

func (k *kit) drawMenu(gtx C) {
	m := k.menu
	if m == nil {
		return
	}
	full := gtx.Constraints.Max
	// A click beside the menu closes it.
	shut := false
	area := clip.Rect{Max: full}.Push(gtx.Ops)
	event.Op(gtx.Ops, &m.tag)
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &m.tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := e.(pointer.Event); ok {
			shut = true
		}
	}
	area.Pop()
	m.list.Axis = layout.Vertical
	rec := op.Record(gtx.Ops)
	in := gtx
	in.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(300), min(full.Y-gtx.Dp(16), gtx.Dp(520)))}
	in.Constraints.Min.X = gtx.Dp(200)
	d := box(k.p.paper, k.p.line, 8, func(gtx C) D {
		return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx C) D {
			// All lines share the width of the widest one.
			w := gtx.Constraints.Min.X
			if len(m.items) < 60 {
				for _, i := range m.items {
					r := op.Record(gtx.Ops)
					g := gtx
					g.Constraints.Min = image.Point{}
					x := k.text(i.label+"   "+i.key, T{lines: 1})(g)
					r.Stop()
					w = max(w, min(gtx.Constraints.Max.X, x.Size.X+gtx.Dp(44)))
				}
			} else {
				w = gtx.Constraints.Max.X
			}
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			gtx.Constraints.Min.Y = 0
			return k.list(&m.list).Layout(gtx, len(m.items), func(gtx C, i int) D {
				x := m.items[i]
				switch {
				case x.do == nil && x.label == "":
					return pad(5, 0, 5, 0, k.hr())(gtx)
				case x.do == nil:
					return pad(7, 13, 3, 13, k.text(x.label, T{size: 12, color: k.p.dim, bold: true}))(gtx)
				}
				return k.btn("menu/"+string(rune(0x100+i)), x.label, B{look: rowB, on: x.on, key: x.key}, func() {
					if k.menu == m {
						k.menu = nil
					}
					x.do()
				})(gtx)
			})
		})
	})(in)
	call := rec.Stop()
	p := m.at.Add(image.Pt(0, gtx.Dp(6)))
	p.X = max(4, min(p.X-gtx.Dp(12), full.X-d.Size.X-4))
	p.Y = max(4, min(p.Y, full.Y-d.Size.Y-4))
	t := op.Offset(p).Push(gtx.Ops)
	shadow(gtx, d.Size, 8)
	block_(gtx, m, d.Size)
	call.Add(gtx.Ops)
	t.Pop()
	if shut && k.menu == m {
		k.menu = nil
	}
}

func shadow(gtx C, size image.Point, r unit.Dp) {
	for i := range 4 {
		e := gtx.Dp(unit.Dp(2 + 2*i))
		t := op.Offset(image.Pt(-e, -e+gtx.Dp(2))).Push(gtx.Ops)
		round(gtx.Ops, color.NRGBA{A: 14}, size.Add(image.Pt(2*e, 2*e)), gtx.Dp(r)+e)
		t.Pop()
	}
}
