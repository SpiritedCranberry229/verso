package main

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

func (a *App) hot(r Rect, tip string, click func(Event)) {
	a.hots = append(a.hots, Hot{r: r, tip: keyText(tip), click: click})
}
func (a *App) over(r Rect) bool { return a.hover && a.drag == nil && r.has(a.mx, a.my) }

// button: a clickable label on one row. Returns the next x.
func (a *App) button(x, y int, label, tip string, on bool, fn func(Event)) int {
	t, b := a.th, a.buf
	id, label := signed(label)
	w := strW(label) + 2
	if id != "" {
		if w += 2; label != "" {
			w++
		}
	}
	r := Rect{x, y, w, 1}
	bg, fg := Color(0), t.fg
	if on {
		bg, fg = t.accent, onColor(t.accent)
	}
	if fn == nil {
		fg = t.line
	} else {
		if a.over(r) {
			bg = t.hover
			if on {
				bg = mix(t.accent, t.fg, .25)
			}
		}
		a.hot(r, tip, fn)
	}
	if id != "" {
		b.fill(r, bg)
		a.sign(x+1, y, id, fg)
		b.text(x+4, y, label, fg, bg, 0)
		return x + w
	}
	b.text(x, y, " "+label+" ", fg, bg, 0)
	return x + w
}

func (a *App) draw() {
	b, t := a.buf, a.th
	a.hots = a.hots[:0]
	a.hover = len(a.modals) == 0 && a.cmd == nil
	if a.w < 40 || a.h < 12 {
		b.center(Rect{0, 0, a.w, a.h}, a.h/2, T("Make the window a bit larger"), t.fg, 0, 0)
		return
	}
	ph := a.panelH()
	if st := a.stage(); st != nil {
		r := Rect{0, 1, a.w, a.h - 1 - ph}
		if a.fullOn {
			r = Rect{0, 0, a.w, a.h}
		} else {
			a.drawTabs()
		}
		b.within(r, 1, func() { st.draw(a, r) })
		if ph > 0 {
			a.drawMusic(Rect{0, a.h - ph, a.w, ph})
		}
		a.drawTop()
		return
	}
	a.drawTabs()
	a.drawToolbar()
	body := Rect{0, 3, a.w, a.h - 4 - ph}
	sw, iw := 0.0, 0.0
	if !a.cfg.NoSide && a.w >= 72 {
		sw = 23
	}
	if a.cfg.Advanced && a.cfg.Info && a.w >= 112 {
		iw = 34
	}
	side := int(math.Round(a.spring("side", sw, 16)))
	info := int(math.Round(a.spring("info", iw, 16)))
	if side > 0 {
		b.within(Rect{0, body.y, side, body.h}, 1, func() { a.drawSide(Rect{side - 23, body.y, 23, body.h}) })
	}
	main := Rect{side, body.y, a.w - side - info, body.h}
	tb := a.tabs[a.tab]
	sp := 0.0
	if tb.split {
		sp = 1
	}
	s := a.spring(fmt.Sprintf("split%d", a.tab), sp, 16)
	// tab change: the content slides in
	if k := a.prog(a.tabAt, a.ms(200)); k < 1 {
		main.x += int((1 - easeOut(k)) * 10 * float64(a.tabDir))
	}
	b.within(Rect{side, body.y, a.w - side - info, body.h}, 1, func() {
		if s > 0 && tb.panes[1-tb.active] != nil {
			w0 := main.w - int(float64(main.w)*s/2)
			if s == 1 {
				w0 = main.w / 2
			}
			lw := w0
			if tb.active == 1 && s < 1 {
				lw = main.w - w0
			}
			a.drawPane(tb.panes[0], Rect{main.x, main.y, lw, main.h}, tb.active == 0, 0)
			a.drawPane(tb.panes[1], Rect{main.x + lw, main.y, main.w - lw, main.h}, tb.active == 1, 1)
			for y := main.y; y < main.y+main.h; y++ {
				b.set(main.x+lw-1, y, '│', t.line, 0)
			}
		} else {
			a.drawPane(tb.pane(), main, true, tb.active)
		}
	})
	if info > 0 {
		b.within(Rect{a.w - info, body.y, info, body.h}, 1, func() { a.drawInfo(Rect{a.w - info, body.y, 34, body.h}) })
	}
	if ph > 0 {
		a.drawMusic(Rect{0, a.h - 1 - ph, a.w, ph})
	}
	a.drawStatus()
	a.drawTop()
}

// drawTop: messages, commands and sheets, above everything else.
func (a *App) drawTop() {
	a.drawToasts()
	if a.cmd != nil {
		a.hover = len(a.modals) == 0
		a.cmd.draw(a)
	}
	for i, m := range a.modals {
		a.hover = i == len(a.modals)-1
		a.hots = a.hots[:0]
		m.draw(a)
	}
	a.springLoad()
	a.drawDrag()
	a.drawTip()
	for p, f := range a.flash {
		if a.now.Sub(f).Seconds() > 1.2 {
			delete(a.flash, p)
		} else {
			a.again = true
		}
	}
}

func (a *App) drawTabs() {
	b, t := a.buf, a.th
	b.fill(Rect{0, 0, a.w, 1}, t.panel)
	// basic / advanced switch
	const mw = 23
	mx := a.w - mw
	gear := Rect{a.w - 4, 0, 3, 1}
	if a.over(gear) {
		b.fill(gear, t.hover)
	}
	a.mini(a.w-3, 0, "gear", t.dim)
	a.hot(gear, T("Settings (Ctrl+,)"), func(Event) { a.push(&Settings{}) })
	k := 0.0
	if a.cfg.Advanced {
		k = 1
	}
	pos := a.spring("mode", k, 14)
	n1, n2 := strW(T("Basic"))+2, strW(T("Advanced"))+2
	sx := mx + 18 - n1 - n2
	b.fill(Rect{sx, 0, n1 + n2, 1}, t.hover)
	x0 := sx + int(math.Round(pos*float64(n1)))
	x1 := sx + n1 + int(math.Round(pos*float64(n2)))
	b.fill(Rect{x0, 0, x1 - x0, 1}, t.accent)
	i := 0
	for _, s := range " " + T("Basic") + "  " + T("Advanced") {
		if s != ' ' {
			fg := t.dim
			if sx+i >= x0 && sx+i < x1 {
				fg = onColor(t.accent)
			}
			b.set(sx+i, 0, s, fg, 0)
		}
		i++
	}
	a.hot(Rect{sx, 0, n1, 1}, T("Basic mode: simple, with buttons and icons"), func(Event) { a.setMode(false) })
	a.hot(Rect{sx + n1, 0, n2, 1}, T("Advanced mode: details, git, shortcuts"), func(Event) { a.setMode(true) })

	x := 1
	avail := mx - 5
	w := min(26, max(8, avail/len(a.tabs)))
	for i, tb := range a.tabs {
		if x+w > mx-3 {
			break
		}
		r := Rect{x, 0, w, 1}
		bg, fg := t.panel, t.dim
		if i == a.tab {
			bg, fg = t.bg, t.fg
		} else if a.over(r) {
			bg = t.hover
		}
		b.fill(r, bg)
		a.tabIcon(x+1, tb)
		b.text(x+4, 0, fit(a.tabName(tb), w-7), fg, 0, 0)
		a.hot(r, "", func(ev Event) {
			if ev.btn == "middle" {
				a.closeTab(i)
			} else {
				a.setTab(i)
			}
		})
		if tb.stage == nil {
			a.hots[len(a.hots)-1].drop = tb.pane().loc
		}
		if i == a.tab || a.over(r) {
			c := Rect{x + w - 2, 0, 1, 1}
			cf := t.dim
			if a.over(c) {
				cf = t.red
			}
			b.set(c.x, 0, '×', cf, 0)
			a.hot(c, T("Close tab"), func(Event) { a.closeTab(i) })
		}
		x += w
	}
	a.button(x, 0, "@plus", T("New tab (Ctrl+T)"), false, func(Event) { a.addTab(a.tabLoc()) })
}
func (a *App) tabLoc() string {
	if l := a.pane().loc; isReal(l) {
		return l
	}
	return home
}

