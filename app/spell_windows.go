package main

import (
	"errors"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

/* The spelling checker of Windows 8 and later (spellcheck.h). Its objects have
   no names for their methods, so these are called by their place. */

type com struct{ vtbl *[32]uintptr }

func (c *com) call(n int, a ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(c.vtbl[n], append([]uintptr{uintptr(unsafe.Pointer(c))}, a...)...)
	return r
}

func (c *com) release() { c.call(2) }

var (
	spellFactory  = ole.NewGUID("{7AB36653-1796-484B-BDFA-E74F1DB7C1DC}")
	spellFactoryI = ole.NewGUID("{8E018A9D-2415-4677-BF08-794EA61F94BB}")
	errNoSpelling = errors.New("Windows has no spelling checker for this language")
)

// checker runs f with a checker for the language of the computer, or English.
func checker[R any](f func(c *com) (R, error)) (R, error) {
	return onThread(func() (r R, err error) {
		var fac *com
		const inProc, local = 1, 4
		if hr, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(spellFactory)), 0, inProc|local, uintptr(unsafe.Pointer(spellFactoryI)), uintptr(unsafe.Pointer(&fac))); hr != 0 || fac == nil {
			return r, errNoSpelling
		}
		defer fac.release()
		buf := make([]uint16, 85)
		kernel32.NewProc("GetUserDefaultLocaleName").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		for _, lang := range []string{windows.UTF16ToString(buf), "en-US", "en-GB"} {
			var ok int32
			if lang == "" || fac.call(4, uintptr(unsafe.Pointer(wstr(lang))), uintptr(unsafe.Pointer(&ok))) != 0 || ok == 0 {
				continue
			}
			var c *com
			if fac.call(5, uintptr(unsafe.Pointer(wstr(lang))), uintptr(unsafe.Pointer(&c))) == 0 && c != nil {
				defer c.release()
				return f(c)
			}
		}
		return r, errNoSpelling
	})
}

// sysSpell gives the words that look wrong.
func sysSpell(words []string) ([]string, error) {
	return checker(func(c *com) (bad []string, _ error) {
		for _, w := range words {
			var list *com
			if c.call(4, uintptr(unsafe.Pointer(wstr(w))), uintptr(unsafe.Pointer(&list))) != 0 || list == nil {
				continue
			}
			var x *com
			if list.call(3, uintptr(unsafe.Pointer(&x))) == 0 && x != nil {
				bad = append(bad, w)
				x.release()
			}
			list.release()
		}
		return
	})
}

func sysSuggest(word string) ([]string, error) {
	return checker(func(c *com) (l []string, _ error) {
		var list *com
		if c.call(5, uintptr(unsafe.Pointer(wstr(word))), uintptr(unsafe.Pointer(&list))) > 1 || list == nil {
			return nil, errNoSpelling
		}
		defer list.release()
		for len(l) < 8 {
			var s *uint16
			var n uint32
			if list.call(3, 1, uintptr(unsafe.Pointer(&s)), uintptr(unsafe.Pointer(&n))) != 0 || n == 0 {
				break
			}
			l = append(l, windows.UTF16PtrToString(s))
			ole32.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(s)))
		}
		return
	})
}

// sysLearn puts a word in the dictionary of the person.
func sysLearn(word string) error {
	_, err := checker(func(c *com) (none, error) {
		if c.call(6, uintptr(unsafe.Pointer(wstr(word)))) != 0 {
			return none{}, errors.New("Windows could not keep this word")
		}
		return none{}, nil
	})
	return err
}
