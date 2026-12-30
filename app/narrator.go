package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gioui.org/layout"

	"tezreader/cast"
	"tezreader/store"
	"tezreader/voice"
)

/* Reads the novel aloud with the offline voices or the voices of Windows. A
   voice is written "pc:<number>" or "win:<name>". Empty lets the app pick. */

type piece struct {
	block  int
	v, who string
	lang   string
	text   string
}

type person struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
	Guess string `json:"guess"`
	store.Role
}

type voiceInfo struct {
	Status voice.Status  `json:"status"`
	Voices []voice.Voice `json:"voices"`
}

type narrator struct {
	u      *ui
	on     bool
	paused bool
	stale  bool // the text changed during this piece
	turn   int  // counts moves, so late answers are dropped
	ch     int
	idx    int
	want   int
	items  []piece
	people []person
	hold   time.Time // until then the page stays where the reader put it
	moved  bool      // a new piece has started and the page may follow
	wait   string
	round  int64
	play   *playing
	info   *voiceInfo
	sys    []sysVoice
	sysOK  bool
	clips  map[string]*soundClip
	order  []string
	lang   string // the language shown in the panel
	poll   bool
}

type soundClip struct {
	done chan struct{}
	pcm  []int16
	err  error
}

func newNarrator(u *ui) *narrator { return &narrator{u: u, clips: map[string]*soundClip{}, round: 1} }

var langNames = []opt{{"en", "English"}, {"hi", "Hindi"}, {"es", "Spanish"}, {"fr", "French"}, {"it", "Italian"}, {"pt", "Portuguese"}, {"de", "German"}, {"id", "Indonesian"}, {"vi", "Vietnamese"}, {"bn", "Bengali"}, {"ta", "Tamil"}, {"te", "Telugu"}, {"gu", "Gujarati"}, {"kn", "Kannada"}, {"ml", "Malayalam"}, {"pa", "Punjabi"}, {"ur", "Urdu"}, {"ar", "Arabic"}, {"th", "Thai"}, {"ru", "Russian"}, {"ja", "Japanese"}, {"ko", "Korean"}, {"zh", "Chinese"}}

func langName(l string) string {
	for _, o := range langNames {
		if o.v == l {
			return o.t
		}
	}
	return "this language"
}

var scripts = []struct {
	lang string
	t    []*unicode.RangeTable
}{{"hi", tab(unicode.Devanagari)}, {"bn", tab(unicode.Bengali)}, {"ta", tab(unicode.Tamil)}, {"te", tab(unicode.Telugu)}, {"gu", tab(unicode.Gujarati)}, {"kn", tab(unicode.Kannada)}, {"ml", tab(unicode.Malayalam)}, {"pa", tab(unicode.Gurmukhi)}, {"ar", tab(unicode.Arabic)}, {"th", tab(unicode.Thai)}, {"ru", tab(unicode.Cyrillic)}, {"ko", tab(unicode.Hangul)}, {"zh", tab(unicode.Han, unicode.Hiragana, unicode.Katakana)}, {"", tab(unicode.Latin)}}

func tab(t ...*unicode.RangeTable) []*unicode.RangeTable { return t }

var common = map[string]string{
	"en": "the and of to was his her he she it that with you had for not is in at on they said but from",
	"es": "el la los las de que y en un una no se por con su para como pero más había dijo él ella estaba era",
	"fr": "le la les de des et un une que qui dans ne pas est il elle son sa pour avec mais était dit vous je sur",
	"it": "il lo la gli le di che e un una non si per con suo sua ma era disse più come lui lei aveva della nel",
	"pt": "o a os as de que e em um uma não se por com seu sua para mas mais era disse ele ela estava do da no na",
	"de": "der die das und ist nicht er sie es ein eine war mit den dem zu von auf sich sein ich aber sagte",
	"id": "yang dan di itu dengan ini dia tidak untuk dari ke pada akan ada mereka telah sudah seperti adalah",
	"vi": "và của là không có một người đã trong được với cho này hắn nàng ta những nói đó",
}

