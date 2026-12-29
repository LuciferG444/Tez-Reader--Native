package main

import (
	"image"
	"image/color"
)

// opaque drops transparency when all of a picture would be invisible.
func opaque(m image.Image) image.Image {
	b := m.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := m.At(x, y).RGBA(); a > 0 {
				return m
			}
		}
	}
	o := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA)
			if n, ok := m.(*image.NRGBA); ok {
				c = n.NRGBAAt(x, y)
			}
			c.A = 255
			o.SetNRGBA(x, y, c)
		}
	}
	return o
}
