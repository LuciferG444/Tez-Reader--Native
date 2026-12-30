//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

/* What differs outside Windows. The app is made for Windows; this is enough to
   develop and test it on Linux. */

const shellName = "a terminal"

type sysVoice struct{ Name, Lang, Gender string }

func sysVoices() []sysVoice { return nil }

func sysSay(string, string) ([]byte, error) { return nil, errors.New("that voice does not exist") }

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Tez Reader could not start:", err)
	os.Exit(1)
}

func claim(string) bool { return true }
func hook(any)          {}

func fit(w, h int) (int, int) { return w, h }

func ask_(env string, args ...string) (string, error) {
	if v := os.Getenv(env); v != "" { // for tests
		return v, nil
	}
	b, err := exec.Command("zenity", append([]string{"--file-selection"}, args...)...).Output()
	var ex *exec.ExitError
	if errors.As(err, &ex) {
		return "", nil // cancelled
	}
	return strings.TrimSpace(string(b)), err
}

func pickOpen() (string, error) { return ask_("TEZ_OPEN") }
func pickFonts() ([]string, error) {
	s, err := ask_("TEZ_FONT")
	if s == "" {
		return nil, err
	}
	return strings.Split(s, "|"), err
}
func pickPicture() (string, error) { return ask_("TEZ_PIC") }
func clipPicture() ([]byte, error) {
	if v := os.Getenv("TEZ_CLIP"); v != "" { // for tests
		return os.ReadFile(v)
	}
	return nil, nil
}
func clipHTML(string) string {
	b, _ := os.ReadFile(os.Getenv("TEZ_HTML")) // for tests
	return string(b)
}
func pickSave(name, dir string) (string, error) {
	return ask_("TEZ_SAVE", "--save", "--filename="+dir+"/"+name)
}
func pickDir() (string, error) { return ask_("TEZ_DIR", "--directory") }

func showFolder(dir string) { _ = exec.Command("xdg-open", dir).Start() }
func browse(u string)       { _ = exec.Command("xdg-open", u).Start() }

// A checker for tests: TEZ_SPELL lists wrong words with a better one each,
// like "teh=the,recieve=receive".
func sysSpell(words []string) (bad []string, _ error) {
	for _, w := range words {
		if l, _ := sysSuggest(w); l != nil {
			bad = append(bad, w)
		}
	}
	return
}

func sysSuggest(word string) ([]string, error) {
	for _, p := range strings.Split(os.Getenv("TEZ_SPELL"), ",") {
		if a, b, ok := strings.Cut(p, "="); ok && a == word {
			return []string{b}, nil
		}
	}
	return nil, nil
}

func sysLearn(string) error { return nil }
