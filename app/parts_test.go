package main

import (
	"slices"
	"testing"
)

func TestParts(t *testing.T) {
	var l []block
	for i := range 30 {
		l = append(l, block{N: i})
		if i == 9 {
			l = append(l, block{N: -1}) // a picture after paragraph 9
		}
	}
	for _, c := range []struct{ at, want []int }{
		{nil, []int{0}},
		{[]int{0}, []int{0}},
		{[]int{2, 10, 20}, []int{0, 11, 21}},
		{[]int{0, 10, 10, 99}, []int{0, 11}},
	} {
		if got := partsOf(l, c.at); !slices.Equal(got, c.want) {
			t.Errorf("%v: got %v, want %v", c.at, got, c.want)
		}
	}
	r := &reader{ch: 1, u: &ui{}, toc: []tocEntry{{Ch: 1}, {Ch: 1, Block: 10}, {Ch: 1, Block: 20}, {Ch: 2, Block: 5}}}
	r.full = &chapter{blocks: l, total: 310}
	for i := range l {
		r.full.cum = append(r.full.cum, i*10)
	}
	r.setParts()
	for n, k := range map[int]int{0: 0, 9: 0, 10: 1, 19: 1, 20: 2, 99: 2} {
		if got := r.partFor(dest{block: n}); got != k {
			t.Errorf("paragraph %d is in part %d, want %d", n, got, k)
		}
	}
	r.cut(1)
	if len(r.cur.blocks) != 10 || r.cur.blocks[0].N != 10 || r.cur.cum[0] != 110 || r.cur.end != 210 {
		t.Errorf("part 1: %d blocks from %d, %d to %d", len(r.cur.blocks), r.cur.blocks[0].N, r.cur.cum[0], r.cur.end)
	}
}
