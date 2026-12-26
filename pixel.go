package main

import (
	"image"
	"math"
)

// Pix è una tela in quarti di cella: 2 punti in larghezza e 2 in altezza per carattere.
type Pix struct {
	w, h int
	p    []Color
}

func newPix(cols, rows int) *Pix { return &Pix{cols * 2, rows * 2, make([]Color, cols*rows*4)} }

var quad = []rune{' ', '▘', '▝', '▀', '▖', '▌', '▞', '▛', '▗', '▚', '▐', '▜', '▄', '▙', '▟', '█'}

func dist(a, b Color) float64 {
	if a == b {
		return 0
	}
	ar, ag, ab := a.f()
	br, bg, bb := b.f()
	return (ar-br)*(ar-br) + 1.5*(ag-bg)*(ag-bg) + (ab-bb)*(ab-bb)
}

func avg(cs []Color) Color {
	var r, g, b float64
	for _, c := range cs {
		x, y, z := c.f()
		r, g, b = r+x, g+y, b+z
	}
	n := float64(len(cs))
	return rgb(r/n, g/n, b/n)
}

// blit sceglie per ogni cella il blocco e i due colori che meglio approssimano i quattro punti.
func (b *Buf) blit(x, y int, px *Pix) {
	if px == nil {
		return
	}
	for cy := 0; cy < px.h/2; cy++ {
		for cx := 0; cx < px.w/2; cx++ {
			X, Y := x+cx, y+cy
			if !b.clip.has(X, Y) {
				continue
			}
			i := cy*2*px.w + cx*2
			q := [4]Color{px.p[i], px.p[i+1], px.p[i+px.w], px.p[i+px.w+1]}
			if q[0]|q[1]|q[2]|q[3] == 0 {
				continue
			}
			under := b.c[Y*b.w+X].bg
			for k := range q {
				if q[k] == 0 {
					q[k] = under
				}
			}
			if q[0] == q[1] && q[1] == q[2] && q[2] == q[3] {
				b.put(X, Y, ' ', "", q[0], q[0], 0, 1)
				continue
			}
			best, bf, bb, be := 0, q[0], q[0], math.MaxFloat64
			for m := 1; m < 8; m++ { // le maschere 8..15 sono complementari
				var on, off [4]Color
				n, f := 0, 0
				for k := 0; k < 4; k++ {
					if m&(1<<k) != 0 {
						on[n] = q[k]
						n++
					} else {
						off[f] = q[k]
						f++
					}
				}
				ca, co := avg(on[:n]), avg(off[:f])
				e := 0.0
				for k := 0; k < 4; k++ {
					if m&(1<<k) != 0 {
						e += dist(q[k], ca)
					} else {
						e += dist(q[k], co)
					}
				}
				if e < be {
					best, bf, bb, be = m, ca, co, e
				}
			}
			b.put(X, Y, quad[best], "", bf, bb, 0, 1)
		}
	}
}

func render(cols, rows int, fn func(u, v float64) Color) *Pix {
	p := newPix(cols, rows)
	for y := 0; y < p.h; y++ {
		for x := 0; x < p.w; x++ {
			p.p[y*p.w+x] = fn((float64(x)+.5)/float64(p.w), (float64(y)+.5)/float64(p.h))
		}
	}
	return p
}

func in(u, v, x0, y0, x1, y1 float64) bool { return u >= x0 && u < x1 && v >= y0 && v < y1 }

// folderArt disegna la cartella: open 0 = chiusa, 1 = spalancata con i fogli che escono.
func folderArt(cols, rows int, open float64, col, paper Color, full bool) *Pix {
	back, front, edge := shade(col, .72), col, mix(col, hex(0xffffff), .28)
	if lum(col) > .75 {
		edge = shade(col, .9)
	}
	px := 1 / float64(rows*2)
	return render(cols, rows, func(u, v float64) Color {
		top := .30 + .30*open
		if v >= top && v < .96 {
			k := (.96 - v) / (.96 - top)
			sh := .13 * open * k
			if u >= .03+sh && u < .97+sh*.6-.0*open {
				if v < top+px*1.01 {
					return edge
				}
				return front
			}
		}
		if full && open > .02 {
			for i := 0; i < 3; i++ { // tre fogli a ventaglio
				f := float64(i)
				y0 := .30 - (.30-.06*f)*open
				x0 := .16 + .07*f
				if in(u, v, x0, y0, x0+.54, .9) {
					if v > y0+px && int(v*float64(rows*2))%2 == 0 && u > x0+.08 && u < x0+.40 {
						return shade(paper, .82)
					}
					return shade(paper, .86+.07*(2-f))
				}
			}
		}
		if in(u, v, .03, .14, .93, .96) || in(u, v, .03, .04, .42, .14) {
			return back
		}
		return 0
	})
}

