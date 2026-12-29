package main

import (
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"

	"tezreader/server"
	"tezreader/store"
)

const appName = "Tez Reader - Native"

// prefs are the person's choices. The names match those of the first Tez
// Reader, whose choices are taken over on the first start.
type prefs struct {
	Theme      string                       `json:"theme"`
	Color      string                       `json:"color"` // green, blue or red, for every screen
	Paper      string                       `json:"paper"`
	Ink        string                       `json:"ink"`
	Size       float32                      `json:"size"`
	Lead       float32                      `json:"lead"`
	Width      float32                      `json:"width"`
	Font       string                       `json:"font"`
	Mode       string                       `json:"mode"` // scroll or pages
	LastFirst  bool                         `json:"lastFirst"`
	Cols       int                          `json:"cols"`
	Marks      bool                         `json:"marks"`
	Lang       string                       `json:"lang"`
	Task       string                       `json:"task"`
	Extra      string                       `json:"extra"`
	Sort       string                       `json:"sort"`
	Voice      string                       `json:"voice"`
	VoiceM     string                       `json:"voiceM"`
	VoiceF     string                       `json:"voiceF"`
	VoiceBy    map[string]map[string]string `json:"voiceBy"`
	Cast       bool                         `json:"cast"`
	Rate       float32                      `json:"rate"`
	AutoNext   bool                         `json:"autoNext"`
	TOC        bool                         `json:"toc"`
	Drawer     string                       `json:"drawer"` // the AI tool for covers
	Shape      string                       `json:"artShape"`
	Style      string                       `json:"artStyle"`
	CoverTitle bool                         `json:"coverTitle"`
	Room       string                       `json:"room"` // writer, when that was open last
	Plain      bool                         `json:"wPlain"`
	NoSpell    bool                         `json:"wNoSpell"`
	WSize      float32                      `json:"wSize"`
	WWidth     float32                      `json:"wWidth"`
	NoList     bool                         `json:"wNoList"`
	Author     string                       `json:"wAuthor"`
	W, H       int
}

func (p *prefs) fix() {
	if _, ok := shades[p.Theme]; !ok {
		p.Theme = "light"
	}
	if _, ok := hues[p.Color]; !ok {
		p.Color = "green"
	}
	lim := func(v *float32, lo, hi, def float32) {
		if *v < lo || *v > hi {
			*v = def
		}
	}
	lim(&p.Size, 12, 40, 19)
	lim(&p.Lead, 1.1, 2.6, 1.7)
	lim(&p.Width, 20, 90, 42)
	lim(&p.Rate, 0.5, 2.5, 1)
	lim(&p.WSize, 14, 30, 19)
	lim(&p.WWidth, 26, 60, 38)
	if p.Mode != "pages" {
		p.Mode = "scroll"
	}
	if p.Cols != 1 {
		p.Cols = 2
	}
	if p.VoiceBy == nil {
		p.VoiceBy = map[string]map[string]string{}
	}
	if p.W < 400 || p.H < 300 {
		p.W, p.H = 1240, 820
	}
}

type dialog struct {
	wide  unit.Dp
	body  func() []W
	enter func()
	gone  func() // called when it closes

	head, foot func() W     // lines that do not scroll
	stay       func() bool  // asked at Esc: true keeps it open
	picture    func([]byte) // takes a picture that is pasted
	tag        bool
	size       image.Point
}

type ui struct {
	spell speller
	*kit
	set  prefs
	file string // where set is kept

	mine     []*wpara // copied while writing, with its styles
	mineText string
	mineOf   string // the novel it is from

	srv *server.Server
	h   http.Handler
	win *app.Window

	mu    sync.Mutex
	queue []func()
	wake  func() // asks for a new frame

	saveSet   *time.Timer
	dlg       *dialog
	toastT    string
	toastAt   time.Time
	busy      string // shown while something slow runs
	full      bool
	plainSize bool
	size      image.Point
	keyTag    bool
	blur      bool // the next frame takes the keys away from a text field
	mouseT    bool

	lib library
	r   *reader // the open novel
	nv  *novel  // the page of a novel
	w   *writer // Be a Writer, when it is open
	pic pictures
	ai  aiState
	nar *narrator
	pd  panelData
	cov coverState
	top topState
	web webState
}

