package main

import (
	"image"
	"strings"
	"testing"

	"gioui.org/text"
)

func TestParsePage(t *testing.T) {
	bs := parsePage(`<h2 data-b="0" id="x-top">One</h2><div><p data-b="1" data-s="ai">He <i>said</i>
	 <b><i>no</i></b><br/>twice <a data-ch="3" data-frag="n1" href="#">1</a></p><hr><p data-b="2" hidden>gone</p><img src="/res/a/b.png" alt="Map"><ol><li data-b="3">a</li><li data-b="4">b</li></ol></div>`)
	if len(bs) != 6 {
		t.Fatalf("%d blocks: %+v", len(bs), bs)
	}
	if bs[0].Head != 2 || bs[0].IDs[0] != "top" || bs[1].Edited != "ai" || bs[1].text() != "He said no\ntwice 1" {
		t.Fatalf("%+v %q", bs[:2], bs[1].text())
	}
	if got := bs[1].inline(); got != "He <i>said</i> <b><i>no</i></b><br>twice 1" {
		t.Fatal(got)
	}
	if bs[1].Links[0].Ch != 3 || bs[2].Kind != rule || bs[3].Kind != pict || bs[5].Mark != "2." {
		t.Fatalf("%+v", bs)
	}
}

// The engine takes bold off a paragraph with a style.
func TestParsePlain(t *testing.T) {
	b := parsePage(`<strong><p data-b="0" style="font-weight:normal;font-style:normal">a <b>b</b> <i>c</i></p><p data-b="1" style="font-weight: 700">d</p></strong>`)
	if b[0].inline() != "a <b>b</b> <i>c</i>" || b[1].inline() != "<b>d</b>" {
		t.Fatal(b[0].inline(), b[1].inline())
	}
}

func shaper() *text.Shaper { return text.NewShaper(text.WithCollection(fonts())) }

// Every rune of a paragraph must be found on exactly one line, whichever way
// the paragraph was set.
func TestSetKeepsEveryRune(t *testing.T) {
	sh := shaper()
	long := strings.Repeat("The captain—old, grey and tired—looked at the well-known sea. ", 6)
	for name, spans := range map[string][]span{
		"plain":  {{Text: long}},
		"mixed":  {{Text: long}, {Text: "Quietly", look: look{Ital: true}}, {Text: ", he " + long}},
		"breaks": {{Text: "one\ntwo "}, {Text: "three\n\nfour", look: look{Bold: true}}},
		"hindi":  {{Text: "दरवाज़े धीरे से खुले, और शहर जागने लगा। "}, {Text: "शहर", look: look{Bold: true}}},
		"urdu":   {{Text: "دروازے آہستہ سے کھلے اور شہر جاگنے لگا۔ دروازے آہستہ سے کھلے"}},
	} {
		b := &block{Spans: spans}
		p := typeset{Face: "Literata", Size: 19, Lead: 1.6, Width: 420}.set(sh, b)
		seen := make([]int, len(p.text))
		for _, c := range p.cl {
			for i := c.at; i < c.at+c.n && i < len(seen); i++ {
				seen[i]++
			}
			if x := (c.x + c.w).Floor(); x > 421 && !c.space {
				t.Errorf("%s: text runs past the edge at %d", name, x)
			}
		}
		for i, n := range seen {
			if n != 1 && p.text[i] != '\n' {
				t.Errorf("%s: rune %d %q seen %d times", name, i, p.text[i], n)
			}
		}
	}
}

func TestPointAndBack(t *testing.T) {
	p := typeset{Face: "Literata", Size: 19, Lead: 1.6, Width: 300}.set(shaper(), &block{Spans: []span{{Text: "Call me Ishmael. Some years ago, never mind how "}, {Text: "long", look: look{Ital: true}}, {Text: " precisely."}}})
	for i := range p.text {
		r := p.rects(i, i+1)
		if len(r) != 1 {
			t.Fatalf("rune %d has %d boxes", i, len(r))
		}
		if p.text[i] == ' ' {
			continue
		}
		if got, on := p.index(r[0].Min.Add(image.Pt(1, 3))); got != i || !on {
			t.Errorf("rune %d %q came back as %d", i, p.text[i], got)
		}
	}
	if a, b := p.word(9); string(p.text[a:b]) != "Ishmael" {
		t.Error(string(p.text[a:b]))
	}
}
