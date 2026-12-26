package main

import (
	"path/filepath"
	"strings"
	"time"
)

func (a *App) event(ev Event) {
	a.now = time.Now()
	a.dirty = true
	defer a.afterEvent()
	ev, ok := a.osKey(ev)
	if !ok || a.winEvent(ev) {
		return
	}
	switch ev.kind {
	case "quit":
		for _, t := range a.tasks {
			t.cancel()
		}
		a.quit = true
	case "resize":
		a.eachPane(func(p *Pane) { p.follow = true })
	case "mouse":
		a.mouse(ev)
	case "key", "paste":
		a.moveAt = a.now.Add(-time.Hour) // drop the mouse tip
		a.sideKeyOrPane(ev)
	}
}

func (a *App) sideKeyOrPane(ev Event) {
	if a.mediaKey(ev.key) {
		return
	}
	if a.drag != nil || a.press != nil && a.press.band {
		if ev.key == "esc" {
			a.drag, a.press = nil, nil
		}
		return
	}
	if n := len(a.modals); n > 0 {
		a.modals[n-1].key(a, ev)
		return
	}
	if a.cmd != nil {
		if ev.kind == "paste" {
			a.cmd.f.key(ev)
			a.cmd.update(a)
			return
		}
		a.cmd.key(a, ev)
		return
	}
	if a.input != nil {
		a.inputKey(ev)
		return
	}
	if a.stageKey(ev) {
		return
	}
	if s := a.stage(); s != nil {
		if ev.kind == "paste" || ev.key != "" {
			s.key(a, ev)
		}
		return
	}
	if ev.kind == "paste" { // a path pasted or dropped from the desktop: go there
		s := strings.TrimSpace(ev.text)
		s = strings.Trim(strings.TrimPrefix(strings.Split(s, "\n")[0], "file://"), `'"`)
		if filepath.IsAbs(untilde(s)) && exists(untilde(s)) {
			a.jump(s)
		}
		return
	}
	if a.sideFocus >= 0 && a.sideKey(ev) {
		return
	}
	a.paneKey(ev)
}

func (a *App) inputKey(ev Event) {
	p := a.pane()
	f := a.input
	switch ev.key {
	case "esc":
		a.input = nil
		if f.id == "search" {
			p.query = ""
			a.refilter(p)
		}
		return
	case "enter":
		s := strings.TrimSpace(f.str())
		a.input = nil
		if f.id == "path" {
			if s != "" {
				a.jump(s)
			}
		} else if s != "" {
			a.searchDeep(s)
		}
		return
	case "tab":
		if f.id == "path" {
			if l := dirSugg(a, f.str()); len(l) > 0 {
				f.set(strings.TrimSuffix(l[0].text, "/") + "/")
			}
			return
		}
		a.input = nil // the filter stays, focus goes back to the files
		return
	case "down", "up", "pgdown", "pgup":
		if f.id == "search" {
			a.input = nil
			a.paneKey(ev)
			return
		}
	}
	f.key(ev)
	if f.id == "search" && p.query != f.str() {
		p.query = f.str()
		if strings.Contains(p.query, "testo:") || strings.Contains(p.query, "text:") {
			return
		}
		a.refilter(p)
		p.cur = 0
	}
}

func (a *App) sideKey(ev Event) bool {
	mv := func(d int) {
		for i := a.sideFocus + d; i >= 0 && i < len(a.side); i += d {
			if !a.side[i].head {
				a.sideFocus = i
				return
			}
		}
	}
	switch ev.key {
	case "down", "j":
		mv(1)
	case "up", "k":
		mv(-1)
	case "enter", "space", "right", "l":
		if a.sideFocus < len(a.side) {
			a.openSide(a.side[a.sideFocus])
		}
	case "esc", "tab", "shift+tab":
		a.sideFocus = -1
	default:
		a.sideFocus = -1
		return false
	}
	return true
}

func (a *App) moveTo(p *Pane, i int) {
	if len(p.items) == 0 {
		p.cur = -1
		return
	}
	p.cur = max(0, min(i, len(p.items)-1))
	p.follow = true
}
func (a *App) moveCur(p *Pane, d int) {
	a.moveTo(p, p.cur+d)
	p.anchor = p.cur
}