func (a *App) drawToolbar() {
	b, t := a.buf, a.th
	p := a.pane()
	y := 1
	cond := func(ok bool, fn func(Event)) func(Event) {
		if ok {
			return fn
		}
		return nil
	}
	x := 1
	x = a.button(x, y, "@left", T("Back (Alt+←)"), false, cond(p.hp > 0, func(Event) { a.back(p, -1) }))
	x = a.button(x, y, "@right", T("Forward (Alt+→)"), false, cond(p.hp < len(p.hist)-1, func(Event) { a.back(p, 1) }))
	x = a.button(x, y, "@up", T("Parent folder (Backspace)"), false, cond(p.loc != "/", func(Event) { a.up(p) }))
	x = a.button(x, y, "@reload", T("Refresh (Ctrl+R)"), false, func(Event) { a.sizes = map[string]int64{}; a.reload() })
	x++
	sw := min(34, a.w/4)
	pr := Rect{x, y, a.w - x - sw - 3, 1}
	sr := Rect{a.w - sw - 1, y, sw, 1}
	// path
	b.fill(pr, t.panel)
	if a.input != nil && a.input.id == "path" {
		a.input.draw(a, Rect{pr.x + 1, y, pr.w - 2, 1}, t.fg, t.panel)
	} else {
		a.hot(pr, T("Click to type a path (Ctrl+L)"), func(Event) { a.editPath() })
		a.crumbs(p, pr)
	}
	// bookmark star at the end of the path
	if isReal(p.loc) && (a.input == nil || a.input.id != "path") {
		st := Rect{pr.x + pr.w - 3, y, 3, 1}
		sc := t.dim
		if contains(a.cfg.Bookmarks, p.loc) {
			sc = cYellow
		} else if a.over(st) {
			sc = t.fg
		}
		a.mini(st.x, y, "star", sc)
		a.hot(st, a.bookLabel(p.loc)+" (Ctrl+D)", func(Event) { a.toggleBookmark(p.loc) })
	}
	// search
	sbg := t.panel
	if a.over(sr) {
		sbg = t.hover
	}
	b.fill(sr, sbg)
	b.text(sr.x+1, y, "⌕", t.accent, 0, Bold)
	if a.input != nil && a.input.id == "search" {
		b.fill(sr, t.hover)
		b.text(sr.x+1, y, "⌕", t.accent, 0, Bold)
		a.input.draw(a, Rect{sr.x + 3, y, sr.w - 4, 1}, t.fg, t.hover)
	} else {
		s, c := T("Search in here"), t.dim
		if p.query != "" {
			s, c = p.query, t.fg
		}
		b.text(sr.x+3, y, fit(s, sr.w-6), c, 0, 0)
		a.hot(sr, T("Filter here; Enter also searches the subfolders (Ctrl+F)"), func(Event) { a.startSearch() })
	}
	if p.query != "" || strings.HasPrefix(p.loc, "search:") {
		c := Rect{sr.x + sr.w - 2, y, 1, 1}
		b.set(c.x, y, '×', t.dim, 0)
		a.hot(c, T("Close the search"), func(Event) { a.endSearch() })
	}
	// actions
	y = 2
	x = 1
	tg := p.targets()
	some := len(tg) > 0
	lab := func(g, s string) string {
		if a.w < 100 && a.cfg.Advanced || a.w < 118 {
			return g
		}
		return g + " " + s
	}
	real := isReal(p.loc)
	if p.loc == lTrash {
		x = a.button(x, y, T("↶ Restore"), T("Puts the files back where they were"), false, cond(some, func(Event) { a.doRestore(p.targets()) }))
		x = a.button(x, y, T("× Delete forever"), "", false, cond(some, func(Event) { a.doDelete(p.targets()) }))
		x = a.button(x, y, T("Empty trash"), "", false, cond(len(p.all) > 0, func(Event) { a.emptyTrash() }))
	} else {
		x = a.button(x, y, lab("@plus", T("New")), T("New folder or file"), false, cond(real, func(ev Event) { a.newMenu(ev) }))
		x = a.button(x, y, lab("@copy", T("Copy")), T("Copy (Ctrl+C)"), false, cond(some, func(Event) { a.doCopy(false) }))
		x = a.button(x, y, lab("@cut", T("Cut")), T("Cut (Ctrl+X)"), false, cond(some && real, func(Event) { a.doCopy(true) }))
		x = a.button(x, y, lab("@paste", T("Paste")), T("Paste (Ctrl+V)"), false, cond(len(a.clip) > 0 && real, func(Event) { a.doPaste() }))
		x = a.button(x, y, lab("@rename", T("Rename")), T("Rename (F2)"), false, cond(some && !tg[0].arc, func(Event) { a.askRename() }))
		x = a.button(x, y, lab("@trash", T("Delete")), T("Move to trash (Del)"), false, cond(some && !tg[0].arc, func(Event) { a.doTrash(paths(p.targets())) }))
	}
	x = a.button(x, y, lab("@flip", T("Flip")), T("Flip the file and see its back (Tab)"), false, cond(some, func(Event) { a.showCard(p, p.current(), true) }))
	if len(a.undo) > 0 {
		x = a.button(x, y, "@undo", T("Undo: ")+a.undo[len(a.undo)-1].label+" (Ctrl+Z)", false, func(Event) { a.doUndo() })
	}
	// views, from the right
	nv := len(viewNames)
	if !a.cfg.Advanced {
		nv = 5
	}
	vx := a.w - 1 - nv*3
	if a.cfg.Advanced {
		vx -= 3
	}
	sortL := "↓ " + sortName(a.cfg.Sort)
	if a.cfg.Desc {
		sortL = "↑ " + sortName(a.cfg.Sort)
	}
	if sx := vx - strW(sortL) - 3; sx > x {
		a.button(sx, y, sortL, T("Sort by…"), false, func(ev Event) { a.sortMenu(ev.x, ev.y+1) })
	}
	for i := 0; i < nv; i++ {
		vx = a.button(vx, y, viewGlyph[i], T("View: ")+cmdWord(viewNames[i]), p.view == View(i), func(Event) { a.setView(a.pane(), View(i)) })
	}
	if a.cfg.Advanced {
		a.button(vx, y, "◨", T("Two folders side by side (F3)"), a.tabs[a.tab].split, func(Event) { a.toggleSplit() })
	}
}

func (a *App) crumbs(p *Pane, r Rect) {
	b, t := a.buf, a.th
	type seg struct{ name, loc string }
	var segs []seg
	loc := p.loc
	if strings.HasPrefix(loc, "arc:") {
		f, in := arcSplit(loc)
		cur := ""
		segs = append(segs, seg{filepath.Base(f), "arc:" + f + "!"})
		for _, s := range strings.Split(in, "/") {
			if s != "" {
				cur = strings.TrimPrefix(cur+"/"+s, "/")
				segs = append(segs, seg{s, "arc:" + f + "!" + cur})
			}
		}
		loc = filepath.Dir(f)
	} else if !isReal(loc) {
		segs = append(segs, seg{a.locName(loc), loc})
		loc = ""
	}
	var pre []seg
	for l := loc; l != ""; l = filepath.Dir(l) {
		if l == home || l == "/" {
			pre = append([]seg{{a.locName(l), l}}, pre...)
			break
		}
		pre = append([]seg{{filepath.Base(l), l}}, pre...)
	}
	segs = append(pre, segs...)
	tot := 0
	for _, s := range segs {
		tot += strW(s.name) + 3
	}
	skip := 0
	for tot > r.w-6 && skip < len(segs)-1 {
		tot -= strW(segs[skip].name) + 3
		skip++
	}
	x := r.x
	if skip > 0 {
		b.text(x+1, r.y, "…", t.dim, 0, 0)
		x += 2
	}
	for i := skip; i < len(segs); i++ {
		s := segs[i]
		nm := fit(s.name, r.w-6)
		sr := Rect{x, r.y, strW(nm) + 2, 1}
		fg, bg, at := t.dim, Color(0), uint8(0)
		if i == len(segs)-1 {
			fg, at = t.fg, Bold
		}
		if a.over(sr) || a.drag != nil && a.drag.over == s.loc && sr.has(a.mx, a.my) {
			bg, fg = t.hover, t.fg
		}
		b.text(x, r.y, " "+nm+" ", fg, bg, at)
		if i < len(segs)-1 {
			a.hot(sr, "", func(Event) {
				how := "jump"
				if inside(p.loc, s.loc) {
					how = "leave"
				}
				a.goTo(p, s.loc, how)
			})
			a.hots[len(a.hots)-1].drop = s.loc
			b.text(x+sr.w, r.y, "›", t.line, 0, 0)
		}
		x += sr.w + 1
	}
	if p.loading || p.scanning {
		a.spinner(r.x+r.w-6, r.y)
	}
}