// langOf finds the language of a text by its letters. Short lines in Latin
// letters say too little, and count as the language found just before them.
func langOf(s, near string) string {
	best, n := "", 0
	for _, x := range scripts {
		c := 0
		for _, r := range s {
			if unicode.In(r, x.t...) {
				c++
			}
		}
		if x.lang != "" {
			c *= 3 // names often stay in Latin letters
		}
		if c > n {
			best, n = x.lang, c
		}
	}
	switch {
	case best == "ar" && strings.ContainsAny(s, "ٹڈڑںےہ"):
		return "ur"
	case best == "zh":
		for _, r := range s {
			if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
				return "ja"
			}
		}
	}
	if best != "" {
		return best
	}
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) })
	first, second := 0, 0
	for _, o := range langNames {
		if common[o.v] == "" {
			continue
		}
		known, c := strings.Fields(common[o.v]), 0
		for _, w := range words {
			if slices.Contains(known, w) {
				c++
			}
		}
		if c > first {
			best, first, second = o.v, c, first
		} else {
			second = max(second, c)
		}
	}
	if first >= 2 && first > second {
		return best
	}
	return near
}

/* ---------- which voice ---------- */

func (n *narrator) ready() bool { return n.info != nil && n.info.Status.Ready }

func (n *narrator) pc(v string) *voice.Voice {
	if n.info != nil {
		for i := range n.info.Voices {
			if x := &n.info.Voices[i]; "pc:"+strconv.Itoa(x.SID) == v {
				return x
			}
		}
	}
	return nil
}

func (n *narrator) win(v string) *sysVoice {
	for i := range n.sys {
		if "win:"+n.sys[i].Name == v {
			return &n.sys[i]
		}
	}
	return nil
}

func base(lang string) string { return strings.ToLower(lang[:min(2, len(lang))]) }

func (n *narrator) chosen(role, lang string) string {
	s := &n.u.set
	if lang != "en" {
		return s.VoiceBy[lang][role]
	}
	return map[string]string{"voice": s.Voice, "voiceM": s.VoiceM, "voiceF": s.VoiceF}[role]
}

func (n *narrator) choose(role, lang, v string) {
	s := &n.u.set
	switch {
	case lang != "en":
		if s.VoiceBy[lang] == nil {
			s.VoiceBy[lang] = map[string]string{}
		}
		s.VoiceBy[lang][role] = v
	case role == "voice":
		s.Voice = v
	case role == "voiceM":
		s.VoiceM = v
	default:
		s.VoiceF = v
	}
	n.u.save()
	n.revoice()
}

// resolve turns a choice into a voice that can read the language: the chosen
// one, or the best other one. "none:" means that there is no such voice.
func (n *narrator) resolve(v, role, lang string) string {
	p, w := n.pc(v), n.win(v)
	if p != nil && n.ready() && base(p.Lang) == lang || w != nil && base(w.Lang) == lang {
		return v
	}
	if role == "n" && (p != nil && p.Gender == "m" || w != nil && w.Gender == "m") {
		role = "m"
	}
	if n.ready() {
		var all, women []voice.Voice
		man := ""
		for _, x := range n.info.Voices {
			if base(x.Lang) != lang {
				continue
			}
			all = append(all, x)
			if x.Gender == "f" {
				women = append(women, x)
			} else if man == "" {
				man = "pc:" + strconv.Itoa(x.SID)
			}
		}
		switch {
		case len(all) == 0:
		case role == "m" && man != "":
			return man
		case role == "f" && len(women) > 1:
			return "pc:" + strconv.Itoa(women[1].SID) // not the narrator's own
		case role == "f" && len(women) > 0:
			return "pc:" + strconv.Itoa(women[0].SID)
		default:
			return "pc:" + strconv.Itoa(all[0].SID)
		}
	}
	any := ""
	for _, x := range n.sys {
		if base(x.Lang) == lang {
			if role == "n" || x.Gender == role {
				return "win:" + x.Name
			}
			any = or(any, "win:"+x.Name)
		}
	}
	return or(any, "none:"+lang)
}

func (n *narrator) voiceFor(s cast.Seg, lang string) string {
	if n.u.set.Cast && s.Speech {
		g := s.Gender
		for _, p := range n.people {
			if p.Name == s.Who && p.Voice != "" {
				return n.resolve(p.Voice, or(g, "n"), lang)
			}
		}
		if g != "" {
			return n.resolve(n.chosen("voice"+strings.ToUpper(g), lang), g, lang)
		}
	}
	return n.resolve(n.chosen("voice", lang), "n", lang)
}

func (n *narrator) name(v string) string {
	if l, ok := strings.CutPrefix(v, "none:"); ok {
		return "no voice for " + langName(l)
	}
	if p := n.pc(v); p != nil {
		return p.Name
	}
	return sysShort(strings.TrimPrefix(v, "win:"))
}

func sysShort(s string) string {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "Microsoft "), " Desktop")
	s, _, _ = strings.Cut(s, " - ")
	return s
}

