package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
)

/* The colors of the app: one of three hues, each in five shades from light to
   black. They are the same on every screen. */

var (
	hueNames   = []opt{{"blue", "Blue"}, {"green", "Green"}, {"red", "Red"}}
	shadeNames = []opt{{"light", "Light"}, {"sepia", "Sepia"}, {"gray", "Gray"}, {"dark", "Dark"}, {"black", "Black"}}
	shades     = hues["green"]
)

// bg, paper, ink, dim, line, accent, on the accent, tint, marked words, error, star
var hues = map[string]map[string]palette{
	"green": {
		"light": {rgb(0xf7f8f7), rgb(0xffffff), rgb(0x1d2321), rgb(0x5d6a65), rgb(0xdbe1de), rgb(0x0f6b57), rgb(0xffffff), rgb(0xe3f0ec), rgb(0xffe08a), rgb(0xa8321f), rgb(0xb7791f), false},
		"sepia": {rgb(0xece0c8), rgb(0xf5ecd9), rgb(0x3d3123), rgb(0x685840), rgb(0xd9c9aa), rgb(0x2b6147), rgb(0xffffff), rgb(0xdfdfbf), rgb(0xf3c969), rgb(0x9c2c1a), rgb(0xa8660f), false},
		"gray":  {rgb(0x3b3e3d), rgb(0x484c4a), rgb(0xe6e8e7), rgb(0xb9bfbc), rgb(0x5d6260), rgb(0x8fdcc6), rgb(0x12231e), rgb(0x4b5752), rgb(0x80692a), rgb(0xf6b1aa), rgb(0xe9b949), true},
		"dark":  {rgb(0x181c1b), rgb(0x1f2423), rgb(0xd3dad7), rgb(0x8f9b96), rgb(0x323a38), rgb(0x6cc5ad), rgb(0x10201b), rgb(0x26352f), rgb(0x6b5a1d), rgb(0xf2a39c), rgb(0xe9b949), true},
		"black": {rgb(0x000000), rgb(0x000000), rgb(0xb9bfbc), rgb(0x7d8682), rgb(0x262b29), rgb(0x6cc5ad), rgb(0x04110d), rgb(0x14211d), rgb(0x5a4b16), rgb(0xf2a39c), rgb(0xe9b949), true},
	},
	"blue": {
		"light": {rgb(0xeef1f7), rgb(0xfdfdff), rgb(0x1b2234), rgb(0x586279), rgb(0xd0d7e4), rgb(0x2a4fc4), rgb(0xffffff), rgb(0xdfe6fa), rgb(0xffe08a), rgb(0xb02c26), rgb(0xb7791f), false},
		"sepia": {rgb(0xe9dfca), rgb(0xf9f3e6), rgb(0x33291d), rgb(0x67583f), rgb(0xd7caaf), rgb(0x2f4fae), rgb(0xffffff), rgb(0xdcdfe6), rgb(0xf3c969), rgb(0x9c2c1a), rgb(0xa8660f), false},
		"gray":  {rgb(0x31353e), rgb(0x3c414c), rgb(0xe5e8f0), rgb(0xb0b7c6), rgb(0x545b6a), rgb(0xadbfff), rgb(0x0f1630), rgb(0x424b67), rgb(0x80692a), rgb(0xffa59d), rgb(0xe9b949), true},
		"dark":  {rgb(0x0f131c), rgb(0x181d29), rgb(0xd3d9e6), rgb(0x8f99ae), rgb(0x2c3447), rgb(0x93abff), rgb(0x0f1630), rgb(0x232d4c), rgb(0x6b5a1d), rgb(0xff9087), rgb(0xe9b949), true},
		"black": {rgb(0x000000), rgb(0x0b0d13), rgb(0xb9c0cf), rgb(0x7f899e), rgb(0x232939), rgb(0x93abff), rgb(0x0f1630), rgb(0x192140), rgb(0x5a4b16), rgb(0xff9087), rgb(0xe9b949), true},
	},
	"red": {
		"light": {rgb(0xf9f5f5), rgb(0xffffff), rgb(0x271a1d), rgb(0x6d5a5e), rgb(0xe6dadc), rgb(0x981b3b), rgb(0xffffff), rgb(0xf8e4e9), rgb(0xffe08a), rgb(0xa04300), rgb(0xb7791f), false},
		"sepia": {rgb(0xece0c8), rgb(0xf7eedd), rgb(0x3d3123), rgb(0x685840), rgb(0xd9c9aa), rgb(0x8c2136), rgb(0xffffff), rgb(0xf0dac8), rgb(0xf3c969), rgb(0x8a3d00), rgb(0xa8660f), false},
		"gray":  {rgb(0x3e3a3b), rgb(0x4b4748), rgb(0xede7e8), rgb(0xc2b8ba), rgb(0x635c5e), rgb(0xffb9c5), rgb(0x360c17), rgb(0x664f55), rgb(0x80692a), rgb(0xffbd8a), rgb(0xe9b949), true},
		"dark":  {rgb(0x1b1718), rgb(0x242021), rgb(0xddd4d6), rgb(0xa39599), rgb(0x3b3335), rgb(0xf58fa5), rgb(0x2b0a12), rgb(0x40262d), rgb(0x6b5a1d), rgb(0xf6ab73), rgb(0xe9b949), true},
		"black": {rgb(0x000000), rgb(0x0c0909), rgb(0xc3b9bb), rgb(0x8b7f82), rgb(0x2e2628), rgb(0xf58fa5), rgb(0x2b0a12), rgb(0x31181e), rgb(0x5a4b16), rgb(0xf6ab73), rgb(0xe9b949), true},
	},
}

