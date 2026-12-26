package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		if strings.HasSuffix(f, "_test.go") || f == "raster.go" || f == "window_linux.go" {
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
