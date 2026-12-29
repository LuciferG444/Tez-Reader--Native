# Tez Reader - Native

A fast novel reader for Windows that draws its own window and text. It has no web view and no browser engine inside. It opens EPUB and PDF books, fixes wrong names and words across a whole novel, translates chapters with the AI tool you already use, reads aloud offline, and has a place to write your own novel.

**Download:** [Windows installer](https://github.com/LuciferG444/Tez-Reader--Native/releases/latest/download/TezReader-Native-Setup.exe) · [Windows, without installing](https://github.com/LuciferG444/Tez-Reader--Native/releases/latest/download/TezReader-Native.exe)

![A novel with the chapter list and the names panel open](docs/names.png)

This is the native edition of [Tez Reader](https://github.com/LuciferG444/Tez-Reader). [What differs](#compared-with-tez-reader) is listed below.

## Features

### Reading
- Opens **EPUB** and **PDF** files, and **ZIP** files that hold books. You can also drop a file on the window.
- Gets a novel **from a link**. Paste the address of its page on a website, check the chapter list, and it becomes a book in your library. You can read while the rest comes in, and new chapters are added when they come out.
- PDF novels are turned into normal flowing text with chapters.
- Five themes, any of eight background and text colors, eight fonts, and your own text size, line spacing and width.
- Search inside a novel, bookmarks, and notes on selected words.
- It opens each novel where you stopped.
- In full screen (`F11`) the bars hide. Move the mouse to the top, or scroll up, for a small handle that brings the options back. The page moves down for them, so they cover no text.

### Fixing names and words
- Replace a wrong name or word everywhere in one novel, or in all novels, and see the changes before you save.
- The app lists the names it finds in a novel and points out similar spellings that may be the same person.
- Edit any paragraph by hand.
- A switch at the top goes between **Original** and your **Translated** or **Edited** text.

### Translating and editing with AI
- Translate, smooth out a rough machine translation, or give your own instruction, for selected paragraphs, a chapter, a range of chapters or the whole novel.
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
- Write your own novels, with bold, italics, headings, quotes, scene breaks, footnotes and pictures. Everything is saved as you type, and earlier versions of a chapter can be brought back.
- A **table of contents** page for each novel. Open, add, rename or delete chapters there, and drag them into another order. A deleted chapter can be brought back.
- Pages for characters and notes, a name generator, and find and replace.
- An AI editor that suggests changes. You accept or reject each one.
- **Export** saves an EPUB with your cover and a contents page.

![Writing a chapter with the page of a character open](docs/writing.png)

![The table of contents of a novel being written](docs/contents.png)

### Library
- Reading status, star ratings, collections and notes for each novel.
- Every novel has its own folder in `Tez Reader Library` in your home folder, with a copy of the book and your edits, notes and bookmarks. You can move the library anywhere.
- Covers: use your own picture, one from the book, or one made by an AI tool.
- **Export** saves a new EPUB with your edits, translations and word fixes in it.

![Selected words with the buttons beside them, in the dark theme](docs/reading-dark.png)

## Compared with Tez Reader

Both apps use the same library folder, so your novels, notes, translations and downloaded voices are in both. Only one of them can be open at a time.

Not in this edition:

- Pictures of scenes drawn by AI while you read
- Refine, which finds chapters and removes watermarks
- Turning pages with two pages side by side. This edition scrolls, and the arrow keys and `Space` move by a screen
- Mac and Linux. The code builds on Linux for development, but it has only been made ready for Windows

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
| `L` | Listen or pause |
| `S` / `W` | Narrator: skip or go back one paragraph |
| `O` | Switch between the original and your version |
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
