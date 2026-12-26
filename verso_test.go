package main

import (
	"archive/tar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Ogni prova lavora solo dentro t.TempDir(): nessuna operazione tocca percorsi reali.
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
		t.Fatalf("%s: %q %v, atteso %q", p, b, err, s)
	}
}
func gone(t *testing.T, p string) {
	t.Helper()
	if exists(p) {
		t.Fatalf("%s esiste ancora", p)
	}
}

func TestCopyKeepsEverything(t *testing.T) {
	h := setup(t)
	f := w(t, h+"/a/sub/x.txt", "ciao")
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	os.Chtimes(f, old, old)
	os.Symlink("sub/x.txt", h+"/a/link")
	os.Mkdir(h+"/b", 0o755)
	k := newTask("copia", "")
	rec := k.transfer([]string{h + "/a"}, h+"/b", false, KeepBoth)
	want(t, h+"/b/a/sub/x.txt", "ciao")
	fi, _ := os.Stat(h + "/b/a/sub/x.txt")
	if fi.Mode().Perm() != 0o640 || !fi.ModTime().Equal(old) {
		t.Fatal("permessi o data persi", fi.Mode(), fi.ModTime())
	}
	if l, _ := os.Readlink(h + "/b/a/link"); l != "sub/x.txt" {
		t.Fatal("collegamento non conservato")
	}
	redo := k.invert(rec)
	gone(t, h+"/b/a")
	want(t, h+"/a/sub/x.txt", "ciao")
	k.invert(redo)
	want(t, h+"/b/a/sub/x.txt", "ciao")
}

func TestConflicts(t *testing.T) {
	h := setup(t)
	n := 0
	var b string
	fresh := func() []string {
		n++
		b = filepath.Join(h, "caso"+string(rune('a'+n)))
		w(t, b+"/s/f.txt", "nuovo")
		w(t, b+"/d/f.txt", "vecchio")
		w(t, b+"/s/dir/uno", "1n")
		w(t, b+"/d/dir/uno", "1v")
		w(t, b+"/d/dir/due", "2v")
		return []string{b + "/s/f.txt", b + "/s/dir"}
	}
	k := newTask("", "")
	src := fresh()
	k.transfer(src, b+"/d", false, KeepBoth)
	want(t, b+"/d/f.txt", "vecchio")
	want(t, b+"/d/f (2).txt", "nuovo")
	src = fresh()
	k.transfer(src, b+"/d", true, Skip)
	want(t, b+"/s/f.txt", "nuovo")
	want(t, b+"/d/f.txt", "vecchio")
	for _, mv := range []bool{false, true} {
		src = fresh()
		rec := k.transfer(src, b+"/d", mv, Replace)
		want(t, b+"/d/f.txt", "nuovo")
		gone(t, b+"/d/dir/due")
		k.invert(rec)
		want(t, b+"/d/f.txt", "vecchio")
		want(t, b+"/d/dir/due", "2v")
		want(t, b+"/s/f.txt", "nuovo")
		src = fresh()
		rec = k.transfer(src, b+"/d", mv, Merge)
		want(t, b+"/d/dir/uno", "1n")
		want(t, b+"/d/dir/due", "2v")
		if mv {
			gone(t, b+"/s/dir")
		}
		redo := k.invert(rec)
		want(t, b+"/d/dir/uno", "1v")
		want(t, b+"/s/dir/uno", "1n")
		k.invert(redo)
		want(t, b+"/d/dir/uno", "1n")
	}
	if len(k.errs) > 0 {
		t.Fatal(k.errs)
	}
}

func TestRefusedTransfers(t *testing.T) {
	h := setup(t)
	w(t, h+"/a/f", "x")
	os.Mkdir(h+"/a/in", 0o755)
	os.Symlink(h+"/a/in", h+"/scorciatoia")
	for _, mv := range []bool{true, false} {
		for _, d := range []string{h + "/a/in", h + "/a", h + "/scorciatoia"} {
			k := newTask("", "")
			k.transfer([]string{h + "/a"}, d, mv, Replace)
			want(t, h+"/a/f", "x")
			if len(k.errs) == 0 {
				t.Fatal("avrebbe dovuto rifiutare", d)
			}
		}
	}
	// stesso file visto attraverso una cartella collegata
	os.Symlink(h+"/a", h+"/alias")
	for _, mv := range []bool{true, false} {
		k := newTask("", "")
		k.transfer([]string{h + "/a/f"}, h+"/alias", mv, Replace)
		want(t, h+"/a/f", "x")
	}
	// sostituire un antenato con un suo contenuto
	w(t, h+"/p/p/f", "dentro")
	k := newTask("", "")
	k.transfer([]string{h + "/p/p"}, h, true, Replace)
	want(t, h+"/p/p/f", "dentro")
}

// Solo il riconoscimento: qui non si chiama mai una funzione che elimina.
func TestProtectedPaths(t *testing.T) {
	h := setup(t)
	for _, p := range []string{"/", "/usr", "/usr/", "/home", "/etc", h, h + "/.", filepath.Dir(h)} {
		if !protected(p) {
			t.Error("non protetta:", p)
		}
	}
	if protected(h + "/Documenti") {
		t.Error("le cartelle dell'utente devono restare gestibili")
	}
}