// spinner: a small sheet spinning on itself
func (a *App) spinner(x, y int) {
	f := []string{"▐█▌", "▐▌ ", " │ ", " ▐▌"}
	i := int(a.now.UnixMilli()/110) % len(f)
	a.buf.text(x-1, y, f[i], a.th.accent, 0, 0)
	a.again = true
}

func (a *App) drawSide(r Rect) {
	b, t := a.buf, a.th
	b.fill(r, t.panel)
	cur := a.pane().loc
	rows := len(a.side)
	for _, s := range a.side {
		if s.bar {
			rows++
		}
		if s.head {
			rows++
		}
	}
	tight := rows > r.h
	if tight {
		rows = len(a.side)
	}
	most := max(0, rows-r.h)
	if a.sideFocus != a.sideSeen { // the keyboard moved: bring its row into view
		if a.sideSeen = a.sideFocus; a.sideFocus >= 0 && tight {
			top := a.sideFocus
			if top > 0 && a.side[top-1].head {
				top--
			}
			a.sideTop = max(a.sideFocus-r.h+1, min(a.sideTop, top))
		}
	}
	a.sideTop = max(0, min(most, a.sideTop))
	if most > 0 {
		a.hots = append(a.hots, Hot{r: r, wheel: func(d int) { a.sideTop += d * 3 }})
		defer func() {
			h := max(1, r.h*r.h/rows)
			y := r.y + (r.h-h)*a.sideTop/most
			for i := 0; i < h; i++ {
				b.set(r.x+r.w-1, y+i, '▐', mix(t.panel, t.dim, .45), 0)
			}
		}()
	}
	y := r.y - a.sideTop
	for i, s := range a.side {
		if y >= r.y+r.h {
			break
		}
		if y < r.y { // scrolled away
			y++
			continue
		}
		if s.head {
			if !tight && i > 0 {
				y++
			}
			b.text(r.x+2, y, s.label, t.dim, 0, 0)
			y++
			continue
		}
		rr := Rect{r.x, y, r.w, 1}
		if s.bar && !tight {
			rr.h = 2
		}
		bg := Color(0)
		on := s.loc != "" && s.loc == cur
		dropping := a.drag != nil && s.loc != "" && rr.has(a.mx, a.my) && a.canDrop(s.loc)
		hv := a.spring("s"+s.label+s.loc, map[bool]float64{true: 1}[on || a.over(rr) || dropping || a.sideFocus == i], 26)
		if hv > 0 {
			bg = mix(t.panel, t.hover, hv)
			b.fill(Rect{rr.x + 1, rr.y, rr.w - 2, rr.h}, bg)
		}
		if on || dropping {
			for k := 0; k < rr.h; k++ {
				b.set(rr.x+1, rr.y+k, '▌', t.accent, 0)
			}
		}
		if a.sideFocus == i {
			b.set(rr.x+rr.w-2, rr.y, '◂', t.accent, 0)
		}
		if s.col != 0 {
			b.text(r.x+3, y, "●", t.tag(s.loc[4:]), 0, 0)
		} else {
			a.sideIcon(r.x+3, y, s)
		}
		fg := t.fg
		if s.loc == "" || s.loc == lAddBook {
			fg = t.dim
		}
		led := 0
		if s.dev != "" && s.loc != "" {
			if led = a.driveLights(r.x+r.w-5, y, s.dev); led > 0 {
				led--
			}
		}
		b.text(r.x+6, y, fit(s.label, r.w-9-led), fg, 0, 0)
		if s.bar && !tight {
			a.bar(Rect{r.x + 6, y + 1, r.w - 9, 1}, s.used, t.accent, bg)
		}
		tip := tilde(s.loc)
		if s.loc == "" {
			tip = T("Mount ") + s.dev
		} else if !isReal(s.loc) {
			tip = ""
		}
		a.hots = append(a.hots, Hot{r: rr, tip: tip, drop: s.loc, click: func(ev Event) {
			if ev.btn == "middle" && s.loc != "" {
				a.addTab(s.loc)
				return
			}
			a.openSide(s)
		}, right: func(ev Event) { a.sideMenu(s, ev) }})
		y += rr.h
	}
}
func (a *App) openSide(s Side) {
	a.sideFocus = -1
	if s.loc == "" {
		a.mount(s.dev, true)
		return
	}
	if s.loc == lAddBook {
		a.toggleBookmark(a.bookTarget())
		return
	}
	a.goTo(a.pane(), s.loc, "jump")
}

func (a *App) bar(r Rect, v float64, c, bg Color) {
	t := a.th
	if v > .9 {
		c = t.red
	}
	n := v * float64(r.w*2)
	for i := 0; i < r.w; i++ {
		l, rr := float64(i*2) < n, float64(i*2+1) < n
		switch {
		case l && rr:
			a.buf.set(r.x+i, r.y, '━', c, bg)
		case l:
			a.buf.set(r.x+i, r.y, '╸', c, bg)
		default:
			a.buf.set(r.x+i, r.y, '─', t.line, bg)
		}
	}
}

// ---- file pane

func (a *App) geometry(p *Pane, r Rect) {
	keep := p.rects
	p.area, p.viewH, p.rects = r, r.h, nil
	switch p.view {
	case VIcons:
		z := [][2]int{{14, 6}, {17, 8}, {22, 11}, {30, 14}}[a.cfg.Zoom]
		p.cols = max(1, (r.w-2)/z[0])
		p.cw, p.ch = (r.w-2)/p.cols, z[1]
	case VCompact:
		p.cols = max(1, (r.w-2)/30)
		p.cw, p.ch = (r.w-2)/p.cols, 1
	case VList:
		p.cols, p.cw, p.ch = 1, r.w-1, 1
		p.viewH--
	case VColumns:
		p.cols, p.cw, p.ch = 1, r.w*36/100, 1
	case VGallery:
		p.cols, p.cw, p.ch = max(1, len(p.items)), 15, 6
	case VMap:
		p.cols, p.cw, p.ch = 1, 1, 1
		if mr := (Rect{r.x + 1, r.y, r.w - 2, r.h}); !p.mapOK || p.mapFor != mr {
			a.squarify(p, mr)
			p.mapOK, p.mapFor = true, mr
		} else {
			p.rects = keep
		}
	}
	n := (len(p.items) + p.cols - 1) / p.cols
	p.contentH = n * p.ch
	if p.view == VGallery || p.view == VMap {
		p.contentH = 0
	}
	if p.view == VIcons {
		p.contentH++
	}
}

func (p *Pane) place(i int) Rect {
	r := p.area
	sc := int(math.Round(p.scroll))
	switch p.view {
	case VIcons:
		return Rect{r.x + 1 + i%p.cols*p.cw, r.y + 1 + i/p.cols*p.ch - sc, p.cw, p.ch}
	case VCompact:
		return Rect{r.x + 1 + i%p.cols*p.cw, r.y + i/p.cols - sc, p.cw - 1, 1}
	case VList:
		return Rect{r.x, r.y + 1 + i - sc, p.cw, 1}
	case VColumns:
		return Rect{r.x + r.w*22/100, r.y + i - sc, p.cw, 1}
	case VGallery:
		return Rect{r.x + 1 + i*p.cw - sc, r.y + r.h - p.ch, p.cw, p.ch}
	}
	if i < len(p.rects) {
		return p.rects[i]
	}
	return Rect{}
}

