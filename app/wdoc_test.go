package main

import (
	"math/rand/v2"
	"strings"
	"testing"

	"tezreader/write"
)

func TestWriterKeepsTheFile(t *testing.T) {
	for _, s := range []string{
		"", "<p>One</p>", "<p>One <b>two</b> <i>three</i></p><p><br></p><p>Four</p>",
		`<h2>Head</h2><p class="center">Mid</p><blockquote>Said<br>so</blockquote><hr><p>x</p>`,
		`<ul><li>a</li><li>b</li></ul><ol><li>c</li></ol><p>d</p>`,
		`<p>Word<sup data-fn="a &amp; &#34;b&#34;"></sup> more</p><figure data-pic="p1"></figure><p>5 &lt; 6 &amp; it&#39;s</p>`,
		"<p><b>a</b><b><i>b</i></b><i>c</i></p>",
		"<p>two \u00a0spaces</p>",
	} {
		c, err := write.Clean(s)
		if err != nil || c != strings.NewReplacer("<br>", "<br/>", "<hr>", "<hr/>").Replace(s) {
			t.Fatalf("the test's own text is not as stored: %s\n%s", s, c)
		}
		got := docHTML(parseDoc(s))
		if got != s {
			t.Errorf("\n%s became\n%s", s, got)
		}
	}
	if d := parseDoc("<blockquote><p>a</p><p>b</p></blockquote>loose <b>text</b>"); len(d) != 3 || d[1].tag != "blockquote" || d[2].plain() != "loose text" {
		t.Error(docHTML(d))
	}
}

func (d *doc) want(t *testing.T, s string) {
	t.Helper()
	if g := docHTML(d.ps); g != s {
		t.Fatalf("got %s\nnot %s", g, s)
	}
}

func TestWriterEdits(t *testing.T) {
	d := newDoc("")
	for _, c := range `"Go--now," he said.` {
		d.insert(d.smart(string(c)), "type")
	}
	d.want(t, "<p>“Go—now,” he said.</p>")
	d.enter()
	d.toggle(ital)
	d.insert("It's", "type")
	d.toggle(ital)
	d.insert(" on", "type")
	d.want(t, "<p>“Go—now,” he said.</p><p><i>It&#39;s</i> on</p>")
	d.set(pos{0, 1}, pos{1, 2})
	d.toggle(bold)
	d.toggle(bold)
	d.erase(-1, false)
	d.want(t, "<p>“<i>&#39;s</i> on</p>")
	d.back(&d.undo, &d.redo)
	d.back(&d.undo, &d.redo)
	d.back(&d.undo, &d.redo)
	d.want(t, "<p>“Go—now,” he said.</p><p><i>It&#39;s</i> on</p>")
	d.back(&d.redo, &d.undo)
	d.back(&d.redo, &d.undo)
	d.back(&d.redo, &d.undo)
	d.want(t, "<p>“<i>&#39;s</i> on</p>")

	d = newDoc("<h2>Head</h2><p>one two</p>")
	d.set(pos{0, 4}, pos{0, 4})
	d.enter()
	d.want(t, "<h2>Head</h2><p><br></p><p>one two</p>")
	d.after(&wpara{tag: "hr"})
	d.want(t, "<h2>Head</h2><hr><p>one two</p>")
	if d.b != (pos{2, 0}) {
		t.Fatal(d.b)
	}
	d.erase(-1, false)
	d.want(t, "<h2>Head</h2><p>one two</p>")
	d.set(pos{1, 7}, pos{1, 7})
	d.erase(-1, true)
	d.want(t, "<h2>Head</h2><p>one \u00a0</p>"[:len("<h2>Head</h2><p>one")]+" </p>")
	d.set(pos{1, 0}, pos{1, 0})
	d.erase(-1, false)
	if len(d.ps) != 1 || d.ps[0].tag != "h2" {
		t.Fatal(docHTML(d.ps))
	}

	// Selecting everything and typing, with fixed parts at the ends.
	d = newDoc(`<hr><p>a</p><hr>`)
	d.set(pos{0, 0}, pos{2, 0})
	d.insert("x", "type")
	d.want(t, "<p>x</p>")

	d = newDoc("<p>abcd</p>")
	d.set(pos{0, 2}, pos{0, 2})
	d.insert("1\n2\n3", "")
	d.want(t, "<p>ab1</p><p>2</p><p>3cd</p>")
	if d.at(d.flat(pos{2, 1})) != (pos{2, 1}) || d.b != (pos{2, 1}) {
		t.Fatal(d.b)
	}
	d.set(pos{0, 1}, pos{2, 1})
	c := d.copied()
	if plainOf(c) != "b1\n2\n3" {
		t.Fatal(plainOf(c))
	}
	d.set(pos{2, 3}, pos{2, 3})
	d.paste(c)
	d.want(t, "<p>ab1</p><p>2</p><p>3cdb1</p><p>2</p><p>3</p>")
	d.swap(d.find("B1"), "Z")
	d.want(t, "<p>aZ</p><p>2</p><p>3cdZ</p><p>2</p><p>3</p>")

	w := parseDoc(`<p>He <b>ran</b><sup data-fn="fast"></sup> &amp; hid</p>`)[0]
	if s := w.forAI(); s != "He <b>ran</b>{{1}} &amp; hid" {
		t.Fatal(s)
	}
	if s := docHTML([]*wpara{w.fromAI("He <b>fled</b>{{1}} &amp; hid.{{2}}")}); s != `<p>He <b>fled</b><sup data-fn="fast"></sup> &amp; hid.</p>` {
		t.Fatal(s)
	}
}

// Many random edits: the caret stays in the text and undo leads back.
func TestWriterRandom(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		ops := make([]byte, 3*(1+rnd.IntN(40)))
		for i := range ops {
			ops[i] = byte(rnd.Uint32())
		}
		d := newDoc(`<h2>Head</h2><p>one <b>two</b></p><hr><ul><li>a</li><li>b</li></ul><figure data-pic="x"></figure><p>end</p>`)
		first := docHTML(d.ps)
		for i := 0; i+2 < len(ops); i += 3 {
			a, b := pos{int(ops[i+1] >> 4), int(ops[i+1] & 15)}, pos{int(ops[i+2] >> 4), int(ops[i+2] & 15)}
			d.set(d.fix(a), d.fix(b))
			switch ops[i] % 12 {
			case 0:
				d.insert(d.smart("-"), "type")
			case 1:
				d.enter()
			case 2:
				d.erase(-1, false)
			case 3:
				d.erase(1, true)
			case 4:
				d.toggle(ital)
			case 5:
				d.block("h2")
			case 6:
				d.after(&wpara{tag: "hr"})
			case 7:
				d.paste(d.copied())
			case 8:
				d.back(&d.undo, &d.redo)
			case 9:
				d.insert("x\ny", "")
			case 10:
				d.erase(-1, true)
			case 11:
				d.erase(1, false)
			}
			if d.fix(d.a) != d.a || d.fix(d.b) != d.b || len(d.ps) == 0 {
				t.Fatal("the caret is outside the text", d.a, d.b)
			}
			if p := d.at(d.flat(d.b)); p != d.b {
				t.Fatal(p, d.b)
			}
		}
		for d.back(&d.undo, &d.redo) {
		}
		if docHTML(d.ps) != first {
			t.Fatal("undo does not lead back")
		}
	}
}