func newUI(dir string, srv *server.Server, sh *text.Shaper) *ui {
	u := &ui{kit: newKit(sh), srv: srv, h: srv, file: filepath.Join(dir, "native.json"), wake: func() {}}
	u.set = prefs{Theme: "light", Marks: true, Lang: "English", Task: "translate", Cast: true, AutoNext: true, Font: defaultFont, TOC: true, CoverTitle: true}
	if _, err := os.Stat(u.file); err != nil {
		var s struct{ UI json.RawMessage }
		if s, err = get[struct{ UI json.RawMessage }](u.h, "/api/settings"); err == nil && len(s.UI) > 0 {
			_ = json.Unmarshal(s.UI, &u.set)
		}
	} else {
		_ = store.Load(u.file, &u.set)
	}
	u.later = u.post
	u.set.fix()
	u.lib.view = view{"all", ""}
	u.pic.u = u
	u.nar = newNarrator(u)
	u.theme()
	return u
}

func (u *ui) theme() {
	u.p = paletteOf(u.set.Theme, u.set.Color)
	u.th.Palette.Bg, u.th.Palette.Fg, u.th.Palette.ContrastBg, u.th.Palette.ContrastFg = u.p.paper, u.p.ink, u.p.accent, u.p.on
	if u.r != nil {
		u.r.reset()
	}
}

// save writes the choices a moment later, so a slider does not write each step.
func (u *ui) save() {
	if u.saveSet != nil {
		u.saveSet.Stop()
	}
	u.saveSet = time.AfterFunc(500*time.Millisecond, func() { u.post(u.saveNow) })
}

func (u *ui) saveNow() { _ = store.Save(u.file, u.set) }

/* ---------- work beside the window ---------- */

// post runs f in the window's own goroutine, which owns all state.
func (u *ui) post(f func()) {
	u.mu.Lock()
	u.queue = append(u.queue, f)
	u.mu.Unlock()
	u.wake()
}

func (u *ui) drain() {
	for {
		u.mu.Lock()
		q := u.queue
		u.queue = nil
		u.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, f := range q {
			f()
		}
	}
}

// bg does slow work and hands the result back. An error is shown.
func bg[V any](u *ui, work func() (V, error), done func(V)) {
	bge(u, work, func(v V, err error) {
		if err != nil {
			u.fail(err)
			return
		}
		if done != nil {
			done(v)
		}
	})
}

func bge[V any](u *ui, work func() (V, error), done func(V, error)) {
	go func() {
		v, err := work()
		u.post(func() { done(v, err) })
	}()
}

func (u *ui) toast(s string) {
	if s == "" {
		return
	}
	u.toastT, u.toastAt = strings.ToUpper(s[:1])+s[1:], time.Now()
	if s[0] >= 0x80 {
		u.toastT = s
	}
}

func (u *ui) fail(err error) { u.toast(err.Error()) }

func (u *ui) show(wide unit.Dp, enter func(), body func() []W) {
	u.menu = nil
	u.shut()
	u.dlg = &dialog{wide: wide, body: body, enter: enter}
	delete(u.lists, "dialog")
}

func (u *ui) shut() {
	if d := u.dlg; d != nil && d.gone != nil {
		d.gone()
	}
	u.dlg = nil
}

// confirm asks before something that is hard to take back.
func (u *ui) confirm(title, text, yes string, do func()) {
	u.show(440, nil, func() []W {
		return []W{u.h2(title), u.note(text), flow(8, u.btn("yes", yes, B{look: mainB}, func() { u.shut(); do() }), u.btn("no", "Cancel", B{}, u.shut))}
	})
}

/* ---------- frame ---------- */

