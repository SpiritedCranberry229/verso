package main

import "path/filepath"

// Stage is a tool living in a tab: video, terminal, editor, viewer.
type Stage interface {
	title() (name, sym string)
	draw(a *App, r Rect)
	key(a *App, ev Event)
	mouse(a *App, ev Event) bool // true = handled
	close(a *App) bool           // false = it will close by itself, or the user must answer first
	kill()                       // the application is quitting
}

func (a *App) stage() Stage {
	if len(a.tabs) == 0 {
		return nil
	}
	return a.tabs[a.tab].stage
}

// openStage puts a tool in a new tab, next to the files it comes from.
func (a *App) openStage(s Stage) {
	from := a.pane()
	t := &Tab{stage: s, back: a.tabs[a.tab]}
	n := a.newPane(a.defView())
	n.loc, n.hist = from.loc, []string{from.loc}
	t.panes[0] = n
	i := a.tab + 1
	a.tabs = append(a.tabs[:i:i], append([]*Tab{t}, a.tabs[i:]...)...)
	a.tab, a.tabAt, a.tabDir = i, a.now, 1
}

func (a *App) closeStage(s Stage) {
	for i, t := range a.tabs {
		if t.stage == s {
			t.stage = nil
			a.dropTab(i)
			a.full(false)
			return
		}
	}
}

func (a *App) full(on bool) {
	if a.fullOn != on {
		a.fullOn = on
		a.win.fullscreen(on)
	}
}

func (a *App) tabName(t *Tab) string {
	if t.stage != nil {
		n, _ := t.stage.title()
		return n
	}
	return a.locName(t.pane().loc)
}
func (a *App) tabIcon(x int, t *Tab) {
	if t.stage != nil {
		_, s := t.stage.title()
		a.mini(x, 0, s, 0)
		return
	}
	loc := t.pane().loc
	sym := map[string]string{lTrash: "trash", lRecent: "clock"}[loc]
	if sym == "" && isReal(loc) {
		sym = folderSym(loc)
	}
	if sym != "" {
		a.mini(x, 0, sym, 0)
		return
	}
	a.miniItem(x, 0, &Entry{path: loc, name: filepath.Base(loc), isDir: true, kind: KDir}, false)
}

// stageKey: keys that work above any tool. True = done.
func (a *App) stageKey(ev Event) bool {
	switch ev.key {
	case "ctrl+pgup":
		a.setTab(a.tab - 1)
	case "ctrl+pgdown":
		a.setTab(a.tab + 1)
	case "ctrl+f4":
		a.closeTab(a.tab)
	default:
		if n := len(ev.key); n == 5 && ev.key[:4] == "alt+" && ev.key[4] >= '1' && ev.key[4] <= '9' {
			a.setTab(int(ev.key[4] - '1'))
			return true
		}
		return false
	}
	return true
}
