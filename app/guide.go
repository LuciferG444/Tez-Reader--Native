package main

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
)

type guideItem struct {
	title, text string
	steps       []string
	pics        [][2]string // the name in help, and what it shows
}

// guide explains every feature. The other Tez apps show the same list.
var guide = []guideItem{
	{title: "Open a novel", text: "Choose File, then Open book, or drop a file on the window. EPUB, PDF and ZIP files work. The library keeps its own copy, so the file you opened is never changed.", pics: [][2]string{{"library", "The library, with collections on the left"}}},
	{title: "Get a novel from a website", text: "Choose File, then Novel from a link, and paste the address of the novel's page. The chapters are fetched one by one and made into a book. When new ones come out, they are added without touching your place, notes or changes. Only chapters that anyone can open are fetched.", pics: [][2]string{{"link", "The chapters found behind a link"}}},
	{title: "Update novel", text: "For a novel that is not complete, also one that you downloaded as an EPUB. It adds the chapters that are missing, at the start, in the middle or at the end. Your reading place, notes, name fixes and translations stay.", steps: []string{
		"Open the page of the novel. If chapters are missing, it says which ones, such as “Chapters 1 to 10 are missing”.",
		"Press Add them or Update novel. You also find Update novel with the three dots on a cover, and in the File menu.",
		"Choose a newer file that has the chapters, or paste a link to a website that has them. The best link is the page that lists the chapters. On a site without such a list, paste the link of the first chapter you need.",
		"You see which chapters are new. Take out the ones you do not want, then press Add. Each one goes to its place by its number, so chapter 1 comes before chapter 11.",
		"Chapters that you have already are not added twice. If an update from a file was wrong, Put the old version back undoes it.",
	}, pics: [][2]string{{"gap", "The page of a novel whose first chapters are missing"}, {"update", "Choose a newer file, or paste a link"}, {"found", "The chapters that would be added"}}},
	{title: "Add or replace a chapter by pasting", text: "For chapters that you copy yourself from a website or a document. Each one goes to its place by its number.", steps: []string{
		"Open the page of the novel and press Paste chapters. It is also in the File menu and behind the three dots on a cover.",
		"The number of the first missing chapter is there already. Copy the text of that chapter and paste it into the box.",
		"Press Add chapter. The next missing number comes by itself. With chapters 1, 2, 3, 8 and 10, you are asked for 4, 5, 6, 7, then 9, then 11.",
		"If the text starts with a line such as “Chapter 5: The Bell”, its number and title are taken from there. You can also change the number, or click one beside Missing.",
		"To give a chapter other text, choose Replace a chapter, pick it and paste the new text. While you read, use File and then Replace this chapter.",
		"Undo takes back the last chapter you added or replaced.",
	}, pics: [][2]string{{"paste", "The first missing chapter, pasted in"}, {"replace", "Giving one chapter other text"}}},
	{title: "Refine", text: "For book files that were made badly, for example with the whole novel in one piece and no table of contents. The original file is never changed.", steps: []string{
		"Open the page of the novel and press Refine. It reads the text and looks for lines that are headings, such as “Chapter 12” or “Chapter 12: The Lamp”.",
		"You get a list of what it found. Beside each name you see how that chapter starts, so you can check it.",
		"Change a name, take out a line that is not a chapter with ×, or add a chapter that was not found by typing its first words.",
		"Press Save. Each chapter now starts on a page of its own while you read, and Chapters lists them all.",
		"On the other two tabs you can change the title, author, cover and summary. Export writes all of it into a new EPUB.",
	}, pics: [][2]string{{"refine", "The chapters that Refine found"}, {"page", "Each chapter starts on a new page"}}},
	{title: "Edit details", text: "Your own things about a novel: status, stars, collections and a note. The status follows your reading until you choose one.", pics: [][2]string{{"details", "Status, stars, collections and your own note"}}},
	{title: "Collections", text: "Groups of novels in the library, such as Favorites. Choose New collection on the left. A novel can be in more than one."},
	{title: "Remove watermarks", text: "Takes out lines that websites put between the text, such as “Read this on …”. It looks for lines that repeat, and shows what it will remove first. You can also select such a line while you read and choose Remove. You can undo it.", pics: [][2]string{{"cut", "Lines that repeat, and where they stand"}}},
	{title: "Names and word fixes", text: "Select a wrong word or name in the text and choose Fix word. It then changes everywhere in this novel, or in all of them. Names, at the top, lists every fix, and AI translations use the names you chose.", pics: [][2]string{{"fix", "Fixing a name everywhere"}}},
	{title: "Translate and edit with AI", text: "Open AI, choose your tool and what you want: translate, improve or fix the text. It can work on a selected part, a chapter or the whole novel. The text from before is kept, so you can always go back to it.", pics: [][2]string{{"ai", "The AI panel beside the text"}}},
	{title: "Original and Translated", text: "These buttons at the top switch between the text of the file and your translated or edited text. The chapter names and the narrator change with it.", pics: [][2]string{{"orig", "The two buttons at the top"}}},
	{title: "Remove translation", text: "Takes a translation out of one chapter, some chapters or the whole novel. The changes you typed yourself stay, and you can put the translation back."},
	{title: "Narrator", text: "Press Listen to have the novel read aloud. It reads the text on the page, original or translated, in a voice for its language. In Voices you choose the narrator, and a voice for each character. The natural voices are one download and then work without internet.", pics: [][2]string{{"listen", "The player at the bottom of the page"}}},
	{title: "Notes and bookmarks", text: "The bookmark sign at the top keeps a place. For a note, select words and choose Note. They stay marked, and a click shows your note. A note can also belong to a whole chapter. Notes, at the top, lists them all.", pics: [][2]string{{"note", "Words with a note"}}},
	{title: "Pictures", text: "Lets AI draw a scene or a character. Select a part of the text and choose Picture, or open Pictures at the top. Keep the ones you like, and they show in the chapter. You can add your own pictures too.", pics: [][2]string{{"art", "Asking for a picture of a scene"}}},
	{title: "Cover", text: "Gives a novel a new cover. Use your own picture, or let AI make one. Choose Cover with the three dots on the novel.", pics: [][2]string{{"cover", "Choosing or making a cover"}}},
	{title: "Export", text: "Makes a new EPUB with your changes, translation, name fixes and pictures in it, to read on another device or app.", pics: [][2]string{{"menu", "Options on a novel’s page. The three dots on a cover open the same list"}}},
	{title: "Be a Writer", text: "A place to write your own novels. Its button is at the top right of the library. It has a library of its own with a status for each novel, a contents page, footnotes, notes about characters, a name generator, pictures, and an AI editor whose changes you accept or refuse one by one. Focus, or F9, hides all but the page. Everything is saved while you type.", pics: [][2]string{{"write", "Writing a chapter"}}},
	{title: "Font", text: "Press Font at the top while you read. Choose a font from the list, where each one is written in its own letters, and set the size, thickness, line spacing, letter spacing, space between paragraphs, first line indent and alignment. The page changes while you move them. Add a font file puts a font of your own in the list, as a TTF, OTF or WOFF file. If it has separate files for bold and italic, choose them together. Back to normal undoes everything.", pics: [][2]string{{"font", "The font options beside the text"}}},
	{title: "Bold and italic", text: "Some websites make a whole chapter bold by mistake. Tez Reader shows such a chapter normally.", steps: []string{
		"To take all bold out of a novel, press Font while you read and choose Remove all under Bold text in this novel. Headings stay bold. Keep all shows the bold as it is in the file.",
		"To make words bold or italic, select them and press B or I in the small bar. Press it again to take it off. The keys are Ctrl+B and Ctrl+I.",
		"Undo changes, in the same bar, brings the paragraph back as it was.",
	}, pics: [][2]string{{"bold", "B and I appear when you select words"}}},
	{title: "Look of the page", text: "Font also has the colors of the page and text, and lets you choose whether you scroll or turn pages. Theme, the small round icon at the top, changes the color of the whole app, light or dark.", pics: [][2]string{{"look", "Pages and colors, below the font"}}},
	{title: "Full screen", text: "Press F11, or use the button at the top right. The options hide while you read or write. Move the mouse to the top or scroll up, then click the small bar in the middle to get them back. F10 does the same.", pics: [][2]string{{"full", "The small bar in the top middle"}}},
	{title: "Library folder", text: "All novels, notes and changes are ordinary files in one folder. Choose File, then Library folder, to open it or to move it. Copy it to keep a backup."},
}

