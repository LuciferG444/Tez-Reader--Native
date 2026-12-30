package main

import (
	"bytes"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/text"
	fontapi "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"

	"tezreader/server"
)

//go:embed fonts/*.ttf fonts/*.otf
var fontFiles embed.FS

// cut is one file of a font. A weight of 0 means that the file holds every weight.
type cut struct {
	file   string
	italic bool
	weight int
	own    string // the path of a file that the reader added
}

// family is a font to read with.
type family struct {
	name, note string
	own        bool
	cuts       []cut
}

func vary(name, note, file string, italic bool) family {
	f := family{name: name, note: note, cuts: []cut{{file: file + ".ttf"}}}
	if italic {
		f.cuts = append(f.cuts, cut{file: file + "-Italic.ttf", italic: true})
	}
	return f
}

// These come with the app.
var bundled = []family{
	vary("Literata", "", "Literata", true),
	vary("Lora", "", "Lora", true),
	{name: "Merriweather", cuts: []cut{{file: "Merriweather-Light.ttf", weight: 300}, {file: "Merriweather-Regular.ttf", weight: 400}, {file: "Merriweather-Bold.ttf", weight: 700}, {file: "Merriweather-Black.ttf", weight: 900},
		{file: "Merriweather-LightItalic.ttf", weight: 300, italic: true}, {file: "Merriweather-Italic.ttf", weight: 400, italic: true}, {file: "Merriweather-BoldItalic.ttf", weight: 700, italic: true}, {file: "Merriweather-BlackItalic.ttf", weight: 900, italic: true}}},
	vary("Source Serif", "", "SourceSerif", true),
	vary("Open Sans", "", "OpenSans", true),
	vary("Atkinson Hyperlegible", "clear letters", "Atkinson", true),
	{name: "OpenDyslexic", note: "for dyslexia", cuts: []cut{{file: "OpenDyslexic-Regular.otf", weight: 400}, {file: "OpenDyslexic-Bold.otf", weight: 700}, {file: "OpenDyslexic-Italic.otf", weight: 400, italic: true}, {file: "OpenDyslexic-BoldItalic.otf", weight: 700, italic: true}}},
	vary("Noto Serif Devanagari", "Hindi, हिन्दी", "Devanagari", false),
}

// systemFonts are looked for on the computer.
func systemFonts() []string {
	if runtime.GOOS == "windows" {
		return []string{"Georgia", "Cambria", "Sitka Text", "Palatino Linotype", "Segoe UI", "Verdana", "Nirmala UI"}
	}
	return []string{"Noto Serif", "DejaVu Serif", "Noto Sans", "DejaVu Sans"}
}

const (
	defaultFont = "Literata"
	fallbacks   = ", Literata, Nirmala UI, Noto Serif, serif"
)

// cutFace is one weight of a font. The shaper tells faces apart by their font,
// so each weight has a copy of its own.
type cutFace struct {
	f *fontapi.Font
	v []fontapi.Variation
}

func (c cutFace) Face() *fontapi.Face {
	f := *c.f
	x := fontapi.NewFace(&f)
	if len(c.v) > 0 {
		x.SetVariations(c.v)
	}
	return x
}

var parsed = map[string]*fontapi.Font{} // by file; used by the window's goroutine only

func (c cut) load() (*fontapi.Font, error) {
	key := c.file + "|" + c.own
	if f := parsed[key]; f != nil {
		return f, nil
	}
	var b []byte
	var err error
	if c.own != "" {
		b, err = os.ReadFile(c.own)
	} else {
		b, err = fontFiles.ReadFile("fonts/" + c.file)
	}
	if err != nil {
		return nil, err
	}
	f, err := parseFont(b)
	if err == nil {
		parsed[key] = f
	}
	return f, err
}

func parseFont(b []byte) (f *fontapi.Font, err error) {
	defer func() {
		if recover() != nil {
			f, err = nil, errors.New("this font file is damaged")
		}
	}()
	l, err := opentype.NewLoader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return fontapi.NewFont(l)
}

