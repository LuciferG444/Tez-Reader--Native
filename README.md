# Tez Reader - Native

Tez Reader - Native is a fast, free and open-source EPUB reader for Windows, made for novels. It draws its own window and text, with no web view or browser engine inside. It opens EPUB and PDF books, gets novels from a link, fixes wrong names and words across a whole novel, translates chapters with the AI tool you already use, and reads aloud offline. It also has a separate place to write your own novels.

**Download:** [Windows installer](https://github.com/LuciferG444/Tez-Reader--Native/releases/latest/download/TezReader-Native-Setup.exe) · [Windows, without installing](https://github.com/LuciferG444/Tez-Reader--Native/releases/latest/download/TezReader-Native.exe)

![A novel with the chapter list and the names panel open](docs/names.png)

This is the native edition of [Tez Reader](https://github.com/LuciferG444/Tez-Reader). [What differs](#compared-with-tez-reader) is listed below. For Android, there is [Tezroid](https://github.com/LuciferG444/Tezroid).

## Features

### Reading
- Opens **EPUB** and **PDF** files, and **ZIP** files that hold books. You can also drop a file on the window.
- Gets a novel **from a link**: paste the address of its page on a website, check the chapter list, and it becomes a book in your library. You can read while the rest comes in. It understands many kinds of sites, also ones that have no chapter list or load their chapters in the background.
- Looks for **new chapters** twice a day while it is open, or when you ask, and adds them. Your place, notes, edits and name fixes stay.
- **Updates a novel** that is not complete, from a newer EPUB, PDF or ZIP, or from a link. You see which chapters are new, they go to their right place, at the start, in the middle or at the end, and everything you did in the novel stays. An update from a file can be undone. The page of a novel says when chapters are missing, such as "Chapters 1 to 10 are missing".
- PDF novels are turned into normal flowing text with chapters.
- Each novel has its own page with its cover, summary, progress and chapters.
- The whole app comes in **blue, green or red**, each from light to black. The round sign at the top right changes it. The page can also have any background and text color.
- **Font** at the top right changes the text: eight fonts that come with the app, the ones on your computer, or your own font file. Set the size, thickness, spacing, first line indent, width and alignment, and go back to normal with one press.
- **Removes unwanted bold**: when a whole chapter is bold by mistake, the app shows it as normal text. You can also remove all bold, or keep it all.
- Search inside a novel, bookmarks, and notes on selected words.
- It opens each novel where you stopped.
- **Help** explains every feature, with steps and pictures. You can search it.
- Read by scrolling, or **turn pages** with one page or two side by side. **Font** has the choice.
- In **full screen** (the button at the top right, or `F11`) the options hide while you read or write. Move the mouse to the top or scroll up, and a small bar in the top middle brings them back. The page moves down for them, so they cover no text.

![Getting a novel from a link, shown with a test site](docs/link.png)

![The page of a novel](docs/novel.png)

![The font panel beside a chapter](docs/font.png)

### Fixing names and words
- Replace a wrong name or word everywhere in one novel, or in all novels, and see the changes before you save.
- The app lists the names it finds in a novel and points out similar spellings that may be the same person.
- Edit any paragraph by hand, and make selected words **bold or italic**.
- **Paste chapters**: copy a chapter from anywhere and paste it into a novel. The app fills in the next missing number. You can replace the text of a chapter the same way, and undo it.
- **Refine** a novel: change its title, author, summary and cover, and find the chapters of a book that has no table of contents. Each one then starts on a new page.
- **Remove watermarks**, the lines that websites put into a text. The app points out lines that look like one.
- A switch at the top goes between **Original** and your **Translated** or **Edited** text.

![Selected words with the buttons beside them, in the dark theme](docs/reading-dark.png)

### Translating and editing with AI
- Translate, smooth out a rough machine translation, or give your own instruction, for selected paragraphs, a chapter, a range of chapters or the whole novel.
- **Remove a translation** again, from some chapters or the whole novel.
- Have AI draw **a scene or a character** while you read, or paste a picture of your own. The pictures you keep stand in the text.
- Character names are remembered, to keep them the same from chapter to chapter.
- You choose the tool:

| Tool | What it needs |
| --- | --- |
| Claude (Claude Code), ChatGPT (Codex), Gemini (Antigravity) | The tool installed and signed in with your own account |
| Ollama, LM Studio | A model running on your computer |
| Claude, OpenAI or Gemini API | Your own API key, billed per use |
| Any chat app | Nothing. Copy the text out and paste the reply back |

### Reading aloud
- 27 natural English voices, plus Hindi, Spanish, French, Italian and Portuguese ones, that run on your computer. They need one download of about 360 MB and then work offline. The voices built into Windows work too.
- The narrator reads the text on the page, original or translated, and picks a voice for its language.
- Choose a voice for each character. The app guesses who is speaking, so it is sometimes wrong. You can correct any line.

### Be a Writer
- The blue button at the top right of the library opens it.
- Your own novels, in their own library, marked as Writing, Idea, On hold, Finished or Dropped.
- A clean page with bold, italics, headings, quotes, scene breaks, footnotes, pictures, find and replace, word counts and a daily goal.
- Each novel has a **contents page** with its cover, word counts and chapters. Open, add, rename and delete chapters there, and drag them into another order. Exported books get a contents page too.
- **Focus** (`F9`) hides everything but the page. Misspelled words are underlined, with the spelling checker of Windows.
- Everything is saved as you type. Earlier versions of each chapter are kept, and deleted chapters can be brought back.
- The AI editor suggests corrections, and you accept or reject each one.
- A page for each character, loose notes, and a name generator that works offline.
- **Export** saves the novel as an EPUB with its cover.

![Writing a chapter with the page of a character open](docs/writing.png)

![The table of contents of a novel being written](docs/contents.png)

### Library
- Reading status, star ratings, collections and notes for each novel.
- Every novel has its own folder in `Tez Reader Library` in your home folder, with a copy of the book and your edits, notes and bookmarks. You can move the library anywhere.
- Give any novel a **cover**: your own picture, one from the book, or one that AI makes.
- **Export** saves a new EPUB with your edits, translations and word fixes in it.

![Choosing a cover for a novel](docs/cover.png)

## Compared with Tez Reader

Both apps use the same library folder, so your novels, notes, translations and downloaded voices are in both. Only one of them can be open at a time.

This edition does what Tez Reader does, with these differences:

- It runs only on Windows. The code builds on Linux for development, but no Mac or Linux version is made
- It has no browser engine, so a book's own fonts and page design are not shown, only its headings, bold, italics, pictures and links

## Install

You need Windows 10 or 11, 64-bit.

1. Download [TezReader-Native-Setup.exe](https://github.com/LuciferG444/Tez-Reader--Native/releases/latest/download/TezReader-Native-Setup.exe) and open it.
2. Windows may show "Windows protected your PC" because the app is not signed. Click **More info**, then **Run anyway**.

It installs for you only and does not ask for an administrator. Uninstalling it leaves your library where it is.

## Keys

| Key | Action |
| --- | --- |
| `←` `→` `Space` | Move by a screen |
| `Ctrl` + `←` / `→` | Previous or next chapter |
| `Ctrl` + `O` | Open a book |
| `Ctrl` + `F` | Search |
| `Ctrl` + `+` / `-` | Text size |
| `C` | Chapters |
| `B` | Bookmark this place |
| `M` | Bookmarks and notes |
| `N` | Names and words |
| `A` | AI |
| `I` | Pictures |
| `F` | Font and colors |
| `Ctrl` + `B` / `I` | Make the selected words bold or italic |
| `H` | The page of the novel |
| `L` | Listen or pause |
| `S` / `W` | Narrator: skip or go back one paragraph |
| `O` | Switch between the original and your version |
| `F9` | Focus, in Be a Writer |
| `F1` | All shortcuts |
| `F11` | Full screen |
| `F10` | Show or hide the options in full screen |
| `Esc` | Close a panel, or go back to the library |

## Your files and privacy

- Your original book files are never changed.
- Books, notes and settings stay on your computer. Text is sent out only when you use an online AI tool, and then only the part you chose, with the names the app has collected for that novel.
- Novels from a link are fetched straight from their site, one page at a time. Only chapters that anyone can open are fetched, and pages that a site closes to apps are left alone. Follow the rules of the site.
- API keys are stored encrypted with your Windows sign-in.

## Known limits

- Scanned PDFs are pictures of pages. They can be read, but translation, word fixes and the narrator need real text.
- PDFs with complex layouts, such as columns or tables, may not convert cleanly.
- Novels from a link work on sites whose pages hold the chapter list and the text. A site that needs a sign-in, or that checks for a real browser, does not work.
- A book's own fonts and page design are not used. Headings, bold, italics, pictures and links are.

## Build it yourself

You need [Go 1.27](https://go.dev/dl/), and [NSIS](https://nsis.sourceforge.io/) for the installer. This works on Windows with Git Bash, and on Linux:

```
build/windows/build.sh
```

The results are in `build/bin`. GitHub also builds the app and tries it on Windows, with the steps in `.github/workflows/build.yml`.

To run the tests:

```
go test ./...
```

## How the code is organized

Everything is Go. The window and the text are drawn with [Gio](https://gioui.org), which uses Direct3D 11 on Windows.

| Folder | What it does |
| --- | --- |
| `app/` | The app: window, library, reading page, panels, narrator and Be a Writer |
| `epub/` | Opens books and exports edited copies |
| `pdf/` | Turns a PDF into an EPUB |
| `rules/` | Replaces words and names |
| `ai/` | Talks to the AI tools |
| `cast/` | Guesses who speaks each line |
| `voice/` | Downloads and runs the offline voices |
| `web/` | Gets novels from websites |
| `store/` | Keeps the library, one folder per novel |
| `server/` | Connects the app to everything above, inside the program. It opens no port |
| `art/` | Asks the AI tools for pictures |
| `write/` | Keeps the novels you write and exports them |

Settings and voices are kept in `%APPDATA%\TezReader`.

## Contributors

- [LuciferG444](https://github.com/LuciferG444), creator and owner
- [Claude](https://github.com/claude), AI coding assistant by Anthropic

## Contact

luciferg.dev@gmail.com

## License

[MIT](LICENSE). The parts made by others are listed in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt). The natural voices are a separate download:

- [Kokoro-82M](https://huggingface.co/hexgrad/Kokoro-82M) voices, Apache 2.0
- [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) speech engine, Apache 2.0. Its build includes [espeak-ng](https://github.com/espeak-ng/espeak-ng), GPL 3

The pictures show *Moby-Dick* by Herman Melville, which is in the public domain.