func pageBase(u, v float64, t *Theme) (Color, bool) {
	if !in(u, v, .14, .02, .86, .98) {
		return 0, false
	}
	if cu, cv := u-.62, v-.02; cu > 0 && cv < .22 { // orecchia
		if cu/.24 > cv/.22 {
			return 0, false
		}
		return shade(t.paper, .74), false
	}
	return t.paper, true
}

func fileArt(k Kind, cols, rows int, t *Theme) *Pix {
	c := t.kind(k)
	px := 1 / float64(rows*2)
	band := .64
	return render(cols, rows, func(u, v float64) Color {
		switch k {
		case KImage:
			if !in(u, v, .06, .10, .94, .92) {
				return 0
			}
			if !in(u, v, .06+px*.8, .10+px, .94-px*.8, .92-px) {
				return t.paper
			}
			if (u-.70)*(u-.70)+(v-.32)*(v-.32) < .009 {
				return t.yellow
			}
			if v > .84-.95*math.Max(0, .34-math.Abs(u-.36)) {
				return shade(c, .68)
			}
			if v > .84-.75*math.Max(0, .30-math.Abs(u-.70)) {
				return c
			}
			return mix(t.accent, t.paper, .45)
		case KVideo:
			if !in(u, v, .04, .14, .96, .88) {
				return 0
			}
			if u < .16 || u >= .84 {
				if int(v*float64(rows*2))%2 == 0 {
					return t.paper
				}
				return shade(c, .5)
			}
			if tx := u - .38; tx > 0 && math.Abs(v-.51) < .22*(1-tx/.30) {
				return t.paper
			}
			return c
		case KExec:
			if !in(u, v, .04, .10, .96, .92) {
				return 0
			}
			if v < .10+px*1.6 {
				return c
			}
			dk := mix(t.ink, hex(0), .35)
			if d := math.Abs(v - .55); u > .16 && u < .44 && math.Abs((u-.16)-(.26-d*1.35)) < .05 && d < .2 {
				return c
			}
			if in(u, v, .50, .70, .74, .70+px*1.01) {
				return t.paper
			}
			return dk
		case KAudio:
			dx, dy := (u - .5), (v-.5)*float64(rows)*2/float64(cols)
			r := math.Hypot(dx, dy)
			switch {
			case r > .47:
				return 0
			case r < .06:
				return t.bg
			case r < .19:
				return c
			case math.Mod(r*20, 2) < 1:
				return mix(t.ink, hex(0), .3)
			}
			return mix(t.ink, hex(0xffffff), .12)
		case KArchive:
			if !in(u, v, .08, .08, .92, .96) {
				return 0
			}
			if v < .26 {
				return shade(c, .78)
			}
			if u > .43 && u < .57 {
				if v > .60 && v < .76 {
					return t.paper
				}
				if v < .60 {
					if (int(v*float64(rows*2))+int(u*float64(cols*2)))%2 == 0 {
						return t.paper
					}
					return shade(c, .55)
				}
			}
			return c
		case KDB, KDisk:
			if !in(u, v, .14, .08, .86, .94) {
				return 0
			}
			if math.Mod(v-.08, .29) < px*1.01 {
				return mix(c, hex(0xffffff), .4)
			}
			if math.Mod(v-.08, .29) > .29-px*1.01 {
				return shade(c, .55)
			}
			return c
		}
		p, body := pageBase(u, v, t)
		if !body {
			return p
		}
		if v > band && v < .90 {
			return c
		}
		if k == KSheet {
			if v > .24 && v < band-px && u > .2 && u < .8 && (int(v*float64(rows*2))%2 == 0) != (int(u*8)%2 == 0) {
				return mix(c, t.paper, .5)
			}
			return p
		}
		if k == KSlides {
			if in(u, v, .24, .28, .76, .56) {
				return mix(c, t.paper, .35)
			}
			return p
		}
		if row := int(v * float64(rows*2)); v > .16 && v < band-px*.8 && row%2 == 1 && u > .24 {
			end := []float64{.72, .60, .74, .5}[row/2%4]
			ind := 0.0
			if k == KCode {
				ind = []float64{0, .08, .16, .08}[row/2%4]
			}
			if u > .24+ind && u < end {
				if k == KCode && row/2%2 == 0 {
					return mix(c, t.paper, .2)
				}
				return shade(t.paper, .74)
			}
		}
		return p
	})
}

