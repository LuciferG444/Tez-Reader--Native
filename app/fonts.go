package main

import (
	"embed"

	"gioui.org/font"
	"gioui.org/font/opentype"
)

//go:embed fonts/*.ttf fonts/*.otf
var fontFiles embed.FS

// fonts are the ones that come with the app. Fonts of the system are found by
// the shaper itself.
func fonts() (out []font.FontFace) {
	l, _ := fontFiles.ReadDir("fonts")
	for _, f := range l {
		b, err := fontFiles.ReadFile("fonts/" + f.Name())
		if err != nil {
			continue
		}
		face, err := opentype.ParseCollection(b)
		if err != nil {
			continue
		}
		for _, x := range face {
			// The names are set here, so they do not depend on the file.
			switch f.Name() {
			case "Inter-Regular.otf":
				x.Font = font.Font{Typeface: "Inter"}
			case "Inter-SemiBold.otf":
				x.Font = font.Font{Typeface: "Inter", Weight: font.Bold}
			case "Literata-Regular.ttf":
				x.Font = font.Font{Typeface: "Literata"}
			case "Literata-Bold.ttf":
				x.Font = font.Font{Typeface: "Literata", Weight: font.Bold}
			case "Literata-Italic.ttf":
				x.Font = font.Font{Typeface: "Literata", Style: font.Italic}
			case "Literata-BoldItalic.ttf":
				x.Font = font.Font{Typeface: "Literata", Style: font.Italic, Weight: font.Bold}
			}
			out = append(out, x)
		}
	}
	return out
}
