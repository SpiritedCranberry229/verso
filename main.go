package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

const version = "1.1"

const usage = `verso, il gestore di file in cui ogni file ha un retro.

Uso: verso [opzioni] [cartella o file]       in una finestra
     verso-tui [opzioni] [cartella o file]   nel terminale

  --finestra, --tui      scegli dove, comunque si chiami il programma
  --base, --avanzata     parti in una modalità precisa
  --tema NOME            usa un tema (inchiostro, carta, brezza, nord, gruvbox…)
  --senza-animazioni     tutto immediato
  --scegli FILE          scrivi in FILE i percorsi scelti con Invio, poi esci
  --cd-file FILE         all'uscita scrivi in FILE l'ultima cartella
  --init bash|zsh|fish   stampa la funzione "v", che uscendo ti lascia nella cartella
  --versione, --aiuto
`

const initSh = `v() {
  local f d
  f="$(mktemp)" || return
  verso-tui --cd-file "$f" "$@"
  d="$(cat "$f")"
  rm -f "$f"
  [ -n "$d" ] && [ -d "$d" ] && cd -- "$d"
}
`
const initFish = `function v
  set f (mktemp); or return
  verso-tui --cd-file $f $argv
  set d (cat $f | string collect)
  rm -f $f
  test -d "$d"; and cd -- "$d"
end
`

func main() {
	cfg := loadConfig()
	path, cdFile, chooser := "", "", ""
	args := os.Args[1:]
	next := func(i *int) string {
		*i++
		if *i >= len(args) {
			fmt.Fprintln(os.Stderr, "Manca il valore di", args[*i-1])
			os.Exit(2)
		}
		return args[*i]
	}
	raw := false
	tui := strings.HasPrefix(filepath.Base(os.Args[0]), "verso-tui")
	for i := 0; i < len(args); i++ {
		s := args[i]
		if raw || !strings.HasPrefix(s, "-") {
			path = s
			continue
		}
		switch s {
		case "--":
			raw = true
		case "--tui", "--terminale":
			tui = true
		case "--finestra", "--gui":
			tui = false
		case "--base":
			cfg.Advanced, cfg.Welcomed = false, true
		case "--avanzata", "--advanced":
			cfg.Advanced, cfg.Welcomed = true, true
		case "--tema", "--theme":
			cfg.Theme = next(&i)
		case "--senza-animazioni", "--no-animations":
			cfg.Anim = 0
		case "--cd-file":
			cdFile = next(&i)
		case "--scegli", "--choose":
			chooser = next(&i)
		case "--init":
			if next(&i) == "fish" {
				fmt.Print(initFish)
			} else {
				fmt.Print(initSh)
			}
			return
		case "--versione", "--version", "-V":
			fmt.Println(about())
			return
		case "--aiuto", "--help", "-h":
			fmt.Print(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "Opzione sconosciuta: %s\n\n%s", s, usage)
			os.Exit(2)
		}
	}
	var term *Term
	var err error
	if tui {
		if term, err = openTerm(); err != nil {
			fmt.Fprintln(os.Stderr, "verso-tui ha bisogno di un terminale interattivo.")
			os.Exit(1)
		}
	} else {
		win, err := openWindow(&cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Non posso aprire la finestra: %v.\nPer usarlo nel terminale: verso-tui\n", err)
			os.Exit(1)
		}
		term = &Term{events: win.events, win: win}
	}
	defer func() {
		if r := recover(); r != nil {
			term.leave()
			fmt.Fprintf(os.Stderr, "verso si è interrotto per un errore interno: %v\n%s", r, debug.Stack())
			os.Exit(1)
		}
	}()
	ct := os.Getenv("COLORTERM")
	tn := os.Getenv("TERM")
	a := &App{term: term, cfg: cfg, th: themeBy(cfg.Theme), posts: make(chan func(), 4096), springs: map[string]float64{},
		pv: map[string]*Preview{}, pvSem: make(chan bool, 4), pix: map[string]*Pix{}, sizes: map[string]int64{}, sizing: map[string]bool{},
		flash: map[string]time.Time{}, sideFocus: -1, now: time.Now(), last: time.Now(), chooser: chooser, cdFile: cdFile, mx: -1, my: -1}
	a.paint.true24 = ct == "truecolor" || ct == "24bit" || strings.Contains(tn, "kitty") || strings.Contains(tn, "ghostty") || strings.Contains(tn, "direct") || strings.Contains(tn, "alacritty") || strings.Contains(tn, "foot")
	if term.win != nil {
		term.win.ras.loaded = func() {
			term.win.reload.Store(true)
			a.post(func() {})
		}
	}
	a.w, a.h = term.size()
	if a.w >= 72 && !cfg.NoSide {
		a.springs["side"] = 23
	}
	if cfg.Advanced {
		a.springs["mode"] = 1
		if cfg.Info && a.w >= 112 {
			a.springs["info"] = 34
		}
	}
	sel := ""
	var locs []string
	if path != "" {
		p, err := filepath.Abs(untilde(path))
		if err == nil {
			if fi, e := os.Stat(p); e == nil && !fi.IsDir() {
				sel, p = p, filepath.Dir(p)
			} else if e != nil {
				a.warn(path + " non esiste")
				p = home
			}
			locs = []string{p}
		}
	} else if locs = cfg.Tabs; len(locs) == 0 {
		wd, err := os.Getwd()
		if err != nil {
			wd = home
		}
		locs = []string{wd}
	}
	for _, l := range locs {
		if isDir(l) {
			a.addTab(l)
		}
	}
	if len(a.tabs) == 0 {
		a.addTab(home)
	}
	a.tab = 0
	if sel != "" {
		a.reveal(a.pane(), sel)
	}
	a.refreshSide()
	if !cfg.Welcomed && chooser == "" {
		a.push(&Welcome{})
	}
	a.loop()
	if term.win != nil {
		a.cfg.WinW, a.cfg.WinH = split(term.win.size.Load())
	}
	term.leave()
	a.save()
	if cdFile != "" {
		if l := a.tabLoc(); isReal(l) {
			os.WriteFile(cdFile, []byte(l), 0o600)
		}
	}
}