// The pictures are of this app's own screens, taken at twice their size.
//
//go:embed help
var helpFiles embed.FS

func (g *guideItem) has(q string) bool {
	return strings.Contains(strings.ToLower(g.title+" "+g.text+" "+strings.Join(g.steps, " ")), q)
}

// guideBox opens Help, at one feature if name is given. A dialog that is open
// comes back after it as it was.
func (u *ui) guideBox(name string) {
	under, list := u.dlg, u.lists["dialog"]
	u.dlg = nil
	u.put("guide/q", "")
	u.show(720, nil, func() []W {
		q := strings.ToLower(strings.TrimSpace(u.value("guide/q")))
		l := []W{}
		for i := range guide {
			if g := &guide[i]; g.has(q) {
				l = append(l, u.guideItem(g))
			}
		}
		if len(l) == 0 {
			l = append(l, u.note("Nothing about this was found."))
		}
		return l
	})
	u.focus = "guide/q"
	for i, g := range guide {
		if g.title == name {
			at(u.lists, "dialog").Position = layout.Position{BeforeEnd: true, First: i}
		}
	}
	u.dlg.head = func() W {
		return stack(10, u.h2("What everything does"), u.field("guide/q", F{hint: "Find a feature", change: func(string) { delete(u.lists, "dialog") }}))
	}
	u.dlg.foot = func() W {
		if under != nil {
			return flow(8, u.btn("close", "Back", B{look: mainB}, func() { u.dlg.stay() }))
		}
		return flow(8, u.btn("close", "Close", B{look: mainB}, u.shut), u.btn("keys", "Keyboard shortcuts", B{}, u.keysBox))
	}
	if under != nil {
		u.dlg.stay = func() bool {
			u.dlg, u.lists["dialog"] = under, list
			if list == nil {
				delete(u.lists, "dialog")
			}
			return true
		}
	}
}