// move moves the cursor following the geometry of the view.
func (a *App) move(p *Pane, dir string, extend bool) {
	old := p.cur
	if p.cur < 0 {
		a.moveTo(p, 0)
		p.anchor = p.cur
		return
	}
	n := p.cur
	page := max(1, (p.viewH/max(1, p.ch)-1)*p.cols)
	switch dir {
	case "home":
		n = 0
	case "end":
		n = len(p.items) - 1
	case "pgup":
		n -= page
	case "pgdown":
		n += page
	default:
		switch p.view {
		case VIcons, VCompact:
			n += map[string]int{"left": -1, "right": 1, "up": -p.cols, "down": p.cols}[dir]
			if n < 0 && dir == "up" || n >= len(p.items) && dir == "down" && p.cur/p.cols == (len(p.items)-1)/p.cols {
				n = p.cur
			}
		case VGallery:
			n += map[string]int{"left": -1, "right": 1, "up": -1, "down": 1}[dir]
		case VMap:
			n = a.nearest(p, dir)
		default:
			n += map[string]int{"up": -1, "down": 1}[dir]
		}
	}
	a.moveTo(p, n)
	if extend {
		p.sel = map[string]bool{}
		for i := min(p.anchor, p.cur); i <= max(p.anchor, p.cur); i++ {
			if i >= 0 && i < len(p.items) {
				p.sel[p.items[i].path] = true
			}
		}
	} else {
		if p.cur != old && len(p.sel) > 0 && !a.cfg.Advanced {
			p.sel = map[string]bool{}
		}
		p.anchor = p.cur
	}
}
func (a *App) nearest(p *Pane, dir string) int {
	if p.cur >= len(p.rects) {
		return p.cur
	}
	c := p.rects[p.cur]
	cx, cy := c.x*2+c.w, c.y*4+c.h*2
	best, bd := p.cur, 1<<30
	for i, r := range p.rects {
		if i == p.cur || r.w < 1 || r.h < 1 {
			continue
		}
		dx, dy := r.x*2+r.w-cx, r.y*4+r.h*2-cy
		var along, across int
		switch dir {
		case "left":
			along, across = -dx, iabs(dy)
		case "right":
			along, across = dx, iabs(dy)
		case "up":
			along, across = -dy, iabs(dx)
		case "down":
			along, across = dy, iabs(dx)
		}
		if along > 0 && along+across*2 < bd {
			best, bd = i, along+across*2
		}
	}
	return best
}

func (a *App) toggleSel(p *Pane) {
	if e := p.current(); e != nil {
		if p.sel[e.path] {
			delete(p.sel, e.path)
		} else {
			p.sel[e.path] = true
		}
	}
}