func (n *narrator) noVoice(lang string) string {
	s := "This computer has no voice that can read " + langName(lang) + ". "
	if !n.ready() && n.info != nil && slices.ContainsFunc(n.info.Voices, func(v voice.Voice) bool { return base(v.Lang) == lang }) {
		return s + "The natural voices can. Get them under Settings, Voices."
	}
	return s + "You can add one in the language settings of Windows."
}

/* ---------- what to read ---------- */

// pieces cuts long text at sentence ends, so that the first words come soon
// and pausing never goes far back.
func pieces(s string, limit int) (out []string) {
	r := []rune(strings.TrimSpace(s))
	for len(r) > limit {
		cut := -1
		for i := 0; i < min(len(r)-1, limit*2); i++ {
			if strings.ContainsRune(".!?…।。！？", r[i]) && (r[i+1] == ' ' || r[i] > 0x2ff || strings.ContainsRune("\"”’)]", r[i+1])) {
				e := i + 1
				for e < len(r) && strings.ContainsRune("\"”’)]", r[e]) {
					e++
				}
				if e <= limit || cut < 0 {
					cut = e
				}
			}
			if i > limit && cut >= 0 {
				break
			}
		}
		if cut < 0 {
			for i := min(len(r)-1, limit*2); i > limit/2; i-- {
				if r[i] == ' ' {
					cut = i
					break
				}
			}
		}
		if cut < 0 {
			cut = min(len(r), limit*2)
		}
		if t := strings.TrimSpace(string(r[:cut])); t != "" {
			out = append(out, t)
		}
		r = []rune(strings.TrimSpace(string(r[cut:])))
	}
	if len(r) > 0 {
		out = append(out, string(r))
	}
	return
}

func speakable(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) })
}

func (n *narrator) plan(segs [][]cast.Seg) (out []piece) {
	near := "en"
	for b, l := range segs {
		var all strings.Builder
		for _, s := range l {
			all.WriteString(s.Text + " ")
		}
		lang := langOf(all.String(), near)
		if common[lang] != "" {
			near = lang
		}
		var last *piece
		var line []piece
		for _, s := range l {
			if !speakable(s.Text) {
				continue
			}
			v, who := n.voiceFor(s, lang), ""
			if n.u.set.Cast && s.Speech {
				who = s.Who
			}
			if last != nil && last.v == v && last.who == who {
				last.text += " " + s.Text
				continue
			}
			line = append(line, piece{b, v, who, lang, s.Text})
			last = &line[len(line)-1]
		}
		for _, p := range line {
			for _, t := range pieces(p.text, 180) {
				p.text = t
				out = append(out, p)
			}
		}
	}
	return
}

type script struct {
	segs   [][]cast.Seg
	people []person
	info   *voiceInfo
	sys    []sysVoice
}

// build prepares a chapter for reading aloud.
func (n *narrator) build(ch int, done func(error)) {
	r := n.u.r
	id, turn := r.book.ID, n.turn
	q := fmt.Sprintf("/api/speech?b=%s&ch=%d", id, ch)
	if r.orig {
		q += "&orig=1"
	}
	have := n.sysOK
	bge(n.u, func() (s script, err error) {
		if s.segs, err = get[[][]cast.Seg](n.u.h, q); err != nil {
			return
		}
		if s.people, err = get[[]person](n.u.h, "/api/cast?b="+id); err != nil {
			return
		}
		if s.info, err = get[*voiceInfo](n.u.h, "/api/voices"); err == nil && !have {
			s.sys = sysVoices()
		}
		return
	}, func(s script, err error) {
		if turn != n.turn || n.u.r != r {
			return
		}
		if err == nil {
			n.people, n.info = s.people, s.info
			if !have {
				n.sys, n.sysOK = s.sys, true
			}
			n.items = n.plan(s.segs)
		}
		done(err)
	})
}

func (n *narrator) at(block int) int {
	for i, p := range n.items {
		if p.block >= block {
			return i
		}
	}
	return len(n.items)
}

/* ---------- controls ---------- */

func (n *narrator) hush() {
	n.turn++
	n.round = max(time.Now().UnixMilli(), n.round+1)
	if n.play != nil {
		n.play.stop()
		n.play = nil
	}
}

func (n *narrator) stop() {
	if n.on {
		n.hush()
		n.on, n.paused, n.items = false, false, nil
	}
}

func (n *narrator) fail(err error) {
	n.hush()
	n.paused, n.wait = true, ""
	n.u.fail(err)
}

