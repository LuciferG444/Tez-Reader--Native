package main

import (
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/text"

	"tezreader/server"
)

func fontUI(t *testing.T) *ui {
	d := t.TempDir()
	h := http.NewServeMux()
	h.HandleFunc("/api/fonts", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]server.Font{{File: "Own.ttf", Family: "Own"}})
	})
	u := &ui{kit: newKit(text.NewShaper(text.WithCollection(fonts()))), h: h, file: filepath.Join(d, "native.json")}
	u.set.fix()
	return u
}

func (u *ui) wide(t *testing.T, l look) int {
	p := u.textSet(20, 4000, color.NRGBA{A: 255}, color.NRGBA{A: 255}).set(u.fo.sh, &block{Spans: []span{{"The rain had stopped before dawn", l}}})
	if len(p.lines) != 1 {
		t.Fatalf("%s: %d lines, %d letters", u.set.Font, len(p.lines), len(p.cl))
	}
	c := p.cl[len(p.cl)-1]
	return int(c.x + c.w - p.cl[0].x)
}

func TestFonts(t *testing.T) {
	u := fontUI(t)
	seen := map[int]string{}
	for _, f := range bundled {
		u.set.Font, u.set.Weight = f.name, 400
		u.reface()
		n := u.wide(t, look{})
		if seen[n] != "" {
			t.Errorf("%s looks like %s", f.name, seen[n])
		}
		seen[n] = f.name
		if b := u.wide(t, look{Bold: true}); b == n {
			t.Errorf("%s: bold is as wide as the rest", f.name)
		}
		u.set.Weight = 800
		u.reface()
		if b := u.wide(t, look{}); b == n {
			t.Errorf("%s: no change with the thickness", f.name)
		}
	}
}

func TestOwnFont(t *testing.T) {
	u := fontUI(t)
	b, _ := fontFiles.ReadFile("fonts/OpenDyslexic-Regular.otf")
	dir := filepath.Join(filepath.Dir(u.file), "fonts")
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "Own.ttf"), b, 0o600)
	u.readFonts()
	u.set.Font = "Own"
	u.reface()
	if u.fontNow().name != "Own" || !u.fo.fake[0] || !u.fo.fake[1] {
		t.Fatal(u.fontNow().name, u.fo.fake)
	}
	n := u.wide(t, look{Bold: true, Ital: true})
	u.set.Font = "OpenDyslexic"
	u.reface()
	if u.fo.fake != [2]bool{} || u.wide(t, look{}) != n {
		t.Fatal("the font that was added is not used")
	}
	if _, err := parseFont([]byte("wOF2 and nothing else in it at all")); err == nil {
		t.Fatal("read a file that is no font")
	}
}

func TestSpacing(t *testing.T) {
	u := fontUI(t)
	u.set.Font = "Lora"
	u.reface()
	b := &block{Spans: []span{{Text: strings.Repeat("Some years ago, never mind how long precisely. ", 12)}}}
	set := u.textSet(20, 420, color.NRGBA{A: 255}, color.NRGBA{A: 255})
	base := set.set(u.fo.sh, b)
	right := func(p *setPara, k int) int { // without the space at the end
		l := p.lines[k]
		c := p.cl[l.to-1]
		for i := l.to - 1; c.space; i-- {
			c = p.cl[i-1]
		}
		return (c.x + c.w).Round()
	}
	set.Both = true
	p := set.set(u.fo.sh, b)
	for k := range p.lines[:len(p.lines)-1] {
		if r := right(p, k); r < 419 || r > 421 {
			t.Errorf("line %d ends at %d", k, r)
		}
	}
	if r := right(p, len(p.lines)-1); r > 415 {
		t.Errorf("the last line is stretched to %d", r)
	}
	set.Both, set.Indent = false, 2
	if p = set.set(u.fo.sh, b); p.cl[0].x.Round() != 40 || p.cl[p.lines[1].from].x != 0 {
		t.Error("indent", p.cl[0].x, p.cl[p.lines[1].from].x)
	}
	set.Indent, set.Space = 0, 0.1
	if p = set.set(u.fo.sh, b); len(p.lines) <= len(base.lines) {
		t.Error("no room between the letters")
	}
	hindi := &block{Spans: []span{{Text: "वह सुबह होने से पहले"}}}
	set.Space, set.Indent = 0, 0.01
	a := set.set(u.fo.sh, hindi)
	set.Space = 0.1
	z := set.set(u.fo.sh, hindi)
	if d := z.cl[len(z.cl)-1].x - a.cl[len(a.cl)-1].x; d.Round() > 12 { // only at the spaces
		t.Error("Hindi letters are torn apart", d)
	}
}

func TestRestyled(t *testing.T) {
	b := &block{Spans: []span{{Text: "one two "}, {"three", look{Ital: true}}}}
	if s := b.restyled(4, 13, false, true).inline(); s != "one <b>two </b><b><i>three</i></b>" {
		t.Error(s)
	}
	if s := b.restyled(8, 13, true, false).inline(); s != "one two three" {
		t.Error(s)
	}
	h := &block{Head: 2, Spans: []span{{"The Bell", look{Bold: true}}}}
	if s := h.restyled(4, 8, true, true).inline(); s != "The <i>Bell</i>" {
		t.Error(s)
	}
}

func TestKept(t *testing.T) {
	var k kept
	l := k.add("<p>One <i>two</i>.</p><p>A<br/>B</p><hr/><p>Four &amp; five</p>")
	if strings.Join(l, "|") != "One two.|A|B|* * *|Four & five" {
		t.Fatal(l)
	}
	if s := k.page("One two.\n\nA\nB\n\n* * *\nFour & 5"); s != "<p>One <i>two</i>.</p><p>A<br/>B</p><hr/><p>Four &amp; 5</p>" {
		t.Error(s)
	}
	if s := came("abc def", "abc xyz def"); s != "xyz " && s != " xyz" {
		t.Errorf("%q", s)
	}
	h := "Version:0.9\r\nStartHTML:0000000060\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	n := len(fmt.Sprintf(h, 0, 0))
	if s := clipFragment([]byte(fmt.Sprintf(h, n, n+8) + "<b>x</b>" + "tail\x00")); s != "<b>x</b>" {
		t.Errorf("%q", s)
	}
}

func TestMissingNumbers(t *testing.T) {
	v := pasteView{Missing: [][2]int{{4, 7}, {9, 9}}, Next: 11}
	n, got := 0, []int{}
	for range 7 {
		n = v.after(n)
		got = append(got, n)
	}
	for i, x := range []int{4, 5, 6, 7, 9, 11, 12} {
		if got[i] != x {
			t.Fatal(got)
		}
	}
}
