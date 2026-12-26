package main

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func screenText(v *VT) string {
	var l []string
	for y := 0; y < v.h; y++ {
		var s strings.Builder
		for _, c := range v.c[y*v.w : (y+1)*v.w] {
			if c.w > 0 {
				s.WriteRune(c.r)
			}
		}
		l = append(l, strings.TrimRight(s.String(), " "))
	}
	return strings.TrimRight(strings.Join(l, "\n"), "\n")
}

func TestVT(t *testing.T) {
	for _, x := range [][2]string{
		{"one\r\ntwo", "one\ntwo"},
		{"abcdef\x1b[3Dx", "abcxef"},
		{"\x1b[2;3Hhi\x1b[H!", "!\n  hi"},
		{"abcdef\x1b[1;3H\x1b[K", "ab"},
		{"0123456789AB", "0123456789\nAB"},
		{"a\r\nb\r\nc\r\nd\r\ne", "b\nc\nd\ne"},
		{"main\x1b[?1049hvim\x1b[?1049l", "main"},
		{"\x1b[1;31mred\x1b[0m \x1b]0;title\x07ok", "red ok"},
		{"abc\x1b[1;1H\x1b[2@", "  abc"},
		{"1\r\n2\r\n3\x1b[2;1H\x1b[L", "1\n\n2\n3"},
	} {
		v := newVT(10, 4)
		v.write([]byte(x[0]))
		if got := screenText(v); got != x[1] {
			t.Errorf("%q: %q instead of %q", x[0], got, x[1])
		}
		// the same bytes, one at a time
		w := newVT(10, 4)
		for i := range len(x[0]) {
			w.write([]byte{x[0][i]})
		}
		if got := screenText(w); got != x[1] {
			t.Errorf("%q in pieces: %q", x[0], got)
		}
	}
	// whatever a program prints, it must not bring verso down
	r := rand.New(rand.NewSource(1))
	set := []byte("\x1b\x1b[[[]?;;0123456789hlmHJKLMPX@ABCDrSTqtu\a\r\n\x0e\x0f\xe4\xb8\xad\xffabc")
	for range 300 {
		v := newVT(1+r.Intn(30), 1+r.Intn(12))
		b := make([]byte, 1500)
		for i := range b {
			b[i] = set[r.Intn(len(set))]
		}
		v.write(b[:700])
		v.resize(1+r.Intn(30), 1+r.Intn(12))
		v.write(b[700:])
		screenText(v)
	}
}

func TestBands(t *testing.T) {
	peak := func(f float64) int {
		s := make([]float64, 2048)
		for i := range s {
			s[i] = .5 * math.Sin(2*math.Pi*f*float64(i)/22050)
		}
		b := bands(s, 60)
		top := 0
		for i := range b {
			if b[i] > b[top] {
				top = i
			}
		}
		return top
	}
	if a, b, c := peak(100), peak(1000), peak(6000); !(a < b && b < c) {
		t.Errorf("low, middle and high are not in order: %d %d %d", a, b, c)
	}
}

func TestBuiltin(t *testing.T) {
	a := &App{}
	for n, want := range map[string]string{"a.jpg": "image", "a.mp4": "video", "a.mp3": "audio", "a.txt": "text", "a.go": "code", "a.pdf": "pdf", "a.docx": "office", "a.html": "web", "a.zip": "other"} {
		e := &Entry{name: n, path: "/nowhere/" + n}
		e.kind = kindOf(e)
		if got := familyOf(e); got != want {
			t.Errorf("%s: %s instead of %s", n, got, want)
		}
		_, fn := a.builtin(e)
		if in := contains([]string{"image", "video", "audio", "text", "code"}, want); in && fn == nil {
			t.Errorf("%s does not open inside", n)
		}
	}
}

// Whoever comes from 1.1, in Italian only, must find everything as it was.
func TestOldConfig(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	os.MkdirAll(filepath.Join(d, "verso"), 0o755)
	os.WriteFile(cfgPath(), []byte(`{"Welcomed":true,"Theme":"carta","Sort":"dimensione","Bookmarks":["/tmp"],"Tabs":["/tmp","verso:cestino"],"Tagged":{"/tmp":["Rosso"]}}`), 0o600)
	c := loadConfig()
	if c.Lang != "it" || c.Theme != "paper" || c.Sort != "size" || len(c.Bookmarks) != 1 || len(c.Tagged["/tmp"]) != 1 {
		t.Errorf("%+v", c)
	}
	if themeBy(c.Theme).id != "paper" {
		t.Error("theme lost")
	}
}
