// Tez Reader - Native: a novel reader that draws its own window and text.
package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing/fstest"
	"time"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"

	"tezreader/server"
	"tezreader/voice"
)

const actionClose = system.ActionClose

// bookArg gives the first book among the words a program was started with.
func bookArg(args []string, dir string) string {
	for _, a := range args {
		switch strings.ToLower(filepath.Ext(a)) {
		case ".epub", ".pdf", ".zip":
			if !filepath.IsAbs(a) {
				a = filepath.Join(dir, a)
			}
			return a
		}
	}
	return ""
}

func main() {
	if voice.Main() {
		return
	}
	if f := os.Getenv("TEZ_STACKS"); f != "" { // to see what the app waits for
		go func() {
			for range time.Tick(time.Second) {
				b := make([]byte, 1<<20)
				_ = os.WriteFile(f, b[:runtime.Stack(b, true)], 0o600)
			}
		}()
	}
	cwd, _ := os.Getwd()
	first := bookArg(os.Args[1:], cwd)
	// Two programs must not write to one library.
	if !claim(first) {
		return
	}
	dir, lib := folders()
	srv, err := server.New(dir, lib, fstest.MapFS{})
	if err != nil {
		fatal(err)
	}
	srv.Startup = func() string { return first }
	srv.PickOpen, srv.PickSave, srv.PickDir = pickOpen, pickSave, pickDir
	srv.Show, srv.Browse = showFolder, browse
	srv.CopyAll()
	if os.Getenv("TEZ_SITES") != "" { // for tests, with a stand-in site on this computer
		srv.Web.Local, srv.Web.Gap = true, 150*time.Millisecond
	}
	srv.StartWeb(15 * time.Second)
	go func() {
		if err := run(newUI(dir, srv, text.NewShaper(text.WithCollection(fonts()))), first); err != nil {
			fatal(err)
		}
		srv.Stop()
		os.Exit(0)
	}()
	app.Main()
}

func folders() (dir, lib string) {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	dir = filepath.Join(base, "TezReader")
	if d := os.Getenv("TEZ_DATA"); d != "" { // for tests, to leave the real library alone
		return d, filepath.Join(d, "library")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = dir
	}
	return dir, filepath.Join(home, "Tez Reader Library")
}

func run(u *ui, first string) error {
	w := new(app.Window)
	u.win, u.wake = w, w.Invalidate
	W, H := fit(u.set.W, u.set.H)
	w.Option(app.Title(appName), app.Size(unit.Dp(W), unit.Dp(H)), app.MinSize(520, 400))
	open := func(p string) {
		if p != "" {
			u.post(func() {
				if u.dlg != nil && u.dlg.file != nil {
					u.dlg.file(p)
					return
				}
				u.openBook(obj{"path": p})
			})
		}
	}
	onFile = open
	u.refresh()
	u.pollJob()
	u.lookWeb()
	bge(u, func() (struct{ Lost string }, error) { return get[struct{ Lost string }](u.h, "/api/folder") }, func(v struct{ Lost string }, _ error) {
		if v.Lost != "" && u.dlg == nil {
			u.folderBox()
		}
	})
	if open(first); first == "" && u.set.Room == "writer" {
		u.openWriter()
	}
	w.Perform(system.ActionCenter)
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			u.nar.stop()
			if u.r != nil {
				u.r.flush()
			}
			if u.w != nil {
				u.w.flush(false)
			}
			u.saveNow()
			return e.Err
		case app.ConfigEvent:
			u.full = e.Config.Mode == app.Fullscreen
			u.plainSize = e.Config.Mode == app.Windowed
		case app.ViewEvent:
			go w.Run(func() { hook(e) }) // in the window's own thread, which Windows asks for
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			if u.plainSize && e.Size.X > 0 {
				u.set.W, u.set.H = int(float32(e.Size.X)/e.Metric.PxPerDp), int(float32(e.Size.Y)/e.Metric.PxPerDp)
			}
			u.frame(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// onFile opens a file that was dropped on the window or given by a second start.
var onFile = func(string) {}