func (a *App) drawPane(p *Pane, r Rect, active bool, side int) {
	b, t := a.buf, a.th
	if r.w < 6 || r.h < 3 {
		return
	}
	a.geometry(p, r)
	split := a.tabs[a.tab].split
	// smooth scrolling
	horiz := p.view == VGallery
	if p.follow && p.cur >= 0 && p.cur < len(p.items) {
		if horiz {
			c := p.cur*p.cw + p.cw/2 - r.w/2
			p.target = max(0, min(c, len(p.items)*p.cw-r.w+2))
		} else if p.contentH > 0 {
			y := p.cur / p.cols * p.ch
			m := 0
			if p.ch == 1 {
				m = min(2, p.viewH/4)
			}
			if y-m < p.target {
				p.target = y - m
			}
			if y+p.ch+m > p.target+p.viewH {
				p.target = y + p.ch + m - p.viewH
			}
		}
	}
	p.follow = false
	if !horiz {
		p.target = max(0, min(p.target, p.contentH-p.viewH))
	} else {
		p.target = max(0, min(p.target, len(p.items)*p.cw-r.w+2))
	}
	if d := float64(p.target) - p.scroll; math.Abs(d) < .6 || a.cfg.Anim == 0 || math.Abs(d) > 400 {
		p.scroll = float64(p.target)
	} else {
		p.scroll += d * (1 - math.Exp(-a.dt*22))
		a.again = true
	}
	// the whole area takes empty clicks, the wheel and drags
	a.hots = append(a.hots, Hot{r: r, drop: p.loc, click: func(ev Event) { a.pressPane(p, side, ev) }, right: func(ev Event) { a.rightPane(p, side, ev) },
		wheel: func(d int) {
			if horiz || p.view == VMap {
				a.moveCur(p, d)
			} else {
				p.target = max(0, min(p.target+d*3, p.contentH-p.viewH))
			}
		}})
	k := 1.0
	if p.tr != nil {
		if k = a.prog(p.tr.start, p.tr.dur); k >= 1 {
			p.tr = nil
		}
	}
	p.vis = p.vis[:0]
	b.within(r, 1, func() {
		if p.view == VColumns {
			a.drawMillerSides(p, k)
		}
		if p.view == VGallery {
			a.drawGalleryTop(p, k)
		}
		clip := r
		if p.view == VList {
			clip = Rect{r.x, r.y + 1, r.w, r.h - 1}
		}
		b.within(clip, 1, func() { a.drawItems(p, clip, k, active) })
		if p.view == VList {
			a.drawHeader(p, Rect{r.x, r.y, r.w, 1})
		}
		if len(p.items) == 0 && !p.loading && (p.tr == nil || p.tr.kind != "enter" || k > .6) {
			a.drawEmpty(p, r)
		}
		if p.contentH > p.viewH && p.viewH > 0 { // scroll bar
			top := r.y + r.h - p.viewH
			h := max(1, p.viewH*p.viewH/p.contentH)
			y := int(p.scroll / float64(p.contentH-p.viewH) * float64(p.viewH-h))
			sr := Rect{r.x + r.w - 1, top, 1, p.viewH}
			if split && side == 0 {
				sr.x--
			}
			for i := 0; i < h; i++ {
				b.set(sr.x, top+y+i, '▐', mix(t.line, t.dim, map[bool]float64{true: 1}[a.over(sr)]), 0)
			}
			a.hot(sr, "", func(ev Event) {
				p.target = (ev.y - top) * (p.contentH - p.viewH) / max(1, p.viewH-1)
			})
		}
		if split && active {
			for x := r.x; x < r.x+r.w-1; x++ {
				c := &b.c[r.y*b.w+min(b.w-1, max(0, x))]
				c.at |= Under
			}
		}
	})
	if a.press != nil && a.press.band && a.press.p == p {
		x0, y0, x1, y1 := min(a.press.x, a.mx), min(a.press.y, a.my), max(a.press.x, a.mx), max(a.press.y, a.my)
		b.within(r, 1, func() { b.tint(Rect{x0, y0, x1 - x0 + 1, y1 - y0 + 1}, t.accent, .28) })
	}
}

func (a *App) drawItems(p *Pane, clip Rect, k float64, active bool) {
	b := a.buf
	tr := p.tr
	first, last := 0, len(p.items)
	if p.view != VMap && p.view != VGallery && p.ch > 0 {
		first = max(0, int(p.scroll)/p.ch*p.cols-p.cols)
		last = min(last, (int(p.scroll)+p.viewH)/p.ch*p.cols+p.cols*2)
	}
	if p.view == VGallery {
		first = max(0, int(p.scroll)/p.cw-1)
		last = min(last, (int(p.scroll)+p.area.w)/p.cw+2)
	}
	// 1. what is leaving
	if tr != nil {
		if tr.here == nil {
			tr.here = make(map[string]bool, len(p.items))
			for _, e := range p.items {
				tr.here[e.path] = true
			}
		}
		for _, o := range tr.old {
			switch tr.kind {
			case "enter":
				if o.e.path != tr.path && k < .4 {
					a.drawItem(p, tr.oldV, o.e, -1, o.r, 1-k/.4, active)
				}
			case "leave":
				if k < .55 {
					dst := Rect{p.area.x + p.area.w/2, p.area.y + p.area.h/2, o.r.w, o.r.h}
					if p.cur >= 0 && p.cur < len(p.items) {
						d := p.place(p.cur)
						dst.x, dst.y = d.x+d.w/2-o.r.w/2, d.y+d.h/2-o.r.h/2
						if p.view != VIcons {
							dst.x = d.x
						}
					}
					e := easeInOut(k / .55)
					a.drawItem(p, tr.oldV, o.e, -1, lerpRect(o.r, dst, e), 1-e*.9, active)
				}
			case "morph":
				if !tr.here[o.e.path] { // falls away
					q := o.r
					q.y += int(k * k * 4)
					a.drawItem(p, tr.oldV, o.e, -1, q, 1-k, active)
				}
			}
		}
	}
	// 2. the items that are here
	for i := first; i < last; i++ {
		e, r := p.items[i], p.place(i)
		if p.view == VMap && (r.w < 1 || r.h < 1) {
			continue
		}
		al := 1.0
		q := r
		if tr != nil {
			switch tr.kind {
			case "enter":
				o := tr.origin
				o.x, o.y = o.x+o.w/2-r.w/2, o.y+o.h/2-r.h/2
				if p.view == VList || p.view == VCompact || p.view == VColumns {
					o.x = r.x
				}
				d := .22 + .28*float64(i-first)/float64(max(1, last-first))
				kk := easeOut((k - d) / (1 - d) * 1.15)
				q, al = lerpRect(Rect{o.x, o.y, r.w, r.h}, r, kk), clamp01(kk*1.6)
				if kk <= 0 {
					al = 0
				}
			case "leave":
				al = clamp01(k*2 - .4)
				if e.path == tr.path || i == p.cur {
					al = clamp01(k * 4)
				}
			case "morph":
				if f, ok := tr.from[e.path]; ok {
					if tr.oldV != p.view {
						f.w, f.h = r.w, r.h
					}
					q = lerpRect(f, r, easeOut(k))
				} else {
					al = easeOut(k)
					q.y += int((1 - al) * 2)
				}
			}
		}
		p.vis = append(p.vis, placed{e, i, r})
		if al > .03 {
			a.drawItem(p, p.view, e, i, q, al, active)
		}
	}
	// 3. the opening folder, above everything
	if tr != nil && tr.kind == "enter" && k < .75 {
		o := tr.origin
		w, h := 12, 6
		if tr.oldV == VIcons && len(tr.old) > 0 {
			z := iconSizes[a.cfg.Zoom]
			w, h = z[0], z[1]
		}
		grow := easeOut(k / .75)
		w, h = w+int(grow*6)/2*2, h+int(grow*3)
		op := easeOut(k / .35)
		cx, cy := o.x+o.w/2, o.y+h/2
		if tr.oldV != VIcons {
			cx, cy = p.area.x+p.area.w/2, max(p.area.y+h/2, min(p.area.y+p.area.h-h/2-1, o.y))
		} else {
			cy = o.y + (h-int(grow*3))/2
		}
		b.within(clip, 1-easeInOut((k-.4)/.35), func() {
			a.lay(cx-w/2, cy-h/2, a.icon(&Entry{path: tr.path, isDir: true, kind: KDir, nItems: map[bool]int{true: 0, false: 1}[tr.empty], look: tr.look}, parseLook(tr.look), w, h, op))
		})
	}
}

var iconSizes = [][2]int{{8, 4}, {10, 5}, {14, 7}, {22, 10}}

// folder opening: ajar under the mouse, wide open when something is dragged over it
func (a *App) openness(e *Entry, cur, hov bool) float64 {
	if !e.isDir {
		return 0
	}
	to := 0.0
	if cur {
		to = .28
	}
	if hov {
		to = .6
	}
	if a.drag != nil && a.drag.over == e.path {
		to = 1
	}
	return a.spring("o:"+e.path, to, 18)
}

func (a *App) isCut(e *Entry) bool { return a.cut && contains(a.clip, e.path) }

