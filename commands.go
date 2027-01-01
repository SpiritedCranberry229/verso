package main

import (
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Command struct {
	name, alias, arg, desc string // name is "english|italiano"
	adv                    bool
	run                    func(*App, string)
	comp                   func(*App, string) []Sugg
}
type Sugg struct {
	text, label, desc string
	needArg           bool
}

var commands []*Command

func init() {
	c := func(name, alias, arg, desc string, adv bool, run func(*App, string), comp ...func(*App, string) []Sugg) {
		x := &Command{name: name, alias: alias, arg: arg, desc: desc, adv: adv, run: run}
		if len(comp) > 0 {
			x.comp = comp[0]
		}
		commands = append(commands, x)
	}
	words := func(l ...string) func(*App, string) []Sugg {
		return func(_ *App, q string) (out []Sugg) {
			for _, w := range l {
				w = cmdWord(w)
				if fuzzy(q, w) > 0 {
					out = append(out, Sugg{text: w, label: w})
				}
			}
			return
		}
	}
	// modes and looks
	c("basic|base", "basic semplice", "", "Switch to basic mode", false, func(a *App, _ string) { a.setMode(false) })
	c("advanced|avanzata", "advanced", "", "Switch to advanced mode", false, func(a *App, _ string) { a.setMode(true) })
	for i, d := range []string{"Icon view, with thumbnails", "Compact view on several columns", "List view, with folders that expand", "Side-by-side columns", "Gallery view, with a large preview", "Map of the used space"} {
		c(viewNames[i], []string{"icons", "compact", "list", "columns miller", "gallery", "treemap spazio disco"}[i], "", d, i == 5, func(a *App, _ string) { a.setView(a.pane(), View(i)) })
	}
	c("theme|tema", "colori", "[name]", "Change the colours, with live preview", false, func(a *App, s string) {
		if s == "" {
			a.themeMenu()
			return
		}
		if s == themeSystem || s == "sistema" {
			a.cfg.Theme = themeSystem
			a.applyTheme()
			return
		}
		for _, t := range allThemes() {
			if t.id == newID(s) {
				a.cfg.Theme = t.id
				a.applyTheme()
				return
			}
		}
		a.warn(T("Unknown theme: ") + s)
	}, func(_ *App, q string) (out []Sugg) {
		for _, t := range allThemes() {
			if fuzzy(q, t.id) > 0 || fuzzy(q, T(t.name)) > 0 {
				out = append(out, Sugg{text: t.id, label: t.id, desc: T(t.name)})
			}
		}
		return
	})
	c("animations|animazioni", "animations velocita", "off|fast|normal|slow", "Set the animation speed", false, func(a *App, s string) {
		for i, n := range animNames {
			if isWord(n, s) {
				a.cfg.Anim = i
				a.say(T("Animations: ")+cmdWord(n), "", nil)
				return
			}
		}
		a.warn(T("Choose: off, fast, normal, slow"))
	}, words(animNames...))
	c("zoom", "", "+|-|1-4", "Icon size", false, func(a *App, s string) {
		switch s {
		case "+", "":
			a.zoom(1)
		case "-":
			a.zoom(-1)
		default:
			n, _ := strconv.Atoi(s)
			a.zoom(max(1, min(4, n)) - 1 - a.cfg.Zoom)
		}
	})
	c("textsize|carattere", "textsize font", "+|-|0", "Text size", false, func(a *App, s string) {
		a.textSize(map[string]int{"+": 1, "": 1, "-": -1}[s])
	}, words("+", "-", "0"))
	c("artcraft", "craft pdfcraft photocraft", "", "Open files with the ArtCraft apps, when installed (on/off)", false, func(a *App, _ string) {
		if a.cfg.NoCraft = !a.cfg.NoCraft; a.cfg.NoCraft {
			a.say(T("ArtCraft: off"), "", nil)
		} else {
			a.say(T("ArtCraft: on, when the app is installed"), "", nil)
		}
	})
	c("sidebar|barra", "sidebar", "", "Show or hide the sidebar", false, func(a *App, _ string) { a.cfg.NoSide = !a.cfg.NoSide })
	c("infopanel|pannello", "infopanel", "", "Show or hide the details panel", true, func(a *App, _ string) { a.cfg.Info = !a.cfg.Info })
	c("sort|ordina", "sort", "name|size|date|type", "Change the sorting (repeat to reverse)", false, func(a *App, s string) {
		if s = newID(s); contains([]string{"name", "size", "date", "type"}, s) {
			a.setSort(s)
		} else {
			a.sortMenu(-1, 0)
		}
	}, words("name|nome", "size|dimensione", "date|data", "type|tipo"))
	c("settings|impostazioni", "preferences options opzioni config", "", "Every setting of verso", false, func(a *App, _ string) { a.push(&Settings{}) })
	c("icon|icona", "emblem", "", "Choose the icon and colour of the selected items", false, func(a *App, _ string) {
		if l := a.pane().targets(); len(l) > 0 && !l[0].arc && l[0].trash == nil {
			a.push(newIconBox(l))
		}
	})
	c("language|lingua", "", "en|it", "Change the language", false, func(a *App, s string) { a.setLanguage(strings.ToLower(s)) }, words("en", "it"))
	c("hidden|nascosti", "hidden", "", "Show or hide hidden files", false, func(a *App, _ string) { a.toggleHidden() })
	// looking
	c("flip|gira", "info dettagli flip proprieta retro", "", "Flip the file and see the details on its back", false, func(a *App, _ string) { a.showCard(a.pane(), a.pane().current(), true) })
	c("preview|anteprima", "preview quicklook guarda", "", "Look at the file without opening it", false, func(a *App, _ string) { a.showCard(a.pane(), a.pane().current(), false) })
	// moving around
	c("go|vai", "cd go jump z", "folder", "Go to a folder; a few letters of a visited one are enough", false, func(a *App, s string) { a.jump(s) }, dirSugg)
	c("home", "", "", "Go to your Home", false, func(a *App, _ string) { a.goTo(a.pane(), home, "jump") })
	c("up|su", "up", "", "Parent folder", false, func(a *App, _ string) { a.up(a.pane()) })
	c("back|indietro", "back", "", "Go back", false, func(a *App, _ string) { a.back(a.pane(), -1) })
	c("forward|avanti", "forward", "", "Go forward", false, func(a *App, _ string) { a.back(a.pane(), 1) })
	c("recent|recenti", "recent", "", "Recently opened files", false, func(a *App, _ string) { a.goTo(a.pane(), lRecent, "jump") })
	c("trash|cestino", "trash", "", "Open the trash", false, func(a *App, _ string) { a.goTo(a.pane(), lTrash, "jump") })
	c("bookmark|preferito", "bookmark", "", "Add or remove this folder from the bookmarks", false, func(a *App, _ string) { a.toggleBookmark(a.bookTarget()) })
	c("tab|scheda", "tab", "[folder]", "Open a new tab", false, func(a *App, s string) {
		if s == "" {
			s = a.tabLoc()
		}
		a.addTab(untilde(s))
	}, dirSugg)
	c("close|chiudi", "close", "", "Close the tab", false, func(a *App, _ string) { a.closeTab(a.tab) })
	c("split|dividi", "split", "", "Two folders side by side", true, func(a *App, _ string) { a.toggleSplit() })
	// searching
	c("search|cerca", "find search", "text ext:pdf size:>10M date:<7d type:image", "Search the subfolders", false, func(a *App, s string) {
		if s == "" {
			a.startSearch()
		} else {
			a.searchDeep(s)
		}
	})
	c("grep|testo", "grep contenuto", "words", "Search inside files", false, func(a *App, s string) {
		if s != "" {
			a.searchDeep("text:" + s)
		}
	})
	c("filter|filtra", "filter", "text", "Show only matching files", false, func(a *App, s string) { a.pane().query = s; a.refilter(a.pane()) })
	c("duplicates|doppioni", "duplicati duplicates", "", "Find identical files in this folder", true, func(a *App, _ string) {
		if isReal(a.pane().loc) {
			a.goTo(a.pane(), "dupes:"+a.pane().loc, "jump")
		} else {
			a.warn(T("First open the folder to scan for duplicates"))
		}
	})
	// files
	c("mkdir|nuova-cartella", "mkdir", "name", "Create a folder (a/b/c works too)", false, func(a *App, s string) { a.newItem(s, true) })
	c("touch|nuovo-file", "touch", "name", "Create an empty file", false, func(a *App, s string) { a.newItem(s, false) })
	c("rename|rinomina", "rename bulk", "", "Rename; with several files selected, all at once", false, func(a *App, _ string) { a.askRename() })
	c("copy|copia", "copy", "", "Copy to the clipboard", false, func(a *App, _ string) { a.doCopy(false) })
	c("cut|taglia", "cut", "", "Cut, to move", false, func(a *App, _ string) { a.doCopy(true) })
	c("paste|incolla", "paste", "", "Paste here", false, func(a *App, _ string) { a.doPaste() })
	c("duplicate|duplica", "duplicate", "", "Make a copy next to it", false, func(a *App, _ string) { a.transfer(paths(a.pane().targets()), a.pane().loc, false) })
	c("copy-to|copia-in", "copyto cp", "folder", "Copy the selection to a folder", false, func(a *App, s string) { a.sendTo(s, false) }, dirSugg)
	c("move-to|sposta-in", "moveto mv", "folder", "Move the selection to a folder", false, func(a *App, s string) { a.sendTo(s, true) }, dirSugg)
	c("delete|cestina", "delete rm", "", "Move to trash", false, func(a *App, _ string) { a.doTrash(paths(a.pane().targets())) })
	c("delete-forever|elimina", "shred", "", "Delete forever, skipping the trash", false, func(a *App, _ string) { a.doDelete(a.pane().targets()) })
	c("restore|ripristina", "restore", "", "Put the files chosen in the trash back", false, func(a *App, _ string) {
		if a.pane().loc == lTrash {
			a.doRestore(a.pane().targets())
		} else {
			a.goTo(a.pane(), lTrash, "jump")
		}
	})
	c("empty-trash|svuota-cestino", "emptytrash", "", "Delete everything in the trash", false, func(a *App, _ string) { a.emptyTrash() })
	c("undo|annulla", "undo", "", "Undo the last operation", false, func(a *App, _ string) { a.doUndo() })
	c("redo|ripeti", "redo", "", "Redo what you undid", false, func(a *App, _ string) { a.doRedo() })
	c("tasks|operazioni", "tasks jobs", "", "Copies and moves in progress", false, func(a *App, _ string) { a.push(&Tasks{}) })
	c("compress|comprimi", "zip compress", "[name.zip | name.tar.gz]", "Create an archive from the selection", false, func(a *App, s string) { a.compressSel(s) })
	c("extract|estrai", "extract unzip", "", "Extract the archive here", false, func(a *App, _ string) { a.extractSel() })
	c("tag|etichetta", "tag", "colour", "Add or remove a coloured tag (the ones Dolphin uses)", false, func(a *App, s string) {
		for _, t := range tagNames {
			if t == tagID(s) {
				a.toggleTag(a.pane().targets(), t)
				return
			}
		}
		a.tagMenu(-1, 0)
	}, func(_ *App, q string) (out []Sugg) {
		for _, t := range tagNames {
			if fuzzy(q, T(t)) > 0 {
				out = append(out, Sugg{text: T(t), label: T(t)})
			}
		}
		return
	})
	c("note|nota", "comment", "text", "Write a note on the back of the file", false, func(a *App, s string) {
		if e := a.pane().current(); e != nil && !e.arc {
			if err := setX(e.path, xNote, s); err != nil {
				a.warn(T("Note not saved: ") + why(err))
				return
			}
			a.showCard(a.pane(), e, true)
		}
	})
	c("chmod|permessi", "chmod", "755", "Change the permissions of the selection", true, func(a *App, s string) {
		o, err := strconv.ParseUint(s, 8, 12)
		if err != nil {
			a.warn(T("Type the permissions in octal, for example /chmod 644"))
			return
		}
		for _, e := range a.pane().targets() {
			a.chmod(e, modeFromOctal(uint32(o)))
		}
		a.say(T("Permissions: ")+s, T("Undo"), a.doUndo)
	}, words("644", "755", "600", "700", "664", "775"))
	c("link|collega", "symlink ln", "", "Create links here to the copied files", true, func(a *App, _ string) { a.linkHere() })
	c("sizes|dimensioni", "du size", "", "Compute the space used by folders", true, func(a *App, _ string) {
		p := a.pane()
		if p.view != VMap {
			a.setView(p, VList)
		}
		a.measure(p)
		if a.cfg.Sort != "size" {
			a.setSort("size")
		}
	})
	c("compare|confronta", "diff compare", "", "Highlight the differences between the two panes", true, func(a *App, _ string) { a.compare() })
	c("path|percorso", "path pwd", "", "Copy the path to the clipboard", false, func(a *App, _ string) {
		if l := paths(a.pane().targets()); len(l) > 0 {
			a.copyText(strings.Join(l, "\n"))
		}
	})
	// opening and running
	c("open|apri", "open", "", "Open with the default tool", false, func(a *App, _ string) { a.openEntry(a.pane(), a.pane().current()) })
	c("open-with|apri-con", "openwith", "", "Choose which program to open it with", false, func(a *App, _ string) { a.openWith(a.pane().current()) })
	c("edit|modifica", "edit", "", "Open in the text editor", false, func(a *App, _ string) {
		if e := a.pane().current(); e != nil && !e.isDir && !e.arc {
			a.edit(e.path)
		}
	})
	c("terminal|terminale", "shell", "", "Open a terminal in this folder", false, func(a *App, _ string) { a.shell() })
	c("run|esegui", "! run", "command", "Run a command here ({} = selected files)", true, func(a *App, s string) { a.runShell(s) })
	// music
	c("play|riproduci", "music musica ascolta", "", "Play all the music in this folder", false, func(a *App, _ string) {
		var l []string
		for _, e := range a.pane().items {
			if e.kind == KAudio && !e.arc {
				l = append(l, e.path)
			}
		}
		if len(l) == 0 {
			a.warn(T("There is no music in this folder"))
			return
		}
		a.playList(l, 0)
	})
	c("pause|pausa", "", "", "Pause or resume the music", false, func(a *App, _ string) {
		if a.music != nil {
			a.musicToggle()
		}
	})
	c("equalizer|equalizzatore", "eq", "", "Adjust bass, mids and treble", false, func(a *App, _ string) { a.push(&EQ{}) })
	// selecting
	c("select-all|tutto", "selectall", "", "Select all", false, func(a *App, _ string) { a.selectAll() })
	c("invert|inverti", "invert", "", "Invert the selection", false, func(a *App, _ string) { a.invertSel() })
	c("select|seleziona", "select glob", "*.jpg", "Select by pattern", false, func(a *App, s string) {
		q := parseQuery(s)
		p := a.pane()
		for _, e := range p.items {
			if q.score(e) > 0 {
				p.sel[e.path] = true
			}
		}
		a.say(plural(len(p.sel), T("selected"), T("selected")), "", nil)
	})
	c("refresh|aggiorna", "refresh reload", "", "Read the folder again", false, func(a *App, _ string) { a.sizes = map[string]int64{}; a.reload() })
	c("help|aiuto", "help ?", "", "Keys and commands", false, func(a *App, _ string) { a.help() })
	c("quit|esci", "quit exit q", "", "Quit verso", false, func(a *App, _ string) { a.tryQuit() })
}

func dirSugg(a *App, q string) (out []Sugg) {
	seen := map[string]bool{}
	add := func(p, d string) {
		if !seen[p] && len(out) < 40 {
			seen[p] = true
			out = append(out, Sugg{text: tilde(p), label: tilde(p), desc: d})
		}
	}
	if q == "" || !strings.HasPrefix(q, "/") && !strings.HasPrefix(q, "~") && !strings.HasPrefix(q, ".") {
		type kv struct {
			p string
			s float64
		}
		var l []kv
		for p := range a.cfg.Visits {
			f := fuzzy(q, filepath.Base(p))*3 + fuzzy(q, p)
			if f > 0 && (q == "" || fuzzy(q, p) > 0) {
				l = append(l, kv{p, float64(f) * (1 + a.frecency(p))})
			}
		}
		sort.Slice(l, func(i, j int) bool { return l[i].s > l[j].s })
		for i, x := range l {
			if i < 10 && exists(x.p) {
				add(x.p, T("visited before"))
			}
		}
	}
	dir, pre := filepath.Split(untilde(q))
	base := dir
	if !filepath.IsAbs(dir) {
		if !isReal(a.pane().loc) {
			return
		}
		base = filepath.Join(a.pane().loc, dir)
	}
	des, _ := os.ReadDir(base)
	for _, d := range des {
		n := d.Name()
		if strings.HasPrefix(n, ".") && !strings.HasPrefix(pre, ".") || !strings.HasPrefix(strings.ToLower(n), strings.ToLower(pre)) {
			continue
		}
		p := filepath.Join(base, n)
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 && isDir(p) {
			add(p, "")
		}
	}
	return
}
func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// ---- actions used by the commands

func (a *App) resolveDir(s string) string {
	s = strings.TrimSpace(untilde(s))
	if s == "" {
		return ""
	}
	p := s
	if !filepath.IsAbs(p) && isReal(a.pane().loc) {
		p = filepath.Join(a.pane().loc, p)
	}
	if filepath.IsAbs(p) && isDir(p) {
		return filepath.Clean(p)
	}
	if strings.HasPrefix(s, "/") {
		return ""
	}
	if l := dirSugg(a, s); len(l) > 0 {
		return untilde(l[0].text)
	}
	return ""
}
func (a *App) jump(s string) {
	if s == "" {
		a.openCmd(cmdWord("/go |/vai "))
		return
	}
	full := untilde(s)
	if !filepath.IsAbs(full) && isReal(a.pane().loc) {
		full = filepath.Join(a.pane().loc, full)
	}
	if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
		a.reveal(a.pane(), filepath.Clean(full))
		return
	}
	if d := a.resolveDir(s); d != "" {
		a.goTo(a.pane(), d, "jump")
	} else {
		a.warn(T("No folder matches ") + s)
	}
}
func (a *App) sendTo(s string, move bool) {
	if d := a.resolveDir(s); d != "" {
		a.transfer(paths(a.pane().targets()), d, move)
	} else {
		a.warn(T("Name an existing folder"))
	}
}
func (a *App) zoom(d int) {
	z := max(0, min(3, a.cfg.Zoom+d))
	if z != a.cfg.Zoom {
		a.morph(a.pane())
		a.cfg.Zoom = z
		a.pane().follow = true
	}
}
func (a *App) toggleHidden() {
	a.cfg.Hidden = !a.cfg.Hidden
	a.eachPane(a.refilter)
	a.say(map[bool]string{true: T("Hidden files are now shown"), false: T("Hidden files are now hidden")}[a.cfg.Hidden], "", nil)
}
func (a *App) bookTarget() string {
	if e := a.pane().current(); e != nil && e.isDir && len(a.pane().sel) == 1 && !e.arc {
		return e.path
	}
	return a.tabLoc()
}
func (a *App) newItem(s string, dir bool) {
	if s != "" {
		a.create(s, dir)
		return
	}
	t, d := T("New file"), T("Untitled.txt")
	if dir {
		t, d = T("New folder"), T("New folder")
	}
	p := a.pane()
	if !isReal(p.loc) {
		a.warn(T("Nothing can be created in here"))
		return
	}
	f := newField("new", filepath.Base(uniquePath(filepath.Join(p.loc, d))))
	f.all = true
	f.keep = len(f.s)
	if !dir {
		f.keep = len(f.s) - 4
	}
	a.push(&Prompt{title: t, f: f, btn: T("Create"), ok: func(s string) { a.create(s, dir) }, hint: func(s string) string {
		if exists(filepath.Join(p.loc, s)) && s != "" {
			return T("It already exists")
		}
		if strings.Contains(s, "/") {
			return ""
		}
		return badName(s)
	}})
}
func (a *App) askRename() {
	l := a.pane().targets()
	if len(l) == 0 || l[0].arc || l[0].trash != nil {
		return
	}
	if len(l) > 1 {
		a.push(&Batch{l: l, f: [3]*Field{newField("a", ""), newField("b", ""), newField("c", T("{name}"))}, sel: 2})
		return
	}
	e := l[0]
	f := newField("rename", e.name)
	stem, _ := splitExt(e.name)
	if e.isDir {
		stem = e.name
	}
	f.all, f.keep = true, len([]rune(stem))
	a.push(&Prompt{title: T("Rename"), f: f, btn: T("Rename"), hint: func(s string) string {
		if s != e.name && s != "" && exists(filepath.Join(filepath.Dir(e.path), s)) {
			return T("It already exists")
		}
		return badName(s)
	}, ok: func(s string) { a.rename([]pair{{e.path, filepath.Join(filepath.Dir(e.path), s)}}) }})
}
func (a *App) compressSel(s string) {
	p := a.pane()
	l := paths(p.targets())
	if len(l) == 0 || !isReal(p.loc) {
		return
	}
	if s == "" {
		s = filepath.Base(p.loc)
		if len(l) == 1 {
			s = filepath.Base(l[0])
		}
	}
	if f := arcFormat(s); f != "zip" && f != "gz" {
		s += ".zip"
	}
	if badName(s) != "" {
		a.warn(T("Invalid name"))
		return
	}
	dst := uniquePath(filepath.Join(p.loc, s))
	t := newTask("compress", T("Creating ")+filepath.Base(dst))
	a.run(t, T("Created: ")+filepath.Base(dst), func() *Record { return t.compress(l, dst) }, a.flashRec)
}
func (a *App) extractSel() {
	p := a.pane()
	if f, ok := strings.CutPrefix(p.loc, "arc:"); ok {
		f, _ = arcSplit("arc:" + f)
		a.extractTo(f)
		return
	}
	n := 0
	for _, e := range p.targets() {
		if !e.isDir && arcFormat(e.name) != "" {
			a.extractTo(e.path)
			n++
		}
	}
	if n == 0 {
		a.warn(T("Choose an archive first"))
	}
}
func (a *App) extractTo(f string) {
	t := newTask("extract", T("Extracting ")+filepath.Base(f))
	a.run(t, T("Extracted: ")+filepath.Base(f), func() *Record { return t.extractHere(f, filepath.Dir(f)) }, a.flashRec)
}
func (a *App) linkHere() {
	if len(a.clip) == 0 || !isReal(a.pane().loc) {
		a.warn(T("Copy the files to link first"))
		return
	}
	rec := &Record{label: T("links")}
	for _, c := range a.clip {
		d := uniquePath(filepath.Join(a.pane().loc, filepath.Base(c)))
		if err := os.Symlink(c, d); err != nil {
			a.warn(T("Link not created: ") + why(err))
			break
		}
		rec.created = append(rec.created, d)
	}
	if !rec.empty() {
		a.pushRec(rec)
		a.flashRec(rec)
		a.reload()
		a.say(T("Created ")+plural(len(rec.created), T("link"), T("links")), T("Undo"), a.doUndo)
	}
}
func (a *App) compare() {
	o := a.other()
	if o == nil {
		a.warn(T("First put two folders side by side with /split"))
		return
	}
	a.compared = map[string]Color{}
	p := a.pane()
	n := 0
	side := func(x, y *Pane) {
		m := map[string]*Entry{}
		for _, e := range y.items {
			m[e.name] = e
		}
		for _, e := range x.items {
			q := m[e.name]
			switch {
			case q == nil:
				a.compared[e.path] = a.th.green
				n++
			case !e.isDir && (q.size != e.size || e.mtime.Unix() > q.mtime.Unix()):
				a.compared[e.path] = a.th.yellow
				n++
			}
		}
	}
	side(p, o)
	side(o, p)
	if n == 0 {
		a.say(T("The two folders match"), "", nil)
	} else {
		a.say(T("Green: only on one side. Yellow: different or newer"), T("Clear the colours"), func() { a.compared = nil })
	}
}