func (u *ui) guideItem(g *guideItem) W {
	l := []W{u.text(g.title, T{size: 15, bold: true}), u.text(g.text, T{})}
	for i, s := range g.steps {
		l = append(l, pad(1, 0, 1, 4, func(gtx C) D {
			return layout.Flex{}.Layout(gtx, layout.Rigid(fixed_(22, u.text(fmt.Sprintf("%d.", i+1), T{color: u.p.accent, bold: true}))), layout.Flexed(1, u.text(s, T{})))
		}))
	}
	for _, p := range g.pics {
		l = append(l, pad(8, 0, 6, 0, stack(4, u.helpPic(p[0]), u.note(p[1]))))
	}
	return pad(0, 0, 8, 0, stack(4, l...))
}

// helpPic is a picture as wide as the dialog. Its place is kept while it loads.
func (u *ui) helpPic(name string) W {
	name = "help/" + name + ".webp"
	size, ok := helpSizes[name]
	if !ok {
		if b, err := helpFiles.ReadFile(name); err == nil {
			c, _, _ := image.DecodeConfig(bytes.NewReader(b))
			size = image.Pt(c.Width, c.Height)
		}
		helpSizes[name] = size
	}
	return func(gtx C) D {
		if size.X == 0 {
			return D{}
		}
		w := min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(size.X)*.57))
		s := image.Pt(w, w*size.Y/size.X)
		in := gtx
		in.Constraints.Min.X = 0
		return box(u.p.tint, u.p.line, 6, func(gtx C) D {
			if p := u.pic.get("/" + name); p.ready {
				drawFit(gtx, p, s, false)
			}
			return D{Size: s}
		})(in)
	}
}

var helpSizes = map[string]image.Point{}