func (n *narrator) start(ch, block int) {
	n.hush()
	n.on, n.paused, n.stale, n.ch, n.want, n.items, n.hold = true, false, false, ch, block, nil, time.Time{}
	n.wait = "Getting ready…"
	n.build(ch, func(err error) {
		if err != nil {
			n.stop()
			n.u.fail(err)
			return
		}
		n.idx = n.at(block)
		if block < 0 && len(n.items) > 0 {
			n.idx = n.at(n.items[len(n.items)-1].block)
		}
		n.speak()
	})
}

func (n *narrator) toggle() {
	r := n.u.r
	if r == nil {
		return
	}
	if !n.on {
		n.begin()
		return
	}
	if n.paused {
		n.paused, n.hold = false, time.Time{}
		switch {
		case n.play != nil:
			n.play.resume()
		case len(n.items) > 0:
			n.speak()
		default:
			n.start(n.ch, n.want)
		}
		return
	}
	n.paused = true
	if n.play != nil {
		n.play.pause()
	} else {
		n.hush()
	}
}

// begin offers the better voices the first time.
func (n *narrator) begin() {
	u, r := n.u, n.u.r
	ch, block := r.ch, r.at
	type have struct {
		info *voiceInfo
		sys  []sysVoice
	}
	bg(u, func() (h have, err error) {
		h.info, err = get[*voiceInfo](u.h, "/api/voices")
		h.sys = sysVoices()
		return
	}, func(h have) {
		n.info, n.sys, n.sysOK = h.info, h.sys, true
		if u.r != r {
			return
		}
		if n.ready() || h.info.Status.Phase != "" && len(h.sys) > 0 {
			n.start(ch, block)
			return
		}
		u.show(480, nil, func() []W {
			t := "Windows voices work right away but sound more mechanical. You can change this later under Voices."
			var sys W
			if len(n.sys) == 0 {
				t = "No voices were found on this computer, so the narrator needs this download."
			} else {
				sys = u.btn("v/sys", "Use Windows voices now", B{}, func() { u.shut(); n.start(ch, block) })
			}
			return []W{u.h2("Choose how to listen"), u.text("Natural voices run on this computer, work offline on any novel, and cost nothing. They need one download of about 360 MB.", T{}), u.note(t),
				flow(8, u.btn("v/get", "Download natural voices", B{look: mainB}, func() { u.shut(); r.openPanel("voice"); n.download() }), sys, u.btn("v/no", "Cancel", B{}, u.shut))}
		})
	})
}

func (n *narrator) skip(d int) {
	if !n.on {
		if n.u.r != nil {
			n.u.toast("Press L or Listen to start the narrator. Then S skips a paragraph and W goes back.")
		}
		return
	}
	if len(n.items) == 0 {
		return
	}
	i := min(n.idx, len(n.items)-1)
	b := n.items[i].block
	if d > 0 {
		for i < len(n.items) && n.items[i].block == b {
			i++
		}
	} else {
		i = n.at(b)
		if i == n.idx && i > 0 {
			i = n.at(n.items[i-1].block)
		} else if n.idx == 0 && n.ch > 0 {
			n.start(n.ch-1, -1)
			n.u.r.load(n.ch, dest{end: true, nar: true})
			return
		}
	}
	n.hush()
	n.idx, n.paused, n.hold = i, false, time.Time{}
	n.speak()
}

// revoice makes new voices or changed text count from the current paragraph.
func (n *narrator) revoice() {
	if !n.on {
		return
	}
	b, was := n.want, n.paused
	if len(n.items) > 0 {
		b = n.items[min(n.idx, len(n.items)-1)].block
	}
	if !was {
		n.start(n.ch, b)
		return
	}
	n.hush()
	n.items, n.want = nil, b
}

func (n *narrator) rate(v float32) {
	n.u.set.Rate = v
	n.u.save()
	if n.on && !n.paused && len(n.items) > 0 {
		n.hush()
		n.speak()
	} else if n.play != nil {
		n.hush()
	}
}

// pageShown takes the narrator along when the reader goes to another chapter.
func (n *narrator) pageShown(ch int, to dest) {
	if !n.on || to.nar || ch == n.ch {
		n.moved = n.on
		return
	}
	if n.paused {
		n.stop()
		return
	}
	n.start(ch, to.block)
}

// partShown does the same for a chapter in the same file.
func (n *narrator) partShown(ch, block int) {
	if !n.on || n.ch != ch {
		return
	}
	if n.paused {
		n.stop()
		return
	}
	n.start(ch, max(block, 0))
}

/* ---------- speaking ---------- */

