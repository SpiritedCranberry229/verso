package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Card is the sheet: the preview in front, a postcard with the details on the back.
type Card struct {
	p        *Pane
	e        *Entry
	from     Rect
	start    time.Time // opening or closing
	closing  bool
	ang0     float64
	ang1     float64
	turn     time.Time
	slide    int // direction when moving to the next file
	slideAt  time.Time
	old      *Entry
	scroll   int
	lines    int
	focus    int // permission box, -1 = none
	birth    time.Time
	atime    time.Time
	sum      string
	summing  bool
	size     int64
	sizeN    int64
	sizeDone bool
	cancel   context.CancelFunc
	r        Rect
	noteIn   *Field
}

func (a *App) showCard(p *Pane, e *Entry, back bool) {
	if e == nil {
		return
	}
	for _, m := range a.modals {
		if _, ok := m.(*Card); ok {
			return
		}
	}
	c := &Card{p: p, focus: -1, start: a.now, turn: a.now, from: Rect{a.w / 2, a.h / 2, 8, 4}}
	for _, v := range p.vis {
		if v.e.path == e.path {
			c.from = v.r
			if p.view != VIcons {
				c.from.w = min(10, c.from.w)
			}
		}
	}
	if back {
		c.ang1 = math.Pi
	}
	c.load(a, e)
	a.push(c)
}

func (c *Card) load(a *App, e *Entry) {
	if c.cancel != nil {
		c.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.e, c.scroll, c.lines, c.focus, c.sum, c.summing, c.size, c.sizeN, c.sizeDone, c.noteIn = e, 0, 0, -1, "", false, 0, 0, false, nil
	c.birth, c.atime = time.Time{}, time.Time{}
	if e.arc {
		return
	}
	var st syscall.Stat_t
	if syscall.Stat(e.path, &st) == nil {
		c.atime = time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec))
	}
	go func() {
		if out, err := exec.Command("stat", "-L", "-c", "%W", "--", e.path).Output(); err == nil {
			if n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); n > 0 {
				a.post(func() {
					if c.e == e {
						c.birth = time.Unix(n, 0)
					}
				})
			}
		}
	}()
	if e.isDir {
		go func() {
			p := e.path
			if r, err := filepath.EvalSymlinks(p); err == nil {
				p = r
			}
			s, n := treeSize(ctx, p)
			a.post(func() {
				if c.e == e && ctx.Err() == nil {
					c.size, c.sizeN, c.sizeDone = s, n-1, true
					a.sizes[e.path] = s
				}
			})
		}()
	}
}

func (c *Card) angle(a *App) float64 {
	k := a.prog(c.turn, a.ms(560))
	return c.ang0 + (c.ang1-c.ang0)*easeInOut(k)
}
func (c *Card) isBack() bool { return math.Cos(c.ang1) < 0 }
func (c *Card) flip(a *App) {
	c.ang0 = c.angle(a)
	c.ang1 = math.Round(c.ang1/math.Pi)*math.Pi + math.Pi
	c.turn, c.focus = a.now, -1
}
func (c *Card) close(a *App) {
	if c.closing {
		return
	}
	c.closing, c.start = true, a.now
	c.cancel()
	for _, v := range c.p.vis {
		if v.e.path == c.e.path {
			c.from = v.r
			if c.p.view != VIcons {
				c.from.w = min(10, c.from.w)
			}
		}
	}
}

func (c *Card) step(a *App, d int) {
	n := c.p.cur + d
	if n < 0 || n >= len(c.p.items) {
		return
	}
	a.moveTo(c.p, n)
	c.old, c.slide, c.slideAt = c.e, d, a.now
	c.load(a, c.p.items[n])
}

