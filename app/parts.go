package main

import (
	"slices"
	"strings"
)

/* A file can hold several chapters, above all after Refine has found them. Only
   one is shown at a time, so that each starts on a page of its own. */

// partsOf gives the blocks at which the chapters of a file start, from the
// paragraphs that the table of contents names. The first one is always 0.
func partsOf(blocks []block, starts []int) []int {
	l := []int{0}
	for _, n := range starts {
		if n <= 4 { // only the title of the book or so stands above it
			continue
		}
		for i := l[len(l)-1]; i < len(blocks); i++ {
			if blocks[i].N >= n {
				if i > l[len(l)-1] {
					l = append(l, i)
				}
				break
			}
		}
	}
	return l
}

func (r *reader) setParts() {
	var at []int
	for _, t := range r.toc {
		if t.Ch == r.ch {
			at = append(at, t.Block)
		}
	}
	slices.Sort(at)
	r.parts, r.part = partsOf(r.full.blocks, at), 0
}

// partAt is the part that holds a paragraph.
func (r *reader) partAt(n int) int {
	for i, b := range r.full.blocks {
		if b.N >= n {
			return r.partOf(i)
		}
	}
	return len(r.parts) - 1
}

func (r *reader) partOf(i int) int {
	k := 0
	for k+1 < len(r.parts) && r.parts[k+1] <= i {
		k++
	}
	return k
}

// partFor is the part that a place is in.
func (r *reader) partFor(to dest) int {
	switch {
	case to.end:
		return len(r.parts) - 1
	case to.frag != "":
		for i, b := range r.full.blocks {
			if slices.Contains(b.IDs, to.frag) {
				return r.partOf(i)
			}
		}
		return 0
	}
	return r.partAt(to.block)
}

// cut puts one part on the page.
func (r *reader) cut(k int) {
	c := *r.full
	a, b := r.parts[k], len(c.blocks)
	if c.end = c.total; k+1 < len(r.parts) {
		b = r.parts[k+1]
		c.end = c.cum[b]
	}
	c.blocks, c.cum = c.blocks[a:b:b], c.cum[a:b:b]
	if h := c.blocks; k > 0 && h[0].Head == 0 && h[0].Kind == para && strings.EqualFold(strings.TrimSpace(h[0].text()), strings.TrimSpace(r.titleOf(r.ch, h[0].N))) {
		c.blocks = slices.Clone(h) // a name that Refine found in plain text
		c.blocks[0].Head = 2
	}
	r.part, r.cur = k, &c
	r.clear()
	r.hasSel, r.tools, r.pop, r.dragging = false, false, nil, false
}

// showPart goes to a place in the chapters of this file.
func (r *reader) showPart(to dest) {
	if k := r.partFor(to); k != r.part {
		r.cut(k)
		r.markWords()
		r.tocSeek = true
	}
	r.place(to)
}

func (r *reader) more() bool { return r.part < len(r.parts)-1 || r.ch < r.book.Chapters-1 }

// onward goes to the next chapter, in this file or in the next one.
func (r *reader) onward() {
	if r.cur != nil && r.part < len(r.parts)-1 {
		r.step(r.part+1, dest{})
		return
	}
	r.load(r.ch+1, dest{})
}

// back goes to the end of the chapter before.
func (r *reader) back() {
	if r.cur != nil && r.part > 0 {
		r.step(r.part-1, dest{end: true})
	} else if r.ch > 0 {
		r.load(r.ch-1, dest{end: true})
	}
}

func (r *reader) step(k int, to dest) {
	r.cut(k)
	r.markWords()
	r.tocSeek = true
	r.place(to)
	r.u.nar.partShown(r.ch, r.full.blocks[r.parts[k]].N)
}