func (a *App) drawItem(p *Pane, v View, e *Entry, i int, r Rect, alpha float64, active bool) {
	b, t := a.buf, a.th
	live := i >= 0
	cur := live && i == p.cur
	sel := live && p.sel[e.path]
	hov := live && a.over(r) && p.tr == nil && p.area.has(a.mx, a.my)
	drop := a.drag != nil && a.drag.over == e.path && live
	if a.isCut(e) || a.drag != nil && contains(a.drag.paths, e.path) && a.drag.from == p {
		alpha *= .5
	}
	hidden := e.hidden()
	name := t.fg
	if hidden {
		name = t.dim
	}
	if e.kind == KBroken {
		name = t.red
	}
	if c, ok := a.compared[e.path]; ok {
		name = c
	}
	bg := Color(0)
	if hov {
		bg = mix(t.bg, t.hover, .55)
	}
	if sel {
		bg = mix(t.bg, t.accent, .30)
	}
	if cur {
		bg = t.hover
		if sel {
			bg = mix(t.bg, t.accent, .42)
		}
		if !active {
			bg = mix(t.bg, bg, .5)
		}
	}
	if drop {
		bg = mix(t.bg, t.accent, .5)
	}
	if f, ok := a.flash[e.path]; ok { // just arrived: a flash
		z := 1 - clamp01(a.now.Sub(f).Seconds()/1.1)
		base := bg
		if base == 0 {
			base = t.bg
		}
		bg = mix(base, t.accent, z*.45)
	}
	b.within(b.clip, alpha, func() {
		switch v {
		case VIcons:
			a.itemIcon(p, e, r, bg, name, cur, sel, hov)
		case VGallery:
			a.itemStrip(p, e, r, bg, name, cur)
		case VMap:
			a.itemMap(p, e, r, cur, hov, sel)
		default:
			a.itemRow(p, v, e, r, bg, name, cur, sel, hov)
		}
	})
}

func (a *App) itemIcon(p *Pane, e *Entry, r Rect, bg, name Color, cur, sel, hov bool) {
	b, t := a.buf, a.th
	z := iconSizes[a.cfg.Zoom]
	lines := 2
	if a.cfg.Zoom == 0 {
		lines = 1
	}
	in := Rect{r.x + 1, r.y, r.w - 1, r.h - 1}
	if bg != 0 {
		b.fill(in, bg)
	}
	ix := r.x + (r.w+1-z[0])/2
	a.lay(ix, r.y, a.art(p, e, z[0], z[1], a.openness(e, cur, hov)))
	lk := a.lookOf(e)
	if pv := a.pv[e.path]; a.hasBand(e, lk) && !(lk.sym == "" && pv != nil && pv.img != nil && thumbable(e)) {
		c := lk.color
		if c == 0 {
			c = a.kindCol(e.kind)
		}
		x := strings.ToUpper(e.ext())
		row := r.y + int(math.Round(float64(z[1])*.77-.5))
		b.text(ix+(z[0]-strW(x))/2, row, x, onColor(c), 0, Bold)
	}
	ny := r.y + z[1]
	for i, l := range wrapName(e.name, in.w-2, lines) {
		at := uint8(0)
		if cur {
			at = Bold
		}
		b.center(Rect{in.x + 1, 0, in.w - 2, 1}, ny+i, l, name, 0, at)
	}
	if sel || hov {
		g, c := '+', t.accent
		if sel {
			g = '✓'
		}
		b.put(in.x, r.y, g, "", onColor(c), c, Bold, 1)
	}
	for i, tg := range e.tags {
		if i < 3 {
			b.set(in.x+in.w-1-i, r.y, '●', t.tag(tg), 0)
		}
	}
	if e.isLink {
		b.set(ix, r.y+z[1]-1, '↗', t.accent, t.bg)
	}
	if s := a.gitOf(p, e); s != "" {
		b.set(in.x+in.w-1, r.y+z[1]-1, []rune(s)[0], a.gitCol(s), 0)
	}
}

func (a *App) gitOf(p *Pane, e *Entry) string {
	if p.git == nil || !a.cfg.Advanced {
		return ""
	}
	return p.git.st[e.path]
}
func (a *App) gitCol(s string) Color {
	switch s {
	case "?", "A":
		return a.th.green
	case "D", "U":
		return a.th.red
	}
	return a.th.yellow
}

type column struct {
	id, label string
	w         int
	right     bool
}

func (a *App) columns(p *Pane, w int) (cols []column, nameW int) {
	add := func(c column, need int) {
		if w > need {
			cols = append(cols, c)
		}
	}
	noted := !isReal(p.loc) && !strings.HasPrefix(p.loc, "arc:")
	if noted {
		add(column{"note", T("Location"), max(14, w*34/100), false}, 50)
	}
	add(column{"size", T("Size"), 12, true}, 34)
	add(column{"date", T("Modified"), 14, false}, 52)
	if a.cfg.Advanced {
		if !noted {
			add(column{"perm", T("Permissions"), 11, false}, 74)
			add(column{"own", T("Owner"), 13, false}, 96)
		}
		add(column{"type", T("Kind"), 15, false}, 116)
	} else {
		add(column{"type", T("Kind"), 18, false}, 74)
	}
	nameW = w - 3
	for _, c := range cols {
		nameW -= c.w + 2
	}
	return
}

func (a *App) drawHeader(p *Pane, r Rect) {
	b, t := a.buf, a.th
	b.fill(r, t.bg)
	cols, nw := a.columns(p, p.cw)
	h := func(x, w int, id, label string, right bool) {
		s := label
		if a.cfg.Sort == id {
			s += map[bool]string{false: " ↓", true: " ↑"}[a.cfg.Desc]
		}
		hr := Rect{x, r.y, w, 1}
		fg := t.dim
		if a.cfg.Sort == id {
			fg = t.accent
		}
		if a.over(hr) {
			fg = t.fg
		}
		if right {
			b.right(x+w, r.y, s, fg, 0, 0)
		} else {
			b.text(x, r.y, fit(s, w), fg, 0, 0)
		}
		if id == "name" || id == "size" || id == "date" || id == "type" {
			a.hot(hr, T("Sort by ")+strings.ToLower(label), func(Event) { a.setSort(id) })
		}
	}
	h(r.x+5, nw-3, "name", T("Name"), false)
	x := r.x + 3 + nw
	for _, c := range cols {
		h(x, c.w, c.id, c.label, c.right)
		x += c.w + 2
	}
}

func (a *App) sizeText(e *Entry) string {
	if e.isDir {
		if s, ok := a.sizes[e.path]; ok {
			return human(s)
		}
		switch {
		case a.sizing[e.path]:
			return T("counting…")
		case e.nItems == -2:
			return T("protected")
		case e.nItems < 0:
			return ""
		}
		return plural(e.nItems, T("entry"), T("entries"))
	}
	return human(e.size)
}

func (a *App) itemRow(p *Pane, v View, e *Entry, r Rect, bg, name Color, cur, sel, hov bool) {
	b, t := a.buf, a.th
	if bg != 0 {
		b.fill(Rect{r.x + 1, r.y, r.w - 1, 1}, bg)
	}
	if cur {
		b.set(r.x+1, r.y, '▌', t.accent, 0)
	}
	x := r.x + 2
	if sel {
		b.set(r.x+1, r.y, '✓', t.accent, 0)
	}
	nw := r.w - 3
	var cols []column
	if v == VList {
		cols, nw = a.columns(p, p.cw)
		x += e.depth * 2
		if e.isDir && e.trash == nil && !e.arc {
			g := '▸'
			if _, ok := p.open[e.path]; ok {
				g = '▾'
			}
			b.set(x, r.y, g, t.dim, 0)
		}
		x += 2
		nw -= 2 + e.depth*2
	}
	a.miniItem(x, r.y, e, a.openness(e, cur, hov) > .45)
	x += 3
	nw -= 4
	badge := 0
	if s := a.gitOf(p, e); s != "" {
		badge += 2
		b.text(x+nw-1, r.y, s, a.gitCol(s), 0, Bold)
	}
	for i, tg := range e.tags {
		if i < 3 {
			b.set(x+nw-1-badge, r.y, '●', t.tag(tg), 0)
			badge++
		}
	}
	if badge > 0 {
		badge++
	}
	at := uint8(0)
	if e.isDir {
		at = Bold
	}
	nx := b.text(x, r.y, fitName(e.name, nw-badge), name, 0, at)
	if e.isLink && nx+4 < x+nw-badge {
		b.text(nx, r.y, fit(" → "+e.target, x+nw-badge-nx), t.dim, 0, Italic)
	}
	if v == VColumns && e.isDir {
		b.set(r.x+r.w-2, r.y, '›', t.dim, 0)
	}
	if v != VList {
		return
	}
	_, w0 := a.columns(p, p.cw)
	x = r.x + 3 + w0
	for _, c := range cols {
		s, fg := "", t.dim
		switch c.id {
		case "size":
			s = a.sizeText(e)
			if !e.isDir && e.size > 100e6 {
				fg = t.orange
			}
		case "date":
			s = when(e.mtime)
			if a.now.Sub(e.mtime).Hours() < 24 {
				fg = mix(t.dim, t.green, .7)
			}
		case "type":
			s = T(kindNames[e.kind])
		case "note":
			s = e.note
		case "own":
			s = idName(e.uid, false) + ":" + idName(e.gid, true)
		case "perm":
			for j, ch := range permString(e.mode) {
				cc := t.line
				switch ch {
				case 'r':
					cc = t.yellow
				case 'w':
					cc = t.red
				case 'x', 's', 't':
					cc = t.green
				case 'd', 'l':
					cc = t.accent
				}
				b.set(x+j, r.y, ch, cc, 0)
			}
			x += c.w + 2
			continue
		}
		if c.right {
			b.right(x+c.w, r.y, fit(s, c.w), fg, 0, 0)
		} else {
			b.text(x, r.y, fit(s, c.w), fg, 0, 0)
		}
		x += c.w + 2
	}
}

