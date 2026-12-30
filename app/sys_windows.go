package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"gioui.org/app"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

const shellName = "PowerShell"

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
)

func wstr(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

// mainWindow is the reader's window once it is open.
var mainWindow atomic.Uintptr

func fatal(err error) {
	_, _ = windows.MessageBox(0, wstr("Tez Reader could not start.\n\n"+err.Error()), wstr(appName), windows.MB_ICONERROR)
	os.Exit(1)
}

func showFolder(dir string) {
	c := exec.Command("explorer.exe", dir)
	if c.Start() == nil {
		go func() { _ = c.Wait() }() // Explorer reports failure even when it worked
	}
}

func browse(u string) {
	_ = windows.ShellExecute(0, wstr("open"), wstr(u), nil, nil, windows.SW_SHOWNORMAL)
}

// fit shrinks a window to the space beside the taskbar.
func fit(w, h int) (int, int) {
	var r windows.Rect
	const getWorkArea = 0x30
	if ok, _, _ := user32.NewProc("SystemParametersInfoW").Call(getWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ok == 0 {
		return w, h
	}
	dpi := 96
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d > 0 {
			dpi = int(d)
		}
	}
	// The title bar and the borders come on top of the size asked for.
	free := func(px, less, least int) int { return max(px*96/dpi-less, least) }
	return min(w, free(int(r.Right-r.Left), 24, 520)), min(h, free(int(r.Bottom-r.Top), 56, 400))
}

/* ---------- one program per library ---------- */

// The web view edition of Tez Reader looks for a hidden window with this name
// before it touches the library, and hands its file to it. Having the same
// window keeps the two editions from writing to one library at once.
const (
	lockID   = "wails-app-tez-reader-5b1f7c0e"
	ownClass = "tez-reader-native"
	copyKind = 1542
)

type copyData struct {
	kind uintptr
	size uint32
	data *uint16
}

type secondStart struct {
	Args             []string
	WorkingDirectory string
}

func findWindow(class, name string) uintptr {
	var n uintptr
	if name != "" {
		n = uintptr(unsafe.Pointer(wstr(name)))
	}
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wstr(class))), n)
	return h
}

func claim(first string) bool {
	hand := func(h uintptr) bool {
		if h == 0 {
			return false
		}
		b, _ := json.Marshal(secondStart{Args: []string{first}})
		s, _ := windows.UTF16FromString(string(b))
		d := copyData{copyKind, uint32(len(s) * 2), &s[0]}
		user32.NewProc("AllowSetForegroundWindow").Call(^uintptr(0))
		var res uintptr
		const wmCopyData, abortIfHung = 0x4A, 2
		user32.NewProc("SendMessageTimeoutW").Call(h, wmCopyData, 0, uintptr(unsafe.Pointer(&d)), abortIfHung, 5000, uintptr(unsafe.Pointer(&res)))
		runtime.KeepAlive(s)
		return true
	}
	if hand(findWindow(ownClass, "")) {
		return false
	}
	_, err := windows.CreateMutex(nil, false, wstr(lockID+"-sim"))
	if err != nil { // someone has it: this edition starting at this moment, or the other one
		for range 20 {
			if hand(findWindow(ownClass, "")) {
				return false
			}
			if findWindow(lockID+"-sic", lockID+"-siw") != 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		_, _ = windows.MessageBox(0, wstr("The other Tez Reader is open. Both use the same library, so please close it first and start this one again."), wstr(appName), windows.MB_ICONINFORMATION)
		return false
	}
	ready := make(chan struct{})
	go hidden(ready)
	<-ready
	return true
}

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, class                        *uint16
	iconSm                             uintptr
}

