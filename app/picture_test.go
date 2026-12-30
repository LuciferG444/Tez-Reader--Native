package main

import (
	"encoding/base64"
	"testing"
)

// White, black and a red, saved as WebP.
const stripes = "UklGRkoAAABXRUJQVlA4ID4AAAAQAgCdASowABAAAAAAJYwB2APwA/QACIfgAP7/3t2Q//vrkI/+ESv//+o1fqgN//UbP//+w2Hg/Egf/2D4AA=="

func TestWebPColors(t *testing.T) {
	b, _ := base64.StdEncoding.DecodeString(stripes)
	m, err := decode(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][3]int{{255, 255, 255}, {0, 0, 0}, {200, 40, 40}} {
		r, g, b, _ := m.At(i*16+8, 8).RGBA()
		for j, v := range []uint32{r, g, b} {
			if d := int(v>>8) - want[j]; d < -4 || d > 4 {
				t.Errorf("color %d is %d %d %d, want %v", i, r>>8, g>>8, b>>8, want)
				break
			}
		}
	}
}
