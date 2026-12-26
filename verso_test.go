package main

import (
	"archive/tar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Every test works only inside t.TempDir(): nothing touches real paths.
func setup(t *testing.T) string {
	d := t.TempDir()
	home = filepath.Join(d, "home")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	os.MkdirAll(home, 0o755)
	return home
}
func w(t *testing.T, p, s string) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o640); err != nil {
		t.Fatal(err)
	}
	return p
}
func want(t *testing.T, p, s string) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil || string(b) != s {
		t.Fatalf("%s: %q %v, want %q", p, b, err, s)
	}
}
func gone(t *testing.T, p string) {
	t.Helper()
	if exists(p) {
		t.Fatalf("%s still exists", p)
	}
}

func TestCopyKeepsEverything(t *testing.T) {
	h := setup(t)
	f := w(t, h+"/a/sub/x.txt", "hello")
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	os.Chtimes(f, old, old)
	os.Symlink("sub/x.txt", h+"/a/link")
	os.Mkdir(h+"/b", 0o755)
	k := newTask("copy", "")
	rec := k.transfer([]string{h + "/a"}, h+"/b", false, KeepBoth)
	want(t, h+"/b/a/sub/x.txt", "hello")
	fi, _ := os.Stat(h + "/b/a/sub/x.txt")
	if fi.Mode().Perm() != 0o640 || !fi.ModTime().Equal(old) {
		t.Fatal("mode or date lost", fi.Mode(), fi.ModTime())
	}
	if l, _ := os.Readlink(h + "/b/a/link"); l != "sub/x.txt" {
		t.Fatal("link not preserved")
	}
	redo := k.invert(rec)
	gone(t, h+"/b/a")
	want(t, h+"/a/sub/x.txt", "hello")
	k.invert(redo)
	want(t, h+"/b/a/sub/x.txt", "hello")
}

func TestConflicts(t *testing.T) {
	h := setup(t)
	n := 0
	var b string
	fresh := func() []string {
		n++
		b = filepath.Join(h, "case"+string(rune('a'+n)))
		w(t, b+"/s/f.txt", "new")
		w(t, b+"/d/f.txt", "old")
		w(t, b+"/s/dir/one", "1n")
		w(t, b+"/d/dir/one", "1v")
		w(t, b+"/d/dir/two", "2v")
		return []string{b + "/s/f.txt", b + "/s/dir"}
	}
	k := newTask("", "")
	src := fresh()
	k.transfer(src, b+"/d", false, KeepBoth)
	want(t, b+"/d/f.txt", "old")
	want(t, b+"/d/f (2).txt", "new")
	src = fresh()
	k.transfer(src, b+"/d", true, Skip)
	want(t, b+"/s/f.txt", "new")
	want(t, b+"/d/f.txt", "old")
	for _, mv := range []bool{false, true} {
		src = fresh()
		rec := k.transfer(src, b+"/d", mv, Replace)
		want(t, b+"/d/f.txt", "new")
		gone(t, b+"/d/dir/two")
		k.invert(rec)
		want(t, b+"/d/f.txt", "old")
		want(t, b+"/d/dir/two", "2v")
		want(t, b+"/s/f.txt", "new")
		src = fresh()
		rec = k.transfer(src, b+"/d", mv, Merge)
		want(t, b+"/d/dir/one", "1n")
		want(t, b+"/d/dir/two", "2v")
		if mv {
			gone(t, b+"/s/dir")
		}
		redo := k.invert(rec)
		want(t, b+"/d/dir/one", "1v")
		want(t, b+"/s/dir/one", "1n")
		k.invert(redo)
		want(t, b+"/d/dir/one", "1n")
	}
	if len(k.errs) > 0 {
		t.Fatal(k.errs)
	}
}

func TestRefusedTransfers(t *testing.T) {
	h := setup(t)
	w(t, h+"/a/f", "x")
	os.Mkdir(h+"/a/in", 0o755)
	os.Symlink(h+"/a/in", h+"/shortcut")
	for _, mv := range []bool{true, false} {
		for _, d := range []string{h + "/a/in", h + "/a", h + "/shortcut"} {
			k := newTask("", "")
			k.transfer([]string{h + "/a"}, d, mv, Replace)
			want(t, h+"/a/f", "x")
			if len(k.errs) == 0 {
				t.Fatal("should have refused", d)
			}
		}
	}
	// same file seen through a linked folder
	os.Symlink(h+"/a", h+"/alias")
	for _, mv := range []bool{true, false} {
		k := newTask("", "")
		k.transfer([]string{h + "/a/f"}, h+"/alias", mv, Replace)
		want(t, h+"/a/f", "x")
	}
	// replacing an ancestor with something inside it
	w(t, h+"/p/p/f", "inside")
	k := newTask("", "")
	k.transfer([]string{h + "/p/p"}, h, true, Replace)
	want(t, h+"/p/p/f", "inside")
}

// Recognition only: no function that deletes is ever called here.
func TestProtectedPaths(t *testing.T) {
	h := setup(t)
	for _, p := range []string{"/", "/usr", "/usr/", "/home", "/etc", h, h + "/.", filepath.Dir(h)} {
		if !protected(p) {
			t.Error("not protected:", p)
		}
	}
	if protected(h + "/Documents") {
		t.Error("the user's own folders must stay manageable")
	}
}