func (u *ui) frame(gtx C) {
	u.drain()
	u.size = gtx.Constraints.Max
	u.was, u.typing = u.typing, false
	u.keys(gtx)
	u.clip(gtx)
	u.webPaste(gtx)
	u.watchMouse(gtx)
	fill(gtx.Ops, u.p.bg, gtx.Constraints.Max)
	in := gtx
	if u.dlg != nil {
		in = gtx.Disabled()
	}
	if u.r != nil {
		u.r.layout(in)
	} else if u.w != nil {
		u.w.layout(in)
	} else if u.nv != nil {
		u.novelScreen(in)
	} else {
		u.libraryScreen(in)
	}
	u.drawDialog(gtx)
	u.drawMenu(gtx)
	u.drawToast(gtx)
	// Above everything, and letting everything through.
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.mouseT)
}

func (u *ui) watchMouse(gtx C) {
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &u.mouseT, Kinds: pointer.Press | pointer.Release | pointer.Move | pointer.Drag})
		if !ok {
			return
		}
		if e, ok := e.(pointer.Event); ok {
			u.mouse = e.Position.Round()
		}
	}
}

func (u *ui) drawDialog(gtx C) {
	d := u.dlg
	if d == nil {
		return
	}
	full := gtx.Constraints.Max
	fill(gtx.Ops, color.NRGBA{A: 110}, full)
	block_(gtx, &d.tag, full)
	m := op.Record(gtx.Ops)
	in := gtx
	w := min(gtx.Dp(d.wide), full.X-gtx.Dp(32))
	in.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, full.Y-gtx.Dp(48))}
	s := box(u.p.paper, u.p.line, 10, pad(20, 10, 20, 22, func(gtx C) D {
		var l []layout.FlexChild
		if d.head != nil {
			l = append(l, layout.Rigid(pad(0, 12, 14, 0, d.head())))
		}
		l = append(l, layout.Flexed(1, func(gtx C) D { gtx.Constraints.Min.Y = 0; return u.scroll("dialog", 14, d.body()...)(gtx) }))
		if d.foot != nil {
			l = append(l, layout.Rigid(pad(14, 12, 0, 0, d.foot())))
		}
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, l...)
	}))(in)
	c := m.Stop()
	t := op.Offset(image.Pt((full.X-s.Size.X)/2, max(gtx.Dp(20), (full.Y-s.Size.Y)*2/5))).Push(gtx.Ops)
	shadow(gtx, s.Size, 10)
	c.Add(gtx.Ops)
	t.Pop()
}

func (u *ui) drawToast(gtx C) {
	msg := u.busy
	if msg == "" {
		left := 3500*time.Millisecond + time.Duration(len(u.toastT))*45*time.Millisecond - gtx.Now.Sub(u.toastAt)
		if u.toastT == "" || left <= 0 {
			u.toastT = ""
			return
		}
		msg = u.toastT
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
	}
	m := op.Record(gtx.Ops)
	in := gtx
	in.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(560), gtx.Constraints.Max.X-32), gtx.Constraints.Max.Y)}
	d := box(u.p.ink, color.NRGBA{}, 8, pad(10, 16, 10, 16, u.text(msg, T{color: u.p.paper})))(in)
	c := m.Stop()
	defer op.Offset(image.Pt((gtx.Constraints.Max.X-d.Size.X)/2, gtx.Constraints.Max.Y-d.Size.Y-gtx.Dp(64))).Push(gtx.Ops).Pop()
	c.Add(gtx.Ops)
}

/* ---------- keys ---------- */