func (a *App) itemStrip(p *Pane, e *Entry, r Rect, bg, name Color, cur bool) {
	b := a.buf
	if bg != 0 {
		b.fill(Rect{r.x, r.y, r.w - 1, r.h}, bg)
	}
	a.lay(r.x+(r.w-1-8)/2, r.y, a.art(p, e, 8, 4, a.openness(e, cur, a.over(r))))
	b.center(Rect{r.x, 0, r.w - 1, 1}, r.y+4, fitName(e.name, r.w-2), name, 0, 0)
	if cur {
		for x := r.x; x < r.x+r.w-1; x++ {
			b.set(x, r.y+5, '▀', a.th.accent, 0)
		}
	}
}

func (a *App) drawGalleryTop(p *Pane, k float64) {
	e := p.current()
	if e == nil {
		return
	}
	r := p.area
	h := r.h - p.ch - 2
	if h < 4 {
		return
	}
	al := 1.0
	if p.tr != nil {
		al = k
	}
	a.buf.within(r, al, func() {
		a.bigPreview(e, Rect{r.x + 2, r.y, r.w - 4, h}, 0)
		a.buf.center(r, r.y+h, e.name, a.th.fg, 0, Bold)
	})
	a.hot(Rect{r.x, r.y, r.w, h}, "", func(Event) { a.showCard(p, e, false) })
}

// bigPreview draws an image, text or a listing inside a box. Returns the number of lines available.
func (a *App) bigPreview(e *Entry, r Rect, scroll int) int {
	b, t := a.buf, a.th
	pv := a.preview(e)
	if !pv.ready {
		a.spinner(r.x+r.w/2, r.y+r.h/2)
		return 0
	}
	if pv.img != nil {
		a.lay(r.x, r.y, a.imgPix(e.path, a.sharp(e, pv.img, r), r.w, r.h))
		return 0
	}
	if len(pv.lines) > 0 {
		x := r.x
		if pv.code {
			x += 5
		}
		for i := 0; i < r.h && i+scroll < len(pv.lines); i++ {
			if pv.code {
				b.right(r.x+4, r.y+i, fmt.Sprint(i+scroll+1), t.line, 0, 0)
			}
			cx := x
			for _, s := range pv.lines[i+scroll] {
				if s.e != nil && cx+2 < r.x+r.w {
					a.miniItem(cx, r.y+i, s.e, false)
				}
				at := uint8(0)
				if s.b {
					at = Bold
				}
				b.within(Rect{x, r.y, r.x + r.w - x, r.h}, 1, func() { cx = b.text(cx, r.y+i, s.s, t.span(s.c), 0, at) })
				if cx > r.x+r.w {
					break
				}
			}
		}
		return len(pv.lines)
	}
	w := min(30, r.w)
	h := min(w/2, r.h-2-len(pv.info))
	if h > 3 {
		w = h * 2
		a.lay(r.x+(r.w-w)/2, r.y+(r.h-h-2-len(pv.info))/2, a.art(nil, e, w, h, .4))
	}
	y := r.y + (r.h+max(0, h)-len(pv.info))/2
	if pv.err != "" {
		b.center(r, min(y, r.y+r.h-1), pv.err, t.dim, 0, 0)
	}
	for i, l := range pv.info {
		b.center(r, y+i, l[0]+": "+l[1], t.dim, 0, 0)
	}
	return 0
}

func (a *App) drawMillerSides(p *Pane, k float64) {
	b, t := a.buf, a.th
	r := p.area
	lw := r.w * 22 / 100
	mid := r.x + lw + p.cw
	l := make([]*Entry, 0, len(p.parent))
	for _, e := range p.parent {
		if !e.hidden() || a.cfg.Hidden || e.path == p.loc {
			l = append(l, e)
		}
	}
	sortEntries(l, a.cfg.Sort, a.cfg.Desc, a.sizes)
	at := 0
	for i, e := range l {
		if e.path == p.loc {
			at = i
		}
	}
	off := max(0, min(at-r.h/2, len(l)-r.h))
	for i := off; i < len(l) && i-off < r.h; i++ {
		e := l[i]
		rr := Rect{r.x, r.y + i - off, lw - 1, 1}
		bg, fg := Color(0), t.dim
		if e.path == p.loc {
			bg, fg = t.hover, t.fg
		} else if a.over(rr) {
			bg = t.panel
		}
		if bg != 0 {
			b.fill(Rect{rr.x + 1, rr.y, rr.w - 1, 1}, bg)
		}
		a.miniItem(rr.x+2, rr.y, e, e.path == p.loc)
		b.text(rr.x+5, rr.y, fitName(e.name, rr.w-6), fg, 0, 0)
		a.hot(rr, "", func(Event) {
			if e.isDir {
				a.goTo(p, e.path, "jump")
			} else {
				a.reveal(p, e.path)
			}
		})
	}
	for y := r.y; y < r.y+r.h; y++ {
		b.set(r.x+lw-1, y, '│', t.line, 0)
		b.set(mid, y, '│', t.line, 0)
	}
	if e := p.current(); e != nil && p.tr == nil {
		pr := Rect{mid + 2, r.y, r.x + r.w - mid - 3, r.h}
		if e.isDir {
			a.hot(pr, T("Go into ")+e.name, func(Event) { a.openEntry(p, e) })
		} else {
			a.hot(pr, "", func(Event) { a.showCard(p, e, false) })
		}
		b.within(pr, 1, func() { a.bigPreview(e, pr, 0) })
	}
}

// ---- space map