func (a *App) paneKey(ev Event) {
	p := a.pane()
	k := ev.key
	adv := a.cfg.Advanced
	// typing in basic mode: jump to the file starting like this
	if !adv && ev.text != "" && k != "/" && k != "?" {
		on := a.typed != "" && a.now.Sub(a.typedAt).Seconds() < 1.2
		if k != "space" && k != "+" && k != "-" || on {
			if !on {
				a.typed = ""
			}
			a.typed += ev.text
			a.typedAt = a.now
			low := strings.ToLower(a.typed)
			for i, e := range p.items {
				if strings.HasPrefix(strings.ToLower(e.name), low) {
					a.moveTo(p, i)
					p.anchor = i
					return
				}
			}
			for i, e := range p.items {
				if strings.Contains(strings.ToLower(e.name), low) {
					a.moveTo(p, i)
					p.anchor = i
					return
				}
			}
			return
		}
	}
	if ex, ok := strings.CutPrefix(k, "shift+"); ok {
		switch ex {
		case "up", "down", "left", "right", "home", "end", "pgup", "pgdown":
			a.move(p, ex, true)
			return
		}
	}
	switch k {
	case "/":
		a.openCmd("/")
	case "?", "f1":
		a.help()
	case "up", "down", "home", "end", "pgup", "pgdown":
		a.move(p, k, false)
	case "left":
		a.goLeft(p)
	case "right":
		a.goRight(p)
	case "enter":
		a.openEntry(p, p.current())
	case "backspace", "alt+up":
		a.up(p)
	case "alt+left":
		a.back(p, -1)
	case "alt+right":
		a.back(p, 1)
	case "alt+home":
		a.goTo(p, home, "jump")
	case "esc":
		switch {
		case len(p.sel) > 0:
			p.sel = map[string]bool{}
		case a.compared != nil:
			a.compared = nil
		case p.query != "" || strings.HasPrefix(p.loc, "search:"):
			a.endSearch()
		case len(a.toasts) > 0:
			a.toasts = nil
		case a.cut:
			a.clip, a.cut = nil, false
		}
	case "space":
		a.showCard(p, p.current(), false)
	case "tab":
		if t := a.tabs[a.tab]; t.split {
			t.active = 1 - t.active
		} else {
			a.showCard(p, p.current(), true)
		}
	case "shift+tab":
		if !a.cfg.NoSide && len(a.side) > 1 {
			a.sideFocus = 1
		}
	case "alt+enter", "f12":
		a.showCard(p, p.current(), true)
	case "ctrl+space", "insert":
		a.toggleSel(p)
		if k == "insert" {
			a.moveCur(p, 1)
		}
	case "ctrl+a":
		a.selectAll()
	case "ctrl+c":
		a.doCopy(false)
	case "ctrl+x":
		a.doCopy(true)
	case "ctrl+v":
		a.doPaste()
	case "ctrl+z":
		a.doUndo()
	case "ctrl+y":
		a.doRedo()
	case "ctrl+f":
		a.startSearch()
	case "ctrl+p":
		a.openCmd(cmdWord("/go |/vai "))
	case "ctrl+l":
		a.editPath()
	case "ctrl+t":
		a.addTab(a.tabLoc())
	case "ctrl+w":
		a.closeTab(a.tab)
	case "ctrl+n":
		a.newItem("", true)
	case "ctrl+r":
		a.sizes = map[string]int64{}
		a.reload()
	case "ctrl+,":
		a.push(&Settings{})
	case "ctrl+q":
		a.tryQuit()
	case "ctrl+d":
		a.toggleBookmark(a.bookTarget())
	case "f2":
		a.askRename()
	case "f3":
		a.toggleSplit()
	case "f4":
		a.shell()
	case "f5", "f6":
		if o := a.other(); o != nil {
			a.transfer(paths(p.targets()), o.loc, k == "f6")
		} else if k == "f5" {
			a.reload()
		}
	case "f7":
		a.newItem("", true)
	case "delete", "f8":
		a.doTrash(paths(p.targets()))
	case "shift+delete":
		a.doDelete(p.targets())
	case "f9":
		a.cfg.NoSide = !a.cfg.NoSide
	case "f11":
		a.cfg.Info = !a.cfg.Info
	case "f10":
		a.contextAtCursor(p)
	case "alt+.":
		a.toggleHidden()
	case "+", "ctrl+up":
		a.zoom(1)
	case "-", "ctrl+down":
		if k == "-" && adv {
			a.up(p)
		} else {
			a.zoom(-1)
		}
	default:
		if n := strings.TrimPrefix(k, "alt+"); n != k && len(n) == 1 && n[0] >= '1' && n[0] <= '9' {
			a.setTab(int(n[0] - '1'))
			return
		}
		if adv {
			a.vimKey(p, ev)
		}
	}
}

func (a *App) goLeft(p *Pane) {
	switch p.view {
	case VColumns:
		a.up(p)
	case VList:
		e := p.current()
		if e == nil {
			return
		}
		if _, ok := p.open[e.path]; ok {
			a.toggleExpand(p, e)
			return
		}
		for i := p.cur - 1; i >= 0 && e.depth > 0; i-- { // to the containing folder
			if p.items[i].depth < e.depth {
				a.moveTo(p, i)
				return
			}
		}
	default:
		a.move(p, "left", false)
	}
}
func (a *App) goRight(p *Pane) {
	switch p.view {
	case VColumns:
		if e := p.current(); e != nil && e.isDir {
			a.openEntry(p, e)
		}
	case VList:
		if e := p.current(); e != nil && e.isDir && !e.arc {
			if _, ok := p.open[e.path]; !ok {
				a.toggleExpand(p, e)
			} else {
				a.move(p, "down", false)
			}
		}
	default:
		a.move(p, "right", false)
	}
}

