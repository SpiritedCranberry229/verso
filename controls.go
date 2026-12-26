package main

import (
	"math"
)

// ---- controls drawn at the full resolution of the screen

// slider draws a bar to drag; fn gets the new value (0 to 1), then once more with done
// true when the button is released, and returns the text to show meanwhile.
func (a *App) slider(r Rect, k float64, marks []float64, col Color, fn func(k float64, done bool) string) {
	if r.w < 3 {
		return
	}
	t := a.th
	cw, ch := a.cell()
	p := newPic(r.w*cw, r.h*ch)
	k = clamp01(k)
	th := max(3, ch/6)
	y := (p.h - th) / 2
	kr := ch * 2 / 7
	x := kr + int(k*float64(p.w-2*kr))
	p.rect(0, y, p.w, th, t.line)
	p.rect(0, y, x, th, col)
	for _, m := range marks {
		if m > 0 && m < 1 {
			p.rect(kr+int(m*float64(p.w-2*kr)), y-2, 1, th+4, t.dim)
		}
	}
	if a.over(r) || a.grab != nil && a.grab.r == r {
		kr += max(1, ch/18)
	}
	p.dotAt(float64(x), float64(p.h)/2, float64(kr), t.fg)
	a.lay(r.x, r.y, p)
	a.slideHot(r, fn)
}
func (a *App) slideHot(r Rect, fn func(k float64, done bool) string) {
	a.hots = append(a.hots, Hot{r: r, slide: fn, click: func(Event) {}})
}

// dotAt: a smooth disc.
func (p *Pic) dotAt(x, y, r float64, c Color) {
	for j := int(y - r - 1); j <= int(y+r+1); j++ {
		for i := int(x - r - 1); i <= int(x+r+1); i++ {
			if k := clamp01(r + .5 - math.Hypot(float64(i)+.5-x, float64(j)+.5-y)); k > 0 && i >= 0 && j >= 0 && i < p.w && j < p.h {
				d := p.p[(j*p.w+i)*4:]
				u := hex(uint32(d[0])<<16 | uint32(d[1])<<8 | uint32(d[2]))
				al := uint32(float64(255)*k + float64(d[3])*(1-k))
				if d[3] == 0 {
					u = c
				}
				p.set(i, j, mix(u, c, k), al)
			}
		}
	}
}
func (p *Pic) pill(x, y, w, h int, c Color) {
	r := float64(h) / 2
	p.rect(x+h/2, y, w-h/2*2, h, c)
	p.dotAt(float64(x)+r, float64(y)+r, r, c)
	p.dotAt(float64(x+w)-r, float64(y)+r, r, c)
}

// toggle: an on/off switch, 5 cells wide.
func (a *App) toggle(x, y int, on bool, fn func()) {
	t := a.th
	cw, ch := a.cell()
	p := newPic(5*cw, ch)
	h := ch * 7 / 9
	w := h * 2
	k := 0.0
	if on {
		k = 1
	}
	c := mix(t.line, t.accent, k)
	if a.over(Rect{x, y, 5, 1}) {
		c = mix(c, t.fg, .15)
	}
	p.pill(1, (ch-h)/2, w, h, c)
	kc := t.fg
	if on {
		kc = onColor(t.accent)
	}
	p.dotAt(1+float64(h)/2+k*float64(w-h), float64(ch)/2, float64(h)/2-2, kc)
	a.lay(x, y, p)
	if fn != nil {
		a.hot(Rect{x, y, 5, 1}, "", func(Event) { fn() })
	}
}

// swatch: a coloured square to choose.
func (a *App) swatch(x, y int, c Color, on bool, tip string, fn func()) int {
	t := a.th
	cw, ch := a.cell()
	p := newPic(3*cw, ch)
	r := float64(ch) * .42
	cx, cy := float64(p.w)/2, float64(ch)/2
	if on {
		p.dotAt(cx, cy, r+1, t.fg)
		p.dotAt(cx, cy, r-1, t.panel)
		r -= 2.5
	} else if a.over(Rect{x, y, 3, 1}) {
		r++
	}
	p.dotAt(cx, cy, r, c)
	a.lay(x, y, p)
	a.hot(Rect{x, y, 3, 1}, tip, func(Event) { fn() })
	return x + 3
}