// face gives the cut that is nearest to a weight, under a name for the shaper.
func (f family) face(as font.Font, weight int) (out font.FontFace, exact, ok bool) {
	var best cut
	dist := 1 << 30
	for _, c := range f.cuts {
		d := abs(c.weight - weight)
		if c.weight == 0 {
			d = 0
		}
		if c.italic == (as.Style == font.Italic) && d < dist {
			best, dist = c, d
		}
	}
	if dist == 1<<30 {
		return
	}
	x, err := best.load()
	if err != nil {
		return
	}
	c := cutFace{f: x}
	if best.weight == 0 {
		c.v = []fontapi.Variation{{Tag: opentype.MustNewTag("wght"), Value: float32(weight)}, {Tag: opentype.MustNewTag("opsz"), Value: 14}}
	}
	return font.FontFace{Font: as, Face: c}, dist < 200, true
}

// fonts are the ones for the app's own texts. Fonts of the system are found by
// the shaper itself.
func fonts() (out []font.FontFace) {
	add := func(f family, l ...font.Font) {
		for _, as := range l {
			if x, _, ok := f.face(as, 400+int(as.Weight)); ok {
				out = append(out, x)
			}
		}
	}
	add(family{cuts: []cut{{file: "Inter-Regular.otf", weight: 400}, {file: "Inter-SemiBold.otf", weight: 700}}}, font.Font{Typeface: "Inter"}, font.Font{Typeface: "Inter", Weight: font.Bold})
	lit := font.Font{Typeface: "Literata"}
	add(bundled[0], lit, font.Font{Typeface: lit.Typeface, Weight: font.Bold}, font.Font{Typeface: lit.Typeface, Style: font.Italic}, font.Font{Typeface: lit.Typeface, Style: font.Italic, Weight: font.Bold})
	return out
}

// fontState is the font to read with, and the shaper that knows it.
type fontState struct {
	own   []family
	sh    *text.Shaper // for the text of novels
	list  *text.Shaper // knows every font, for the list of them
	key   string
	face  string // for typeset.Face
	heavy int    // for typeset.Weight
	fake  [2]bool
}

// families lists every font that can be chosen: your own first.
func (u *ui) families() []family {
	l := slices.Clone(u.fo.own)
	l = append(l, bundled...)
	for _, n := range systemFonts() {
		l = append(l, family{name: n})
	}
	return l
}

func (u *ui) fontNow() family {
	l := u.families()
	i := slices.IndexFunc(l, func(f family) bool { return f.name == u.set.Font })
	if i < 0 {
		return bundled[0]
	}
	return l[i]
}

// readFonts finds the font files that the reader added.
func (u *ui) readFonts() {
	dir := filepath.Join(filepath.Dir(u.file), "fonts")
	u.fo.own, u.fo.list, u.fo.key = nil, nil, ""
	for k := range parsed {
		if !strings.HasSuffix(k, "|") {
			delete(parsed, k)
		}
	}
	if _, err := os.Stat(dir); err != nil {
		return
	}
	l, _ := get[[]server.Font](u.h, "/api/fonts")
	for _, f := range l {
		if strings.HasSuffix(f.File, ".woff2") {
			continue // the first app's; it cannot be read here
		}
		c := cut{own: filepath.Join(dir, f.File), italic: f.Italic, weight: 400}
		if f.Bold {
			c.weight = 700
		}
		if f.Vary {
			c.weight = 0
		}
		if _, err := c.load(); err != nil {
			continue
		}
		n := f.Family
		if slices.ContainsFunc(bundled, func(b family) bool { return b.name == n }) || slices.Contains(systemFonts(), n) {
			n += " (yours)"
		}
		i := slices.IndexFunc(u.fo.own, func(x family) bool { return x.name == n })
		if i < 0 {
			note := "yours"
			if n != f.Family {
				note = "" // the name says so
			}
			u.fo.own = append(u.fo.own, family{name: n, note: note, own: true})
			i = len(u.fo.own) - 1
		}
		u.fo.own[i].cuts = append(u.fo.own[i].cuts, c)
	}
}

