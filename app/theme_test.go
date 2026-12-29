package main

import (
	"image/color"
	"testing"
)

func contrast(a, b color.NRGBA) float64 {
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// Every hue must be readable in every shade.
func TestContrast(t *testing.T) {
	for h, l := range hues {
		if len(l) != len(shadeNames) {
			t.Errorf("%s has %d shades", h, len(l))
		}
		for s, p := range l {
			for _, x := range []struct {
				n    string
				a, b color.NRGBA
				min  float64
			}{{"ink on paper", p.ink, p.paper, 7}, {"ink on bg", p.ink, p.bg, 7}, {"dim on paper", p.dim, p.paper, 4.5}, {"dim on bg", p.dim, p.bg, 4.5}, {"accent on paper", p.accent, p.paper, 4.5}, {"accent on bg", p.accent, p.bg, 4.5},
				{"accent on tint", p.accent, p.tint, 4.5}, {"on accent", p.on, p.accent, 4.5}, {"error", p.err, p.paper, 4.5}} {
				if c := contrast(x.a, x.b); c < x.min {
					t.Errorf("%s %s: %s is %.2f", h, s, x.n, c)
				}
			}
		}
	}
	for _, c := range []uint32{0, 0xffffff, 0x2a4fc4, 0x981b3b, 0x6cc5ad, 0x808080} {
		if h, s, v := hsv(rgb(c)); fromHSV(h, s, v) != rgb(c) {
			t.Errorf("%06x came back as %v", c, fromHSV(h, s, v))
		}
	}
}