func (c *Card) draw(a *App) {
	b, t := a.buf, a.th
	k := a.prog(c.start, a.ms(420))
	if c.closing {
		k = 1 - a.prog(c.start, a.ms(260))
		if k <= 0 {
			a.drop(c)
			return
		}
	}
	e := easeOut(k)
	b.tint(Rect{0, 0, b.w, b.h}, mix(t.bg, hex(0), .55), .55*e)
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { c.close(a) })
	w, h := min(92, a.w-6), min(27, a.h-4)
	c.r = Rect{(a.w - w) / 2, (a.h - h) / 2, w, h}
	ang := c.angle(a)
	sl := 1.0
	if c.old != nil {
		if sl = a.prog(c.slideAt, a.ms(240)); sl >= 1 {
			c.old = nil
		}
	}
	settled := k >= 1 && sl >= 1 && math.Abs(ang-c.ang1) < .002
	// the two faces are drawn apart and then projected
	face := func(back bool, x *Entry) *Buf {
		f := newBuf(w, h, t.panel)
		ob, oh := a.buf, a.hots
		a.buf, a.hots = f, nil
		omx, omy, ohv := a.mx, a.my, a.hover
		a.mx, a.my, a.hover = a.mx-c.r.x, a.my-c.r.y, a.hover && settled
		if back {
			c.drawBack(a, x)
		} else {
			c.drawFront(a, x)
		}
		nh := a.hots
		a.buf, a.hots, a.mx, a.my, a.hover = ob, oh, omx, omy, ohv
		if settled {
			for _, q := range nh {
				q.r.x, q.r.y = q.r.x+c.r.x, q.r.y+c.r.y
				a.hots = append(a.hots, q)
			}
		}
		return f
	}
	cx, cy := float64(c.r.x)+float64(w)/2, float64(c.r.y)+float64(h)/2
	fx, fy := float64(c.from.x)+float64(c.from.w)/2, float64(c.from.y)+float64(c.from.h)/2
	x, y := fx+(cx-fx)*e, fy+(cy-fy)*e
	if settled {
		b.shadow(c.r)
		a.hot(c.r, "", func(Event) {}) // clicks on the sheet do not close it
	}
	cos := math.Cos(ang)
	if c.old != nil {
		off := float64(c.slide) * float64(a.w) * .9
		z := easeOut(sl)
		fo, fn := face(cos < 0, c.old), face(cos < 0, c.e)
		b.flipDraw(fo, fo, x-off*z, y, 0, 1)
		b.flipDraw(fn, fn, x+off*(1-z), y, 0, 1)
		return
	}
	f := face(cos < 0, c.e)
	b.flipDraw(f, f, x, y, ang, .12+.88*e)
}

func (c *Card) drawFront(a *App, e *Entry) {
	b, t := a.buf, a.th
	W, H := b.w, b.h
	b.fill(Rect{0, 0, W, 1}, t.kind(e.kind))
	on := onColor(t.kind(e.kind))
	a.mini(2, 0, miniSym(e), on)
	b.text(5, 0, fitName(e.name, W-20), on, 0, Bold)
	x := W - 3
	b.set(x, 0, '×', on, 0)
	a.hot(Rect{x - 1, 0, 3, 1}, T("Close (Esc)"), func(Event) { c.close(a) })
	area := Rect{2, 2, W - 4, H - 5}
	a.hot(Rect{0, 1, W, H - 3}, "", func(Event) { c.flip(a) })
	a.hots[len(a.hots)-1].wheel = func(d int) { c.scrollBy(d * 3) }
	n := 0
	b.within(area, 1, func() { n = a.bigPreview(e, area, c.scroll) })
	c.lines = n
	if n > area.h {
		p := float64(c.scroll) / float64(max(1, n-area.h))
		b.set(W-1, 2+int(p*float64(area.h-1)), '▐', t.dim, 0)
	}
	y := H - 2
	x = 1
	x = a.button(x, y, T("⟲ Flip"), T("See the back (Tab)"), true, func(Event) { c.flip(a) }) + 1
	if !e.arc && e.trash == nil {
		x = a.button(x, y, T("Open"), T("Enter"), false, func(Event) { c.open(a) })
	}
	x = a.button(x, y, "◂", T("Previous"), false, func(Event) { c.step(a, -1) })
	x = a.button(x, y, "▸", T("Next"), false, func(Event) { c.step(a, 1) })
	s := a.sizeText(e)
	if s != "" {
		s += ", "
	}
	b.right(W-3, y, fit(s+when(e.mtime), W-x-6), t.dim, 0, 0)
}

func (c *Card) scrollBy(d int) {
	c.scroll = max(0, min(c.scroll+d, c.lines-(c.r.h-5)))
}

func (c *Card) open(a *App) {
	c.cancel()
	a.drop(c)
	a.openEntry(c.p, c.e)
}

func human2(n int64) string {
	if n < 1000 {
		return plural(int(n), T("bytes"), T("bytes"))
	}
	return human(n) + " (" + thousands(n) + T(" bytes)")
}