// imagePix adatta un'immagine a cols×rows celle; cover riempie tutto ritagliando.
func imagePix(im *image.RGBA, cols, rows int, cover bool) *Pix {
	iw, ih := float64(im.Rect.Dx()), float64(im.Rect.Dy())
	if iw == 0 || ih == 0 || cols < 1 || rows < 1 {
		return nil
	}
	// una cella è larga 1 e alta 2 unità
	s := math.Min(float64(cols)/iw, float64(rows*2)/ih)
	if cover {
		s = math.Max(float64(cols)/iw, float64(rows*2)/ih)
	}
	p := newPix(cols, rows)
	dw, dh := iw*s*2, ih*s
	ox, oy := (float64(p.w)-dw)/2, (float64(p.h)-dh)/2
	for y := 0; y < p.h; y++ {
		sy0, sy1 := (float64(y)-oy)/dh*ih, (float64(y)+1-oy)/dh*ih
		if sy1 <= .001 || sy0 >= ih-.001 {
			continue
		}
		for x := 0; x < p.w; x++ {
			sx0, sx1 := (float64(x)-ox)/dw*iw, (float64(x)+1-ox)/dw*iw
			if sx1 <= .001 || sx0 >= iw-.001 {
				continue
			}
			p.p[y*p.w+x] = boxAvg(im, sx0, sy0, sx1, sy1)
		}
	}
	return p
}

func boxAvg(im *image.RGBA, x0, y0, x1, y1 float64) Color {
	W, H := im.Rect.Dx(), im.Rect.Dy()
	cl := func(v, m int) int { return max(0, min(m, v)) }
	ax, ay := cl(int(x0), W-1), cl(int(y0), H-1)
	bx, by := cl(int(math.Ceil(x1)), W), cl(int(math.Ceil(y1)), H)
	var r, g, b, a, n int
	for y := ay; y < max(by, ay+1); y++ {
		i := y*im.Stride + ax*4
		for x := ax; x < max(bx, ax+1); x++ {
			r += int(im.Pix[i])
			g += int(im.Pix[i+1])
			b += int(im.Pix[i+2])
			a += int(im.Pix[i+3])
			n++
			i += 4
		}
	}
	if a < n*40 {
		return 0
	}
	f := 255 / float64(a)
	return rgb(float64(r)*f, float64(g)*f, float64(b)*f)
}

// ---- voltare il foglio

// flipDraw proietta due facce su un foglio che ruota attorno all'asse verticale.
// ang: 0 = fronte, π = retro. scale: 1 = dimensione piena.
func (b *Buf) flipDraw(front, back *Buf, cx, cy float64, ang, scale float64) {
	src := front
	cos, sin := math.Cos(ang), math.Sin(ang)
	mir := 1.0
	if cos < 0 {
		src, mir = back, -1
	}
	W, H := float64(src.w), float64(src.h)
	if math.Abs(sin) < .001 && scale > .999 {
		x0, y0 := int(math.Round(cx-W/2)), int(math.Round(cy-H/2))
		for y := 0; y < src.h; y++ {
			for x := 0; x < src.w; x++ {
				c := src.c[y*src.w+x]
				if c.w > 0 {
					b.put(x0+x, y0+y, c.r, c.x, c.fg, c.bg, c.at, int(c.w))
				}
			}
		}
		return
	}
	hw := W / 2 * math.Abs(cos) * scale
	lit := .62 + .38*math.Abs(cos)
	const persp = .30
	x0, x1 := int(math.Floor(cx-hw)), int(math.Ceil(cx+hw))
	if x1-x0 < 1 {
		x1 = x0 + 1
	}
	for x := x0; x < x1; x++ {
		u := 0.0
		if hw > .3 {
			u = (float64(x) + .5 - cx) / hw
		}
		if u < -1 || u > 1 {
			continue
		}
		z := u * mir * sin // lato che viene verso chi guarda
		ph := H * scale * (1 + persp*z*math.Abs(sin)) / 2
		sx := int((u + 1) / 2 * W)
		sx = max(0, min(src.w-1, sx))
		l := lit * (1 + .14*z)
		top, bot := cy-ph, cy+ph
		for y := int(math.Floor(top)); y < int(math.Ceil(bot)); y++ {
			v := (float64(y) + .5 - top) / (bot - top)
			sy := max(0, min(src.h-1, int(v*H)))
			c := src.c[sy*src.w+sx]
			fg, bg := shade(c.fg, l), shade(c.bg, l)
			// bordi a mezza cella per una sagoma morbida
			if float64(y)+.5 <= top+.01 {
				b.put(x, y, '▄', "", bg, 0, 0, 1)
				continue
			}
			if float64(y)+.5 >= bot-.01 {
				b.put(x, y, '▀', "", bg, 0, 0, 1)
				continue
			}
			r := c.r
			if c.w != 1 {
				r = ' '
			}
			b.put(x, y, r, "", fg, bg, c.at, 1)
		}
	}
}

func easeOut(t float64) float64 { return 1 - math.Pow(1-clamp01(t), 3) }
func easeInOut(t float64) float64 {
	t = clamp01(t)
	return t * t * (3 - 2*t)
}
func easeBack(t float64) float64 {
	t = clamp01(t) - 1
	return 1 + 2.2*t*t*t + 1.2*t*t
}
func clamp01(t float64) float64 { return math.Max(0, math.Min(1, t)) }