func paletteOf(shade, hue string) palette { return hues[hue][shade] }

func (u *ui) setShade(v string) { u.set.Theme, u.set.Paper, u.set.Ink = v, "", ""; u.look() }
func (u *ui) setHue(v string)   { u.set.Color = v; u.look() }

func (u *ui) themeMenu() []entry {
	l := []entry{{label: "App color"}}
	for _, o := range hueNames {
		l = append(l, entry{label: o.t, on: u.set.Color == o.v, dot: paletteOf(u.set.Theme, o.v).accent, do: func() { u.setHue(o.v) }})
	}
	l = append(l, entry{}, entry{label: "Light or dark"})
	for _, o := range shadeNames {
		p := paletteOf(o.v, u.set.Color)
		l = append(l, entry{label: o.t, on: u.set.Theme == o.v, dot: mix(p.paper, p.ink, 60), do: func() { u.setShade(o.v) }})
	}
	return append(l, entry{}, entry{label: "Font and colors…", do: func() { u.panelOr("look") }})
}

func (u *ui) colorBtns() W {
	var l []W
	for _, o := range hueNames {
		l = append(l, u.btn("hue/"+o.v, o.t, B{on: u.set.Color == o.v, dot: paletteOf(u.set.Theme, o.v).accent}, func() { u.setHue(o.v) }))
	}
	return flow(6, l...)
}

// themeIcon is a disc in the app's color, half light and half dark.
func (u *ui) themeIcon() W {
	return func(gtx C) D {
		s := gtx.Dp(14)
		disc := clip.Ellipse{Max: image.Pt(s, s)}
		paint.FillShape(gtx.Ops, u.p.accent, disc.Op(gtx.Ops))
		in := gtx.Dp(2)
		a := clip.Rect{Min: image.Pt(s/2, 0), Max: image.Pt(s, s)}.Push(gtx.Ops)
		paint.FillShape(gtx.Ops, u.p.bg, clip.Ellipse{Min: image.Pt(in, in), Max: image.Pt(s-in, s-in)}.Op(gtx.Ops))
		a.Pop()
		return D{Size: image.Pt(s, s)}
	}
}

// sample shows the choices when no novel is open.
func (u *ui) sample() W {
	return func(gtx C) D {
		paper, ink := (&reader{u: u}).colors()
		return box(paper, u.p.line, 8, pad(14, 18, 14, 18, func(gtx C) D {
			t := (&reader{u: u}).typeset(gtx, gtx.Constraints.Max.X, ink)
			p := t.set(u.fo.sh, &block{Align: text.Start, Spans: []span{{Text: "The rain had stopped before dawn. She folded the letter twice and put it back where she had found it."}}})
			p.call.Add(gtx.Ops)
			return D{Size: image.Pt(gtx.Constraints.Max.X, p.size.Y)}
		}))(gtx)
	}
}

