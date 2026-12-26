package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// The first thread belongs to the desktop, in the tests too.
func TestMain(m *testing.M) {
	runMain(func() { os.Exit(m.Run()) })
}

func TestMacTrash(t *testing.T) {
	p := filepath.Join(home, "verso prova.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	setX(p, xTags, "red")
	if l := readTags(p); len(l) != 1 {
		t.Error("tags", l)
	}
	r, err := trashPut(p)
	if err != nil || exists(p) || !exists(r.file) {
		t.Fatal(r, err)
	}
	ok := false
	for _, e := range trashList() {
		ok = ok || e.trash.orig == p
	}
	if !ok {
		t.Error("not listed", trashClosed())
	}
	if q, err := trashRestore(r, newTask("x", "x")); err != nil || q != p {
		t.Error(q, err)
	}
	os.Remove(p)
}

func TestMacPty(t *testing.T) {
	m, c, err := startPty([]string{"/bin/sh", "-c", "stty size; tty"}, "/", os.Environ(), 91, 27)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan string, 1)
	go func() {
		var s string
		b := make([]byte, 4096)
		for {
			n, err := m.Read(b)
			if s += string(b[:n]); err != nil {
				out <- s + " (" + err.Error() + ")"
				return
			}
		}
	}()
	select {
	case s := <-out:
		if !strings.Contains(s, "27 91") || !strings.Contains(s, "/dev/ttys") {
			t.Error(s)
		}
	case <-time.After(5 * time.Second):
		t.Error("it never ends")
	}
	c.Wait()
}

func TestMacSystem(t *testing.T) {
	l := mounts()
	if len(l) == 0 || l[0].path != "/" || l[0].total == 0 {
		t.Error(l)
	}
	t.Log(l)
	if a, b := fileTimes(home); a.IsZero() || b.IsZero() {
		t.Error(a, b)
	}
	if len(deskApps()) < 10 {
		t.Error(deskApps())
	}
	if !isProgram("/System/Applications/Calculator.app") || isProgram(home) {
		t.Error("programs")
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("ciao"), 0o600)
	e, _ := newEntry(filepath.Join(d, "a.txt"))
	near, _ := appsFor(e)
	if len(near) == 0 {
		t.Error("no program for a text")
	}
	fi, _ := os.Stat(e.path)
	if err := newTask("x", "x").copyFile(e.path, filepath.Join(d, "b.txt"), fi); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "b.txt")); string(b) != "ciao" {
		t.Error("copy")
	}
	r := newRaster(30)
	for _, c := range "日ก" {
		if g := r.glyph(Cell{r: c, w: 2}); g.mask == nil {
			t.Errorf("%c", c)
		}
	}
	if g := r.glyph(Cell{r: '🚀', w: 2}); g.color == nil {
		t.Error("emoji without colours")
	}
	w := &Window{}
	if s, ok := w.typed(0, 0, false); !ok || s == "" {
		t.Error("keyboard", s, ok)
	}
	if im := nativeImage("/System/Library/CoreServices/DefaultDesktop.heic", 300); im == nil {
		t.Log("no HEIC to try")
	} else if im.Rect.Dx() != 300 {
		t.Error(im.Rect)
	}
	if s := keyText("Ctrl+C"); s != "Cmd+C" {
		t.Error(s)
	}
}

