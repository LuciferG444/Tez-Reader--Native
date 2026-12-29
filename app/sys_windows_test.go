package main

import "testing"

func TestWindowsVoices(t *testing.T) {
	v := sysVoices()
	if len(v) == 0 {
		t.Skip("this Windows has no voices")
	}
	for _, x := range v {
		t.Logf("%+v", x)
		b, err := sysSay(x.Name, "He walked home.")
		if err != nil {
			t.Errorf("%s: %v", x.Name, err)
			continue
		}
		if s, err := readWAV(b); err != nil || len(s) < soundRate/3 {
			t.Errorf("%s: %d samples, %v", x.Name, len(s), err)
		}
	}
	if _, err := sysSay("Nobody", "Hello"); err == nil {
		t.Error("a voice that does not exist spoke")
	}
}

func TestFit(t *testing.T) {
	if w, h := fit(100000, 100000); w > 20000 || h > 20000 || w < 520 || h < 400 {
		t.Errorf("got %d × %d", w, h)
	}
}
