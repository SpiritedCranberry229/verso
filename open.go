package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Families of files that can be given a tool of their own in the settings.
var families = []struct {
	id, name, sym string
	builtin       string // the tool inside verso, if there is one
	kinds         []Kind
}{
	{"image", "Pictures", "picture", "Picture viewer", []Kind{KImage}},
	{"video", "Videos", "video", "mpv", []Kind{KVideo}},
	{"audio", "Music and sounds", "music", "Audacious", []Kind{KAudio}},
	{"text", "Text", "document", "vim", []Kind{KText}},
	{"code", "Code and settings files", "code", "vim", []Kind{KCode, KConfig}},
	{"pdf", "PDF", "book", "PDF viewer", []Kind{KPDF}},
	{"office", "Documents, sheets, slides", "sheet", "", []Kind{KDoc, KSheet, KSlides}},
	{"web", "Web pages", "globe", "", nil},
	{"other", "Everything else", "puzzle", "", nil},
}

func familyOf(e *Entry) string {
	if x := e.ext(); x == "html" || x == "htm" {
		return "web"
	}
	for _, f := range families {
		for _, k := range f.kinds {
			if k == e.kind {
				return f.id
			}
		}
	}
	return "other"
}

// builtin gives the tool of verso for this file, or nil.
func (a *App) builtin(e *Entry) (string, func()) {
	x := e.ext()
	switch e.kind {
	case KImage:
		if !contains(strings.Fields("psd kra xcf raw cr2 nef"), x) {
			return T("Picture viewer"), func() { a.viewImage(e.path) }
		}
	case KVideo:
		return "mpv", func() { a.playVideo(e.path) }
	case KAudio:
		if x != "mid" && x != "midi" {
			return "Audacious", func() { a.playMusic(e.path) }
		}
	case KPDF:
		if _, err := exec.LookPath("pdftoppm"); x == "pdf" && err == nil {
			return T("PDF viewer"), func() { a.viewPDF(e.path) }
		}
	case KText, KCode, KConfig:
		return a.editorName(), func() { a.edit(e.path) }
	case KOther, KExec:
		if b, err := readHead(e.path, 4096); err == nil && isText(b) {
			return a.editorName(), func() { a.edit(e.path) }
		}
	}
	return "", nil
}
func (a *App) editorName() string {
	if f := strings.Fields(a.cfg.Editor); len(f) > 0 {
		return filepath.Base(f[0])
	}
	if l := editors(); len(l) > 0 {
		return l[0]
	}
	return "vim"
}

// open uses the tool chosen for this kind of file: those inside verso come first.
func (a *App) open(e *Entry) {
	how := a.cfg.Openers["."+e.ext()]
	fam := familyOf(e)
	if how == "" {
		how = a.cfg.Openers[fam]
	}
	_, in := a.builtin(e)
	craft := func() bool {
		if c := a.craftFor(e); c != nil && a.detach(c.argv...) == nil {
			a.say(T("Opening ")+e.name+T(" with ")+c.name, "", nil)
			return true
		}
		return false
	}
	if id, ok := strings.CutPrefix(how, "app:"); ok {
		for _, d := range deskApps() {
			if d.id == id {
				a.launch(d, e.path)
				return
			}
		}
		how = "" // it was uninstalled
	}
	switch how {
	case "system":
		a.openSystem(e.path)
		return
	case "craft":
		if craft() {
			return
		}
	case "builtin":
		if in != nil {
			in()
			return
		}
	}
	// documents belong to their own editor, everything else opens in here
	if (fam == "pdf" || fam == "office" || in == nil) && craft() {
		return
	}
	if in != nil && fam != "web" {
		in()
		return
	}
	a.openSystem(e.path)
}

func (a *App) openSystem(path string) {
	if _, err := exec.LookPath("xdg-open"); err == nil && a.detach("xdg-open", path) == nil {
		a.say(T("Opening ")+filepath.Base(path), "", nil)
		return
	}
	if e, err := newEntry(path); err == nil {
		a.showCard(a.pane(), e, false)
	}
}

// ---- installed programs

type deskApp struct {
	id, name, exec, mimes string
	term                  bool
}

var deskMu sync.Mutex
var deskSeen []deskApp
var deskLang string

