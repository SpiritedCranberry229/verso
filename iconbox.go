package main

import (
	"math"
	"path/filepath"
	"time"
)

// IconBox chooses the icon of files and folders.
type IconBox struct {
	l     []*Entry
	k     Look
	f     *Field
	sel   int
	to    int
	cols  int
	start time.Time
}

func newIconBox(l []*Entry) *IconBox {
	return &IconBox{l: l, k: parseLook(l[0].look), f: newField("icon", "")}
}

func (m *IconBox) apply(a *App, k Look) {
	a.drop(m)
	a.setLook(m.l, k)
	a.refreshSide()
	a.reload()
}

func (m *IconBox) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
		m.k = a.lookOf(m.l[0])
		for i, id := range symbolIDs("") {
			if id == m.k.sym {
				m.sel = i
			}
		}
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	e := m.l[0]
	name := plural(len(m.l), T("item"), T("items"))
	if len(m.l) == 1 {
		name = filepath.Base(e.path)
	}
	r, ok := a.sheet(m.start, 100, min(36, a.h-2), T("Icon of ")+name)
	if !ok {
		return
	}
	b, t := a.buf, a.th
	// on the left, how it will look
	b.fill(Rect{r.x + 2, r.y + 3, 22, 14}, t.bg)
	a.lay(r.x+3, r.y+4, a.icon(e, m.k, 20, 10, a.spring("iconbox", .25, 6)))
	c := *e
	c.look = m.k.String()
	a.miniLook(r.x+4, r.y+15, e, m.k, false)
	b.text(r.x+7, r.y+15, fitName(name, 16), t.fg, 0, 0)
	y := r.y + 18
	b.text(r.x+2, y, T("Drawing"), t.dim, 0, 0)
	b.fill(Rect{r.x + 2, y + 1, 22, 1}, t.hover)
	on := T("On a sheet")
	if e.isDir {
		on = T("On folder")
	}
	x := a.button(r.x+2, y+1, on, "", !m.k.solo, func(Event) { m.k.solo = false })
	a.button(x, y+1, T("Alone"), "", m.k.solo, func(Event) { m.k.solo = true })
	by := r.y + r.h - 2
	x = a.button(r.x+2, by, T("Use it"), T("Enter"), true, func(Event) { m.apply(a, m.k) })
	x = a.button(x+1, by, T("Automatic icon"), T("Back to the one verso would choose"), false, func(Event) { m.apply(a, Look{}) })
	a.button(x+1, by, T("Cancel"), "Esc", false, func(Event) { a.drop(m) })
	// on the right, search, colour and drawings
	gx, gw := r.x+27, r.w-30
	b.text(gx, r.y+3, "⌕", t.accent, 0, Bold)
	m.f.draw(a, Rect{gx + 2, r.y + 3, gw - 2, 1}, t.fg, t.hover)
	if len(m.f.s) == 0 {
		b.text(gx+4, r.y+3, T("Search: music, code, heart…"), t.dim, 0, 0)
	}
	cur := ""
	if m.k.color != 0 {
		cur = hexText(m.k.color)
	}
	auto := a.kindCol(e.kind)
	if m.k.solo && symbolByID[m.k.sym] != nil {
		auto = symbolByID[m.k.sym].col
	}
	b.text(gx, r.y+5, T("Colour"), t.dim, 0, 0)
	a.colorRow(gx+9, r.y+5, cur, auto, func(s string) { m.k.color = parseHex(s) })

	ids := symbolIDs(m.f.str())
	g := Rect{gx, r.y + 7, gw, r.h - 10}
	const iw, ih = 7, 4
	m.cols = max(1, g.w/iw)
	m.sel = max(0, min(m.sel, len(ids)-1))
	rows := (len(ids) + m.cols - 1) / m.cols
	m.to = max(0, min(m.to, rows*ih-g.h))
	sc := int(math.Round(a.spring("icons", float64(m.to), 20)))
	a.hots = append(a.hots, Hot{r: g, wheel: func(d int) { m.to += d * ih }})
	if len(ids) == 0 {
		b.center(g, g.y+g.h/2, T("No drawing with this name"), t.dim, 0, 0)
	}
	b.within(g, 1, func() {
		for i, id := range ids {
			q := Rect{g.x + i%m.cols*iw, g.y + i/m.cols*ih - sc, iw, ih}
			v := q.and(g)
			if v.h <= 0 {
				continue
			}
			if id == m.k.sym {
				b.fill(Rect{q.x, q.y, iw - 1, ih - 1}, mix(t.panel, t.accent, .45))
			} else if a.over(v) {
				b.fill(Rect{q.x, q.y, iw - 1, ih - 1}, t.hover)
			}
			a.lay(q.x, q.y, a.icon(e, Look{sym: id, solo: true, color: m.k.color}, 6, 3, 0))
			a.hot(v, T(symbolByID[id].name), func(Event) {
				if m.k.sym == id && a.now.Sub(a.clickAt) < 400*time.Millisecond {
					m.apply(a, m.k)
					return
				}
				m.sel, m.k.sym, a.clickAt = i, id, a.now
			})
		}
	})
}

func (m *IconBox) key(a *App, ev Event) {
	ids := symbolIDs(m.f.str())
	d := 0
	switch ev.key {
	case "esc":
		a.drop(m)
		return
	case "enter":
		m.apply(a, m.k)
		return
	case "tab":
		m.k.solo = !m.k.solo
		return
	case "left":
		d = -1
	case "right":
		d = 1
	case "up":
		d = -m.cols
	case "down":
		d = m.cols
	default:
		m.f.key(ev)
		if ids = symbolIDs(m.f.str()); len(ids) > 0 && ev.text != "" {
			m.sel, m.to, m.k.sym = 0, 0, ids[0]
		}
		return
	}
	if n := m.sel + d; n >= 0 && n < len(ids) {
		m.sel, m.k.sym = n, ids[n]
		y, vis := n/max(1, m.cols)*4, min(36, a.h-2)-10
		if y < m.to {
			m.to = y
		} else if y+4 > m.to+vis {
			m.to = y + 4 - vis
		}
	}
}