// clip gives the sound of a piece. The next ones are made early, so there is
// no gap between them. They are kept in memory only.
func (n *narrator) clip(p piece) *soundClip {
	k := p.v + "|" + p.text
	if c := n.clips[k]; c != nil {
		select {
		case <-c.done:
			if c.err == nil {
				return c
			}
		default:
			return c
		}
	}
	c := &soundClip{done: make(chan struct{})}
	n.clips[k] = c
	n.order = append(n.order, k)
	for len(n.order) > 14 {
		delete(n.clips, n.order[0])
		n.order = n.order[1:]
	}
	round := n.round
	v := n.pc(p.v)
	go func() {
		defer close(c.done)
		var b []byte
		if v != nil {
			b, c.err = ask(context.Background(), n.u.h, "POST", "/api/say", obj{"voice": v.SID, "lang": v.Lang, "text": p.text, "round": round})
		} else {
			b, c.err = sysSay(strings.TrimPrefix(p.v, "win:"), p.text)
		}
		if c.err == nil {
			c.pcm, c.err = readWAV(b)
		}
	}()
	return c
}

func (n *narrator) speak() {
	if n.idx >= len(n.items) {
		n.chapterEnd()
		return
	}
	p := n.items[n.idx]
	n.turn++
	turn := n.turn
	n.moved, n.wait = true, ""
	if l, ok := strings.CutPrefix(p.v, "none:"); ok {
		n.fail(fmt.Errorf("%s", n.noVoice(l)))
		return
	}
	n.wait = "Preparing the voice…"
	c := n.clip(p)
	rate := n.u.set.Rate
	bge(n.u, func() ([]int16, error) {
		<-c.done
		if c.err != nil {
			return nil, c.err
		}
		return stretch(c.pcm, rate), nil
	}, func(pcm []int16, err error) {
		if turn != n.turn {
			return
		}
		if err != nil {
			if err.Error() == voice.ErrStale.Error() { // it was waiting when the reader skipped
				n.speak()
				return
			}
			n.fail(err)
			return
		}
		pl, err := playPCM(pcm)
		if err != nil {
			n.fail(err)
			return
		}
		n.play, n.wait = pl, ""
		if n.paused {
			pl.pause()
		}
		for i := n.idx + 1; i < min(n.idx+4, len(n.items)); i++ {
			if !strings.HasPrefix(n.items[i].v, "none:") {
				n.clip(n.items[i])
			}
		}
		go func() {
			pl.wait()
			n.u.post(func() {
				if turn == n.turn && n.play == pl {
					n.play = nil
					n.next()
				}
			})
		}()
	})
}

func (n *narrator) next() {
	if n.stale { // the text changed during this piece
		n.stale = false
		b := n.items[n.idx].block
		n.turn++
		n.build(n.ch, func(err error) {
			if err != nil {
				n.fail(err)
				return
			}
			n.idx = n.at(b + 1)
			n.speak()
		})
		return
	}
	n.idx++
	n.speak()
}

func (n *narrator) chapterEnd() {
	r := n.u.r
	switch {
	case n.ch+1 >= r.book.Chapters:
		n.stop()
		n.u.toast("That was the end of the novel.")
	case !n.u.set.AutoNext:
		n.stop()
		n.u.toast("End of the chapter.")
	default:
		n.start(n.ch+1, 0)
		r.load(n.ch, dest{nar: true})
	}
}

func (n *narrator) says(ch, block int) bool {
	return n.on && ch == n.ch && n.idx < len(n.items) && n.items[n.idx].block == block
}

// follow keeps the paragraph being read on the page.
func (n *narrator) follow() {
	r := n.u.r
	if !n.on || !n.moved || r.ch != n.ch || r.cur == nil || n.idx >= len(n.items) || time.Now().Before(n.hold) || r.dragging {
		return
	}
	n.moved = false
	b := n.items[n.idx].block
	for _, v := range r.vis {
		if r.cur.blocks[v.i].N == b && (r.paged() || v.r.Min.Y >= -4 && (v.r.Max.Y <= r.view.Y-20 || v.r.Min.Y < r.view.Y/4)) {
			return
		}
	}
	if k := r.partAt(b); k != r.part {
		r.showPart(dest{block: b})
		n.u.wake()
	} else if i := r.find(b); i >= 0 {
		r.go_(i)
		r.list.Position.Offset = -r.view.Y / 5
		n.u.wake()
	}
}

/* ---------- the bar and the panel ---------- */