func (a *App) weight(e *Entry) float64 {
	if e.isDir {
		return float64(a.sizes[e.path])
	}
	return float64(e.size)
}
func (a *App) squarify(p *Pane, r Rect) {
	p.rects = make([]Rect, len(p.items))
	type it struct {
		i int
		w float64
	}
	var l []it
	tot := 0.0
	for i, e := range p.items {
		w := a.weight(e)
		tot += w
		l = append(l, it{i, w})
	}
	if tot == 0 || len(l) == 0 {
		for i := range l {
			l[i].w = 1
		}
		tot = float64(len(l))
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].w > l[j].w })
	// works in square units: a cell is twice as tall as wide
	x, y, w, h := float64(r.x), float64(r.y)*2, float64(r.w), float64(r.h)*2
	scale := w * h / math.Max(1, tot)
	for len(l) > 0 && w > .5 && h > .5 {
		side := math.Min(w, h)
		n, sum, best := 0, 0.0, math.MaxFloat64
		for n < len(l) {
			s := sum + l[n].w*scale
			if s <= 0 {
				break
			}
			mx, mn := l[0].w*scale, l[n].w*scale
			worst := math.Max(side*side*mx/(s*s), s*s/(side*side*math.Max(mn, 1e-9)))
			if worst > best {
				break
			}
			best, sum, n = worst, s, n+1
		}
		if n == 0 {
			break
		}
		th := sum / side
		o := 0.0
		for _, z := range l[:n] {
			ln := z.w * scale / th
			var fx, fy, fw, fh float64
			if w >= h {
				fx, fy, fw, fh = x, y+o, th, ln
			} else {
				fx, fy, fw, fh = x+o, y, ln, th
			}
			o += ln
			x0, y0 := int(math.Round(fx)), int(math.Round(fy/2))
			p.rects[z.i] = Rect{x0, y0, int(math.Round(fx+fw)) - x0, int(math.Round((fy+fh)/2)) - y0}
		}
		if w >= h {
			x, w = x+th, w-th
		} else {
			y, h = y+th, h-th
		}
		l = l[n:]
	}
}
func (a *App) itemMap(p *Pane, e *Entry, r Rect, cur, hov, sel bool) {
	b, t := a.buf, a.th
	if r.w < 1 || r.h < 1 {
		return
	}
	base := t.kind(e.kind)
	if e.isDir { // every folder has its own hue, stable by name
		h := 0
		for _, x := range e.name {
			h = h*31 + int(x)
		}
		base = []Color{t.fold, t.accent, t.green, t.violet, t.orange, t.red, t.yellow}[(h%7+7)%7]
	}
	c := mix(t.bg, base, .42)
	if hov {
		c = mix(t.bg, base, .55)
	}
	if cur || sel {
		c = mix(t.bg, base, .75)
	}
	in := r
	if r.w > 2 {
		in.w--
	}
	b.fill(in, c)
	if r.h > 1 { // thin gap between tiles
		for x := in.x; x < in.x+in.w; x++ {
			b.set(x, in.y+in.h-1, '▁', t.bg, c)
		}
	}
	fg := onColor(c)
	if in.w > 5 {
		b.text(in.x+1, in.y, fitName(e.name, in.w-2), fg, 0, Bold)
		if in.h > 2 {
			b.text(in.x+1, in.y+1, fit(a.sizeText(e), in.w-2), mix(c, fg, .75), 0, 0)
		}
	}
	if cur && in.w > 1 {
		for y := in.y; y < in.y+in.h; y++ {
			b.set(in.x, y, '▌', t.accent, 0)
		}
	}
}

func (a *App) drawEmpty(p *Pane, r Rect) {
	b, t := a.buf, a.th
	w, h := 18, 9
	y := r.y + (r.h-h-3)/2
	msg, sub := T("Empty folder"), T("Drag some files here, or press + New")
	switch {
	case p.scanning && p.loc == lTrash:
		msg, sub = T("Waking up the other drives…"), T("What is in their trash will show up here")
		a.spinner(r.x+r.w/2, y+h/2)
	case p.scanning:
		msg, sub = T("Searching…"), plural(p.scanned, T("item scanned"), T("items scanned"))
		a.spinner(r.x+r.w/2, y+h/2)
	case strings.HasPrefix(p.loc, "search:"):
		msg, sub = T("No results"), T("Try fewer words, or start from a folder higher up")
	case strings.HasPrefix(p.loc, "dupes:"):
		msg, sub = T("No duplicates"), T("Every file in here is unique")
	case p.query != "":
		msg, sub = T("Nothing here with “")+p.query+"”", T("Press Enter to search the subfolders too")
	case p.loc == lTrash:
		msg, sub = T("The trash is empty"), ""
	case p.loc == lRecent:
		msg, sub = T("Nothing yet"), T("The files you open will show up here")
	case strings.HasPrefix(p.loc, "tag:"):
		msg, sub = T("No file has this tag"), T("Right click a file, then Tags")
	case len(p.all) > 0:
		msg, sub = T("Only hidden files"), T("Show them with /hidden")
	}
	if y > r.y && !p.scanning {
		a.lay(r.x+(r.w-w)/2, y, a.folderPic(w, h, .8, mix(t.bg, a.kindCol(KDir), .55), false, ""))
	}
	b.center(r, max(r.y+1, y+h+1), msg, t.fg, 0, Bold)
	b.center(r, max(r.y+2, y+h+2), sub, t.dim, 0, 0)
}

// ---- side panel with the information

func (a *App) drawInfo(r Rect) {
	b, t := a.buf, a.th
	b.fill(r, t.panel)
	p := a.pane()
	e := p.current()
	if e != a.infoE {
		if a.infoE == nil || e == nil || a.infoE.path != e.path {
			a.infoOld, a.infoAt = a.infoE, a.now
		}
		a.infoE = e
	}
	if e == nil {
		return
	}
	in := r.inset(2, 1)
	ph := min(12, r.h/3)
	// the preview flips when the file changes
	face := func(x *Entry) *Buf {
		f := newBuf(in.w, ph, t.panel)
		if x != nil {
			ob := a.buf
			a.buf = f
			if x.isDir || x.kind == KText || x.kind == KCode || x.kind == KConfig {
				w := min(in.w, ph*2)
				a.lay((in.w-w)/2, 0, a.art(p, x, w, ph, .5))
			} else {
				a.bigPreview(x, Rect{0, 0, in.w, ph}, 0)
			}
			a.buf = ob
		}
		return f
	}
	k := a.prog(a.infoAt, a.ms(300))
	if k < 1 {
		b.flipDraw(face(a.infoOld), face(e), float64(in.x)+float64(in.w)/2, float64(in.y)+float64(ph)/2, math.Pi*easeInOut(k), 1)
	} else {
		f := face(e)
		b.flipDraw(f, f, float64(in.x)+float64(in.w)/2, float64(in.y)+float64(ph)/2, 0, 1)
	}
	a.hot(Rect{in.x, in.y, in.w, ph}, T("Enlarge"), func(Event) { a.showCard(p, e, false) })
	y := in.y + ph + 1
	for _, l := range wrapName(e.name, in.w, 2) {
		b.text(in.x, y, l, t.fg, 0, Bold)
		y++
	}
	b.text(in.x, y, T(kindNames[e.kind]), t.dim, 0, 0)
	y += 2
	row := func(k, v string) {
		if v == "" || y >= r.y+r.h-1 {
			return
		}
		b.text(in.x, y, k, t.dim, 0, 0)
		b.text(in.x+12, y, fit(v, in.w-12), t.fg, 0, 0)
		y++
	}
	if n := len(p.sel); n > 1 {
		var s int64
		for _, x := range p.targets() {
			s += int64(a.weight(x))
		}
		row(T("Selection"), plural(n, T("item"), T("items")))
		row(T("Total"), human(s))
		y++
	}
	row(T("Size"), a.sizeText(e))
	row(T("Modified"), when(e.mtime))
	if e.trash == nil && !e.arc {
		row(T("Permissions"), permString(e.mode)[1:]+" "+octal(e.mode))
		row(T("Of"), idName(e.uid, false)+":"+idName(e.gid, true))
	}
	if e.isLink {
		row(T("Points to"), e.target)
	}
	if e.note != "" {
		row(T("Where"), e.note)
	}
	if p.git != nil && p.git.branch != "" {
		row(T("Git branch"), p.git.branch)
	}
	if pv := a.pv[e.path]; pv != nil {
		for _, l := range pv.info {
			row(l[0], l[1])
		}
	}
	y++
	if y < r.y+r.h-3 && !e.arc && e.trash == nil {
		x := in.x
		for _, n := range tagNames {
			g := "○"
			if contains(e.tags, n) {
				g = "●"
			}
			hr := Rect{x, y, 2, 1}
			b.text(x, y, g, t.tag(n), 0, 0)
			a.hot(hr, T("Tag ")+T(n), func(Event) { a.toggleTag(p.targets(), n) })
			x += 3
		}
		y += 2
	}
	if pv := a.pv[e.path]; pv != nil && len(pv.lines) > 0 && y < r.y+r.h-3 && (e.isDir || e.kind == KText || e.kind == KCode || e.kind == KConfig) {
		b.within(Rect{in.x, y, in.w, r.y + r.h - y}, 1, func() { a.bigPreview(e, Rect{in.x, y, in.w, r.y + r.h - y}, 0) })
	} else if !e.isDir {
		a.preview(e)
	}
}

// ---- footer