func hidden(ready chan struct{}) {
	runtime.LockOSThread()
	def := user32.NewProc("DefWindowProcW")
	proc := windows.NewCallback(func(h, msg, w uintptr, l unsafe.Pointer) uintptr {
		if msg == 0x4A && l != nil {
			if d := (*copyData)(l); d.kind == copyKind && d.data != nil {
				var s secondStart
				if json.Unmarshal([]byte(windows.UTF16ToString(unsafe.Slice(d.data, d.size/2))), &s) == nil {
					f := bookArg(s.Args, s.WorkingDirectory)
					go func() { toFront(); onFile(f) }()
				}
			}
			return 1
		}
		r, _, _ := def.Call(h, msg, w, uintptr(l))
		return r
	})
	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	for _, n := range [][2]string{{lockID + "-sic", lockID + "-siw"}, {ownClass, ownClass}} {
		c := wndClass{proc: proc, instance: uintptr(inst), class: wstr(n[0])}
		c.size = uint32(unsafe.Sizeof(c))
		user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&c)))
		user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(c.class)), uintptr(unsafe.Pointer(wstr(n[1]))), 0, 0, 0, 0, 0, 0, 0, uintptr(inst), 0)
	}
	close(ready)
	var msg [12]uintptr // more than a MSG takes
	for {
		if r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func toFront() {
	h := mainWindow.Load()
	if h == 0 {
		return
	}
	if i, _, _ := user32.NewProc("IsIconic").Call(h); i != 0 {
		user32.NewProc("ShowWindow").Call(h, windows.SW_RESTORE)
	}
	user32.NewProc("SetForegroundWindow").Call(h)
}

/* ---------- files dropped on the window ---------- */

var dropProc struct {
	once sync.Once
	cb   uintptr
	was  uintptr
}

func hook(e any) {
	v, ok := e.(app.Win32ViewEvent)
	if !ok {
		return
	}
	mainWindow.Store(v.HWND)
	if v.HWND == 0 {
		return
	}
	dropProc.once.Do(func() {
		call := user32.NewProc("CallWindowProcW")
		query, finish := shell32.NewProc("DragQueryFileW"), shell32.NewProc("DragFinish")
		dropProc.cb = windows.NewCallback(func(h, msg, w, l uintptr) uintptr {
			if msg == 0x233 { // WM_DROPFILES
				buf := make([]uint16, 32768)
				n, _, _ := query.Call(w, 0xFFFFFFFF, 0, 0)
				var files []string
				for i := range n {
					query.Call(w, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
					files = append(files, windows.UTF16ToString(buf))
				}
				finish.Call(w)
				go onFile(bookArg(files, ""))
				return 0
			}
			r, _, _ := call.Call(dropProc.was, h, msg, w, l)
			return r
		})
		// The old procedure is known before the new one can be called.
		wndProc := ^uintptr(3) // GWLP_WNDPROC, -4
		dropProc.was, _, _ = user32.NewProc("GetWindowLongPtrW").Call(v.HWND, wndProc)
		if dropProc.was != 0 {
			user32.NewProc("SetWindowLongPtrW").Call(v.HWND, wndProc, dropProc.cb)
			shell32.NewProc("DragAcceptFiles").Call(v.HWND, 1)
		}
	})
}

/* ---------- Windows' own file windows ---------- */

type openFileName struct {
	size                   uint32
	owner, instance        uintptr
	filter, customFilter   *uint16
	maxCustom, filterIndex uint32
	file                   *uint16
	maxFile                uint32
	fileTitle              *uint16
	maxTitle               uint32
	initialDir, title      *uint16
	flags                  uint32
	fileOffset, fileExt    uint16
	defExt                 *uint16
	custData, hook         uintptr
	templateName           *uint16
	reserved               uintptr
	reserved2, flagsEx     uint32
}

func onThread[R any](f func() (R, error)) (R, error) {
	type res struct {
		v   R
		err error
	}
	c := make(chan res)
	go func() {
		runtime.LockOSThread() // and the thread ends with the goroutine
		ole32.NewProc("OleInitialize").Call(0)
		defer ole32.NewProc("OleUninitialize").Call()
		v, err := f()
		c <- res{v, err}
	}()
	r := <-c
	return r.v, r.err
}

// filter is a list of names and patterns, each ended by a zero.
func filter(p ...string) *uint16 {
	var l []uint16
	for _, s := range p {
		u, _ := windows.UTF16FromString(s)
		l = append(l, u...)
	}
	return &append(l, 0)[0]
}

func fileBox(proc string, o openFileName, name string) (string, error) {
	l, err := filesBox(proc, o, name)
	if len(l) == 0 {
		return "", err
	}
	return l[0], err
}

func filesBox(proc string, o openFileName, name string) ([]string, error) {
	return onThread(func() ([]string, error) {
		buf := make([]uint16, 32768)
		n, _ := windows.UTF16FromString(name)
		copy(buf[:len(buf)-1], n)
		o.size = uint32(unsafe.Sizeof(o))
		o.owner, o.file, o.maxFile = mainWindow.Load(), &buf[0], uint32(len(buf))
		const explorer, noChangeDir, pathMustExist = 0x80000, 0x8, 0x800
		o.flags |= explorer | noChangeDir | pathMustExist
		ok, _, _ := comdlg32.NewProc(proc).Call(uintptr(unsafe.Pointer(&o)))
		if ok == 0 {
			if code, _, _ := comdlg32.NewProc("CommDlgExtendedError").Call(); code != 0 {
				return nil, errors.New("Windows could not show the file window (" + strconv.Itoa(int(code)) + ")")
			}
			return nil, nil // cancelled
		}
		var l []string
		for len(buf) > 0 && buf[0] != 0 {
			s := windows.UTF16ToString(buf)
			l = append(l, s)
			i := slices.Index(buf, 0)
			buf = buf[i+1:]
		}
		return l, nil
	})
}

func pickOpen() (string, error) {
	const fileMustExist, hideReadOnly = 0x1000, 0x4
	return fileBox("GetOpenFileNameW", openFileName{title: wstr("Open a book"), flags: fileMustExist | hideReadOnly,
		filter: filter("Books (EPUB, PDF, ZIP)", "*.epub;*.pdf;*.zip", "All files", "*.*")}, "")
}

// pickFonts lets the reader choose several files. They come as the folder and
// then each name, with a zero after each.
func pickFonts() ([]string, error) {
	const fileMustExist, hideReadOnly, many = 0x1000, 0x4, 0x200
	l, err := filesBox("GetOpenFileNameW", openFileName{title: wstr("Add a font"), flags: fileMustExist | hideReadOnly | many,
		filter: filter("Fonts (TTF, OTF, WOFF)", "*.ttf;*.otf;*.woff", "All files", "*.*")}, "")
	return joinFiles(l), err
}

func pickPicture() (string, error) {
	const fileMustExist, hideReadOnly = 0x1000, 0x4
	return fileBox("GetOpenFileNameW", openFileName{title: wstr("Choose a picture"), flags: fileMustExist | hideReadOnly,
		filter: filter("Pictures (JPEG, PNG, WebP, GIF)", "*.jpg;*.jpeg;*.png;*.webp;*.gif", "All files", "*.*")}, "")
}

func pickSave(name, dir string) (string, error) {
	const overwritePrompt = 0x2
	o := openFileName{title: wstr("Save"), flags: overwritePrompt}
	if ext := strings.TrimPrefix(filepath.Ext(name), "."); ext != "" {
		o.filter, o.defExt = filter(strings.ToUpper(ext)+" file", "*."+ext), wstr(ext)
	}
	if dir != "" {
		o.initialDir = wstr(dir)
	}
	return fileBox("GetSaveFileNameW", o, name)
}

type browseInfo struct {
	owner, root uintptr
	name, title *uint16
	flags       uint32
	fn, param   uintptr
	image       int32
}

func pickDir() (string, error) {
	return onThread(func() (string, error) {
		buf := make([]uint16, 32768)
		const onlyFolders, newStyle = 0x1, 0x40
		b := browseInfo{owner: mainWindow.Load(), name: &buf[0], title: wstr("Choose a folder"), flags: onlyFolders | newStyle}
		id, _, _ := shell32.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&b)))
		if id == 0 {
			return "", nil
		}
		defer ole32.NewProc("CoTaskMemFree").Call(id)
		if ok, _, _ := shell32.NewProc("SHGetPathFromIDListEx").Call(id, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); ok == 0 {
			return "", errors.New("that place is not a folder on this computer")
		}
		return windows.UTF16ToString(buf), nil
	})
}