var rates = []float32{0.7, 0.8, 0.9, 1, 1.1, 1.2, 1.35, 1.5, 1.75, 2}

func times(r float32) string { return strconv.FormatFloat(float64(r), 'g', 3, 32) + "×" }

func (n *narrator) bar() W {
	if !n.on {
		return nil
	}
	u := n.u
	play, now := "Pause", n.wait
	if n.paused {
		play, now = "Play", "Paused"
	} else if now == "" && n.idx < len(n.items) {
		p := n.items[n.idx]
		if now = "read by " + n.name(p.v); p.who != "" {
			now = p.who + ", " + now
		}
	}
	var rs []opt
	for _, r := range rates {
		rs = append(rs, opt{times(r), times(r)})
	}
	var sw W
	if r := u.r; r != nil && r.canSwitch() {
		t := "Read the original"
		if r.orig {
			t = "Read the edited text"
			if r.src == "ai" {
				t = "Read the translation"
			}
		}
		sw = u.btn("nar/switch", t, B{look: quiet}, func() { r.switchText(!r.orig) })
	}
	return box(u.p.paper, u.p.paper, 0, pad(6, 10, 6, 10, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(flow(4, u.btn("nar/back", "Back", B{look: quiet, key: "W"}, func() { n.skip(-1) }), u.btn("nar/play", play, B{look: mainB, key: "L"}, n.toggle), u.btn("nar/skip", "Skip", B{look: quiet, key: "S"}, func() { n.skip(1) }))),
			layout.Flexed(1, pad(0, 12, 0, 12, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.text(now, T{size: 13, color: u.p.dim, lines: 1})(gtx)
			})),
			layout.Rigid(fixed_(86, u.pick("nar/rate", rs, times(u.set.Rate), func(v string) {
				f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "×"), 32)
				n.rate(float32(f))
			}))),
			layout.Rigid(flow(4, sw, u.btn("nar/voices", "Voices", B{look: quiet}, func() { u.r.togglePanel("voice") }), u.btn("nar/stop", "Stop", B{look: quiet}, n.stop))))
	}))
}

func (n *narrator) load() {
	u := n.u
	n.lang = ""
	id := u.bookID()
	bg(u, func() (s script, err error) {
		if s.info, err = get[*voiceInfo](u.h, "/api/voices"); err != nil {
			return
		}
		s.sys = sysVoices()
		if id != "" {
			s.people, err = get[[]person](u.h, "/api/cast?b="+id)
		}
		return
	}, func(s script) {
		n.info, n.sys, n.sysOK, n.people = s.info, s.sys, true, s.people
		if s.info.Status.Phase != "" {
			n.watch()
		}
	})
}

func (n *narrator) download() {
	bg(n.u, func() (*voiceInfo, error) {
		if _, err := post[none](n.u.h, "/api/voices", obj{"do": "download"}); err != nil {
			return nil, err
		}
		return get[*voiceInfo](n.u.h, "/api/voices")
	}, func(v *voiceInfo) { n.info = v; n.watch() })
}

func (n *narrator) watch() {
	if n.poll {
		return
	}
	n.poll = true
	time.AfterFunc(600*time.Millisecond, func() {
		v, err := get[*voiceInfo](n.u.h, "/api/voices")
		n.u.post(func() {
			n.poll = false
			if err != nil {
				return
			}
			n.info = v
			if v.Status.Phase != "" {
				n.watch()
			} else if v.Status.Ready {
				n.u.toast("The natural voices are ready.")
				n.revoice()
			}
		})
	})
}

func (n *narrator) voiceList(lang string, auto string) []opt {
	l := []opt{{"", auto}}
	add := func(head string, f func(voice.Voice) bool) {
		first := true
		for _, v := range n.info.Voices {
			if n.ready() && base(v.Lang) == lang && f(v) {
				if first {
					l, first = append(l, opt{"#" + head, head}), false
				}
				l = append(l, opt{"pc:" + strconv.Itoa(v.SID), v.Name + ", " + v.About})
			}
		}
	}
	add("Women", func(v voice.Voice) bool { return v.Gender == "f" })
	add("Men", func(v voice.Voice) bool { return v.Gender == "m" })
	first := true
	for _, v := range n.sys {
		if base(v.Lang) == lang {
			if first {
				l, first = append(l, opt{"#sys", "Windows voices"}), false
			}
			l = append(l, opt{"win:" + v.Name, sysShort(v.Name)})
		}
	}
	return l
}

