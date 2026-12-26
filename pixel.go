package main

import (
	"math"
)

// Pix is a canvas in quarter cells: 2 dots across and 2 down per character.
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

// blit picks for each cell the block and the two colours that best match the four dots.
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
			for m := 1; m < 8; m++ { // masks 8..15 are complementary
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

// ---- flipping the sheet

// flipDraw projects two faces on a sheet turning around the vertical axis.
// ang: 0 = front, π = back. scale: 1 = full size.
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
					b.paste(x0+x, y0+y, c)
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
		z := u * mir * sin // the side coming towards the viewer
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
			// half-cell edges for a soft outline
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
			if c.pic != nil && b.clip.has(x, y) && b.alpha >= .04 {
				p := &b.c[y*b.w+x]
				p.under = nil
				p.pic, p.pa, p.tc, p.tk = c.pic, uint8(float64(c.pa)*b.alpha), c.tc, c.tk
				kx, ky := W/(2*math.Max(hw, .5)), H/(bot-top) // source cells per cell
				p.sw, p.sh = int16(float64(c.sw)*kx), int16(float64(c.sh)*ky)
				p.sx = c.sx + int16(((u+1)/2*W-float64(sx)-kx/2)*float64(c.sw))
				p.sy = c.sy + int16((v*H-float64(sy)-ky/2)*float64(c.sh))
				p.veil(hex(0), 1-l)
			}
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
