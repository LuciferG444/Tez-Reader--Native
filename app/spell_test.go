package main

import "testing"

func TestWordsOf(t *testing.T) {
	var c []ch
	for _, r := range "‘Don’t’ go 2nd to Zoë, 你好 a x9" {
		c = append(c, ch{r: r})
	}
	got := ""
	for _, w := range wordsOf(c) {
		got += w.s + "|"
	}
	if got != "Don't|go|to|Zoë|" {
		t.Error(got)
	}
}