func TestTrashSpec(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS has a trash of its own")
	}
	h := setup(t)
	a := w(t, h+"/with space è%.txt", "1")
	tr, err := trashPut(a)
	if err != nil {
		t.Fatal(err)
	}
	gone(t, a)
	b, _ := os.ReadFile(tr.info)
	if !strings.Contains(string(b), "with%20space%20%C3%A8%25.txt") || !strings.HasPrefix(string(b), "[Trash Info]\nPath=/") {
		t.Fatal(string(b))
	}
	w(t, a, "2")
	trashPut(a)
	var l []*Entry
	for _, e := range trashList() {
		if inside(e.path, h) {
			l = append(l, e)
		}
	}
	if len(l) != 2 || l[0].trash.orig != a || l[0].name != filepath.Base(a) {
		t.Fatal("trash list", l)
	}
	w(t, a, "taken")
	k := newTask("", "")
	for _, e := range l {
		if _, err := trashRestore(*e.trash, k); err != nil {
			t.Fatal(err)
		}
	}
	want(t, a, "taken")
	if !exists(h+"/with space è% (2).txt") || !exists(h+"/with space è% (3).txt") {
		t.Fatal("restore")
	}
}

func TestCancelledMoveKeepsSource(t *testing.T) {
	h := setup(t)
	w(t, h+"/s/f", "data")
	os.Mkdir(h+"/d", 0o755)
	k := newTask("", "")
	k.cancel()
	k.transfer([]string{h + "/s/f"}, h+"/d", true, KeepBoth)
	want(t, h+"/s/f", "data")
}

func TestArchives(t *testing.T) {
	h := setup(t)
	w(t, h+"/s/a.txt", "aaa")
	w(t, h+"/s/sub/b.txt", "bbb")
	for _, n := range []string{"o.zip", "o.tar.gz"} {
		d := h + "/x" + n
		os.Mkdir(d, 0o755)
		k := newTask("", "")
		k.compress([]string{h + "/s"}, d+"/"+n)
		l, err := arcList("arc:" + d + "/" + n + "!s")
		if err != nil || len(l) != 2 {
			t.Fatal(n, err, l)
		}
		r := k.extractHere(d+"/"+n, d)
		want(t, d+"/s/sub/b.txt", "bbb")
		if len(r.created) != 1 || len(k.errs) > 0 {
			t.Fatal(r, k.errs)
		}
		k.extractSome(d+"/"+n, d, []string{"s/sub"}, "s")
		want(t, d+"/sub/b.txt", "bbb")
	}
}

func TestArchiveCannotEscape(t *testing.T) {
	h := setup(t)
	f, _ := os.Create(h + "/hostile.tar")
	z := tar.NewWriter(f)
	put := func(n, link string) {
		hd := &tar.Header{Name: n, Mode: 0o644, Size: 4, Typeflag: tar.TypeReg}
		if link != "" {
			hd.Typeflag, hd.Linkname, hd.Size = tar.TypeSymlink, link, 0
		}
		z.WriteHeader(hd)
		if link == "" {
			z.Write([]byte("evil"))
		}
	}
	put("../out1", "")
	put("l", "../..")
	put("l/out3", "")
	put("m", h)
	put("m/out4", "")
	put("ok", "")
	z.Close()
	f.Close()
	os.Mkdir(h+"/d", 0o755)
	newTask("", "").extract(h+"/hostile.tar", h+"/d", nil, "")
	for _, n := range []string{"/out1", "/out3", "/out4"} {
		gone(t, h+n)
	}
	want(t, h+"/d/ok", "evil")
}

// A file name, even a hostile one, must not carry control characters.
func TestHostileNames(t *testing.T) {
	b := newBuf(30, 2, hex(0))
	b.text(0, 0, "a\x1b]0;x\x07\u009b31m\u202egpj.\r\n日本e\u0301", hex(0xffffff), 0, 0)
	for _, c := range b.c {
		if c.r != 0 && c.r < 32 || c.r == 0x9b || c.r == 0x202e {
			t.Errorf("%q gets through", c.r)
		}
	}
}

func TestSmall(t *testing.T) {
	if !natLess("photo2", "photo10") || natLess("b", "A") || natLess("a", "a") {
		t.Error("natural order")
	}
	for s, n := range map[string]int{"日本": 4, "è": 1, "e\u0301": 1, "📁": 2, "▙▄": 2} {
		if strW(s) != n {
			t.Errorf("width of %q = %d", s, strW(s))
		}
	}
	q := parseQuery("rel ext:pdf,odt size:>10M date:<7d text:hello world")
	if q.words != "rel" || len(q.exts) != 2 || q.minS != 10e6 || q.text != "hello world" || q.newer.IsZero() {
		t.Errorf("%+v", q)
	}
	a := desktopArgv(`gimp "--nome=a b" %U`, "/x/file; with spaces")
	if len(a) != 3 || a[1] != "--nome=a b" || a[2] != "/x/file; with spaces" {
		t.Error(a)
	}
	if s := shQuote("a'b"); s != `'a'\''b'` {
		t.Error(s)
	}
	if s := fitName("annual-report-2026.pdf", 16); !strings.HasSuffix(s, ".pdf") || strW(s) > 16 {
		t.Error(s)
	}
	if m := modeFromOctal(0o4755); octal(m) != "4755" || permString(m) != "-rwsr-xr-x" {
		t.Error(octal(m), permString(m))
	}
}