// TestMacLive drives a real window with real events and takes pictures of the screen into VERSO_SHOTS.
func TestMacLive(t *testing.T) {
	dir := os.Getenv("VERSO_SHOTS")
	if dir == "" {
		t.Skip("VERSO_SHOTS is empty")
	}
	h := filepath.Join(home, "verso-prova")
	for _, d := range []string{"Documenti", "Giochi", "Musica", "Ricette", "Viaggi 🚀", "日本"} {
		os.MkdirAll(filepath.Join(h, d), 0o755)
	}
	os.WriteFile(filepath.Join(h, "note.txt"), []byte("prima riga\nseconda riga\n"), 0o644)
	run := func(argv ...string) {
		if out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil {
			t.Log(argv, string(out), err)
		}
	}
	_, noMpv := exec.LookPath("mpv")
	if noMpv != nil {
		t.Log("without mpv: no video and no music")
		run = func(argv ...string) {
			if argv[0] != "ffmpeg" {
				exec.Command(argv[0], argv[1:]...).Run()
			}
		}
	}
	run("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=1280x720:d=40", "-f", "lavfi", "-i", "sine=d=40", "-pix_fmt", "yuv420p", "-shortest", filepath.Join(h, "film.mp4"))
	run("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=d=40", filepath.Join(h, "brano.mp3"))
	pic := image.NewRGBA(image.Rect(0, 0, 900, 600))
	for i := range pic.Pix {
		pic.Pix[i] = []byte{byte(i / 4 % 900 / 4), byte(i / 14400), 160, 255}[i%4]
	}
	pf, _ := os.Create(filepath.Join(h, "foto.png"))
	png.Encode(pf, pic)
	pf.Close()
	run("sips", "-s", "format", "heic", filepath.Join(h, "foto.png"), "--out", filepath.Join(h, "foto2.heic"))
	run("sips", "-s", "format", "pdf", filepath.Join(h, "foto.png"), "--out", filepath.Join(h, "foto3.pdf"))

	done := make(chan bool)
	cfg := loadConfig()
	cfg.Welcomed, cfg.Zoom = true, 1
	go func() { start(cfg, h, "", ""); close(done) }()
	for t0 := time.Now(); theWindow == nil || theWindow.ras == nil; time.Sleep(50 * time.Millisecond) {
		if time.Since(t0) > 20*time.Second { // where is everybody?
			out, _ := exec.Command("sample", fmt.Sprint(os.Getpid()), "1", "-mayDie").CombinedOutput()
			b := make([]byte, 1<<16)
			t.Fatalf("no window\n%.3500s\n%s", out, b[:runtime.Stack(b, true)])
		}
	}
	w := theWindow
	n := 0
	shot := func(name string) {
		n++
		run("screencapture", "-x", filepath.Join(dir, fmt.Sprintf("%02d-%s.png", n, name)))
		r := w.ras
		im := image.NewRGBA(image.Rect(0, 0, r.w, r.h)) // what we drew, in case the screen cannot be read
		for i := 0; i+3 < len(r.pix) && i < len(im.Pix); i += 4 {
			im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = r.pix[i+2], r.pix[i+1], r.pix[i], 255
		}
		f, _ := os.Create(filepath.Join(dir, fmt.Sprintf("%02d-%s-raster.png", n, name)))
		png.Encode(f, im)
		f.Close()
	}
	post := func(mk func(win int) objc.ID) {
		onMain(func() {
			app := send(class("NSApplication"), "sharedApplication")
			send(app, "postEvent:atStart:", mk(ask[int](w.win, "windowNumber")), false)
		})
		time.Sleep(60 * time.Millisecond)
	}
	var keyEvent func(c objc.ID, s objc.SEL, kind uint, at nsPoint, mods uint, when float64, win int, ctx, chars, plain objc.ID, again bool, code uint16) objc.ID
	fn, _ := purego.Dlsym(purego.RTLD_DEFAULT, "objc_msgSend") // with its types: small arguments share a slot on Apple silicon
	purego.RegisterFunc(&keyEvent, fn)
	key := func(code uint16, chars string, mods uint) {
		for _, k := range []uint{10, 11} {
			post(func(win int) objc.ID {
				return keyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
					k, nsPoint{}, mods, float64(0), win, objc.ID(0), ns(chars), ns(chars), false, code)
			})
		}
	}
	mouse := func(kind uint, x, y int, clicks int) { // cells
		cw, ch := split(w.cell.Load())
		_, ph := split(w.size.Load())
		p := nsPoint{X: (float64(x) + .5) * float64(cw) / w.dots, Y: (float64(ph) - (float64(y)+.5)*float64(ch)) / w.dots}
		post(func(win int) objc.ID {
			return send(class("NSEvent"), "mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:",
				kind, p, uint(0), float64(0), win, objc.ID(0), 0, clicks, float32(1))
		})
	}
	click := func(x, y int) { mouse(5, x, y, 0); mouse(1, x, y, 1); mouse(2, x, y, 1) }
	title := func(want string) {
		for i := 0; i < 60; i++ {
			if strings.Contains(w.title, want) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Errorf("title %q, want %q", w.title, want)
	}
	open := func(name string) { // type the path and go
		key(37, "l", maskCmd)
		time.Sleep(200 * time.Millisecond)
		w.events <- Event{kind: "paste", text: filepath.Join(h, name)}
		time.Sleep(200 * time.Millisecond)
		key(36, "\r", 0)
		time.Sleep(500 * time.Millisecond)
	}
	time.Sleep(2500 * time.Millisecond)
	title("verso-prova")
	shot("finestra")
	pw, ph := split(w.size.Load())
	t.Log("pixels", pw, ph, "scale", w.dots)
	click(30, 12)
	time.Sleep(400 * time.Millisecond)
	key(124, "\uf703", 0)
	time.Sleep(400 * time.Millisecond)
	shot("clic")
	key(43, ",", maskCmd)
	time.Sleep(800 * time.Millisecond)
	shot("impostazioni")
	key(53, "\x1b", 0)
	time.Sleep(400 * time.Millisecond)
	for _, x := range []struct {
		f    string
		wait time.Duration
	}{{"foto2.heic", 2}, {"foto3.pdf", 2}, {"film.mp4", 5}, {"note.txt", 3}} {
		if x.f == "film.mp4" && noMpv != nil {
			continue
		}
		open(x.f)
		key(36, "\r", 0)
		time.Sleep(x.wait * time.Second)
		title(x.f)
		shot(x.f)
		if x.f == "film.mp4" {
			key(49, " ", 0)
			time.Sleep(500 * time.Millisecond)
			w.events <- Event{kind: "key", key: "ctrl+f4"}
			time.Sleep(700 * time.Millisecond)
			continue
		}
		if x.f == "note.txt" {
			key(5, "G", maskShift)
			key(31, "o", 0)
			key(14, "e", 0)
			time.Sleep(500 * time.Millisecond)
			shot("vim")
			key(53, "\x1b", 0)
			for _, c := range []struct {
				k uint16
				s string
				m uint
			}{{41, ":", maskShift}, {12, "q", 0}, {18, "!", maskShift}, {36, "\r", 0}} {
				key(c.k, c.s, c.m)
			}
			time.Sleep(time.Second)
			continue
		}
		key(53, "\x1b", 0)
		time.Sleep(500 * time.Millisecond)
	}
	if noMpv != nil {
		os.WriteFile(filepath.Join(h, "brano.mp3"), []byte("ID3"), 0o644)
		time.Sleep(time.Second)
		open("brano.mp3")
		key(36, "\r", 0)
		time.Sleep(time.Second)
		shot("manca-mpv")
		key(53, "\x1b", 0)
		time.Sleep(500 * time.Millisecond)
	} else {
		open("brano.mp3")
		key(36, "\r", 0)
		time.Sleep(4 * time.Second)
		shot("musica")
	}
	key(118, "\uf707", 0) // F4
	time.Sleep(3 * time.Second)
	shot("terminale")
	onMain(func() { send(w.win, "setContentSize:", nsSize{W: 700, H: 420}) })
	time.Sleep(time.Second)
	shot("piccola")
	w.events <- Event{kind: "quit"}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it does not close")
	}
	os.RemoveAll(h)
}