var samples = map[string]string{"hi": "दरवाज़े धीरे से खुले, और शहर जागने लगा।", "es": "Las puertas se abrieron despacio y la ciudad empezó a despertar.", "fr": "Les portes s'ouvrirent lentement et la ville commença à s'éveiller.", "it": "Le porte si aprirono lentamente e la città cominciò a svegliarsi.", "pt": "Os portões se abriram devagar e a cidade começou a acordar.", "en": "The gates opened slowly, and the city beyond them began to wake."}

// hear plays a sample of a voice.
func (n *narrator) hear(v, role, lang string) {
	v = n.resolve(v, role, lang)
	if strings.HasPrefix(v, "none:") {
		n.u.toast(n.noVoice(lang))
		return
	}
	if n.on && !n.paused {
		n.toggle()
	}
	c, rate := n.clip(piece{v: v, text: or(samples[lang], samples["en"])}), n.u.set.Rate
	bg(n.u, func() (*playing, error) {
		<-c.done
		if c.err != nil {
			return nil, c.err
		}
		return playPCM(stretch(c.pcm, rate))
	}, nil)
}

func (n *narrator) panel() []W {
	u, r := n.u, n.u.r
	if n.info == nil {
		return []W{u.note("Looking for voices…")}
	}
	var l []W
	s := n.info.Status
	switch {
	case s.Phase != "":
		t := fmt.Sprintf("Downloading: %d of %d MB", s.Done/1e6, s.Total/1e6)
		if s.Phase == "unpack" {
			t = "Installing the voices. This takes a minute or two."
		}
		l = append(l, u.text(t, T{}), u.progress(float32(s.Done)/float32(max(s.Total, 1)), 5), flow(8, u.btn("v/cancel", "Cancel", B{}, func() {
			bg(u, func() (none, error) { return post[none](u.h, "/api/voices", obj{"do": "cancel"}) }, nil)
		})))
	case !s.Ready:
		l = append(l, u.text("Natural voices run on this computer, work offline and cost nothing. They need one download of about 360 MB.", T{}))
		if s.Error != "" {
			l = append(l, u.bad(s.Error))
		}
		l = append(l, flow(8, u.btn("v/dl", "Download natural voices", B{look: mainB}, n.download)))
	}
	lang := n.lang
	if lang == "" {
		lang = "en"
		if r != nil && r.cur != nil {
			var t strings.Builder
			for _, b := range r.cur.blocks[:min(len(r.cur.blocks), 40)] {
				t.WriteString(b.text() + " ")
			}
			lang = langOf(t.String(), "en")
		}
	}
	var ls []opt
	for _, o := range langNames {
		if o.v == "en" || o.v == lang || slices.ContainsFunc(n.info.Voices, func(v voice.Voice) bool { return base(v.Lang) == o.v }) || slices.ContainsFunc(n.sys, func(v sysVoice) bool { return base(v.Lang) == o.v }) {
			ls = append(ls, o)
		}
	}
	l = append(l, u.labeled("Voices for text in", u.pick("v/lang", ls, lang, func(v string) { n.lang = v })))
	if strings.HasPrefix(n.resolve("", "n", lang), "none:") {
		l = append(l, u.bad(n.noVoice(lang)))
	}
	pick := func(label, k, role string) W {
		cur := n.chosen(k, lang)
		return u.labeled(label, ends(u.pick("v/"+k, n.voiceList(lang, "Automatic ("+n.name(n.resolve("", role, lang))+")"), cur, func(v string) { n.choose(k, lang, v) }), u.btn("v/hear/"+k, "Hear", B{}, func() { n.hear(cur, role, lang) })))
	}
	l = append(l, pick("Narrator", "voice", "n"), u.check("v/cast", "Use different voices for characters", u.set.Cast, func(v bool) { u.set.Cast = v; u.save(); n.revoice() }))
	if u.set.Cast {
		l = append(l, pick("Men without their own voice", "voiceM", "m"), pick("Women without their own voice", "voiceF", "f"))
	}
	l = append(l, u.check("v/next", "Continue to the next chapter", u.set.AutoNext, func(v bool) { u.set.AutoNext = v; u.save() }))
	if u.set.Cast && r != nil {
		l = append(l, u.h3("Characters"))
		if len(n.people) == 0 {
			l = append(l, u.note("No speaking characters were found. The app looks for them in English text with quotation marks. Without them, the narrator reads everything."))
		} else {
			l = append(l, u.note("The app guesses who is speaking. If a line is wrong, select it in the novel and choose Speaker."), u.field("v/q", F{hint: "Find a character"}))
		}
		q, c := strings.ToLower(u.value("v/q")), 0
		for i := range n.people {
			p := &n.people[i]
			if q != "" && !strings.Contains(strings.ToLower(p.Name), q) {
				continue
			}
			if c++; c > 40 {
				break
			}
			save := func() {
				o := obj{"b": r.book.ID, "name": p.Name, "voice": p.Voice, "gender": p.Gender}
				bg(u, func() (none, error) { return post[none](u.h, "/api/cast", o) }, func(none) { n.revoice() })
			}
			g := or(p.Gender, or(p.Guess, "n"))
			guess := or(map[string]string{"m": "Man (guess)", "f": "Woman (guess)"}[p.Guess], "Not known")
			l = append(l, stack(5, ends(u.text(p.Name, T{bold: true}), u.note(plural(p.Lines, "line"))),
				ends(u.pick("v/g/"+p.Name, []opt{{"", guess}, {"m", "Man"}, {"f", "Woman"}}, p.Gender, func(v string) { p.Gender = v; save() }), fixed_(170, u.pick("v/v/"+p.Name, n.voiceList(lang, "Default voice"), p.Voice, func(v string) { p.Voice = v; save() }))),
				u.btn("v/h/"+p.Name, "Hear", B{look: linkB}, func() { n.hear(p.Voice, g, lang) })))
		}
	}
	if s.Ready {
		l = append(l, u.btn("v/rm", "Remove the natural voices…", B{look: linkB}, func() {
			u.confirm("Remove the natural voices?", "This frees about 400 MB. You can download them again.", "Remove", func() {
				n.stop()
				bg(u, func() (none, error) { return post[none](u.h, "/api/voices", obj{"do": "remove"}) }, func(none) { n.load() })
			})
		}))
	}
	return l
}