func (a *App) copyText(s string) {
	a.win.setClip(s)
	a.say(T("Path copied"), "", nil)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (a *App) runShell(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	p := a.pane()
	var q []string
	for _, x := range paths(p.targets()) {
		q = append(q, shQuote(x))
	}
	line := strings.ReplaceAll(s, "{}", strings.Join(q, " "))
	dir := home
	if isReal(p.loc) {
		dir = p.loc
	}
	t := newTask("run", "$ "+s)
	a.tasks = append(a.tasks, t)
	go func() {
		c := exec.CommandContext(t.ctx, "sh", "-c", line)
		c.Dir = dir
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no controlling terminal
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
		c.WaitDelay = time.Second
		r, w, err := os.Pipe()
		if err != nil {
			return
		}
		c.Stdout, c.Stderr = w, w
		err = c.Start()
		w.Close()
		var out []byte
		if err == nil {
			out, _ = io.ReadAll(io.LimitReader(r, 1<<20))
			go func() { io.Copy(io.Discard, r); r.Close() }()
			err = c.Wait()
		} else {
			r.Close()
		}
		a.post(func() {
			t.finished, t.end = true, time.Now()
			t.fail(s, err)
			a.reload()
			txt := strings.TrimRight(stripANSI(string(out)), "\n")
			if txt == "" {
				if err != nil {
					a.warn(T("Command failed: ") + err.Error())
				} else {
					a.say(T("Done: ")+fit(s, 40), "", nil)
				}
				return
			}
			pg := &Page{title: "$ " + s}
			for _, l := range strings.Split(txt, "\n") {
				pg.lines = append(pg.lines, [2]string{"", strings.ReplaceAll(l, "\t", "    ")})
			}
			if err != nil {
				pg.lines = append(pg.lines, [2]string{T("Exited with an error: ") + err.Error(), ""})
			}
			a.push(pg)
		})
	}()
}
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (a *App) selectAll() {
	p := a.pane()
	if len(p.sel) == len(p.items) {
		p.sel = map[string]bool{}
		return
	}
	for _, e := range p.items {
		p.sel[e.path] = true
	}
}
func (a *App) invertSel() {
	p := a.pane()
	for _, e := range p.items {
		if p.sel[e.path] {
			delete(p.sel, e.path)
		} else {
			p.sel[e.path] = true
		}
	}
}

// ---- search and path

func (a *App) startSearch() {
	a.input = newField("search", a.pane().query)
	a.input.all, a.input.keep = len(a.input.s) > 0, len(a.input.s)
}
func (a *App) endSearch() {
	p := a.pane()
	a.input = nil
	if strings.HasPrefix(p.loc, "search:") {
		a.goTo(p, parentLoc(p.loc), "jump")
		return
	}
	p.query = ""
	a.refilter(p)
}
func (a *App) searchDeep(q string) {
	p := a.pane()
	root := p.loc
	if strings.HasPrefix(root, "search:") {
		root = parentLoc(root)
	}
	if !isReal(root) {
		a.warn(T("You can only filter in here"))
		return
	}
	a.input = nil
	p.query = ""
	a.goTo(p, "search:"+root+"\x00"+q, "jump")
}
func (a *App) editPath() {
	l := a.pane().loc
	if !isReal(l) {
		l = home
	}
	a.input = newField("path", tilde(l))
	a.input.all, a.input.keep = true, len(a.input.s)
}

// ---- menus

func (a *App) newMenu(ev Event) {
	a.push(&Menu{x: ev.x, y: ev.y + 1, items: []Item{
		{label: T("New folder"), key: "Ctrl+N", fn: func() { a.newItem("", true) }},
		{label: T("New file"), fn: func() { a.newItem("", false) }},
	}})
}
func (a *App) sortMenu(x, y int) {
	m := &Menu{x: x, y: y, title: T("Sort by")}
	for i, s := range []string{"name", "size", "date", "type"} {
		m.items = append(m.items, Item{label: sortName(s), mark: a.cfg.Sort == s, fn: func() { a.setSort(s) }})
		if a.cfg.Sort == s {
			m.sel = i
		}
	}
	m.items = append(m.items, Item{sep: true}, Item{label: T("Reversed"), mark: a.cfg.Desc, fn: func() { a.cfg.Desc = !a.cfg.Desc; a.eachPane(a.refilter) }})
	a.push(m)
}
func (a *App) themeMenu() {
	old := a.th
	m := &Menu{x: -1, title: T("Theme")}
	var l []*Theme
	if t := systemTheme(); t != nil {
		l = append(l, t)
	}
	l = append(l, themes...)
	l = append(l, nil)
	l = append(l, extras...)
	for i, t := range l {
		if t == nil {
			m.items = append(m.items, Item{sep: true})
			continue
		}
		m.items = append(m.items, Item{label: T(t.name), col: t.fold, mark: t.id == a.cfg.Theme, fn: func() { a.cfg.Theme = t.id; a.applyTheme(); a.save() }})
		if t.id == a.cfg.Theme {
			m.sel = i
		}
	}
	m.hover = func(i int) {
		if l[i] != nil {
			a.th = l[i].accented(a.cfg.Accent)
		}
	}
	m.cancel = func() { a.th = old }
	a.push(m)
}
func (a *App) tagMenu(x, y int) {
	l := a.pane().targets()
	if len(l) == 0 {
		return
	}
	m := &Menu{x: x, y: y, title: T("Tags")}
	for _, t := range tagNames {
		m.items = append(m.items, Item{label: T(t), col: a.th.tag(t), mark: contains(l[0].tags, t), fn: func() { a.toggleTag(l, t) }})
	}
	a.push(m)
}
func (a *App) contextMenu(p *Pane, x, y int) {
	l := p.targets()
	if len(l) == 0 {
		a.voidMenu(p, x, y)
		return
	}
	e := l[0]
	m := &Menu{x: x, y: y}
	add := func(l, k string, fn func()) { m.items = append(m.items, Item{label: l, key: k, fn: fn}) }
	sep := func() { m.items = append(m.items, Item{sep: true}) }
	add(T("Flip and see the details"), "Tab", func() { a.showCard(p, e, true) })
	add(T("Preview"), T("Space"), func() { a.showCard(p, e, false) })
	if e.trash != nil {
		sep()
		add(T("Restore"), "", func() { a.doRestore(l) })
		m.items = append(m.items, Item{label: T("Delete forever"), danger: true, fn: func() { a.doDelete(l) }})
		a.push(m)
		return
	}
	add(T("Open"), T("Enter"), func() { a.openEntry(p, e) })
	if e.isDir {
		add(T("Open in a new tab"), "", func() { a.addTab(e.path) })
	} else if !e.arc {
		add(T("Open with…"), "", func() { a.openWith(e) })
	}
	if !isReal(p.loc) && !e.arc {
		add(T("Show in its folder"), "", func() { a.reveal(p, e.path) })
	}
	sep()
	add(T("Copy"), "Ctrl+C", func() { a.doCopy(false) })
	if !e.arc {
		add(T("Cut"), "Ctrl+X", func() { a.doCopy(true) })
		if len(a.clip) > 0 && isReal(p.loc) {
			add(T("Paste here"), "Ctrl+V", a.doPaste)
		}
		add(T("Rename…"), "F2", a.askRename)
		if isReal(p.loc) {
			add(T("Duplicate"), "", func() { a.transfer(paths(l), p.loc, false) })
		}
		if o := a.other(); o != nil && isReal(o.loc) {
			add(T("Copy to the other pane"), "F5", func() { a.transfer(paths(l), o.loc, false) })
			add(T("Move to the other pane"), "F6", func() { a.transfer(paths(l), o.loc, true) })
		}
		sep()
		if !e.isDir && arcFormat(e.name) != "" {
			add(T("Extract here"), "", a.extractSel)
		}
		if isReal(p.loc) {
			add(T("Compress to zip"), "", func() { a.compressSel("") })
		}
		add(T("Tags…"), "", func() { a.tagMenu(x, y) })
		if e.isDir {
			add(a.bookLabel(e.path), "", func() { a.toggleBookmark(e.path) })
		}
		add(T("Change the icon…"), "", func() { a.push(newIconBox(l)) })
		add(T("Copy the path"), "", func() { a.copyText(strings.Join(paths(l), "\n")) })
		sep()
		m.items = append(m.items, Item{label: T("Move to trash"), key: T("Del"), danger: true, fn: func() { a.doTrash(paths(l)) }})
	}
	a.push(m)
}
func (a *App) voidMenu(p *Pane, x, y int) {
	m := &Menu{x: x, y: y}
	add := func(l, k string, fn func()) { m.items = append(m.items, Item{label: l, key: k, fn: fn}) }
	if p.loc == lTrash {
		add(T("Empty trash"), "", a.emptyTrash)
	} else {
		if isReal(p.loc) {
			add(T("New folder"), "Ctrl+N", func() { a.newItem("", true) })
			add(T("New file"), "", func() { a.newItem("", false) })
			if len(a.clip) > 0 {
				add(T("Paste"), "Ctrl+V", a.doPaste)
			}
			m.items = append(m.items, Item{sep: true})
			add(T("Open a terminal here"), "F4", a.shell)
			add(a.bookLabel(p.loc), "Ctrl+D", func() { a.toggleBookmark(p.loc) })
		}
		add(T("Select all"), "Ctrl+A", a.selectAll)
	}
	add(T("Sort by…"), "", func() { a.sortMenu(x, y) })
	m.items = append(m.items, Item{label: T("Hidden files"), mark: a.cfg.Hidden, fn: a.toggleHidden}, Item{sep: true}, Item{label: T("Settings"), key: "Ctrl+,", fn: func() { a.push(&Settings{}) }})
	a.push(m)
}
func (a *App) sideMenu(s Side, ev Event) {
	m := &Menu{x: ev.x, y: ev.y}
	if s.loc != "" {
		m.items = append(m.items, Item{label: T("Open"), fn: func() { a.openSide(s) }}, Item{label: T("Open in a new tab"), fn: func() { a.addTab(s.loc) }})
	}
	if s.loc == lAddBook {
		a.toggleBookmark(a.bookTarget())
		return
	}
	if isReal(s.loc) && s.dev == "" {
		m.items = append(m.items, Item{label: T("Change the icon…"), fn: func() {
			if e, err := newEntry(s.loc); err == nil {
				a.push(newIconBox([]*Entry{e}))
			}
		}})
	}
	if s.bm {
		up := func(d int) func() {
			return func() {
				l := a.cfg.Bookmarks
				for i, b := range l {
					if j := i + d; b == s.loc && j >= 0 && j < len(l) {
						l[i], l[j] = l[j], l[i]
						break
					}
				}
				a.refreshSide()
			}
		}
		m.items = append(m.items, Item{label: T("Move up"), fn: up(-1)}, Item{label: T("Move down"), fn: up(1)})
		m.items = append(m.items, Item{label: T("Remove from bookmarks"), fn: func() { a.toggleBookmark(s.loc) }})
	}
	if s.loc == lTrash {
		m.items = append(m.items, Item{label: T("Empty trash"), danger: true, fn: a.emptyTrash})
	}
	if s.dev != "" && s.rem {
		if s.loc != "" {
			m.items = append(m.items, Item{label: T("Eject"), fn: func() { a.mount(s.dev, false) }})
		} else {
			m.items = append(m.items, Item{label: T("Mount"), fn: func() { a.mount(s.dev, true) }})
		}
	}
	a.push(m)
}

// desktopArgv splits the Exec line without a shell: a file name cannot inject commands.
func desktopArgv(line, file string) (out []string) {
	var cur strings.Builder
	q, has, put := false, false, false
	for i := 0; i <= len(line); i++ {
		if i == len(line) || line[i] == ' ' && !q {
			if s := cur.String(); has {
				switch s {
				case "%f", "%F", "%u", "%U":
					out, put = append(out, file), true
				case "%i", "%c", "%k":
				default:
					out = append(out, strings.ReplaceAll(s, "%%", "%"))
				}
			}
			cur.Reset()
			has = false
			continue
		}
		has = true
		switch {
		case line[i] == '"':
			q = !q
		case line[i] == '\\' && q && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
		default:
			cur.WriteByte(line[i])
		}
	}
	if !put && len(out) > 0 {
		out = append(out, file)
	}
	return
}

func (a *App) help() {
	h := [][2]string{{T("Everywhere"), ""},
		{"/", T("Type a command")}, {T("Space"), T("Preview without opening")}, {"Tab", T("Flip the file: details on its back (with two panes: switch side)")},
		{T("Alt+Enter"), T("Flip the file, always")}, {T("Enter, double click"), T("Open")}, {"Backspace", T("Parent folder")},
		{"Alt+← Alt+→", T("Back and forward")}, {T("Arrows, Shift+arrows"), T("Move, extend the selection")}, {T("Ctrl+Space, Ins"), T("Select or deselect")},
		{"Ctrl+A C X V", T("All, copy, cut, paste")}, {"Ctrl+Z Ctrl+Y", T("Undo and redo, moves and trash included")},
		{"F2", T("Rename; with several files, all at once")}, {T("Del, Shift+Del"), T("Trash, delete forever")},
		{"Ctrl+F", T("Filter; Enter searches the subfolders")}, {"Ctrl+P", T("Jump to a visited folder")}, {"Ctrl+L", T("Type the path")},
		{"Ctrl+T Ctrl+W Alt+1…9", T("Tabs")}, {"Ctrl+N", T("New folder")}, {"Ctrl+R", T("Refresh")}, {T("+ and −, Ctrl+wheel"), T("Icon size")},
		{T("Shift+Tab"), T("Go to the sidebar")}, {"F3 F4 F9", T("Two panes, terminal, sidebar")}, {"Ctrl+D", T("Add or remove a bookmark")}, {"Ctrl+,", T("Settings")}, {"Ctrl+Q", T("Quit")}, {"", ""},
		{"Mouse", ""}, {T("Drag"), T("Move (Ctrl copies); pause on a folder to open it")}, {T("Drag on empty space"), T("Select an area")},
		{T("Right button"), "Menu"}, {T("Middle button"), T("Open in a new tab")}, {T("Side buttons"), T("Back and forward")}, {"", ""},
		{T("Advanced mode only"), ""}, {"h j k l, g g, G", T("Move like in vim")}, {"y d p u", T("Copy, cut, paste, undo")}, {"x", T("Move to trash")},
		{"r a", T("Rename, new folder")}, {"v V", T("Select, invert")}, {"f z", T("Filter, jump to a folder")}, {"1…6", T("Change view")},
		{"s m b", T("Sort, tag, bookmark")}, {". R", T("Hidden files, refresh")}, {"e o c", T("Edit, open with, copy path")}, {"t w", T("New tab, tasks")},
		{"!", T("Run a command ({} = selected files)")}, {"= ~ - [ ]", T("Compare, Home, parent, back, forward")}, {"F5 F6", T("Copy and move to the other pane")}, {"q", T("Quit")}, {"", ""},
		{T("In a search"), ""}, {"ext:pdf,odt", T("By extension")}, {T("type:image"), T("By kind")}, {T("size:>10M size:<1k"), T("By size")},
		{T("date:<7d date:>1y"), T("By age: h hours, d days, w weeks, m months, y years")}, {T("tag:Red"), T("By tag")}, {T("text:word"), T("Inside files (always last)")}, {"*.jpg", T("With wildcards")}, {"", ""}, {T("Commands"), ""}}
	for _, c := range commands {
		s := T(c.desc)
		if c.adv {
			s += T(" (advanced)")
		}
		h = append(h, [2]string{fit("/"+c.nm()+" "+T(c.arg), 30), s})
	}
	for i := range h {
		h[i][0] = keyText(h[i][0])
	}
	a.push(&Page{title: T("Help"), lines: h})
}

// ---- command line

type CmdLine struct {
	f     *Field
	sel   int
	off   int
	start time.Time
	last  string
	sugg  []Sugg
	hist  int
}

func (a *App) openCmd(s string) {
	a.input = nil
	a.cmd = &CmdLine{f: newField("cmd", s), start: a.now, hist: len(a.cfg.CmdHist), last: "\x00"}
	a.cmd.update(a)
}
func (c *CmdLine) split() (*Command, string, bool) {
	s := strings.TrimPrefix(c.f.str(), "/")
	n, arg, sp := strings.Cut(s, " ")
	n = strings.ToLower(n)
	for _, x := range commands {
		if isWord(x.name, n) || contains(strings.Fields(x.alias), n) {
			return x, strings.TrimSpace(arg), sp
		}
	}
	return nil, arg, sp
}
func (c *CmdLine) update(a *App) {
	s := c.f.str()
	if s == c.last {
		return
	}
	c.last, c.sel, c.off, c.sugg = s, 0, 0, nil
	if !strings.HasPrefix(s, "/") {
		return
	}
	cmd, arg, sp := c.split()
	if sp {
		if cmd != nil && cmd.comp != nil {
			for _, g := range cmd.comp(a, arg) {
				g.text = "/" + cmd.nm() + " " + g.text
				c.sugg = append(c.sugg, g)
			}
		}
		return
	}
	q := s[1:]
	type sc struct {
		c *Command
		n int
	}
	var l []sc
	for i, x := range commands {
		n := fuzzy(q, x.nm()) * 2
		if n == 0 {
			n = fuzzy(q, x.name)
		}
		for _, w := range strings.Fields(x.alias) {
			if strings.HasPrefix(w, strings.ToLower(q)) && q != "" {
				n = max(n, 1900)
			}
		}
		if isWord(x.name, q) {
			n = 5000
		}
		if n == 0 || x.adv && !a.cfg.Advanced && !isWord(x.name, q) {
			continue
		}
		if q == "" {
			n = 1000 - i
		}
		l = append(l, sc{x, n})
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].n > l[j].n })
	for _, x := range l {
		c.sugg = append(c.sugg, Sugg{text: "/" + x.c.nm(), label: "/" + x.c.nm() + " " + T(x.c.arg), desc: T(x.c.desc), needArg: x.c.arg != "" && !strings.HasPrefix(x.c.arg, "[")})
	}
}
func (c *CmdLine) draw(a *App) {
	b, t := a.buf, a.th
	k := easeOut(a.prog(c.start, a.ms(160)))
	vis := min(len(c.sugg), min(12, a.h-8))
	h := int(math.Round(float64(vis) * k))
	y := a.h - 2
	a.hots = append(a.hots, Hot{r: Rect{0, 0, a.w, a.h}, click: func(Event) { a.cmd = nil }})
	w := min(a.w, 110)
	if c.sel < c.off {
		c.off = c.sel
	}
	if c.sel >= c.off+vis {
		c.off = c.sel - vis + 1
	}
	r := Rect{0, y - h - 1, w, h + 1}
	b.fill(r, t.panel)
	for x := 0; x < w; x++ {
		b.set(x, r.y, '▔', t.line, t.panel)
	}
	a.hots = append(a.hots, Hot{r: r, click: func(Event) {}, wheel: func(d int) { c.sel = max(0, min(len(c.sugg)-1, c.sel+d)) }})
	for j := 0; j < h; j++ {
		i := c.off + j
		if i >= len(c.sugg) {
			break
		}
		s := c.sugg[i]
		rr := Rect{0, r.y + 1 + j, w, 1}
		if a.over(rr) && a.now.Sub(a.moveAt) < 100*time.Millisecond {
			c.sel = i
		}
		bg := t.panel
		if i == c.sel {
			bg = t.hover
			b.fill(rr, bg)
			b.set(0, rr.y, '▌', t.accent, bg)
		}
		lw := 34
		if s.desc == "" || s.desc == T("visited before") {
			lw = w - 20
		}
		n, arg, _ := strings.Cut(s.label, " ")
		if !strings.HasPrefix(s.label, "/") || strings.HasPrefix(s.text, s.label) == false && s.desc == "" {
			n, arg = s.label, ""
		}
		if c.last != "" && strings.Contains(c.last, " ") {
			n, arg = s.label, ""
		}
		x := b.text(2, rr.y, fitLeft(n, lw), t.accent, 0, 0)
		b.text(x+1, rr.y, fit(arg, max(0, lw-x)), t.dim, 0, Italic)
		b.text(lw+3, rr.y, fit(s.desc, w-lw-4), t.fg, 0, 0)
		a.hot(rr, "", func(Event) { c.sel = i; c.accept(a) })
	}
	b.fill(Rect{0, y, a.w, 1}, t.hover)
	p := "›"
	if strings.HasPrefix(c.f.str(), "!") {
		p = "$"
	}
	b.text(1, y, p, t.accent, 0, Bold)
	c.f.draw(a, Rect{3, y, a.w - 4, 1}, t.fg, t.hover)
}
func (c *CmdLine) accept(a *App) {
	if c.sel < len(c.sugg) {
		s := c.sugg[c.sel]
		if s.needArg && !strings.Contains(c.f.str(), " ") {
			c.f.set(s.text + " ")
			c.update(a)
			return
		}
		if _, arg, sp := c.split(); !sp || arg == "" || c.sel > 0 || !filepath.IsAbs(untilde(arg)) {
			c.f.set(s.text)
		}
	}
	c.run(a)
}
func (c *CmdLine) run(a *App) {
	s := strings.TrimSpace(c.f.str())
	a.cmd = nil
	if s == "" || s == "/" || s == "!" {
		return
	}
	h := a.cfg.CmdHist
	if len(h) == 0 || h[len(h)-1] != s {
		a.cfg.CmdHist = append(h, s)
		if len(a.cfg.CmdHist) > 100 {
			a.cfg.CmdHist = a.cfg.CmdHist[1:]
		}
	}
	if strings.HasPrefix(s, "!") {
		a.runShell(s[1:])
		return
	}
	cmd, arg, _ := c.split()
	if cmd == nil {
		a.warn(T("Unknown command: ") + s + T(". Type / for the list"))
		return
	}
	cmd.run(a, arg)
}
func (c *CmdLine) key(a *App, ev Event) {
	switch ev.key {
	case "esc", "ctrl+c":
		a.cmd = nil
		return
	case "enter":
		c.accept(a)
		return
	case "tab":
		if c.sel < len(c.sugg) {
			s := c.sugg[c.sel]
			t := s.text
			if s.needArg {
				t += " "
			}
			if strings.Contains(c.f.str(), " ") && isDir(untilde(t[strings.Index(t, " ")+1:])) {
				t += "/"
			}
			c.f.set(t)
		}
	case "down", "ctrl+n":
		if len(c.sugg) > 0 {
			c.sel = (c.sel + 1) % len(c.sugg)
		}
		return
	case "up", "ctrl+p":
		if c.sel > 0 && c.hist == len(a.cfg.CmdHist) {
			c.sel--
			return
		}
		if c.hist > 0 { // at the top: goes through past commands
			c.hist--
			c.f.set(a.cfg.CmdHist[c.hist])
		}
	default:
		if ev.key == "backspace" && len(c.f.s) <= 1 {
			a.cmd = nil
			return
		}
		c.f.key(ev)
		c.hist = len(a.cfg.CmdHist)
	}
	c.update(a)
}

func about() string { return fmt.Sprintf("verso %s", version) }