func (a *App) vimKey(p *Pane, ev Event) {
	k := ev.key
	if a.pending == "g" {
		a.pending = ""
		if k == "g" {
			a.move(p, "home", false)
		}
		return
	}
	switch k {
	case "h":
		if p.view == VList || p.view == VColumns {
			if e := p.current(); p.view == VList && e != nil && e.depth > 0 {
				a.goLeft(p)
			} else {
				a.up(p)
			}
		} else {
			a.move(p, "left", false)
		}
	case "l":
		if p.view == VList || p.view == VColumns {
			a.openEntry(p, p.current())
		} else {
			a.move(p, "right", false)
		}
	case "j":
		a.move(p, "down", false)
	case "k":
		a.move(p, "up", false)
	case "g":
		a.pending = "g"
	case "G":
		a.move(p, "end", false)
	case "y":
		a.doCopy(false)
	case "d":
		a.doCopy(true)
	case "p":
		a.doPaste()
	case "u":
		a.doUndo()
	case "x":
		a.doTrash(paths(p.targets()))
	case "r":
		a.askRename()
	case "a":
		a.newItem("", true)
	case "i":
		a.showCard(p, p.current(), true)
	case "v":
		a.toggleSel(p)
		a.moveCur(p, 1)
	case "V":
		a.invertSel()
	case "f":
		a.startSearch()
	case "z":
		a.openCmd(cmdWord("/go |/vai "))
	case "1", "2", "3", "4", "5", "6":
		a.setView(p, View(k[0]-'1'))
	case "s":
		a.sortMenu(-1, 0)
	case "m":
		a.tagMenu(-1, 0)
	case "b":
		a.toggleBookmark(a.bookTarget())
	case ".":
		a.toggleHidden()
	case "R":
		a.reload()
	case "e":
		if e := p.current(); e != nil && !e.isDir && !e.arc {
			a.edit(e.path)
		}
	case "o":
		a.openWith(p.current())
	case "c":
		if l := paths(p.targets()); len(l) > 0 {
			a.copyText(strings.Join(l, "\n"))
		}
	case "t":
		a.addTab(a.tabLoc())
	case "w":
		a.push(&Tasks{})
	case "!":
		a.openCmd("!")
	case "=":
		a.compare()
	case "~":
		a.goTo(p, home, "jump")
	case "[":
		a.back(p, -1)
	case "]":
		a.back(p, 1)
	case "q":
		a.tryQuit()
	}
}

// ---- mouse

func (a *App) hitItem(p *Pane, x, y int) int {
	if !p.area.has(x, y) || p.view == VList && y == p.area.y {
		return -1
	}
	for j := len(p.vis) - 1; j >= 0; j-- {
		r := p.vis[j].r
		if p.view == VIcons {
			r.x, r.w, r.h = r.x+1, r.w-1, r.h-1
		}
		if r.has(x, y) {
			return p.vis[j].i
		}
	}
	return -1
}

func (a *App) mouse(ev Event) {
	if ev.x != a.mx || ev.y != a.my {
		a.moveAt = a.now
	}
	a.mx, a.my = ev.x, ev.y
	if a.grab != nil {
		if ev.act == "drag" || ev.act == "release" {
			a.slideTo(ev.px, ev.act == "release")
		}
		return
	}
	st := a.stage()
	if len(a.modals) > 0 || a.cmd != nil {
		st = nil
	}
	if ev.act != "press" && (a.stPress || st != nil) {
		if st != nil && (a.stPress || ev.act == "move") {
			st.mouse(a, ev)
		}
		a.stPress = a.stPress && ev.act != "release"
		return
	}
	switch ev.act {
	case "move":
		return
	case "drag":
		a.dragMove(ev)
		return
	case "release":
		a.release(ev)
		return
	}
	find := func(ok func(Hot) bool) *Hot {
		for i := len(a.hots) - 1; i >= 0; i-- {
			if a.hots[i].r.has(ev.x, ev.y) && ok(a.hots[i]) {
				h := a.hots[i]
				return &h
			}
		}
		return nil
	}
	if h := find(func(h Hot) bool { return h.click != nil || h.wheel != nil }); st != nil && h == nil {
		a.stPress = st.mouse(a, ev) && (ev.btn == "left" || ev.btn == "middle" || ev.btn == "right")
		return
	}
	switch ev.btn {
	case "up", "down":
		d := 1
		if ev.btn == "up" {
			d = -1
		}
		if ev.ctrl && len(a.modals) == 0 {
			a.zoom(-d)
			return
		}
		if h := find(func(h Hot) bool { return h.wheel != nil }); h != nil {
			h.wheel(d)
		}
	case "back", "fwd":
		if len(a.modals) == 0 {
			a.back(a.pane(), map[string]int{"back": -1, "fwd": 1}[ev.btn])
		}
	case "left", "middle":
		if a.input != nil {
			a.input = nil
		}
		a.sideFocus = -1
		if h := find(func(h Hot) bool { return h.click != nil }); h != nil {
			if h.slide != nil {
				if ev.btn == "left" {
					a.grab = h
					a.win.fine.Store(true)
					a.slideTo(ev.px, false)
				}
				return
			}
			h.click(ev)
		}
	case "right":
		if h := find(func(h Hot) bool { return h.right != nil || h.click != nil }); h != nil {
			if h.right != nil {
				h.right(ev)
			}
		}
	}
}