func (a *App) drawStatus() {
	b, t := a.buf, a.th
	y := a.h - 1
	r := Rect{0, y, a.w, 1}
	b.fill(r, t.panel)
	p := a.pane()
	x := a.button(0, y, T("/ commands"), T("Type / to look for a command"), false, func(Event) { a.openCmd("/") })
	x++
	var s string
	nd, nf := 0, 0
	var sz int64
	for _, e := range p.items {
		if e.isDir {
			nd++
		} else {
			nf++
			sz += e.size
		}
	}
	if len(p.sel) > 0 {
		var ss int64
		tg := p.targets()
		for _, e := range tg {
			ss += int64(a.weight(e))
		}
		s = fmt.Sprintf("%s, %s", plural(len(tg), T("selected"), T("selected")), human(ss))
	} else {
		s = fmt.Sprintf("%s, %s", plural(nd, T("folder"), T("folders")), plural(nf, T("file"), T("files")))
		if nf > 0 {
			s += " (" + human(sz) + ")"
		}
	}
	if p.scanning && p.loc == lTrash {
		s = T("Waiting for the other drives")
	} else if p.scanning {
		s += T(", searching… ") + thousands(int64(p.scanned))
	}
	x = b.text(x, y, s, t.fg, 0, 0) + 2
	if p.git != nil && p.git.branch != "" {
		c, g := t.green, "⎇ "+p.git.branch
		if p.git.dirty > 0 {
			c, g = t.yellow, fmt.Sprintf("⎇ %s, %s", p.git.branch, plural(p.git.dirty, T("change"), T("changes")))
		}
		x = b.text(x, y, g, c, 0, 0) + 2
	}
	if a.typed != "" && a.now.Sub(a.typedAt).Seconds() < 1.2 {
		b.text(x, y, " "+a.typed+" ", onColor(t.accent), t.accent, Bold)
		a.again = true
	}
	// right: free space and tasks
	rx := a.w - 1
	loc := p.loc
	if !isReal(loc) {
		loc = home
	}
	if tot, free := a.space(loc); tot > 0 && a.w > 90 {
		s := human(int64(free)) + T(" free")
		rx = b.right(rx, y, s, t.dim, 0, 0) - 13
		a.bar(Rect{rx, y, 12, 1}, 1-float64(free)/float64(tot), t.accent, 0)
		rx -= 2
	}
	var act *Task
	n := 0
	for _, k := range a.tasks {
		if !k.finished {
			act = k
			n++
		}
	}
	if act != nil {
		f := a.spring("task", act.frac(), 10)
		s := act.title
		if n > 1 {
			s = plural(n, T("task"), T("tasks"))
		}
		s = fit(s, 40)
		tr := Rect{rx - strW(s) - 20, y, strW(s) + 20, 1}
		b.fill(Rect{tr.x - 2, y, tr.w + 2, 1}, t.hover)
		a.taskLight(tr.x-2, y, act)
		b.text(tr.x+1, y, s, t.fg, 0, 0)
		a.bar(Rect{tr.x + strW(s) + 3, y, 10, 1}, min(.899, f), t.green, 0)
		b.text(tr.x+strW(s)+14, y, fmt.Sprintf("%3d%%", int(f*100)), t.fg, 0, 0)
		a.hot(tr, T("Show the tasks"), func(Event) { a.push(&Tasks{}) })
		a.again = true
	} else {
		delete(a.springs, "task")
		if a.cfg.Advanced && a.w > 120 {
			b.right(rx, y, T("Space looks  Tab flips  ? keys"), t.dim, 0, 0)
		} else if a.w > 120 {
			b.right(rx, y, T("Space looks  Tab flips the file"), t.dim, 0, 0)
		}
	}
}

func (a *App) drawToasts() {
	b, t := a.buf, a.th
	y := a.h - 3 - a.panelH()
	keep := a.toasts[:0]
	for _, n := range a.toasts {
		if a.now.Sub(n.start).Seconds() < n.life {
			keep = append(keep, n)
		}
	}
	a.toasts = keep
	for i := len(a.toasts) - 1; i >= 0; i-- {
		n := a.toasts[i]
		age := a.now.Sub(n.start).Seconds()
		in := 1.0
		if d := a.ms(220); d > 0 {
			in = math.Min(easeBack(age/d), clamp01((n.life-age)/d))
			if age < d || n.life-age < d {
				a.again = true
			}
		}
		s := fit(n.text, a.w-20)
		w := strW(s) + 4
		if n.act != "" {
			w += strW(n.act) + 4
		}
		r := Rect{a.w - 1 - int(float64(w)*in), y - 1, w, 3}
		c := t.accent
		if n.bad {
			c = t.red
		}
		b.fill(r, t.hover)
		for k := 0; k < 3; k++ {
			b.set(r.x, r.y+k, '▌', c, 0)
		}
		b.text(r.x+2, y, s, t.fg, 0, 0)
		a.hot(r, "", func(Event) { n.life = 0 })
		if n.act != "" {
			a.button(r.x+w-strW(n.act)-3, y, n.act, "", true, func(Event) { n.life = 0; n.fn() })
		}
		y -= 4
		if y < 6 {
			break
		}
	}
}

func (a *App) drawDrag() {
	d := a.drag
	if d == nil || a.mx < 0 {
		return
	}
	b, t := a.buf, a.th
	w, h := 8, 4
	x, y := a.mx+1, a.my
	b.within(b.clip, .85, func() { a.lay(x, y, a.art(d.from, d.e, w, h, .2)) })
	if n := len(d.paths); n > 1 {
		b.text(x+w-1, y, fmt.Sprintf(" %d ", n), onColor(t.red), t.red, Bold)
	}
	s := T("Drop it on a folder")
	c := t.hover
	if d.over != "" {
		c = t.accent
		v := T("Move to ")
		if d.ctrl || d.arc {
			v = T("Copy to ")
		}
		s = v + a.locName(d.over)
		if d.over == lTrash {
			s = T("Move to trash")
		}
		if !d.ctrl && !d.arc && d.over != lTrash {
			s += T(" (Ctrl copies)")
		}
	}
	b.text(min(x, a.w-strW(s)-3), min(a.h-1, y+h), " "+s+" ", onColor(c), c, 0)
}

func (a *App) drawTip() {
	if a.grab != nil {
		if a.grabText != "" {
			s := " " + a.grabText + " "
			y := a.grab.r.y - 1
			if y < 0 {
				y = a.grab.r.y + 1
			}
			a.buf.text(max(0, min(a.mx-strW(s)/2, a.w-strW(s))), y, s, onColor(a.th.accent), a.th.accent, 0)
		}
		return
	}
	if a.drag != nil || a.press != nil || a.now.Sub(a.moveAt).Milliseconds() < 550 {
		if a.now.Sub(a.moveAt).Milliseconds() < 550 {
			a.again = true
		}
		return
	}
	if a.now.Sub(a.moveAt).Seconds() > 4 {
		return
	}
	for i := len(a.hots) - 1; i >= 0; i-- {
		h := a.hots[i]
		if !h.r.has(a.mx, a.my) {
			continue
		}
		if h.tip == "" {
			return
		}
		s := " " + fit(h.tip, a.w-6) + " "
		y := h.r.y + h.r.h
		if y >= a.h {
			y = h.r.y - 1
		}
		x := max(0, min(h.r.x, a.w-strW(s)-1))
		a.buf.text(x, y, s, a.th.ink, a.th.paper, 0)
		return
	}
}

func miniSym(e *Entry) string {
	if e.isDir {
		return "archive"
	}
	if s := kindSym[e.kind]; s != "" && s != "text" && s != "question" {
		return s
	}
	return "document"
}

func sortName(id string) string {
	return T(map[string]string{"name": "Name", "size": "Size", "date": "Date", "type": "Kind"}[id])
}

// sideIcon: every place has its own icon, bookmarks take the one of their folder.
func (a *App) sideIcon(x, y int, s Side) {
	sym, col := s.sym, Color(0)
	if isReal(s.loc) && s.dev == "" {
		lk := parseLook(s.look)
		if l, ok := a.cfg.Looks[s.loc]; ok {
			lk = parseLook(l)
		}
		if s.bm {
			if f := folderNames[strings.ToLower(filepath.Base(s.loc))]; f != "" {
				sym = f
			}
			col = hashCol(s.loc)
		}
		if lk.sym != "" {
			sym, col = lk.sym, 0
		}
		if lk.color != 0 {
			col = lk.color
		}
	}
	if s.loc == "" {
		col = a.th.dim
	}
	if a.cfg.SideMono {
		col = a.th.accent
	}
	a.mini(x, y, sym, col)
}