// reface makes the shaper for the chosen font and thickness.
func (u *ui) reface() {
	f, w := u.fontNow(), int(u.set.Weight)
	key := fmt.Sprintf("%s %d", f.name, w)
	if u.fo.key == key && u.fo.sh != nil {
		return
	}
	u.fo.key, u.fo.fake, u.fo.heavy = key, [2]bool{}, 0
	bold := min(w+300, 900)
	if len(f.cuts) == 0 { // of the system
		u.fo.face, u.fo.heavy = f.name+fallbacks, w
		u.fo.sh = text.NewShaper(text.WithCollection(fonts()))
		return
	}
	name := "Tez " + strings.ReplaceAll(key, ",", " ")
	var l []font.FontFace
	for i, as := range []font.Font{{}, {Weight: font.Bold}, {Style: font.Italic}, {Style: font.Italic, Weight: font.Bold}} {
		as.Typeface = font.Typeface(name)
		n := w
		if as.Weight != 0 {
			n = bold
		}
		x, exact, ok := f.face(as, n)
		if i == 1 && !exact {
			u.fo.fake[0] = true
		}
		if i == 2 && !ok {
			u.fo.fake[1] = true
		}
		if ok {
			l = append(l, x)
		}
	}
	if len(l) == 0 {
		u.fo.fake = [2]bool{}
	}
	u.fo.face = name + fallbacks
	u.fo.sh = text.NewShaper(text.WithCollection(append(l, fonts()...)))
}

// listShaper knows each font by its name in the list.
func (u *ui) listShaper() *text.Shaper {
	if u.fo.list == nil {
		l := fonts()
		for _, f := range append(slices.Clone(u.fo.own), bundled[1:]...) {
			if x, _, ok := f.face(font.Font{Typeface: listName(f)}, 400); ok {
				l = append(l, x)
			}
		}
		u.fo.list = text.NewShaper(text.WithCollection(l))
	}
	return u.fo.list
}

func listName(f family) font.Typeface {
	if len(f.cuts) == 0 || f.name == defaultFont {
		return font.Typeface(f.name)
	}
	return font.Typeface("Tez " + strings.ReplaceAll(f.name, ",", " "))
}

// textSet gives the way in which the text of novels is set.
func (u *ui) textSet(size float32, w int, ink, link color.NRGBA) typeset {
	s := &u.set
	return typeset{Face: u.fo.face, Weight: u.fo.heavy, Fake: u.fo.fake, Size: size, Lead: s.Lead, Para: 0.85, Width: w, Ink: ink, Link: link}
}

// joinFiles puts the folder before each name. One chosen file is a whole path.
func joinFiles(l []string) []string {
	if len(l) < 2 {
		return l
	}
	var out []string
	for _, n := range l[1:] {
		out = append(out, filepath.Join(l[0], n))
	}
	return out
}

func (u *ui) addFonts() {
	bge(u, func() (server.Font, error) {
		p, err := pickFonts()
		if err != nil || len(p) == 0 {
			return server.Font{}, err
		}
		var f server.Font
		for _, x := range p {
			b, err := os.ReadFile(x)
			if err != nil {
				return f, err
			}
			if strings.HasPrefix(string(b), "wOF2") {
				return f, errors.New("this version can't read WOFF2 files. Choose the TTF or OTF file of the same font")
			}
			if _, err := parseFont(b); err != nil && !strings.HasPrefix(string(b), "ttcf") {
				return f, errors.New("this file is not a font that can be read. Choose a TTF or OTF file")
			}
			if f, err = post[server.Font](u.h, "/api/fonts/add", obj{"name": filepath.Base(x), "data": base64.StdEncoding.EncodeToString(b)}); err != nil {
				return f, err
			}
		}
		return f, nil
	}, func(f server.Font, err error) {
		if err != nil {
			u.fail(err)
		}
		u.readFonts()
		for _, x := range u.fo.own {
			if f.Family != "" && (x.name == f.Family || x.name == f.Family+" (yours)") {
				u.set.Font = x.name
				u.toast("Added " + f.Family + ".")
			}
		}
		u.look()
	})
}

func (u *ui) dropFont(f family) {
	bge(u, func() (none, error) {
		return post[none](u.h, "/api/fonts/delete", obj{"family": strings.TrimSuffix(f.name, " (yours)")})
	}, func(_ none, err error) {
		if err != nil {
			u.fail(err)
		}
		if u.set.Font == f.name {
			u.set.Font = defaultFont
		}
		u.readFonts()
		u.look()
	})
}