// slideTo moves the slider being dragged to a point of the window.
func (a *App) slideTo(px int, done bool) {
	h := a.grab
	cw, ch := a.cell()
	m := ch * 2 / 7
	k := clamp01(float64(px-h.r.x*cw-m) / float64(max(1, h.r.w*cw-2*m)))
	a.grabText = h.slide(k, done)
	if done {
		a.grab, a.grabText = nil, ""
		a.win.fine.Store(false)
	}
}

// mediaKey: the multimedia keys of the keyboard work everywhere.
func (a *App) mediaKey(k string) bool {
	v, _ := a.stage().(*Video)
	switch {
	case k != "play" && k != "nextsong" && k != "prevsong" && k != "stopsong":
		return false
	case v != nil:
		switch k {
		case "play", "stopsong":
			v.toggle()
		case "nextsong":
			v.load(a, 1)
		case "prevsong":
			v.load(a, -1)
		}
	case a.music != nil:
		switch k {
		case "play":
			a.musicToggle()
		case "nextsong":
			a.music.eng.next()
		case "prevsong":
			a.music.eng.prev()
		case "stopsong":
			a.stopMusic()
		}
	}
	return true
}

func (a *App) focusPane(side int) {
	if t := a.tabs[a.tab]; t.panes[side] != nil {
		t.active = side
	}
}

func (a *App) pressPane(p *Pane, side int, ev Event) {
	a.focusPane(side)
	i := a.hitItem(p, ev.x, ev.y)
	if ev.btn == "middle" {
		if i >= 0 && p.items[i].isDir {
			a.addTab(p.items[i].path)
		}
		return
	}
	if i < 0 {
		if !ev.ctrl {
			p.sel = map[string]bool{}
		}
		base := map[string]bool{}
		for k := range p.sel {
			base[k] = true
		}
		a.press = &Press{p: p, i: -1, x: ev.x, y: ev.y, bandSel: base}
		return
	}
	e := p.items[i]
	r := p.place(i)
	if p.view == VList && e.isDir && !e.arc && e.trash == nil {
		if ax := r.x + 2 + e.depth*2; ev.x >= ax && ev.x <= ax+1 {
			a.toggleExpand(p, e)
			return
		}
	}
	if a.clickP == p && a.clickI == i && a.now.Sub(a.clickAt) < 420*time.Millisecond && !ev.ctrl && !ev.shift {
		a.clickP = nil
		a.press = nil
		a.openEntry(p, e)
		return
	}
	a.clickP, a.clickI, a.clickAt = p, i, a.now
	if a.cfg.OneClick && !ev.ctrl && !ev.shift && !(p.view == VIcons && ev.x == r.x+1 && ev.y == r.y) {
		a.clickP = nil
	}
	if p.view == VIcons && ev.x == r.x+1 && ev.y == r.y { // the + sign in the corner
		p.cur = i
		a.toggleSel(p)
		return
	}
	switch {
	case ev.ctrl:
		if len(p.sel) == 0 && p.current() != nil && p.cur != i {
			p.sel[p.current().path] = true
		}
		p.cur = i
		a.toggleSel(p)
		p.anchor = i
	case ev.shift:
		p.cur = i
		p.sel = map[string]bool{}
		for j := min(max(0, p.anchor), i); j <= max(p.anchor, i) && j < len(p.items); j++ {
			p.sel[p.items[j].path] = true
		}
	default:
		keep := p.sel[e.path]
		if !keep {
			p.sel = map[string]bool{}
		}
		p.cur, p.anchor = i, i
		a.press = &Press{p: p, i: i, x: ev.x, y: ev.y, keep: keep}
	}
}

func (a *App) rightPane(p *Pane, side int, ev Event) {
	a.focusPane(side)
	i := a.hitItem(p, ev.x, ev.y)
	if i < 0 {
		p.sel = map[string]bool{}
		a.voidMenu(p, ev.x, ev.y)
		return
	}
	if !p.sel[p.items[i].path] {
		p.sel = map[string]bool{}
	}
	p.cur, p.anchor = i, i
	a.contextMenu(p, ev.x, ev.y)
}
func (a *App) contextAtCursor(p *Pane) {
	if p.cur < 0 || p.cur >= len(p.items) {
		a.voidMenu(p, -1, 0)
		return
	}
	r := p.place(p.cur)
	a.contextMenu(p, r.x+min(r.w, 12)/2, r.y+1)
}