// speaker corrects who says the selected lines.
func (u *ui) speaker(blocks []int) {
	r := u.r
	ch := r.ch
	type lines struct {
		segs   [][]cast.Seg
		people []person
	}
	bg(u, func() (v lines, err error) {
		if v.segs, err = get[[][]cast.Seg](u.h, fmt.Sprintf("/api/speech?b=%s&ch=%d", r.book.ID, ch)); err == nil {
			v.people, err = get[[]person](u.h, "/api/cast?b="+r.book.ID)
		}
		return
	}, func(v lines) {
		var said []int
		var first *cast.Seg
		for _, b := range blocks {
			if b < len(v.segs) {
				for i := range v.segs[b] {
					if s := &v.segs[b][i]; s.Speech {
						if first == nil {
							first = s
						}
						said = append(said, b)
						break
					}
				}
			}
		}
		if first == nil {
			u.toast("There is no speech in quotation marks here.")
			return
		}
		u.put("who", "")
		set := func(who string) {
			who = strings.TrimSpace(who)
			known := who == "" || who[0] == '@' || slices.ContainsFunc(v.people, func(p person) bool { return p.Name == who })
			u.shut()
			bg(u, func() (none, error) {
				for _, b := range said {
					if _, err := post[none](u.h, "/api/cast/line", obj{"b": r.book.ID, "ch": ch, "block": b, "who": who}); err != nil {
						return none{}, err
					}
				}
				if !known {
					return post[none](u.h, "/api/cast", obj{"b": r.book.ID, "name": who, "voice": "", "gender": ""})
				}
				return none{}, nil
			}, func(none) { u.toast("Saved."); u.nar.revoice(); u.nar.load() })
		}
		now := or(first.Who, or(map[string]string{"m": "a man", "f": "a woman"}[first.Gender], "not known, read by the narrator"))
		u.show(520, nil, func() []W {
			var ps []W
			for _, p := range v.people[:min(len(v.people), 40)] {
				ps = append(ps, u.btn("who/"+p.Name, p.Name, B{small: true}, func() { set(p.Name) }))
			}
			b := func(who, t string) W { return u.btn("who/"+who, t, B{small: true}, func() { set(who) }) }
			return []W{u.h2("Who says this?"), u.text(short(first.Text, 160), T{italic: true}), u.note("Now: " + now), flow(6, ps...),
				flow(6, b("@m", "Another man"), b("@f", "Another woman"), b("@n", "Narrator"), b("", "Let the app guess")),
				ends(u.field("who", F{hint: "Another name", enter: func() { set(u.value("who")) }}), u.btn("who+", "Save", B{off: strings.TrimSpace(u.value("who")) == ""}, func() { set(u.value("who")) })),
				flow(8, u.btn("whono", "Cancel", B{}, u.shut))}
		})
	})
}
