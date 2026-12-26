package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestURIs(t *testing.T) {
	in := []string{"/a b/è#?%41.txt", "/x/日本"}
	if got := parseURIs(fileURIs(in)); strings.Join(got, "|") != strings.Join(in, "|") {
		t.Fatal(got)
	}
	host, _ := os.Hostname()
	got := parseURIs("# nota\r\nhttp://a/b\r\nfile://altrove/etc\r\nfile://" + host + "/ok\r\nfile:///due\n")
	if strings.Join(got, "|") != "/ok|/due" {
		t.Fatal(got)
	}
}

// every sign used by the interface must come from the embedded fonts, not from a box
func TestGlyphs(t *testing.T) {
	r := newRaster(15)
	files, _ := filepath.Glob("*.go")
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "raster.go" || f == "window.go" {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, c := range string(b) {
			if c < 0x7f || lineGlyph(c, 9, 20, 15) != nil {
				continue
			}
			ok := false
			for _, fc := range []*face{r.faces[0], r.sym, r.more} {
				ok = ok || fc.draws(c)
			}
			if n++; !ok {
				t.Errorf("%s: missing %q (%U)", f, c, c)
			}
		}
	}
	if n < 50 {
		t.Fatal("too few signs checked:", n)
	}
	for q, c := range quad { // the quarters must cover the cell without holes
		if q == 0 || q == 15 {
			continue
		}
		a, b := lineGlyph(c, 9, 19, 15), lineGlyph(quad[15-q], 9, 19, 15)
		for i := range a.Pix {
			if int(a.Pix[i])+int(b.Pix[i]) != 255 {
				t.Fatalf("%c and %c do not tile", c, quad[15-q])
			}
		}
	}
}

func TestKeyboard(t *testing.T) {
	// Italian keyboard: ò/ç/@ and keypad
	w := &Window{minCode: 8, perCode: 7, keys: []xproto.Keysym{
		0xf2, 0xe7, 0xf2, 0xe7, 0x40, 0xfe5c, 0,
		0xff95, 0xffb7, 0xff95, 0xffb7, 0, 0, 0,
		0x69, 0x49, 0x6c9, 0x6e9, 0, 0, 0}}
	for _, c := range []struct {
		code  xproto.Keycode
		state uint16
		want  rune
	}{{8, 0, 'ò'}, {8, 1, 'ç'}, {8, xproto.ModMask5, '@'}, {9, xproto.ModMask2, '7'}, {10, 0, 'i'}, {10, 1, 'I'}, {10, 1 << 13, 'й'}} {
		if got := keyRune(w.keysym(c.code, c.state)); c.want == 'й' && got == 0 || c.want != 'й' && got != c.want {
			t.Errorf("key %d state %d: %q, want %q", c.code, c.state, got, c.want)
		}
	}
	if keyNames[w.keysym(9, 0)] != "home" {
		t.Error("keypad without Num Lock")
	}
	if compose('e', 0x300) != 'è' || compose('x', 0x300) != 0 {
		t.Error("accents")
	}
}

func TestCraft(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "applications"), 0o755)
	t.Setenv("XDG_DATA_HOME", d)
	t.Setenv("XDG_DATA_DIRS", d)
	t.Setenv("PATH", d)
	os.WriteFile(filepath.Join(d, "flatpak"), []byte("#!/bin/sh\n"), 0o755)
	write := func(app, exec string) {
		os.WriteFile(filepath.Join(d, "applications", "ai.storyteller."+app+".desktop"), []byte("[Desktop Entry]\nExec="+exec+"\n[Desktop Action x]\nExec=no\n"), 0o644)
	}
	a := &App{}
	pdf := &Entry{name: "a b.PDF", path: "/x/a b.PDF"}
	if a.craftFor(pdf) != nil {
		t.Fatal("no app installed")
	}
	write("pdfcraft", "pdfcraft %U") // entry left without its program
	if a.craftFor(pdf) != nil {
		t.Fatal("the program is missing")
	}
	write("pdfcraft", "flatpak run --file-forwarding ai.storyteller.pdfcraft @@u %U @@")
	if c := a.craftFor(pdf); c == nil || strings.Join(c.argv, "|") != "flatpak|run|--file-forwarding|ai.storyteller.pdfcraft|@@u|file:///x/a%20b.PDF|@@" {
		t.Fatal(c)
	}
	if a.craftFor(&Entry{name: "a.html", path: "/a.html"}) != nil {
		t.Error("web pages stay with the browser")
	}
	a.cfg.NoCraft = true
	if a.craftFor(pdf) != nil {
		t.Error("off")
	}
	seen := map[string]string{}
	for _, c := range craftExts {
		for _, x := range strings.Fields(c.exts) {
			if seen[x] != "" {
				t.Errorf("%s in both %s and %s", x, seen[x], c.app)
			}
			seen[x] = c.app
		}
	}
}
