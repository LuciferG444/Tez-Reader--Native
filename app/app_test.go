package main

import (
	"math"
	"strings"
	"testing"
)

func TestMatchFindsTheNearestQuote(t *testing.T) {
	p := []rune("the cat and the dog and the bird")
	if a, b, rest := match(p, []rune("the"), 13, true); a != 12 || b != 15 || rest != nil {
		t.Errorf("got %d %d %q", a, b, string(rest))
	}
	if a, _, rest := match(p, []rune("the bird sang"), 0, true); a != 24 || string(rest) != "sang" {
		t.Errorf("a quote over two paragraphs: got %d, rest %q", a, string(rest))
	}
	if a, _, _ := match(p, []rune("a fish"), 0, true); a >= 0 {
		t.Errorf("found words that are not there, at %d", a)
	}
}

func TestPiecesKeepEveryWord(t *testing.T) {
	s := strings.Repeat("He walked on, slowly. “Who is there?” she said; nobody spoke. ", 12)
	got := pieces(s, 200)
	if len(got) < 3 {
		t.Fatalf("only %d pieces", len(got))
	}
	for _, p := range got {
		if len([]rune(p)) > 200 {
			t.Errorf("a piece of %d letters", len([]rune(p)))
		}
	}
	if a, b := strings.Join(strings.Fields(s), ""), strings.Join(strings.Fields(strings.Join(got, " ")), ""); a != b {
		t.Error("the pieces do not add up to the text")
	}
}

func TestLangOf(t *testing.T) {
	for s, want := range map[string]string{
		"He went home and did not look back at the house.": "en",
		"वह घर गया और उसने पीछे मुड़कर नहीं देखा।":         "hi",
		"彼は家に帰って、振り返らなかった。":                                "ja",
		"他回家了,没有回头看那座房子。":                                  "zh",
		"그는 집으로 돌아갔고 뒤돌아보지 않았다.":                           "ko",
	} {
		if got := langOf(s, ""); got != want {
			t.Errorf("%s: got %q, want %q", s, got, want)
		}
	}
}

func TestStretchChangesOnlyTheLength(t *testing.T) {
	in := make([]int16, soundRate*2)
	for i := range in {
		in[i] = int16(9000 * math.Sin(2*math.Pi*200*float64(i)/soundRate))
	}
	crossings := func(s []int16) (n int) {
		for i := 1; i < len(s); i++ {
			if s[i-1] < 0 && s[i] >= 0 {
				n++
			}
		}
		return
	}
	for _, rate := range []float32{0.75, 1.5, 2} {
		out := stretch(in, rate)
		if want := float64(len(in)) / float64(rate); math.Abs(float64(len(out))-want) > want/10 {
			t.Errorf("%v×: %d samples, want about %.0f", rate, len(out), want)
		}
		hz := float64(crossings(out)) / (float64(len(out)) / soundRate)
		if math.Abs(hz-200) > 10 {
			t.Errorf("%v×: the pitch went from 200 to %.0f Hz", rate, hz)
		}
	}
}

func TestBookArg(t *testing.T) {
	if got := bookArg([]string{"-x", "a.txt"}, "/d"); got != "" {
		t.Errorf("took %q for a book", got)
	}
	if got := bookArg([]string{"A.EPUB"}, "/d"); !strings.HasSuffix(got, "A.EPUB") || len(got) < 8 {
		t.Errorf("got %q", got)
	}
}