func (u *ui) keys(gtx C) {
	event.Op(gtx.Ops, &u.keyTag)
	const all = key.ModCtrl | key.ModShift | key.ModCommand
	fs := []event.Filter{}
	for _, n := range []key.Name{key.NameEscape, key.NameF1, key.NameF9, key.NameF10, key.NameF11, key.NameReturn, key.NameEnter, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow, key.NamePageUp, key.NamePageDown, key.NameHome, key.NameEnd, key.NameSpace, "+", "=", "-", "O", "F", "C", "H", "B", "M", "N", "A", "L", "S", "W", "V", "I"} {
		f := key.Filter{Name: n, Optional: all}
		// While someone types, these keys belong to the text field.
		if u.was {
			switch n {
			case key.NameEscape, key.NameF1, key.NameF9, key.NameF10, key.NameF11:
			case "O", "F", "+", "=", "-":
				f = key.Filter{Name: n, Required: key.ModShortcut}
			default:
				continue
			}
		} else if n == key.NameReturn || n == key.NameEnter || n == key.NameSpace {
			f.Focus = &u.keyTag // a focused button uses them itself
		}
		fs = append(fs, f)
	}
	fs = append(fs, key.FocusFilter{Target: &u.keyTag})
	if m := u.menu; m != nil && !m.seen {
		m.seen = true
		u.blur = u.blur || !u.was
	}
	if u.blur || !u.was && gtx.Focused(nil) {
		u.blur = false
		gtx.Execute(key.FocusCmd{Tag: &u.keyTag})
	}
	for {
		e, ok := gtx.Event(fs...)
		if !ok {
			return
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			u.press(gtx, k)
		}
	}
}

func (u *ui) press(gtx C, k key.Event) {
	ctrl := k.Modifiers.Contain(key.ModShortcut)
	switch {
	case k.Name == key.NameF11:
		u.fullscreen()
		return
	case k.Name == key.NameF9 && u.w != nil && u.w.e != nil && u.menu == nil && u.dlg == nil:
		u.w.focusMode(!u.w.e.calm)
		return
	case k.Name == key.NameEscape && u.w != nil && u.w.e != nil && u.w.e.calm && u.menu == nil && u.dlg == nil:
		u.w.focusMode(false)
		return
	case k.Name == key.NameF10 && u.full:
		u.top.open = !u.top.open
		return
	case k.Name == key.NameF1:
		u.keysBox()
		return
	case u.menu != nil:
		switch m := u.menu; k.Name {
		case key.NameEscape:
			u.menu = nil
		case key.NameDownArrow:
			m.step(1)
		case key.NameUpArrow:
			m.step(-1)
		case key.NameReturn, key.NameEnter:
			if m.sel > 0 {
				u.menu = nil
				m.items[m.sel-1].do()
			}
		}
		return
	case u.dlg != nil:
		if k.Name == key.NameEscape {
			if u.dlg.stay == nil || !u.dlg.stay() {
				u.shut()
			}
		} else if ctrl && k.Name == "V" && u.dlg.picture != nil {
			u.pastePicture(u.dlg.picture)
		} else if (k.Name == key.NameReturn || k.Name == key.NameEnter) && u.dlg.enter != nil {
			u.dlg.enter()
		}
		return
	case ctrl && k.Name == "O":
		u.pickBook()
		return
	case k.Name == key.NameEscape && u.was:
		gtx.Execute(key.FocusCmd{Tag: &u.keyTag})
		return
	}
	if u.r != nil {
		u.r.press(gtx, k, ctrl)
	} else if u.w != nil {
		u.w.key(k, ctrl)
	} else if u.nv != nil {
		u.novelKey(k, ctrl)
	} else if k.Name == key.NameEscape && u.full {
		u.fullscreen()
	} else if ctrl && k.Name == "V" {
		u.web.paste = true
	}
}

func (u *ui) fullscreen() {
	u.full = !u.full
	u.peek()
	if u.win == nil {
		return
	}
	m := app.Windowed
	if u.full {
		m = app.Fullscreen
	}
	go u.win.Option(m.Option())
}

/* ---------- menus and help ---------- */

func (u *ui) menuBar() W {
	b := func(n string, items func() []entry) W {
		return u.btn("bar/"+n, n, B{look: quiet, small: true}, func() { u.open(items()) })
	}
	return func(gtx C) D {
		d := pad(3, 8, 3, 8, ends(flow(2, b("File", u.fileMenu), b("Settings", u.setMenu), b("Help", u.helpMenu)), u.winBtns()))(gtx)
		d.Size.X = gtx.Constraints.Max.X
		return d
	}
}