func (c *Card) drawBack(a *App, e *Entry) {
	b, t := a.buf, a.th
	W, H := b.w, b.h
	pap, ink := t.paper, t.ink
	if lum(pap) > .97 {
		pap = shade(pap, .97)
	}
	dim, rule := mix(ink, pap, .42), mix(ink, pap, .78)
	b.fill(Rect{0, 0, W, H}, pap)
	// air mail border
	red, blu := t.red, t.accent
	if t.light {
		blu = shade(t.accent, 1.1)
	}
	for x := 0; x < W; x++ {
		col := func(o int) Color {
			switch ((x + o) / 3) % 4 {
			case 0:
				return red
			case 2:
				return blu
			}
			return pap
		}
		b.set(x, 0, '▀', col(0), pap)
		b.set(x, H-1, '▄', col(2), pap)
	}
	for y := 0; y < H; y++ {
		cl := []Color{red, pap, blu, pap}[(y/2)%4]
		b.set(0, y, '▌', cl, pap)
		b.set(W-1, y, '▐', cl, pap)
	}
	b.set(W-3, 1, '×', dim, 0)
	a.hot(Rect{W - 4, 1, 3, 1}, T("Close (Esc)"), func(Event) { c.close(a) })
	a.hot(Rect{0, 1, W, H - 2}, "", func(Event) { c.flip(a) })

	wide := W >= 66
	rowEnd := H - 3 // in short windows the permissions get the room first
	if H < 24 && !e.arc && e.trash == nil {
		rowEnd = H - 7
	}
	stampW := 0
	if wide {
		stampW = 22
		// stamp: perforation and the file's picture
		sx, sy, sw, sh := W-stampW-2, 2, 16, 8
		tooth := mix(pap, t.kind(e.kind), .30)
		px := newPix(sw, sh)
		for y := 0; y < px.h; y++ {
			for x := 0; x < px.w; x++ {
				ed := x == 0 || x == px.w-1 || y == 0 || y == px.h-1
				if !ed || (x+y)%2 == 0 {
					px.p[y*px.w+x] = tooth
				}
			}
		}
		b.blit(sx+3, sy, px)
		a.lay(sx+5, sy+1, a.art(c.p, e, 12, 6, .7))
		// postmark with the modification date
		mw, mh := 15, 7
		mx, my := sx-7, sy+3
		ring := render(mw, mh, func(u, v float64) Color {
			dx, dy := (u-.5)*float64(mw), (v-.5)*float64(mh)*2
			r := math.Hypot(dx, dy)
			if r > 6 && r < 6.9 {
				return mix(pap, red, .85)
			}
			return 0
		})
		b.blit(mx, my, ring)
		mo := strings.ToUpper(T(months[e.mtime.Month()-1]))
		ic := mix(red, ink, .25)
		b.text(mx+4, my+2, fmt.Sprintf("%2d %s", e.mtime.Day(), mo), ic, pap, Bold)
		b.text(mx+5, my+3, e.mtime.Format("15:04"), ic, pap, 0)
		b.text(mx+5, my+4, " "+e.mtime.Format("2006"), ic, pap, Bold)
	}
	x, y := 4, 2
	nw := W - 8 - stampW
	if wide {
		nw -= 10
	}
	for _, l := range wrapName(e.name, nw, 2) {
		b.text(x, y, l, ink, 0, Bold)
		y++
	}
	b.text(x, y, T(kindNames[e.kind])+map[bool]string{true: T(" (link)")}[e.isLink], dim, 0, 0)
	y += 2
	row := func(k, v string) {
		if v == "" || y >= rowEnd {
			return
		}
		lim := W - 8 - 13
		if wide && y < 13 {
			lim -= stampW + 10
		}
		b.text(x, y, k, dim, 0, 0)
		b.text(x+13, y, fit(v, lim), ink, 0, 0)
		y++
	}
	loc := filepath.Dir(e.path)
	if e.trash != nil {
		row(T("Was in"), filepath.Dir(e.trash.orig))
		row(T("Deleted"), fullTime(e.trash.when))
	} else if e.arc {
		f, in := arcSplit(e.path)
		row(T("Archive"), tilde(f))
		row(T("Inside"), "/"+in)
	} else {
		row(T("Location"), tilde(loc))
	}
	if e.isDir {
		if c.sizeDone {
			row(T("Size"), human(c.size))
			row(T("Contains"), plural(int(c.sizeN), T("item"), T("items")))
		} else if !e.arc {
			row(T("Size"), T("counting")+strings.Repeat(".", int(a.now.UnixMilli()/300)%4))
			a.again = true
		}
	} else {
		row(T("Size"), human2(e.size))
	}
	if !e.arc && H >= 20 {
		row(T("Created"), map[bool]string{false: fullTime(c.birth)}[c.birth.IsZero()])
	}
	if e.trash == nil {
		row(T("Modified"), fullTime(e.mtime))
	}
	if !c.atime.IsZero() {
		row(T("Accessed"), fullTime(c.atime))
	}
	if e.isLink {
		row(T("Points to"), e.target)
	}
	if !e.isDir {
		row(T("Content"), mimeOf(e))
	}
	if pv := a.pv[e.path]; pv != nil {
		for _, l := range pv.info {
			row(l[0], l[1])
		}
	}
	mine := int(e.uid) == os.Getuid() || os.Getuid() == 0
	if a.cfg.Advanced && !e.arc {
		row(T("Owner"), fmt.Sprintf(T("%s (%d), group %s (%d)"), idName(e.uid, false), e.uid, idName(e.gid, true), e.gid))
		row("Inode", fmt.Sprintf("%d, %s", e.ino, plural(int(e.nlink), T("link"), T("links"))))
	}
	if !e.arc && e.trash == nil {
		if n := getxattr(e.path, xNote); n != "" && c.noteIn == nil {
			row(T("Note"), n)
		}
		if c.sum != "" && y < H-4 {
			b.text(x, y, "SHA-256", dim, 0, 0)
			b.text(x+13, y, fit(c.sum, W-21), ink, 0, 0)
			y++
		}
	}
	// permissions: real boxes to click
	if !e.arc && e.trash == nil {
		if y+6 < H-2 && H >= 20 {
			y++
			b.text(x, y, strings.Repeat("┄", W-8), rule, 0, 0)
			y++
		}
		if y+4 <= H-2 {
			b.text(x, y, T("Who can…"), dim, 0, 0)
			who := []string{T("You (") + idName(e.uid, false) + ")", T("Group ") + idName(e.gid, true), T("Everyone else")}
			if int(e.uid) != os.Getuid() {
				who[0] = T("User ") + idName(e.uid, false)
			}
			act := []string{T("read"), T("write"), T("execute")}
			if e.isDir {
				act = []string{T("list files"), T("change files"), T("go inside")}
			}
			cw := 13
			for j, s := range act {
				b.text(x+20+j*cw, y, s, dim, 0, 0)
			}
			if W > 80 {
				b.text(x+20+3*cw+2, y, permString(e.mode)[1:]+"  "+octal(e.mode), dim, 0, 0)
			}
			for i, s := range who {
				y++
				b.text(x, y, fit(s, 18), ink, 0, 0)
				for j := 0; j < 3; j++ {
					n := i*3 + j
					bit := os.FileMode(1) << (8 - n)
					g, col := "□", dim
					if e.mode&bit != 0 {
						g, col = "■", shade(t.green, .8)
						if t.light {
							col = t.green
						}
					}
					hr := Rect{x + 19 + j*cw, y, 5, 1}
					bg := Color(0)
					if c.focus == n || a.over(hr) && mine {
						bg = mix(pap, blu, .45)
					}
					b.text(hr.x, y, "  "+g+"  ", col, bg, Bold)
					if mine {
						a.hot(hr, "", func(Event) { c.toggle(a, n) })
					}
				}
			}
			if e.isLink {
				b.text(x+20+3*cw+2, y, T("(of the target file)"), dim, 0, 0)
			}
			y++
		}
	}
	// tags and actions
	y = H - 2
	xx := x - 1
	bt := func(s, tip string, prim bool, fn func()) {
		r := Rect{xx, y, strW(s) + 2, 1}
		if r.x+r.w > W-2 {
			return
		}
		bg, fg := Color(0), mix(ink, blu, .35)
		if prim {
			bg, fg = ink, pap
		}
		if a.over(r) {
			bg, fg = mix(ink, blu, .5), pap
		}
		b.text(xx, y, " "+s+" ", fg, bg, 0)
		a.hot(r, tip, func(Event) { fn() })
		xx += r.w + 1
	}
	if c.noteIn != nil {
		b.text(x, y, T("Note: "), dim, 0, 0)
		c.noteIn.draw(a, Rect{x + 6, y, W - 12, 1}, ink, pap)
		return
	}
	bt(T("⟲ Flip"), T("Back to the preview (Tab)"), true, func() { c.flip(a) })
	if e.trash != nil {
		bt(T("Restore"), "", false, func() { c.close(a); a.doRestore([]*Entry{e}) })
		return
	}
	if e.arc {
		return
	}
	bt(T("Note"), T("Write a note about this file (N)"), false, func() { c.note(a) })
	if !e.isDir {
		s := T("Checksum")
		if c.summing {
			s = T("Computing…")
		}
		bt(s, T("Compute SHA-256 (H)"), false, func() { c.hash(a) })
	}
	bt(T("Copy path"), "C", false, func() { a.copyText(e.path) })
	xx++
	for _, n := range tagNames {
		if xx+2 > W-2 {
			break
		}
		g := "○"
		if contains(e.tags, n) {
			g = "●"
		}
		tc := t.tag(n)
		if lum(tc) > .6 {
			tc = shade(tc, .82)
		}
		b.text(xx, y, g, tc, 0, 0)
		a.hot(Rect{xx, y, 2, 1}, T("Tag ")+n, func(Event) { a.toggleTag([]*Entry{e}, n) })
		xx += 2
	}
}