func (a *App) canDrop(loc string) bool {
	if a.drag == nil || loc != lTrash && !isReal(loc) || loc == lTrash && a.drag.arc {
		return false
	}
	for _, s := range a.drag.paths {
		if inside(loc, s) || filepath.Dir(s) == loc && !a.drag.ctrl {
			return false
		}
	}
	return true
}

func (a *App) dragMove(ev Event) {
	if a.press == nil {
		// dragging the scroll bar
		if len(a.modals) == 0 && a.cmd == nil {
			for i := len(a.hots) - 1; i >= 0; i-- {
				if h := a.hots[i]; h.r.w == 1 && h.r.h > 2 && iabs(ev.x-h.r.x) < 3 && ev.y >= h.r.y && ev.y < h.r.y+h.r.h {
					h.click(ev)
					return
				}
			}
		}
		return
	}
	q := a.press
	if q.i < 0 {
		if iabs(ev.x-q.x)+iabs(ev.y-q.y) > 1 {
			q.band = true
		}
		if q.band {
			b := Rect{min(q.x, ev.x), min(q.y, ev.y), iabs(ev.x-q.x) + 1, iabs(ev.y-q.y) + 1}
			q.p.sel = map[string]bool{}
			for k := range q.bandSel {
				q.p.sel[k] = true
			}
			for _, v := range q.p.vis {
				r := v.r
				if q.p.view == VIcons {
					r = r.inset(3, 1)
				}
				if x := r.and(b); x.w > 0 && x.h > 0 {
					q.p.sel[v.e.path] = true
				}
			}
		}
		return
	}
	if a.drag == nil {
		if iabs(ev.x-q.x)+iabs(ev.y-q.y)*2 < 3 {
			return
		}
		l := q.p.targets()
		if len(l) == 0 || l[0].trash != nil {
			return
		}
		a.drag = &Drag{paths: paths(l), e: q.p.items[min(q.i, len(q.p.items)-1)], from: q.p, arc: l[0].arc}
	}
	d := a.drag
	d.ctrl = ev.ctrl
	over := ""
	for i := len(a.hots) - 1; i >= 0 && over == ""; i-- {
		if h := a.hots[i]; h.drop != "" && h.r.has(ev.x, ev.y) {
			over = h.drop
			break
		}
	}
	for s, p := range a.tabs[a.tab].panes {
		if p == nil || !p.area.has(ev.x, ev.y) || s != a.tabs[a.tab].active && !a.tabs[a.tab].split {
			continue
		}
		if i := a.hitItem(p, ev.x, ev.y); i >= 0 && p.items[i].isDir && !contains(d.paths, p.items[i].path) {
			over = p.items[i].path
		}
		if ev.y <= p.area.y+1 { // near the edges the list scrolls
			p.target = max(0, p.target-1)
		} else if ev.y >= p.area.y+p.area.h-1 {
			p.target++
		}
	}
	if !a.canDrop(over) {
		over = ""
	}
	if over != d.over {
		d.over, d.since = over, a.now
	}
}

// springLoad: pausing on a folder while dragging opens it
func (a *App) springLoad() {
	d := a.drag
	if d == nil || d.over == "" || !isReal(d.over) {
		return
	}
	a.again = true
	if a.now.Sub(d.since) < 900*time.Millisecond {
		return
	}
	p := a.pane()
	for _, q := range a.tabs[a.tab].panes {
		if q != nil && q.area.has(a.mx, a.my) {
			p = q
		}
	}
	d.since = a.now.Add(time.Hour)
	if p.loc != d.over {
		a.goTo(p, d.over, "enter")
	}
}

func (a *App) release(ev Event) {
	q, d := a.press, a.drag
	a.press, a.drag = nil, nil
	if d != nil {
		if d.over == lTrash {
			a.doTrash(d.paths)
		} else if d.over != "" {
			a.transfer(d.paths, d.over, !(d.ctrl || ev.ctrl))
		}
		return
	}
	if q != nil && q.i >= 0 && q.keep {
		q.p.sel = map[string]bool{}
	}
	if q != nil && q.i >= 0 && a.cfg.OneClick && q.i < len(q.p.items) {
		a.openEntry(q.p, q.p.items[q.i])
		return
	}
	if q != nil && q.i < 0 && !q.band {
		q.p.cur = -1
	}
}