func (u *ui) fileMenu() []entry {
	l := []entry{{label: "Open book…", key: "Ctrl+O", do: u.pickBook}, {label: "Novel from a link…", do: func() { u.linkBox("") }}}
	if len(u.lib.web) > 0 {
		l = append(l, entry{label: "Check all for new chapters", do: u.webAll})
	}
	n := 0
	for _, b := range u.lib.sorted("opened") {
		if u.r != nil && b.ID == u.r.book.ID || n == 5 {
			continue
		}
		if n++; n == 1 {
			l = append(l, entry{label: "Open recent"})
		}
		l = append(l, entry{label: short(b.Title, 40), do: func() { u.openBook(obj{"id": b.ID}) }})
	}
	l = append(l, entry{})
	if u.w != nil {
		l = append(l, entry{label: "Library", do: u.home}, entry{label: "My novels", do: u.w.goHome})
		if u.w.n != nil {
			l = append(l, entry{label: "Table of contents", do: u.w.contents}, entry{label: "Export as EPUB…", do: u.w.export}, entry{label: "Cover…", do: func() { u.coverBox(u.w.n.ID) }})
		}
		l = append(l, entry{})
	} else {
		l = append(l, entry{label: "Be a Writer", do: u.openWriter})
	}
	if u.r != nil {
		l = append(l, entry{label: "Library", do: u.home}, entry{label: "Page of this novel", key: "H", do: u.toNovel}, entry{}, entry{label: "This novel"})
		l = append(append(l, u.novelItems(u.r.book.ID)...), entry{})
	} else if u.nv != nil {
		l = append(l, entry{label: "Library", do: u.home}, entry{}, entry{label: "This novel"})
		l = append(append(l, u.novelItems(u.nv.v.Book.ID)...), entry{})
	}
	return append(l, entry{label: "Library folder…", do: u.folderBox}, entry{}, entry{label: "Exit", do: u.quit})
}

func (u *ui) setMenu() []entry {
	p := func(n string) func() { return func() { u.panelOr(n) } }
	return []entry{{label: "Theme…", do: func() { u.open(u.themeMenu()) }}, {label: "Appearance…", do: p("look")}, {label: "Voices…", do: p("voice")}, {label: "AI tools…", do: u.toolsBox}, {label: "Word and name fixes…", do: p("names")}, {label: "New chapters…", do: u.webModeBox}, {label: "Library folder…", do: u.folderBox}, {}, {label: "Full screen", key: "F11", do: u.fullscreen}}
}

func (u *ui) helpMenu() []entry {
	return []entry{{label: "Keyboard shortcuts", key: "F1", do: u.keysBox}, {label: "How to use Tez Reader", do: u.guideBox}, {}, {label: "About", do: u.aboutBox}}
}

// panelOr opens a panel beside the page, or the same content as a dialog when
// no novel is open.
func (u *ui) panelOr(n string) {
	if u.r != nil {
		if u.r.panel != n {
			u.r.togglePanel(n)
		}
		return
	}
	u.loadPanel(n)
	u.show(480, nil, func() []W {
		t, l := u.panel(n)
		if n == "look" {
			l = append([]W{u.sample()}, l...)
		}
		return append(append([]W{u.h2(t)}, l...), flow(8, u.btn("done", "Done", B{look: mainB}, u.shut)))
	})
}

func (u *ui) quit() {
	if u.win != nil {
		go u.win.Perform(actionClose)
	}
}