func TestTrashSpec(t *testing.T) {
	h := setup(t)
	a := w(t, h+"/con spazio è%.txt", "1")
	tr, err := trashPut(a)
	if err != nil {
		t.Fatal(err)
	}
	gone(t, a)
	b, _ := os.ReadFile(tr.info)
	if !strings.Contains(string(b), "con%20spazio%20%C3%A8%25.txt") || !strings.HasPrefix(string(b), "[Trash Info]\nPath=/") {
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
		t.Fatal("elenco cestino", l)
	}
	w(t, a, "occupato")
	k := newTask("", "")
	for _, e := range l {
		if _, err := trashRestore(*e.trash, k); err != nil {
			t.Fatal(err)
		}
	}
	want(t, a, "occupato")
	if !exists(h+"/con spazio è% (2).txt") || !exists(h+"/con spazio è% (3).txt") {
		t.Fatal("ripristino")
	}
}

func TestCancelledMoveKeepsSource(t *testing.T) {
	h := setup(t)
	w(t, h+"/s/f", "dati")
	os.Mkdir(h+"/d", 0o755)
	k := newTask("", "")
	k.cancel()
	k.transfer([]string{h + "/s/f"}, h+"/d", true, KeepBoth)
	want(t, h+"/s/f", "dati")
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
	f, _ := os.Create(h + "/ostile.tar")
	z := tar.NewWriter(f)
	put := func(n, link string) {
		hd := &tar.Header{Name: n, Mode: 0o644, Size: 4, Typeflag: tar.TypeReg}
		if link != "" {
			hd.Typeflag, hd.Linkname, hd.Size = tar.TypeSymlink, link, 0
		}
		z.WriteHeader(hd)
		if link == "" {
			z.Write([]byte("male"))
		}
	}
	put("../fuori1", "")
	put("l", "../..")
	put("l/fuori3", "")
	put("m", h)
	put("m/fuori4", "")
	put("ok", "")
	z.Close()
	f.Close()
	os.Mkdir(h+"/d", 0o755)
	newTask("", "").extract(h+"/ostile.tar", h+"/d", nil, "")
	for _, n := range []string{"/fuori1", "/fuori3", "/fuori4"} {
		gone(t, h+n)
	}
	want(t, h+"/d/ok", "male")
}

func TestInput(t *testing.T) {
	for s, k := range map[string]string{"\x1b[A": "up", "\x1b[1;5C": "ctrl+right", "\x1b[3~": "delete", "\x1bOP": "f1", "\x1b[1;3D": "alt+left", "\x01": "ctrl+a", "\x1bx": "alt+x", "è": "è", "\r": "enter", "\x1b[Z": "shift+tab", "\x1b[3;2~": "shift+delete"} {
		ev, n := parseInput([]byte(s))
		if ev.key != k || n != len(s) {
			t.Errorf("%q → %q (%d), atteso %q", s, ev.key, n, k)
		}
	}
	ev, _ := parseInput([]byte("\x1b[<16;5;7M"))
	if ev.btn != "left" || !ev.ctrl || ev.x != 4 || ev.y != 6 {
		t.Error(ev)
	}
	for _, s := range []string{"\x1b[<0;1", "\x1b[200~abc", "\xc3"} {
		if _, n := parseInput([]byte(s)); n != 0 {
			t.Errorf("%q va atteso", s)
		}
	}
}

// Un nome di file, anche ostile, non deve portare sequenze di controllo al terminale.
func TestHostileNames(t *testing.T) {
	b := newBuf(30, 2, hex(0))
	b.text(0, 0, "a\x1b]0;x\x07\u009b31m\u202egpj.\r\n日本e\u0301", hex(0xffffff), 0, 0)
	p := Painter{true24: true}
	s := p.paint(b)
	for _, bad := range []string{"\x1b]", "\x07", "\u009b", "\u202e", "\r", "\n"} {
		if strings.Contains(s, bad) {
			t.Errorf("passa %q", bad)
		}
	}
}

func TestSmall(t *testing.T) {
	if !natLess("foto2", "foto10") || natLess("b", "A") || natLess("a", "a") {
		t.Error("ordine naturale")
	}
	for s, n := range map[string]int{"日本": 4, "è": 1, "e\u0301": 1, "📁": 2, "▙▄": 2} {
		if strW(s) != n {
			t.Errorf("larghezza %q = %d", s, strW(s))
		}
	}
	q := parseQuery("rel ext:pdf,odt dim:>10M data:<7g testo:ciao mondo")
	if q.words != "rel" || len(q.exts) != 2 || q.minS != 10e6 || q.text != "ciao mondo" || q.newer.IsZero() {
		t.Errorf("%+v", q)
	}
	a := desktopArgv(`gimp "--nome=a b" %U`, "/x/file; con spazi")
	if len(a) != 3 || a[1] != "--nome=a b" || a[2] != "/x/file; con spazi" {
		t.Error(a)
	}
	if s := shQuote("a'b"); s != `'a'\''b'` {
		t.Error(s)
	}
	if s := fitName("relazione-finale-2026.pdf", 16); !strings.HasSuffix(s, ".pdf") || strW(s) > 16 {
		t.Error(s)
	}
	if m := modeFromOctal(0o4755); octal(m) != "4755" || permString(m) != "-rwsr-xr-x" {
		t.Error(octal(m), permString(m))
	}
}