/* ---------- any color ---------- */

func hsv(c color.NRGBA) (h, s, v float32) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	switch {
	case d == 0:
	case hi == r:
		h = float32(math.Mod((g-b)/d+6, 6) * 60)
	case hi == g:
		h = float32((b-r)/d+2) * 60
	default:
		h = float32((r-g)/d+4) * 60
	}
	if hi > 0 {
		s = float32(d / hi)
	}
	return h, s, float32(hi)
}

func fromHSV(h, s, v float32) color.NRGBA {
	f := func(n float64) uint8 {
		k := math.Mod(n+float64(h)/60, 6)
		x := float64(v) - float64(v)*float64(s)*max(0, min(k, 4-k, 1))
		return uint8(x*255 + 0.5)
	}
	return color.NRGBA{R: f(5), G: f(3), B: f(1), A: 255}
}

func (u *ui) colorBox(val string, start color.NRGBA, on func(string)) {
	was := val
	c, ok := hex(val)
	if !ok {
		c = start
	}
	h, s, v := hsv(c)
	name := func(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	u.put("color/hex", name(c))
	put := func() { c = fromHSV(h, s, v); u.put("color/hex", name(c)); on(name(c)) }
	typed := func(t string) {
		if t = strings.TrimSpace(t); len(t) == 6 {
			t = "#" + t
		}
		if x, ok := hex(t); ok && len(t) == 7 {
			c = x
			h, s, v = hsv(c)
			on(name(c))
		}
	}
	back := u.panelBack()
	u.show(380, back, func() []W {
		return []W{u.h2("Any color"), func(gtx C) D {
			s := image.Pt(gtx.Constraints.Max.X, gtx.Dp(54))
			round(gtx.Ops, u.p.line, s, gtx.Dp(8))
			defer clip.UniformRRect(image.Rectangle{Min: image.Pt(1, 1), Max: s.Sub(image.Pt(1, 1))}, gtx.Dp(7)).Push(gtx.Ops).Pop()
			fill(gtx.Ops, c, s)
			return D{Size: s}
		}, u.labeled("Hue", stack(0, rainbow, u.slide("color/h", h, 0, 359, 1, func(x float32) { h = x; put() }))),
			u.labeled("Strength", u.slide("color/s", s, 0, 1, 0.01, func(x float32) { s = x; put() })),
			u.labeled("Brightness", u.slide("color/v", v, 0, 1, 0.01, func(x float32) { v = x; put() })),
			u.labeled("Code", u.field("color/hex", F{width: 130, change: typed})),
			flow(8, u.btn("color/ok", "Done", B{look: mainB}, back), u.btn("color/no", "Cancel", B{}, func() { on(was); back() }))}
	})
}

// panelBack closes a dialog that was opened from Font and colors, and shows that
// again when it was a dialog itself.
func (u *ui) panelBack() func() {
	if u.dlg != nil {
		return func() { u.panelOr("look") }
	}
	return u.shut
}

func rainbow(gtx C) D {
	s := image.Pt(gtx.Constraints.Max.X, gtx.Dp(8))
	defer clip.UniformRRect(image.Rectangle{Max: s}, gtx.Dp(4)).Push(gtx.Ops).Pop()
	for i := range 6 {
		a, b := s.X*i/6, s.X*(i+1)/6
		t := clip.Rect{Min: image.Pt(a, 0), Max: image.Pt(b, s.Y)}.Push(gtx.Ops)
		paint.LinearGradientOp{Stop1: f32.Pt(float32(a), 0), Color1: fromHSV(float32(i)*60, 1, 1), Stop2: f32.Pt(float32(b), 0), Color2: fromHSV(float32(i+1)*60, 1, 1)}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		t.Pop()
	}
	return D{Size: s}
}