/* ---------- the voices that come with Windows ---------- */

type sysVoice struct{ Name, Lang, Gender string }

// sapi runs f with a voice object of the Windows speech service.
func sapi[R any](f func(v *ole.IDispatch) (R, error)) (R, error) {
	return onThread(func() (r R, err error) {
		v, err := create("SAPI.SpVoice")
		if err != nil {
			return r, err
		}
		defer v.Release()
		return f(v)
	})
}

func create(id string) (*ole.IDispatch, error) {
	u, err := oleutil.CreateObject(id)
	if err != nil {
		return nil, err
	}
	defer u.Release()
	return u.QueryInterface(ole.IID_IDispatch)
}

// tokens calls f with every voice until it says stop. Windows keeps its newer
// voices in a second place, which the old service can read as well.
func tokens(f func(t *ole.IDispatch, name string) (stop bool)) {
	seen := map[string]bool{}
	for _, root := range []string{`Speech`, `Speech_OneCore`} {
		cat, err := create("SAPI.SpObjectTokenCategory")
		if err != nil {
			return
		}
		func() {
			defer cat.Release()
			if _, err := oleutil.CallMethod(cat, "SetId", `HKEY_LOCAL_MACHINE\SOFTWARE\Microsoft\`+root+`\Voices`, false); err != nil {
				return
			}
			l, err := oleutil.CallMethod(cat, "EnumerateTokens", "", "")
			if err != nil {
				return
			}
			defer l.Clear()
			n, err := oleutil.GetProperty(l.ToIDispatch(), "Count")
			if err != nil {
				return
			}
			for i := range int(n.Val) {
				t, err := oleutil.CallMethod(l.ToIDispatch(), "Item", i)
				if err != nil {
					continue
				}
				d, err := oleutil.CallMethod(t.ToIDispatch(), "GetDescription", 0)
				if err == nil {
					name := d.ToString()
					_ = d.Clear()
					// "Microsoft Zira Desktop - English (United States)"
					name, _, _ = strings.Cut(name, " - ")
					name = strings.TrimSuffix(strings.TrimPrefix(name, "Microsoft "), " Desktop")
					if !seen[name] {
						seen[name] = true
						if f(t.ToIDispatch(), name) {
							seen["\x00"] = true
						}
					}
				}
				_ = t.Clear()
				if seen["\x00"] {
					return
				}
			}
		}()
		if seen["\x00"] {
			return
		}
	}
}

func attr(t *ole.IDispatch, name string) string {
	v, err := oleutil.CallMethod(t, "GetAttribute", name)
	if err != nil {
		return ""
	}
	defer v.Clear()
	return v.ToString()
}

func sysVoices() []sysVoice {
	l, _ := sapi(func(*ole.IDispatch) (l []sysVoice, _ error) {
		tokens(func(t *ole.IDispatch, name string) bool {
			v := sysVoice{Name: name}
			switch strings.ToLower(attr(t, "Gender")) {
			case "male":
				v.Gender = "m"
			case "female":
				v.Gender = "f"
			}
			id, _, _ := strings.Cut(attr(t, "Language"), ";") // "409;9"
			if n, err := strconv.ParseUint(id, 16, 32); err == nil {
				buf := make([]uint16, 85)
				kernel32.NewProc("LCIDToLocaleName").Call(uintptr(n), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
				v.Lang, _, _ = strings.Cut(windows.UTF16ToString(buf), "-")
			}
			if v.Lang != "" {
				l = append(l, v)
			}
			return false
		})
		return l, nil
	})
	return l
}

// sysSay gives the sound of a text as a WAV file.
func sysSay(name, text string) ([]byte, error) {
	tmp, err := os.CreateTemp("", "tez-*.wav")
	if err != nil {
		return nil, err
	}
	path := tmp.Name()
	tmp.Close()
	defer os.Remove(path)
	return sapi(func(v *ole.IDispatch) ([]byte, error) {
		found := false
		var err error
		tokens(func(t *ole.IDispatch, n string) bool {
			if n != name {
				return false
			}
			found = true
			_, err = oleutil.PutPropertyRef(v, "Voice", t)
			return true
		})
		if !found {
			return nil, errors.New("that voice does not exist")
		}
		if err != nil {
			return nil, err
		}
		s, err := create("SAPI.SpFileStream")
		if err != nil {
			return nil, err
		}
		defer s.Release()
		f, err := oleutil.GetProperty(s, "Format")
		if err != nil {
			return nil, err
		}
		const mono22k16 = 22
		_, err = oleutil.PutProperty(f.ToIDispatch(), "Type", mono22k16)
		_ = f.Clear()
		if err != nil {
			return nil, err
		}
		const createForWrite, notXML = 3, 16
		if _, err = oleutil.CallMethod(s, "Open", path, createForWrite, false); err != nil {
			return nil, err
		}
		if _, err = oleutil.PutPropertyRef(v, "AudioOutputStream", s); err == nil {
			_, err = oleutil.CallMethod(v, "Speak", text, notXML)
		}
		if _, e := oleutil.CallMethod(s, "Close"); err == nil {
			err = e
		}
		if err != nil {
			return nil, err
		}
		return os.ReadFile(path)
	})
}
