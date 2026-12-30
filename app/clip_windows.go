package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/image/bmp"
	"golang.org/x/sys/windows"
)

// clipPicture gives the picture that was copied, or nothing. Text that was
// copied together with a picture goes first, as it is what gets pasted then.
func clipPicture() ([]byte, error) {
	done, err := openClip()
	if err != nil {
		return nil, err
	}
	defer done()
	const cfDIB, cfText, cfDrop = 8, 13, 15
	has, read := clipHas, clipRead
	if has(cfText) {
		return nil, nil
	}
	if has(cfDrop) { // a file that was copied in Explorer
		h, _, _ := user32.NewProc("GetClipboardData").Call(cfDrop)
		buf := make([]uint16, 32768)
		if n, _, _ := shell32.NewProc("DragQueryFileW").Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); h != 0 && n > 0 {
			p := windows.UTF16ToString(buf)
			switch strings.ToLower(filepath.Ext(p)) {
			case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
				if i, err := os.Stat(p); err == nil && i.Size() < 60<<20 {
					return os.ReadFile(p)
				}
			}
		}
		return nil, nil
	}
	if f, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(wstr("PNG")))); f != 0 && has(f) {
		if b := read(f); len(b) > 0 {
			return b, nil
		}
	}
	if !has(cfDIB) {
		return nil, nil
	}
	return fromDIB(read(cfDIB))
}

// openClip opens the clipboard. The caller must close it with what it returns.
func openClip() (func(), error) {
	runtime.LockOSThread()
	for range 10 { // another program may hold it for a moment
		if ok, _, _ := user32.NewProc("OpenClipboard").Call(0); ok != 0 {
			return func() { user32.NewProc("CloseClipboard").Call(); runtime.UnlockOSThread() }, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	runtime.UnlockOSThread()
	return nil, errors.New("another program is using the clipboard. Try again")
}

func clipHas(f uintptr) bool {
	r, _, _ := user32.NewProc("IsClipboardFormatAvailable").Call(f)
	return r != 0
}

func clipRead(f uintptr) []byte {
	h, _, _ := user32.NewProc("GetClipboardData").Call(f)
	if h == 0 {
		return nil
	}
	n, _, _ := kernel32.NewProc("GlobalSize").Call(h)
	p, _, _ := kernel32.NewProc("GlobalLock").Call(h)
	if p == 0 || n == 0 || n > 400<<20 {
		return nil
	}
	defer kernel32.NewProc("GlobalUnlock").Call(h)
	out := make([]byte, n)
	var got uintptr
	if windows.ReadProcessMemory(windows.CurrentProcess(), p, &out[0], n, &got) != nil {
		return nil
	}
	return out[:got]
}

// clipHTML gives the copied text as a web page, when a browser or an editor
// copied it so and its words are the ones that were pasted.
func clipHTML(pasted string) string {
	done, err := openClip()
	if err != nil {
		return ""
	}
	defer done()
	const cfText = 13
	words := func(s string) string { return strings.Join(strings.Fields(strings.TrimRight(s, "\x00")), " ") }
	if b := clipRead(cfText); len(b) < 2 || words(windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2))) != words(pasted) {
		return ""
	}
	f, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(wstr("HTML Format"))))
	if f == 0 || !clipHas(f) {
		return ""
	}
	return clipFragment(clipRead(f))
}

// fromDIB makes a PNG of a picture as Windows keeps it in memory, which is a
// BMP file without its first 14 bytes.
func fromDIB(b []byte) ([]byte, error) {
	bad := errors.New("the copied picture could not be read")
	if len(b) < 40 {
		return nil, bad
	}
	u32 := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	size, bits, comp, colors := u32(0), int(binary.LittleEndian.Uint16(b[14:])), u32(16), u32(32)
	if size < 40 || size > len(b) {
		return nil, bad
	}
	if colors == 0 && bits <= 8 {
		colors = 1 << bits
	}
	masks := 0
	if comp == 3 && size == 40 {
		masks = 12
	}
	// Without an alpha channel in use, a 32-bit picture is plain color. The
	// three masks of the usual order say nothing new, so they go.
	if comp == 3 && size == 40 && bits == 32 && len(b) >= 52 {
		if u32(40) != 0xff0000 || u32(44) != 0xff00 || u32(48) != 0xff {
			return nil, bad
		}
		b = append(append([]byte{}, b[:40]...), b[52:]...)
		binary.LittleEndian.PutUint32(b[16:], 0)
		masks = 0
	}
	head := make([]byte, 14)
	copy(head, "BM")
	binary.LittleEndian.PutUint32(head[2:], uint32(14+len(b)))
	binary.LittleEndian.PutUint32(head[10:], uint32(14+size+masks+colors*4))
	m, err := bmp.Decode(bytes.NewReader(append(head, b...)))
	if err != nil {
		return nil, bad
	}
	// Many programs leave the fourth byte at zero, which would be invisible.
	var o bytes.Buffer
	if err := png.Encode(&o, opaque(m)); err != nil {
		return nil, err
	}
	return o.Bytes(), nil
}
