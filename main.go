package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

const version = "2.3"

const usage = `verso, the file manager where every file has a back.

Usage: verso [options] [folder or file]

  --basic, --advanced    start in a given mode
  --theme NAME           use a theme (ink, paper, breeze, nord, gruvbox…)
  --set-theme NAME       choose the theme and quit ("system": like the desktop)
  --lang en|it           use a language
  --no-animations        everything at once
  --choose FILE          write the paths chosen with Enter to FILE, then quit
  --cd-file FILE         when quitting, write the last folder to FILE
  --init bash|zsh|fish   print the function "v", which leaves you in the last folder
  --version, --help
`

// What 1.1 told people to put in their shell: "v" leaves the terminal in the last folder.
const initSh = `v() {
  local f d
  f="$(mktemp)" || return
  verso --cd-file "$f" "$@"
  d="$(cat "$f")"
  rm -f "$f"
  [ -n "$d" ] && [ -d "$d" ] && cd -- "$d"
}
`
const initFish = `function v
  set f (mktemp); or return
  verso --cd-file $f $argv
  set d (cat $f | string collect)
  rm -f $f
  test -d "$d"; and cd -- "$d"
end
`

func main() {
	setLang("")
	cfg := loadConfig()
	setLang(cfg.Lang)
	path, cdFile, chooser := "", "", ""
	args := os.Args[1:]
	next := func(i *int) string {
		*i++
		if *i >= len(args) {
			fmt.Fprintln(os.Stderr, "Missing value for", args[*i-1])
			os.Exit(2)
		}
		return args[*i]
	}
	raw := false
	for i := 0; i < len(args); i++ {
		s := args[i]
		if raw || !strings.HasPrefix(s, "-") {
			path = s
			continue
		}
		switch s {
		case "--":
			raw = true
		case "--gui", "--finestra": // what 1.1 accepted
		case "--basic", "--base":
			cfg.Advanced, cfg.Welcomed = false, true
		case "--advanced", "--avanzata":
			cfg.Advanced, cfg.Welcomed = true, true
		case "--theme", "--tema":
			cfg.Theme = newID(next(&i))
		case "--set-theme":
			if id := next(&i); !setThemeFile(id) {
				fmt.Fprintln(os.Stderr, T("Unknown theme: ")+id)
				os.Exit(1)
			}
			return
		case "--lang":
			cfg.Lang = next(&i)
			setLang(cfg.Lang)
		case "--no-animations", "--senza-animazioni":
			cfg.Anim = 0
		case "--cd-file":
			cdFile = next(&i)
		case "--choose", "--scegli":
			chooser = next(&i)
		case "--init":
			if next(&i) == "fish" {
				fmt.Print(initFish)
			} else {
				fmt.Print(initSh)
			}
			return
		case "--version", "--versione", "-V":
			fmt.Println(about())
			return
		case "--help", "--aiuto", "-h":
			fmt.Print(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "Unknown option: %s\n\n%s", s, usage)
			os.Exit(2)
		}
	}
	runMain(func() { start(cfg, path, cdFile, chooser) })
}

// start opens the window and runs until the end.
func start(cfg Config, path, cdFile, chooser string) {
	win, err := openWindow(&cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, T("Cannot open the window: %v.\n"), err)
		os.Exit(1)
	}
	defer func() {
		if r := recover(); r != nil {
			win.close()
			fmt.Fprintf(os.Stderr, T("verso stopped because of an internal error: %v\n%s"), r, debug.Stack())
			os.Exit(1)
		}
	}()
	a := &App{langSeen: regiaLang(), win: win, cfg: cfg, th: themeBy(cfg.Theme).accented(cfg.Accent), posts: make(chan func(), 4096), springs: map[string]float64{},
		pv: map[string]*Preview{}, pvSem: make(chan bool, 4), pix: map[string]*Pic{}, sizes: map[string]int64{}, sizing: map[string]bool{},
		flash: map[string]time.Time{}, sideFocus: -1, sideSeen: -1, now: time.Now(), last: time.Now(), chooser: chooser, cdFile: cdFile, mx: -1, my: -1}
	win.ras.loaded = func() {
		win.reload.Store(true)
		a.post(func() {})
	}
	a.w, a.h = win.grid()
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
		p, err := filepath.Abs(untilde(strings.TrimPrefix(path, "file://")))
		if err == nil {
			if fi, e := os.Stat(p); e == nil && !fi.IsDir() {
				sel, p = p, filepath.Dir(p)
			} else if e != nil {
				a.warn(path + T(" does not exist"))
				p = home
			}
			locs = []string{p}
		}
	} else if cfg.StartAt == "home" {
		locs = []string{home}
	} else if cfg.StartAt != "" {
		locs = []string{untilde(cfg.StartAt)}
	} else if locs = cfg.Tabs; len(locs) == 0 {
		wd, err := os.Getwd()
		if err != nil || wd == "/" && os.Getenv("TERM") == "" { // from a dock, not from a terminal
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
	a.lightsOff.Store(cfg.NoLights)
	go a.watchLights()
	if !cfg.Welcomed && chooser == "" {
		a.push(&Welcome{})
	}
	a.loop()
	if !a.fullOn {
		a.cfg.WinW, a.cfg.WinH = split(win.size.Load())
	}
	for _, t := range a.tabs {
		if t.stage != nil {
			t.stage.kill()
		}
	}
	a.save()
	win.close()
	if a.music != nil {
		a.stopMusic()
		time.Sleep(150 * time.Millisecond) // let the player hear it
	}
	if cdFile != "" {
		if l := a.tabLoc(); isReal(l) {
			os.WriteFile(cdFile, []byte(l), 0o600)
		}
	}
}