func (c *Card) toggle(a *App, n int) {
	if int(c.e.uid) != os.Getuid() && os.Getuid() != 0 {
		a.warn(T("This file is not yours: you cannot change its permissions"))
		return
	}
	c.focus = n
	m := c.e.mode & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	a.chmod(c.e, m^(os.FileMode(1)<<(8-n)))
}
func (c *Card) note(a *App) {
	c.noteIn = newField("note", getxattr(c.e.path, xNote))
}
func (c *Card) hash(a *App) {
	if c.summing || c.e.isDir {
		return
	}
	c.summing = true
	e := c.e
	ctx, cancel := context.WithCancel(context.Background())
	old := c.cancel
	c.cancel = func() { cancel(); old() }
	go func() {
		s, err := fileHash(ctx, e.path, -1)
		a.post(func() {
			if c.e == e {
				c.summing, c.sum = false, s
				if err != nil && ctx.Err() == nil {
					a.warn(T("Checksum not computed: ") + why(err))
				}
			}
		})
	}()
}

func (c *Card) key(a *App, ev Event) {
	if c.closing {
		return
	}
	if c.noteIn != nil {
		switch ev.key {
		case "esc":
			c.noteIn = nil
		case "enter":
			if err := setX(c.e.path, xNote, c.noteIn.str()); err != nil {
				a.warn(T("Note not saved: ") + why(err))
			}
			c.noteIn = nil
		default:
			c.noteIn.key(ev)
		}
		return
	}
	back := c.isBack()
	switch ev.key {
	case "esc", "q", "space":
		if ev.key == "space" && c.focus >= 0 {
			c.toggle(a, c.focus)
			return
		}
		c.close(a)
	case "tab", "f", "i", "shift+tab", "alt+enter":
		c.flip(a)
	case "enter":
		if c.focus >= 0 {
			c.toggle(a, c.focus)
		} else if c.e.trash == nil && !c.e.arc {
			c.open(a)
		}
	case "left", "h":
		if c.focus > 0 {
			c.focus--
		} else if c.focus < 0 {
			c.step(a, -1)
		}
	case "right", "l":
		if c.focus >= 0 {
			c.focus = min(8, c.focus+1)
		} else {
			c.step(a, 1)
		}
	case "down", "j":
		if !back {
			c.scrollBy(1)
		} else if !c.e.arc && c.e.trash == nil {
			if c.focus < 0 {
				c.focus = 0
			} else if c.focus < 6 {
				c.focus += 3
			}
		}
	case "up", "k":
		if !back {
			c.scrollBy(-1)
		} else if c.focus >= 3 {
			c.focus -= 3
		} else {
			c.focus = -1
		}
	case "pgdown":
		c.scrollBy(c.r.h - 6)
	case "pgup":
		c.scrollBy(-(c.r.h - 6))
	case "home":
		c.scroll = 0
	case "end":
		c.scrollBy(1 << 20)
	case "H", "#":
		c.hash(a)
	case "n":
		if back && !c.e.arc && c.e.trash == nil {
			c.note(a)
		}
	case "c", "ctrl+c":
		a.copyText(c.e.path)
	case "e":
		if !c.e.isDir && !c.e.arc && c.e.trash == nil {
			p := c.e.path
			c.cancel()
			a.drop(c)
			a.edit(p)
		}
	}
}
