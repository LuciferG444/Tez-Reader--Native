package main

import "strings"

// guide explains every feature. The other Tez apps show the same list.
var guide = [][2]string{
	{"Open a novel", "Choose File, then Open book, or drop a file on the window. EPUB, PDF and ZIP files work. The library keeps its own copy, so the file you opened is never changed."},
	{"Get a novel from a website", "Choose File, then Novel from a link, and paste the address of the novel's page. The chapters are fetched one by one and made into a book. When new ones come out, they are added without touching your place, notes or changes. Only chapters that anyone can open are fetched."},
	{"Update novel", "For a novel that is not complete. Open its page and choose Update, or use the three dots on its cover. Give it a newer file, or a link to a website that has more chapters. You see which chapters are new before anything is added. They go to their right place, also in the middle, and your reading place, notes, name fixes and translations stay. If an update from a file was wrong, Put the old version back undoes it."},
	{"Refine", "For book files that were made badly. It finds the chapters when the file has no table of contents, and lets you rename, add or remove lines in that list. You can also change the title, author, cover and summary there, or let AI write the summary. The text of the novel stays the same."},
	{"Edit details", "Your own things about a novel: status, stars, collections and a note. The status follows your reading until you choose one."},
	{"Collections", "Groups of novels in the library, such as Favorites. Choose New collection on the left. A novel can be in more than one."},
	{"Remove watermarks", "Takes out lines that websites put between the text, such as “Read this on …”. It looks for lines that repeat, and shows what it will remove first. You can also select such a line while you read and choose Remove. You can undo it."},
	{"Names and word fixes", "Select a wrong word or name in the text and choose Fix word. It then changes everywhere in this novel, or in all of them. Names, at the top, lists every fix, and AI translations use the names you chose."},
	{"Translate and edit with AI", "Open AI, choose your tool and what you want: translate, improve or fix the text. It can work on a selected part, a chapter or the whole novel. The text from before is kept, so you can always go back to it."},
	{"Original and Translated", "These buttons at the top switch between the text of the file and your translated or edited text. The chapter names and the narrator change with it."},
	{"Remove translation", "Takes a translation out of one chapter, some chapters or the whole novel. The changes you typed yourself stay, and you can put the translation back."},
	{"Narrator", "Press Listen to have the novel read aloud. It reads the text on the page, original or translated, in a voice for its language. In Voices you choose the narrator, and a voice for each character. The natural voices are one download and then work without internet."},
	{"Notes and bookmarks", "The bookmark sign at the top keeps a place. For a note, select words and choose Note. They stay marked, and a click shows your note. A note can also belong to a whole chapter. Notes, at the top, lists them all."},
	{"Pictures", "Lets AI draw a scene or a character. Select a part of the text and choose Picture, or open Pictures at the top. Keep the ones you like, and they show in the chapter. You can add your own pictures too."},
	{"Cover", "Gives a novel a new cover. Use your own picture, or let AI make one. Choose Cover with the three dots on the novel."},
	{"Export", "Makes a new EPUB with your changes, translation, name fixes and pictures in it, to read on another device or app."},
	{"Be a Writer", "A place to write your own novels. Its button is at the top right of the library. It has a library of its own with a status for each novel, a contents page, footnotes, notes about characters, a name generator, pictures, and an AI editor whose changes you accept or refuse one by one. Focus, or F9, hides all but the page. Everything is saved while you type."},
	{"Look of the page", "Appearance changes the letters, their size, the colors of the page and text, and whether you scroll or turn pages. Theme, the small round icon at the top, changes the color of the whole app, light or dark."},
	{"Full screen", "Press F11, or use the button at the top right. The options hide while you read or write. Move the mouse to the top or scroll up, then click the small bar in the middle to get them back. F10 does the same."},
	{"Library folder", "All novels, notes and changes are ordinary files in one folder. Choose File, then Library folder, to open it or to move it. Copy it to keep a backup."},
}

func (u *ui) guideBox() {
	u.put("guide/q", "")
	u.show(620, nil, func() []W {
		q := strings.ToLower(strings.TrimSpace(u.value("guide/q")))
		l := []W{}
		for _, g := range guide {
			if strings.Contains(strings.ToLower(g[0]+" "+g[1]), q) {
				l = append(l, stack(3, u.text(g[0], T{bold: true}), u.text(g[1], T{})))
			}
		}
		if len(l) == 0 {
			l = append(l, u.note("Nothing about this was found."))
		}
		return l
	})
	u.focus = "guide/q"
	u.dlg.head = func() W {
		return stack(10, u.h2("What everything does"), u.field("guide/q", F{hint: "Find a feature"}))
	}
	u.dlg.foot = func() W {
		return flow(8, u.btn("close", "Close", B{look: mainB}, u.shut), u.btn("keys", "Keyboard shortcuts", B{}, u.keysBox))
	}
}