var shortcuts = []struct {
	title string
	keys  [][2]string
}{
	{"Anywhere", [][2]string{{"Ctrl+O", "Open a book"}, {"F1", "This list"}, {"F11", "Full screen. The options hide; move to the top for the handle that shows them"}, {"F10", "Show or hide the options in full screen"}}},
	{"Reading", [][2]string{{"← → Space", "Turn the page"}, {"Ctrl+← Ctrl+→", "Previous or next chapter"}, {"O", "Switch between the original and your changed text"}, {"Ctrl+F", "Search"}, {"Ctrl++ Ctrl+-", "Larger or smaller text"}, {"H", "The page of this novel"}, {"C", "Chapters"}, {"B", "Bookmark this place"}, {"M", "Bookmarks and notes"}, {"N", "Names and words"}, {"A", "AI"}, {"I", "Pictures"}, {"Ctrl+C", "Copy the selected text"}, {"Esc", "Close a panel, or go back to the library"}}},
	{"Be a Writer", [][2]string{{"F9", "Focus: only the page you write on"}, {"Ctrl+B I U", "Bold, italic, underline"}, {"Ctrl+Z Ctrl+Y", "Undo, redo"}, {"Ctrl+F", "Find and replace"}, {"Ctrl+Shift+N", "Footnote"}, {"Ctrl+Shift+X", "Strikethrough"}, {"Shift+Enter", "New line in the same paragraph"}, {"Ctrl+V", "Paste text or a picture"}}},
	{"Narrator", [][2]string{{"L", "Listen or pause"}, {"S", "Skip one paragraph"}, {"W", "Back one paragraph"}}},
}

func (u *ui) keysBox() {
	u.show(560, u.shut, func() []W {
		l := []W{u.h2("Keyboard shortcuts")}
		for _, s := range shortcuts {
			l = append(l, u.h3(s.title))
			for _, k := range s.keys {
				l = append(l, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(fixed_(150, u.text(k[0], T{size: 13, bold: true}))), layout.Flexed(1, u.text(k[1], T{})))
				})
			}
		}
		return append(l, flow(8, u.btn("close", "Close", B{look: mainB}, u.shut)))
	})
}

func (u *ui) guideBox() {
	guide := [][2]string{
		{"Open a novel", "Choose File, then Open book, or drop a file on the window. EPUB, PDF and ZIP files work. The library keeps its own copy."},
		{"Get a novel from a link", "Choose File, then Novel from a link, and paste the address of the page that lists the chapters. New chapters are added when they come out. You can change that under Settings, New chapters."},
		{"Fix a wrong name", "Select the word in the text and choose Fix word. You can change it in this novel or in all of them."},
		{"Tidy up a novel", "On the page of a novel, choose Refine for its title, author, summary, cover and text. Remove watermarks takes out the lines that websites add. Remove translation brings the original back."},
		{"Translate", "Open AI, choose your tool and language, then this chapter or the whole novel. To see the text from before, use the Original button at the top."},
		{"Listen", "Press Listen. The narrator reads the text on the page, original or translated, with a voice for its language."},
		{"Notes and bookmarks", "Select words and choose Note, or use the bookmark sign at the top."},
		{"Pictures", "Press I while reading to have your AI tool draw a scene or a character, or to paste a picture of your own. A picture you keep stands in the text. Cover, in the menu of a novel, works the same way."},
		{"Pages, colors and full screen", "Aa has the text size and turns scrolling into pages. The round color sign at the top right changes the color and the light or dark theme of the whole app. Full screen is beside it."},
		{"Write your own novel", "Choose Be a Writer in the library or in the File menu. Your words are saved as you type. The table of contents page is where you add, rename and reorder chapters. Focus hides everything but the page."},
		{"Take a novel elsewhere", "Choose File, then Export. You get a new EPUB with your changes and translations."},
	}
	u.show(560, u.shut, func() []W {
		l := []W{u.h2("How to use Tez Reader")}
		for _, g := range guide {
			l = append(l, stack(2, u.label(g[0]), u.text(g[1], T{})))
		}
		return append(l, flow(8, u.btn("close", "Close", B{look: mainB}, u.shut), u.btn("keys", "Keyboard shortcuts", B{}, u.keysBox)))
	})
}

func (u *ui) aboutBox() {
	u.show(460, u.shut, func() []W {
		return []W{u.h2(appName), u.text("A fast novel reader with word fixes, AI translation and an offline narrator. The window and the text are drawn by the app itself, without a web view.", T{}),
			u.note("Your novels stay on this computer. Text is sent out only when you use an online AI tool."), flow(8, u.btn("close", "Close", B{look: mainB}, u.shut))}
	})
}

func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

func (u *ui) title(book string) {
	t := appName
	if book != "" {
		t = book + " - " + appName
	}
	if u.win != nil {
		go u.win.Option(app.Title(t))
	}
}