// deskApps reads the installed programs from their .desktop files, once.
func deskApps() []deskApp {
	deskMu.Lock()
	defer deskMu.Unlock()
	if deskSeen != nil && deskLang == lang {
		return deskSeen
	}
	seen := map[string]bool{}
	out := []deskApp{}
	for _, d := range append(dataDirs(), "/var/lib/snapd/desktop") {
		l, _ := filepath.Glob(filepath.Join(d, "applications", "*.desktop"))
		for _, f := range l {
			id := filepath.Base(f)
			if seen[id] {
				continue
			}
			seen[id] = true
			b, _ := os.ReadFile(f)
			kv, sec := map[string]string{}, ""
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(ln, "[") {
					sec = strings.TrimSpace(ln)
				}
				if k, v, ok := strings.Cut(ln, "="); ok && sec == "[Desktop Entry]" {
					kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
			if kv["NoDisplay"] == "true" || kv["Hidden"] == "true" || kv["Exec"] == "" || id == "verso.desktop" {
				continue
			}
			nm := kv["Name["+lang+"]"]
			if nm == "" {
				nm = kv["Name"]
			}
			out = append(out, deskApp{id, nm, kv["Exec"], ";" + kv["MimeType"] + ";", kv["Terminal"] == "true"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	deskSeen, deskLang = out, lang
	return out
}

func (a *App) launch(d deskApp, path string) {
	argv := desktopArgv(d.exec, path)
	if len(argv) == 0 {
		return
	}
	a.remember(path)
	if d.term {
		a.runIn("", argv, false)
	} else if err := a.detach(argv...); err != nil {
		a.warn(T("It does not start: ") + err.Error())
	} else {
		a.say(T("Opening ")+filepath.Base(path)+T(" with ")+d.name, "", nil)
	}
}

func (a *App) openWith(e *Entry) { a.openWithMenu(e, false) }

// openWithMenu: verso's own tool, ArtCraft, then the programs that declare this kind of file.
func (a *App) openWithMenu(e *Entry, always bool) {
	if e == nil || e.isDir || e.arc || e.trash != nil {
		return
	}
	x := e.ext()
	m := &Menu{x: -1, title: T("Open ") + fit(e.name, 30) + T(" with")}
	now := a.cfg.Openers["."+x]
	add := func(label, id string, fn func()) {
		m.items = append(m.items, Item{label: label, mark: id != "" && id == now, fn: func() {
			if always && id != "" {
				a.setOpener("."+x, id)
				a.say(fmt3(T("%s files now open with %s"), "."+x, label), "", nil)
			}
			fn()
		}})
	}
	if n, fn := a.builtin(e); fn != nil {
		add(n+T(" (inside verso)"), "builtin", fn)
	}
	if c := a.craftFor(e); c != nil {
		add(c.name, "craft", func() { a.remember(e.path); a.detach(c.argv...) })
	}
	mt := mimeOf(e)
	fam := strings.Split(mt, "/")[0] + "/"
	var near []deskApp
	first := true
	for _, d := range deskApps() {
		if strings.Contains(d.mimes, ";"+mt+";") {
			if first && len(m.items) > 0 {
				m.items = append(m.items, Item{sep: true})
			}
			first = false
			add(d.name, "app:"+d.id, func() { a.launch(d, e.path) })
		} else if strings.Contains(d.mimes, ";"+fam) {
			near = append(near, d)
		}
	}
	if len(near) > 0 {
		m.items = append(m.items, Item{sep: true})
	}
	for _, d := range near {
		add(d.name, "app:"+d.id, func() { a.launch(d, e.path) })
	}
	m.items = append(m.items, Item{sep: true})
	if e.kind != KText && e.kind != KCode && e.kind != KConfig {
		add(T("Text editor"), "", func() { a.edit(e.path) })
	}
	add(T("Other program…"), "", func() {
		a.pickApp(func(d deskApp) {
			if always {
				a.setOpener("."+x, "app:"+d.id)
			}
			a.launch(d, e.path)
		})
	})
	add(T("Other command…"), "", func() {
		a.push(&Prompt{title: T("Open with the command"), f: newField("cmd", ""), btn: T("Open"), ok: func(s string) {
			if f := strings.Fields(s); len(f) > 0 {
				a.runIn("", append(f, e.path), true)
			}
		}})
	})
	if x != "" {
		m.items = append(m.items, Item{sep: true}, Item{label: fmt3(T("Always, for every .%s file"), x, ""), mark: always, fn: func() { a.openWithMenu(e, !always) }})
		if now != "" {
			m.items = append(m.items, Item{label: T("Back to the usual program"), fn: func() { a.setOpener("."+x, "") }})
		}
	}
	a.push(m)
}

func (a *App) setOpener(k, v string) {
	if a.cfg.Openers == nil {
		a.cfg.Openers = map[string]string{}
	}
	if v == "" {
		delete(a.cfg.Openers, k)
	} else {
		a.cfg.Openers[k] = v
	}
	a.save()
}

// pickApp lists every installed program.
func (a *App) pickApp(ok func(deskApp)) {
	m := &Menu{x: -1, title: T("Choose a program")}
	for _, d := range deskApps() {
		m.items = append(m.items, Item{label: d.name, fn: func() { ok(d) }})
	}
	if len(m.items) == 0 {
		a.warn(T("No program found"))
		return
	}
	a.push(m)
}

func (a *App) openerName(v string) string {
	switch v {
	case "":
		return T("Automatic")
	case "builtin":
		return T("Inside verso")
	case "craft":
		return "ArtCraft"
	case "system":
		return T("System default")
	}
	id, _ := strings.CutPrefix(v, "app:")
	for _, d := range deskApps() {
		if d.id == id {
			return d.name
		}
	}
	return id
}
