package main

import (
	"encoding/base64"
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
	name, alias, arg, desc string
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
				if fuzzy(q, w) > 0 {
					out = append(out, Sugg{text: w, label: w})
				}
			}
			return
		}
	}
	// modalità e aspetto
	c("base", "basic semplice", "", "Passa alla modalità base", false, func(a *App, _ string) { a.setMode(false) })
	c("avanzata", "advanced", "", "Passa alla modalità avanzata", false, func(a *App, _ string) { a.setMode(true) })
	for i, d := range []string{"Vista a icone, con miniature", "Vista compatta su più colonne", "Vista a elenco, con cartelle espandibili", "Vista a colonne affiancate", "Vista galleria, con anteprima grande", "Mappa dello spazio occupato"} {
		c(viewNames[i], []string{"icons", "compact", "list", "columns miller", "gallery", "treemap spazio disco"}[i], "", d, i == 5, func(a *App, _ string) { a.setView(a.pane(), View(i)) })
	}
	c("tema", "theme colori", "[nome]", "Cambia i colori, con anteprima dal vivo", false, func(a *App, s string) {
		if s == "" {
			a.themeMenu()
			return
		}
		for _, t := range themes {
			if t.id == s {
				a.th, a.cfg.Theme = t, s
				return
			}
		}
		a.warn("Tema sconosciuto: " + s)
	}, func(_ *App, q string) (out []Sugg) {
		for _, t := range themes {
			if fuzzy(q, t.id) > 0 {
				out = append(out, Sugg{text: t.id, label: t.id, desc: t.name})
			}
		}
		return
	})
	c("animazioni", "animations velocita", "spente|veloci|normali|lente", "Regola le animazioni", false, func(a *App, s string) {
		for i, n := range []string{"spente", "veloci", "normali", "lente"} {
			if n == s {
				a.cfg.Anim = i
				a.say("Animazioni "+n, "", nil)
				return
			}
		}
		a.warn("Scegli fra: spente, veloci, normali, lente")
	}, words("spente", "veloci", "normali", "lente"))
	c("zoom", "", "+|-|1-4", "Dimensione delle icone", false, func(a *App, s string) {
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
	c("trasparente", "transparent", "", "Usa lo sfondo del terminale", false, func(a *App, _ string) {
		if a.term.win != nil {
			a.warn("Vale solo nel terminale, con verso-tui")
			return
		}
		a.cfg.Transparent = !a.cfg.Transparent
		a.paint.prev = nil
	})
	c("carattere", "textsize font", "+|-|0", "Dimensione del testo (finestra)", false, func(a *App, s string) {
		a.textSize(map[string]int{"+": 1, "": 1, "-": -1}[s])
	}, words("+", "-", "0"))
	c("artcraft", "craft pdfcraft photocraft", "", "Apri i file con le app ArtCraft, se installate (sì/no)", false, func(a *App, _ string) {
		if a.cfg.NoCraft = !a.cfg.NoCraft; a.cfg.NoCraft {
			a.say("ArtCraft: no, si usano i programmi predefiniti", "", nil)
		} else {
			a.say("ArtCraft: sì, quando l'app è installata", "", nil)
		}
	})
	c("barra", "sidebar", "", "Mostra o nascondi la barra laterale", false, func(a *App, _ string) { a.cfg.NoSide = !a.cfg.NoSide })
	c("pannello", "infopanel", "", "Mostra o nascondi il pannello dei dettagli", true, func(a *App, _ string) { a.cfg.Info = !a.cfg.Info })
	c("ordina", "sort", "nome|dimensione|data|tipo", "Cambia l'ordine (ripeti per invertire)", false, func(a *App, s string) {
		if contains([]string{"nome", "dimensione", "data", "tipo"}, s) {
			a.setSort(s)
		} else {
			a.sortMenu(-1, 0)
		}
	}, words("nome", "dimensione", "data", "tipo"))
	c("nascosti", "hidden", "", "Mostra o nascondi i file nascosti", false, func(a *App, _ string) { a.toggleHidden() })
	// guardare
	c("gira", "info dettagli flip proprieta retro", "", "Gira il file e mostra i dettagli sul retro", false, func(a *App, _ string) { a.showCard(a.pane(), a.pane().current(), true) })
	c("anteprima", "preview quicklook guarda", "", "Guarda il file senza aprirlo", false, func(a *App, _ string) { a.showCard(a.pane(), a.pane().current(), false) })
	// muoversi
	c("vai", "cd go jump z", "cartella", "Vai a una cartella; bastano poche lettere di quelle già visitate", false, func(a *App, s string) { a.jump(s) }, dirSugg)
	c("home", "", "", "Vai alla tua Home", false, func(a *App, _ string) { a.goTo(a.pane(), home, "jump") })
	c("su", "up", "", "Cartella superiore", false, func(a *App, _ string) { a.up(a.pane()) })
	c("indietro", "back", "", "Torna indietro", false, func(a *App, _ string) { a.back(a.pane(), -1) })
	c("avanti", "forward", "", "Vai avanti", false, func(a *App, _ string) { a.back(a.pane(), 1) })
	c("recenti", "recent", "", "File aperti di recente", false, func(a *App, _ string) { a.goTo(a.pane(), lRecent, "jump") })
	c("cestino", "trash", "", "Apri il cestino", false, func(a *App, _ string) { a.goTo(a.pane(), lTrash, "jump") })
	c("preferito", "bookmark", "", "Aggiungi o togli questa cartella dai preferiti", false, func(a *App, _ string) { a.toggleBookmark(a.bookTarget()) })
	c("scheda", "tab", "[cartella]", "Apri una nuova scheda", false, func(a *App, s string) {
		if s == "" {
			s = a.tabLoc()
		}
		a.addTab(untilde(s))
	}, dirSugg)
	c("chiudi", "close", "", "Chiudi la scheda", false, func(a *App, _ string) { a.closeTab(a.tab) })
	c("dividi", "split", "", "Affianca due cartelle", true, func(a *App, _ string) { a.toggleSplit() })
	// cercare
	c("cerca", "find search", "testo ext:pdf dim:>10M data:<7g tipo:immagine", "Cerca nelle sottocartelle", false, func(a *App, s string) {
		if s == "" {
			a.startSearch()
		} else {
			a.searchDeep(s)
		}
	})
	c("testo", "grep contenuto", "parole", "Cerca dentro i file", false, func(a *App, s string) {
		if s != "" {
			a.searchDeep("testo:" + s)
		}
	})
	c("filtra", "filter", "testo", "Mostra solo i file che corrispondono", false, func(a *App, s string) { a.pane().query = s; a.refilter(a.pane()) })
	c("doppioni", "duplicati duplicates", "", "Trova i file identici in questa cartella", true, func(a *App, _ string) {
		if isReal(a.pane().loc) {
			a.goTo(a.pane(), "doppi:"+a.pane().loc, "jump")
		} else {
			a.warn("Apri prima la cartella in cui cercare i doppioni")
		}
	})
	// file
	c("nuova-cartella", "mkdir", "nome", "Crea una cartella (anche a/b/c)", false, func(a *App, s string) { a.newItem(s, true) })
	c("nuovo-file", "touch", "nome", "Crea un file vuoto", false, func(a *App, s string) { a.newItem(s, false) })
	c("rinomina", "rename bulk", "", "Rinomina; con più file selezionati, tutti insieme", false, func(a *App, _ string) { a.askRename() })
	c("copia", "copy", "", "Copia negli appunti", false, func(a *App, _ string) { a.doCopy(false) })
	c("taglia", "cut", "", "Taglia, per spostare", false, func(a *App, _ string) { a.doCopy(true) })
	c("incolla", "paste", "", "Incolla qui", false, func(a *App, _ string) { a.doPaste() })
	c("duplica", "duplicate", "", "Crea una copia qui accanto", false, func(a *App, _ string) { a.transfer(paths(a.pane().targets()), a.pane().loc, false) })
	c("copia-in", "copyto cp", "cartella", "Copia la selezione in una cartella", false, func(a *App, s string) { a.sendTo(s, false) }, dirSugg)
	c("sposta-in", "moveto mv", "cartella", "Sposta la selezione in una cartella", false, func(a *App, s string) { a.sendTo(s, true) }, dirSugg)
	c("cestina", "delete rm", "", "Sposta nel cestino", false, func(a *App, _ string) { a.doTrash(paths(a.pane().targets())) })
	c("elimina", "shred", "", "Elimina per sempre, senza cestino", false, func(a *App, _ string) { a.doDelete(a.pane().targets()) })
	c("ripristina", "restore", "", "Rimetti a posto i file scelti nel cestino", false, func(a *App, _ string) {
		if a.pane().loc == lTrash {
			a.doRestore(a.pane().targets())
		} else {
			a.goTo(a.pane(), lTrash, "jump")
		}
	})
	c("svuota-cestino", "emptytrash", "", "Elimina tutto ciò che è nel cestino", false, func(a *App, _ string) { a.emptyTrash() })
	c("annulla", "undo", "", "Annulla l'ultima operazione", false, func(a *App, _ string) { a.doUndo() })
	c("ripeti", "redo", "", "Ripeti ciò che hai annullato", false, func(a *App, _ string) { a.doRedo() })
	c("operazioni", "tasks jobs", "", "Copie e spostamenti in corso", false, func(a *App, _ string) { a.push(&Tasks{}) })
	c("comprimi", "zip compress", "[nome.zip | nome.tar.gz]", "Crea un archivio con la selezione", false, func(a *App, s string) { a.compressSel(s) })
	c("estrai", "extract unzip", "", "Estrai l'archivio qui", false, func(a *App, _ string) { a.extractSel() })
	c("etichetta", "tag", "colore", "Metti o togli un'etichetta colorata (le stesse di Dolphin)", false, func(a *App, s string) {
		for _, t := range tagNames {
			if strings.EqualFold(t, s) {
				a.toggleTag(a.pane().targets(), t)
				return
			}
		}
		a.tagMenu(-1, 0)
	}, words(tagNames...))
	c("nota", "comment", "testo", "Scrivi un appunto sul retro del file", false, func(a *App, s string) {
		if e := a.pane().current(); e != nil && !e.arc {
			if err := setX(e.path, xNote, s); err != nil {
				a.warn("Nota non salvata: " + why(err))
				return
			}
			a.showCard(a.pane(), e, true)
		}
	})
	c("permessi", "chmod", "755", "Cambia i permessi della selezione", true, func(a *App, s string) {
		o, err := strconv.ParseUint(s, 8, 12)
		if err != nil {
			a.warn("Scrivi i permessi in ottale, per esempio /permessi 644")
			return
		}
		for _, e := range a.pane().targets() {
			a.chmod(e, modeFromOctal(uint32(o)))
		}
		a.say("Permessi: "+s, "Annulla", a.doUndo)
	}, words("644", "755", "600", "700", "664", "775"))
	c("collega", "symlink ln", "", "Crea qui collegamenti ai file copiati", true, func(a *App, _ string) { a.linkHere() })
	c("dimensioni", "du size", "", "Calcola lo spazio occupato dalle cartelle", true, func(a *App, _ string) {
		p := a.pane()
		if p.view != VMap {
			a.setView(p, VList)
		}
		a.measure(p)
		if a.cfg.Sort != "dimensione" {
			a.setSort("dimensione")
		}
	})
	c("confronta", "diff compare", "", "Evidenzia le differenze fra i due riquadri", true, func(a *App, _ string) { a.compare() })
	c("percorso", "path pwd", "", "Copia il percorso negli appunti di sistema", false, func(a *App, _ string) {
		if l := paths(a.pane().targets()); len(l) > 0 {
			a.copyText(strings.Join(l, "\n"))
		}
	})
	// aprire ed eseguire
	c("apri", "open", "", "Apri con il programma predefinito", false, func(a *App, _ string) { a.openEntry(a.pane(), a.pane().current()) })
	c("apri-con", "openwith", "", "Scegli con quale programma aprire", false, func(a *App, _ string) { a.openWith() })
	c("modifica", "edit", "", "Apri nell'editor di testo", false, func(a *App, _ string) {
		if e := a.pane().current(); e != nil && !e.isDir && !e.arc {
			a.edit(e.path)
		}
	})
	c("terminale", "shell", "", "Apri una shell in questa cartella", false, func(a *App, _ string) { a.shell() })
	c("esegui", "! run", "comando", "Esegui un comando qui ({} = file scelti)", true, func(a *App, s string) { a.runShell(s) })
	// selezionare
	c("tutto", "selectall", "", "Seleziona tutto", false, func(a *App, _ string) { a.selectAll() })
	c("inverti", "invert", "", "Inverti la selezione", false, func(a *App, _ string) { a.invertSel() })
	c("seleziona", "select glob", "*.jpg", "Seleziona con un modello", false, func(a *App, s string) {
		q := parseQuery(s)
		p := a.pane()
		for _, e := range p.items {
			if q.score(e) > 0 {
				p.sel[e.path] = true
			}
		}
		a.say(plural(len(p.sel), "selezionato", "selezionati"), "", nil)
	})
	c("aggiorna", "refresh reload", "", "Rileggi la cartella", false, func(a *App, _ string) { a.sizes = map[string]int64{}; a.reload() })
	c("aiuto", "help ?", "", "Tasti e comandi", false, func(a *App, _ string) { a.help() })
	c("esci", "quit exit q", "", "Chiudi verso", false, func(a *App, _ string) { a.tryQuit() })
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
				add(x.p, "già visitata")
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

// ---- azioni usate dai comandi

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
		a.openCmd("/vai ")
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
		a.warn("Nessuna cartella corrisponde a " + s)
	}
}
func (a *App) sendTo(s string, move bool) {
	if d := a.resolveDir(s); d != "" {
		a.transfer(paths(a.pane().targets()), d, move)
	} else {
		a.warn("Indica una cartella esistente")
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
	a.say(map[bool]string{true: "File nascosti visibili", false: "File nascosti non più visibili"}[a.cfg.Hidden], "", nil)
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
	t, d := "Nuovo file", "Senza titolo.txt"
	if dir {
		t, d = "Nuova cartella", "Nuova cartella"
	}
	p := a.pane()
	if !isReal(p.loc) {
		a.warn("Qui dentro non si può creare nulla")
		return
	}
	f := newField("new", filepath.Base(uniquePath(filepath.Join(p.loc, d))))
	f.all = true
	f.keep = len(f.s)
	if !dir {
		f.keep = len(f.s) - 4
	}
	a.push(&Prompt{title: t, f: f, btn: "Crea", ok: func(s string) { a.create(s, dir) }, hint: func(s string) string {
		if exists(filepath.Join(p.loc, s)) && s != "" {
			return "Esiste già"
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
		a.push(&Batch{l: l, f: [3]*Field{newField("a", ""), newField("b", ""), newField("c", "{nome}")}, sel: 2})
		return
	}
	e := l[0]
	f := newField("rename", e.name)
	stem, _ := splitExt(e.name)
	if e.isDir {
		stem = e.name
	}
	f.all, f.keep = true, len([]rune(stem))
	a.push(&Prompt{title: "Rinomina", f: f, btn: "Rinomina", hint: func(s string) string {
		if s != e.name && s != "" && exists(filepath.Join(filepath.Dir(e.path), s)) {
			return "Esiste già"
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
		a.warn("Nome non valido")
		return
	}
	dst := uniquePath(filepath.Join(p.loc, s))
	t := newTask("comprimi", "Creo "+filepath.Base(dst))
	a.run(t, "Creato: "+filepath.Base(dst), func() *Record { return t.compress(l, dst) }, a.flashRec)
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
		a.warn("Scegli prima un archivio")
	}
}
func (a *App) extractTo(f string) {
	t := newTask("estrai", "Estraggo "+filepath.Base(f))
	a.run(t, "Estratto: "+filepath.Base(f), func() *Record { return t.extractHere(f, filepath.Dir(f)) }, a.flashRec)
}
func (a *App) linkHere() {
	if len(a.clip) == 0 || !isReal(a.pane().loc) {
		a.warn("Prima copia i file da collegare")
		return
	}
	rec := &Record{label: "collegamenti"}
	for _, c := range a.clip {
		d := uniquePath(filepath.Join(a.pane().loc, filepath.Base(c)))
		if err := os.Symlink(c, d); err != nil {
			a.warn("Collegamento non creato: " + why(err))
			break
		}
		rec.created = append(rec.created, d)
	}
	if !rec.empty() {
		a.pushRec(rec)
		a.flashRec(rec)
		a.reload()
		a.say("Creati "+plural(len(rec.created), "collegamento", "collegamenti"), "Annulla", a.doUndo)
	}
}
func (a *App) compare() {
	o := a.other()
	if o == nil {
		a.warn("Prima affianca due cartelle con /dividi")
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
		a.say("Le due cartelle coincidono", "", nil)
	} else {
		a.say("Verde: solo da un lato. Giallo: diverso o più recente", "Togli i colori", func() { a.compared = nil })
	}
}

func (a *App) copyText(s string) {
	if a.term.win != nil {
		a.term.win.setClip(s)
		a.say("Percorso negli appunti", "", nil)
		return
	}
	// OSC 52 funziona anche via SSH; se c'è un desktop uso anche gli strumenti di sistema
	os.Stdout.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07")
	for _, c := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "-ib"}} {
		if c[0] == "wl-copy" && os.Getenv("WAYLAND_DISPLAY") == "" || c[0] != "wl-copy" && os.Getenv("DISPLAY") == "" {
			continue
		}
		if _, err := exec.LookPath(c[0]); err == nil {
			x := exec.Command(c[0], c[1:]...)
			x.Stdin = strings.NewReader(s)
			go x.Run()
			break
		}
	}
	a.say("Percorso negli appunti", "", nil)
}

func (a *App) shell() {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	a.foreground([]string{sh}, "Scrivi exit per tornare a verso.")
	a.reload()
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
	t := newTask("esegui", "$ "+s)
	a.tasks = append(a.tasks, t)
	go func() {
		c := exec.CommandContext(t.ctx, "sh", "-c", line)
		c.Dir = dir
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // niente accesso al nostro terminale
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
					a.warn("Comando non riuscito: " + err.Error())
				} else {
					a.say("Fatto: "+fit(s, 40), "", nil)
				}
				return
			}
			pg := &Page{title: "$ " + s}
			for _, l := range strings.Split(txt, "\n") {
				pg.lines = append(pg.lines, [2]string{"", strings.ReplaceAll(l, "\t", "    ")})
			}
			if err != nil {
				pg.lines = append(pg.lines, [2]string{"Uscita con errore: " + err.Error(), ""})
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

// ---- ricerca e percorso

func (a *App) startSearch() {
	a.input = newField("search", a.pane().query)
	a.input.all, a.input.keep = len(a.input.s) > 0, len(a.input.s)
}
func (a *App) endSearch() {
	p := a.pane()
	a.input = nil
	if strings.HasPrefix(p.loc, "cerca:") {
		a.goTo(p, parentLoc(p.loc), "jump")
		return
	}
	p.query = ""
	a.refilter(p)
}
func (a *App) searchDeep(q string) {
	p := a.pane()
	root := p.loc
	if strings.HasPrefix(root, "cerca:") {
		root = parentLoc(root)
	}
	if !isReal(root) {
		a.warn("Qui si può solo filtrare")
		return
	}
	a.input = nil
	p.query = ""
	a.goTo(p, "cerca:"+root+"\x00"+q, "jump")
}
func (a *App) editPath() {
	l := a.pane().loc
	if !isReal(l) {
		l = home
	}
	a.input = newField("path", tilde(l))
	a.input.all, a.input.keep = true, len(a.input.s)
}

// ---- menu

func (a *App) newMenu(ev Event) {
	a.push(&Menu{x: ev.x, y: ev.y + 1, items: []Item{
		{label: "Nuova cartella", key: "Ctrl+N", fn: func() { a.newItem("", true) }},
		{label: "Nuovo file", fn: func() { a.newItem("", false) }},
	}})
}
func (a *App) sortMenu(x, y int) {
	m := &Menu{x: x, y: y, title: "Ordina per"}
	for i, s := range []string{"nome", "dimensione", "data", "tipo"} {
		m.items = append(m.items, Item{label: strings.ToUpper(s[:1]) + s[1:], mark: a.cfg.Sort == s, fn: func() { a.setSort(s) }})
		if a.cfg.Sort == s {
			m.sel = i
		}
	}
	m.items = append(m.items, Item{sep: true}, Item{label: "Al contrario", mark: a.cfg.Desc, fn: func() { a.cfg.Desc = !a.cfg.Desc; a.eachPane(a.refilter) }})
	a.push(m)
}
func (a *App) themeMenu() {
	old := a.th
	m := &Menu{x: -1, title: "Tema"}
	for i, t := range themes {
		m.items = append(m.items, Item{label: t.name, col: t.fold, mark: t == old, fn: func() { a.th, a.cfg.Theme = t, t.id; a.save() }})
		if t == old {
			m.sel = i
		}
	}
	m.hover = func(i int) { a.th = themes[i] }
	m.cancel = func() { a.th = old }
	a.push(m)
}
func (a *App) tagMenu(x, y int) {
	l := a.pane().targets()
	if len(l) == 0 {
		return
	}
	m := &Menu{x: x, y: y, title: "Etichette"}
	for _, t := range tagNames {
		m.items = append(m.items, Item{label: t, col: a.th.tag(t), mark: contains(l[0].tags, t), fn: func() { a.toggleTag(l, t) }})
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
	add("Gira e guarda i dettagli", "Tab", func() { a.showCard(p, e, true) })
	add("Anteprima", "Spazio", func() { a.showCard(p, e, false) })
	if e.trash != nil {
		sep()
		add("Ripristina", "", func() { a.doRestore(l) })
		m.items = append(m.items, Item{label: "Elimina per sempre", danger: true, fn: func() { a.doDelete(l) }})
		a.push(m)
		return
	}
	add("Apri", "Invio", func() { a.openEntry(p, e) })
	if e.isDir {
		add("Apri in una nuova scheda", "", func() { a.addTab(e.path) })
	} else if !e.arc {
		add("Apri con…", "", a.openWith)
	}
	if !isReal(p.loc) && !e.arc {
		add("Mostra nella sua cartella", "", func() { a.reveal(p, e.path) })
	}
	sep()
	add("Copia", "Ctrl+C", func() { a.doCopy(false) })
	if !e.arc {
		add("Taglia", "Ctrl+X", func() { a.doCopy(true) })
		if len(a.clip) > 0 && isReal(p.loc) {
			add("Incolla qui", "Ctrl+V", a.doPaste)
		}
		add("Rinomina…", "F2", a.askRename)
		if isReal(p.loc) {
			add("Duplica", "", func() { a.transfer(paths(l), p.loc, false) })
		}
		if o := a.other(); o != nil && isReal(o.loc) {
			add("Copia nell'altro riquadro", "F5", func() { a.transfer(paths(l), o.loc, false) })
			add("Sposta nell'altro riquadro", "F6", func() { a.transfer(paths(l), o.loc, true) })
		}
		sep()
		if !e.isDir && arcFormat(e.name) != "" {
			add("Estrai qui", "", a.extractSel)
		}
		if isReal(p.loc) {
			add("Comprimi in zip", "", func() { a.compressSel("") })
		}
		add("Etichette…", "", func() { a.tagMenu(x, y) })
		if e.isDir {
			add("Aggiungi ai preferiti", "", func() { a.toggleBookmark(e.path) })
		}
		add("Copia il percorso", "", func() { a.copyText(strings.Join(paths(l), "\n")) })
		sep()
		m.items = append(m.items, Item{label: "Sposta nel cestino", key: "Canc", danger: true, fn: func() { a.doTrash(paths(l)) }})
	}
	a.push(m)
}
func (a *App) voidMenu(p *Pane, x, y int) {
	m := &Menu{x: x, y: y}
	add := func(l, k string, fn func()) { m.items = append(m.items, Item{label: l, key: k, fn: fn}) }
	if p.loc == lTrash {
		add("Svuota cestino", "", a.emptyTrash)
	} else {
		if isReal(p.loc) {
			add("Nuova cartella", "Ctrl+N", func() { a.newItem("", true) })
			add("Nuovo file", "", func() { a.newItem("", false) })
			if len(a.clip) > 0 {
				add("Incolla", "Ctrl+V", a.doPaste)
			}
			m.items = append(m.items, Item{sep: true})
			add("Apri una shell qui", "F4", a.shell)
			add("Aggiungi ai preferiti", "", func() { a.toggleBookmark(p.loc) })
		}
		add("Seleziona tutto", "Ctrl+A", a.selectAll)
	}
	add("Ordina per…", "", func() { a.sortMenu(x, y) })
	m.items = append(m.items, Item{label: "File nascosti", mark: a.cfg.Hidden, fn: a.toggleHidden})
	a.push(m)
}
func (a *App) sideMenu(s Side, ev Event) {
	m := &Menu{x: ev.x, y: ev.y}
	if s.loc != "" {
		m.items = append(m.items, Item{label: "Apri", fn: func() { a.openSide(s) }}, Item{label: "Apri in una nuova scheda", fn: func() { a.addTab(s.loc) }})
	}
	if s.bm {
		m.items = append(m.items, Item{label: "Togli dai preferiti", fn: func() { a.toggleBookmark(s.loc) }})
	}
	if s.loc == lTrash {
		m.items = append(m.items, Item{label: "Svuota cestino", danger: true, fn: a.emptyTrash})
	}
	if s.dev != "" && s.rem {
		if s.loc != "" {
			m.items = append(m.items, Item{label: "Scollega", fn: func() { a.mount(s.dev, false) }})
		} else {
			m.items = append(m.items, Item{label: "Collega", fn: func() { a.mount(s.dev, true) }})
		}
	}
	a.push(m)
}

// openWith legge i programmi installati dai file .desktop
func (a *App) openWith() {
	e := a.pane().current()
	if e == nil || e.isDir || e.arc || e.trash != nil {
		return
	}
	mt := mimeOf(e)
	fam := strings.Split(mt, "/")[0] + "/"
	m := &Menu{x: -1, title: "Apri " + fit(e.name, 30) + " con"}
	seen := map[string]bool{}
	var exact, near []Item
	dirs := []string{filepath.Join(home, ".local/share"), "/usr/local/share", "/usr/share", "/var/lib/flatpak/exports/share", filepath.Join(home, ".local/share/flatpak/exports/share"), "/var/lib/snapd/desktop"}
	for _, d := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	for _, d := range dirs {
		l, _ := filepath.Glob(filepath.Join(d, "applications", "*.desktop"))
		for _, f := range l {
			if seen[filepath.Base(f)] {
				continue
			}
			seen[filepath.Base(f)] = true
			b, _ := os.ReadFile(f)
			kv := map[string]string{}
			sec := ""
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(ln, "[") {
					sec = ln
				}
				if k, v, ok := strings.Cut(ln, "="); ok && sec == "[Desktop Entry]" {
					kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
			if kv["NoDisplay"] == "true" || kv["Hidden"] == "true" || kv["Exec"] == "" {
				continue
			}
			nm := kv["Name[it]"]
			if nm == "" {
				nm = kv["Name"]
			}
			argv, term := desktopArgv(kv["Exec"], e.path), kv["Terminal"] == "true"
			if len(argv) == 0 {
				continue
			}
			it := Item{label: nm, fn: func() {
				a.remember(e.path)
				if term {
					a.foreground(argv, "")
				} else if err := a.detach(argv...); err != nil {
					a.warn("Non parte: " + err.Error())
				}
			}}
			if strings.Contains(";"+kv["MimeType"], ";"+mt+";") || strings.HasSuffix(kv["MimeType"], ";"+mt) {
				exact = append(exact, it)
			} else if strings.Contains(kv["MimeType"], fam) {
				near = append(near, it)
			}
		}
	}
	m.items = exact
	if len(near) > 0 && len(exact) > 0 {
		m.items = append(m.items, Item{sep: true})
	}
	m.items = append(m.items, near...)
	if len(m.items) > 0 {
		m.items = append(m.items, Item{sep: true})
	}
	m.items = append(m.items, Item{label: "Editor di testo", fn: func() { a.edit(e.path) }},
		Item{label: "Altro comando…", fn: func() {
			a.push(&Prompt{title: "Apri con il comando", f: newField("cmd", ""), btn: "Apri", ok: func(s string) {
				if f := strings.Fields(s); len(f) > 0 {
					a.foreground(append(f, e.path), "")
					a.reload()
				}
			}})
		}})
	a.push(m)
}

// desktopArgv divide la riga Exec senza passare da una shell: il nome del file non può iniettare comandi.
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
	h := [][2]string{{"Sempre", ""},
		{"/", "Scrivi un comando"}, {"Spazio", "Anteprima senza aprire"}, {"Tab", "Gira il file: dettagli sul retro (con due riquadri: cambia lato)"},
		{"Alt+Invio", "Gira il file, sempre"}, {"Invio, doppio clic", "Apri"}, {"Backspace", "Cartella superiore"},
		{"Alt+← Alt+→", "Indietro e avanti"}, {"Frecce, Maiusc+frecce", "Muoviti, estendi la selezione"}, {"Ctrl+Spazio, Ins", "Seleziona o deseleziona"},
		{"Ctrl+A C X V", "Tutto, copia, taglia, incolla"}, {"Ctrl+Z Ctrl+Y", "Annulla e ripeti, anche spostamenti e cestino"},
		{"F2", "Rinomina; con più file scelti, tutti insieme"}, {"Canc, Maiusc+Canc", "Cestino, elimina per sempre"},
		{"Ctrl+F", "Filtra; Invio cerca nelle sottocartelle"}, {"Ctrl+P", "Salta a una cartella già visitata"}, {"Ctrl+L", "Scrivi il percorso"},
		{"Ctrl+T Ctrl+W Alt+1…9", "Schede"}, {"Ctrl+N", "Nuova cartella"}, {"Ctrl+R", "Aggiorna"}, {"+ e − con Ctrl+rotella", "Dimensione delle icone"},
		{"Maiusc+Tab", "Passa alla barra laterale"}, {"F3 F4 F9", "Due riquadri, shell, barra laterale"}, {"Ctrl+Q", "Esci"}, {"", ""},
		{"Mouse", ""}, {"Trascina", "Sposta (con Ctrl copia); fermati su una cartella per aprirla"}, {"Trascina nel vuoto", "Seleziona un'area"},
		{"Tasto destro", "Menu"}, {"Tasto centrale", "Apri in una nuova scheda"}, {"Tasti laterali", "Indietro e avanti"}, {"", ""},
		{"Solo in modalità avanzata", ""}, {"h j k l, g g, G", "Muoviti come in vim"}, {"y d p u", "Copia, taglia, incolla, annulla"}, {"x", "Sposta nel cestino"},
		{"r a", "Rinomina, nuova cartella"}, {"v V", "Seleziona, inverti"}, {"f z", "Filtra, salta a una cartella"}, {"1…6", "Cambia vista"},
		{"s m b", "Ordina, etichetta, preferito"}, {". R", "File nascosti, aggiorna"}, {"e o c", "Modifica, apri con, copia percorso"}, {"t w", "Nuova scheda, operazioni"},
		{"!", "Esegui un comando ({} = file scelti)"}, {"= ~ - [ ]", "Confronta, Home, superiore, indietro, avanti"}, {"F5 F6", "Copia e sposta nell'altro riquadro"}, {"q", "Esci"}, {"", ""},
		{"Nella ricerca", ""}, {"ext:pdf,odt", "Per estensione"}, {"tipo:immagine", "Per tipo"}, {"dim:>10M dim:<1k", "Per dimensione"},
		{"data:<7g data:>1a", "Per età: h ore, g giorni, s settimane, m mesi, a anni"}, {"tag:Rosso", "Per etichetta"}, {"testo:parola", "Dentro i file (sempre per ultimo)"}, {"*.jpg", "Con i caratteri jolly"}, {"", ""}, {"Comandi", ""}}
	for _, c := range commands {
		s := c.desc
		if c.adv {
			s += " (avanzata)"
		}
		h = append(h, [2]string{fit("/"+c.name+" "+c.arg, 30), s})
	}
	a.push(&Page{title: "Aiuto", lines: h})
}

// ---- riga di comando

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
		if x.name == n || contains(strings.Fields(x.alias), n) {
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
				g.text = "/" + cmd.name + " " + g.text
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
		n := fuzzy(q, x.name) * 2
		for _, w := range strings.Fields(x.alias) {
			if strings.HasPrefix(w, strings.ToLower(q)) && q != "" {
				n = max(n, 1900)
			}
		}
		if x.name == q {
			n = 5000
		}
		if n == 0 || x.adv && !a.cfg.Advanced && x.name != q {
			continue
		}
		if q == "" {
			n = 1000 - i
		}
		l = append(l, sc{x, n})
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].n > l[j].n })
	for _, x := range l {
		c.sugg = append(c.sugg, Sugg{text: "/" + x.c.name, label: "/" + x.c.name + " " + x.c.arg, desc: x.c.desc, needArg: x.c.arg != "" && !strings.HasPrefix(x.c.arg, "[")})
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
		if s.desc == "" || s.desc == "già visitata" {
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
		a.warn("Comando sconosciuto: " + s + ". Scrivi / per l'elenco")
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
		if c.hist > 0 { // in cima: scorre i comandi già usati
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
