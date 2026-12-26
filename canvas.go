package main

import (
	"image"
	"math"

	xdraw "golang.org/x/image/draw"
)

// Pic is a picture made for an exact number of pixels; cells point into it.
type Pic struct {
	w, h int
	p    []byte // premultiplied RGBA
}

func newPic(w, h int) *Pic { return &Pic{w, h, make([]byte, w*h*4)} }

func (p *Pic) set(x, y int, c Color, a uint32) {
	if x < 0 || y < 0 || x >= p.w || y >= p.h {
		return
	}
	d := p.p[(y*p.w+x)*4:]
	d[0], d[1], d[2], d[3] = uint8(uint32(c>>16&255)*a/255), uint8(uint32(c>>8&255)*a/255), uint8(uint32(c&255)*a/255), uint8(a)
}
func (p *Pic) rect(x, y, w, h int, c Color) {
	for j := max(0, y); j < min(p.h, y+h); j++ {
		for i := max(0, x); i < min(p.w, x+w); i++ {
			p.set(i, j, c, 255)
		}
	}
}

// Canvas is where icons are drawn, always in a 32×32 space whatever the number
// of real dots. The same drawing gives pixel art (few large dots, no smoothing)
// or a smooth icon (many dots, averaged at the end).
type Canvas struct {
	n         int
	px        []Color
	soft      bool
	ox, oy, s float64
	ca, cb    Color // ink; with a gradient, from ca (top) to cb (bottom)
	g0, g1    float64
}

func newCanvas(n int, soft bool) *Canvas {
	return &Canvas{n: n, px: make([]Color, n*n), soft: soft, s: 1}
}

// at runs fn with the 32×32 space moved and scaled around (x, y).
func (c *Canvas) at(x, y, s float64, fn func()) {
	ox, oy, os := c.ox, c.oy, c.s
	c.ox, c.oy, c.s = c.ox+(x-16*s)*c.s, c.oy+(y-16*s)*c.s, c.s*s
	fn()
	c.ox, c.oy, c.s = ox, oy, os
}
func (c *Canvas) ink(col Color) *Canvas { c.ca, c.cb, c.g1 = col, col, 0; return c }
func (c *Canvas) grad(a, b Color, y0, y1 float64) *Canvas {
	c.ca, c.cb, c.g0, c.g1 = a, b, y0, y1
	return c
}

var bayer = [16]float64{0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5}

func (c *Canvas) paint(i, j int, y float64) {
	col := c.ca
	if c.g1 != 0 {
		k := clamp01((y - c.g0) / (c.g1 - c.g0))
		if c.soft {
			col = mix(c.ca, c.cb, k)
		} else { // four shades and a chequered passage between them, as in old games
			f := k * 3
			b := math.Floor(f)
			if f-b > (bayer[(j%4)*4+i%4]+.5)/16 {
				b++
			}
			col = mix(c.ca, c.cb, b/3)
		}
	}
	c.px[j*c.n+i] = col
}
func (c *Canvas) dot() float64 { return 32 / float64(c.n) / c.s } // size of a dot in the current space

func (c *Canvas) shape(x0, y0, x1, y1 float64, in func(x, y float64) bool) *Canvas {
	k := float64(c.n) / 32
	d := func(v, o float64) float64 { return (v*c.s + o) * k }
	for j := max(0, int(d(y0, c.oy))); j < min(c.n, int(d(y1, c.oy))+1); j++ {
		y := ((float64(j)+.5)/k - c.oy) / c.s
		for i := max(0, int(d(x0, c.ox))); i < min(c.n, int(d(x1, c.ox))+1); i++ {
			if x := ((float64(i)+.5)/k - c.ox) / c.s; in(x, y) {
				c.paint(i, j, y)
			}
		}
	}
	return c
}

// rect snaps to whole dots and never vanishes, so thin strokes stay sharp.
func (c *Canvas) rect(x0, y0, x1, y1 float64) *Canvas {
	k := float64(c.n) / 32
	r := func(v, o float64) int { return int(math.Round((v*c.s + o) * k)) }
	i0, j0, i1, j1 := r(x0, c.ox), r(y0, c.oy), r(x1, c.ox), r(y1, c.oy)
	i1, j1 = max(i1, i0+1), max(j1, j0+1)
	for j := max(0, j0); j < min(c.n, j1); j++ {
		for i := max(0, i0); i < min(c.n, i1); i++ {
			c.paint(i, j, ((float64(j)+.5)/k-c.oy)/c.s)
		}
	}
	return c
}
func (c *Canvas) round(x0, y0, x1, y1, r float64) *Canvas {
	return c.shape(x0, y0, x1, y1, func(x, y float64) bool {
		if x < x0 || x > x1 || y < y0 || y > y1 {
			return false
		}
		dx, dy := math.Max(0, math.Max(x0+r-x, x-x1+r)), math.Max(0, math.Max(y0+r-y, y-y1+r))
		return dx*dx+dy*dy <= r*r
	})
}
func (c *Canvas) oval(x, y, rx, ry float64) *Canvas {
	return c.shape(x-rx, y-ry, x+rx, y+ry, func(u, v float64) bool {
		return (u-x)*(u-x)/(rx*rx)+(v-y)*(v-y)/(ry*ry) <= 1
	})
}
func (c *Canvas) disc(x, y, r float64) *Canvas { return c.oval(x, y, r, r) }
func (c *Canvas) ring(x, y, r, w float64) *Canvas {
	w = math.Max(w, c.dot())
	return c.shape(x-r, y-r, x+r, y+r, func(u, v float64) bool {
		d := math.Hypot(u-x, v-y)
		return d <= r && d >= r-w
	})
}
func (c *Canvas) poly(p ...float64) *Canvas {
	x0, y0, x1, y1 := 99.0, 99.0, -99.0, -99.0
	for i := 0; i < len(p); i += 2 {
		x0, x1, y0, y1 = math.Min(x0, p[i]), math.Max(x1, p[i]), math.Min(y0, p[i+1]), math.Max(y1, p[i+1])
	}
	return c.shape(x0, y0, x1, y1, func(x, y float64) bool {
		in := false
		for i, j := 0, len(p)-2; i < len(p); j, i = i, i+2 {
			if (p[i+1] > y) != (p[j+1] > y) && x < (p[j]-p[i])*(y-p[i+1])/(p[j+1]-p[i+1])+p[i] {
				in = !in
			}
		}
		return in
	})
}
func (c *Canvas) line(w float64, p ...float64) *Canvas {
	w = math.Max(w, c.dot()*1.01) / 2
	for i := 0; i+3 < len(p); i += 2 {
		ax, ay, bx, by := p[i], p[i+1], p[i+2], p[i+3]
		l := (bx-ax)*(bx-ax) + (by-ay)*(by-ay)
		c.shape(math.Min(ax, bx)-w, math.Min(ay, by)-w, math.Max(ax, bx)+w, math.Max(ay, by)+w, func(x, y float64) bool {
			t := 0.0
			if l > 0 {
				t = clamp01(((x-ax)*(bx-ax) + (y-ay)*(by-ay)) / l)
			}
			return math.Hypot(x-ax-t*(bx-ax), y-ay-t*(by-ay)) <= w
		})
	}
	return c
}

// arc goes from angle a0 to a1 in degrees, clockwise from the right.
func (c *Canvas) arc(x, y, r, w, a0, a1 float64) *Canvas {
	w = math.Max(w, c.dot())
	return c.shape(x-r, y-r, x+r, y+r, func(u, v float64) bool {
		d := math.Hypot(u-x, v-y)
		if d > r || d < r-w {
			return false
		}
		a := math.Atan2(v-y, u-x) * 180 / math.Pi
		for a < a0 {
			a += 360
		}
		return a <= a1
	})
}

// edge darkens the outline of the silhouette.
func (c *Canvas) edge(k float64) *Canvas {
	src := append([]Color(nil), c.px...)
	w := max(1, c.n/40)
	if !c.soft {
		w = 1
	}
	void := func(i, j int) bool { return i < 0 || j < 0 || i >= c.n || j >= c.n || src[j*c.n+i] == 0 }
	for j := 0; j < c.n; j++ {
		for i := 0; i < c.n; i++ {
			if x := src[j*c.n+i]; x != 0 && (void(i-w, j) || void(i+w, j) || void(i, j-w) || void(i, j+w)) {
				c.px[j*c.n+i] = shade(x, k)
			}
		}
	}
	return c
}

// iconPic draws an icon in w×h pixels: with about dots across as pixel art, or smooth with dots 0.
func iconPic(w, h, dots int, fn func(*Canvas)) *Pic {
	p := newPic(w, h)
	s := min(w, h)
	if s < 4 {
		return p
	}
	if dots == 0 {
		const k = 5
		c := newCanvas(s*k, true)
		fn(c)
		for y := 0; y < s; y++ {
			for x := 0; x < s; x++ {
				var r, g, b, n uint32
				for j := 0; j < k; j++ {
					for _, q := range c.px[(y*k+j)*c.n+x*k : (y*k+j)*c.n+x*k+k] {
						if q != 0 {
							r, g, b, n = r+uint32(q>>16&255), g+uint32(q>>8&255), b+uint32(q&255), n+1
						}
					}
				}
				d := p.p[((y+(h-s)/2)*w+x+(w-s)/2)*4:]
				d[0], d[1], d[2], d[3] = uint8(r/(k*k)), uint8(g/(k*k)), uint8(b/(k*k)), uint8(n*255/(k*k))
			}
		}
		return p
	}
	d := dotSize(s, dots)
	c := newCanvas(s/d, false)
	fn(c)
	ox, oy := (w-c.n*d)/2, (h-c.n*d)/2
	for y := 0; y < c.n; y++ {
		for x := 0; x < c.n; x++ {
			if q := c.px[y*c.n+x]; q != 0 {
				p.rect(ox+x*d, oy+y*d, d, d, q)
			}
		}
	}
	return p
}

const minDots, maxDots, stdDots = 16, 64, 32

// dotSize: how many real pixels a dot takes. Never one: it would stop being pixel art.
func dotSize(s, dots int) int { return max(2, int(math.Round(float64(s)/float64(dots)))) }

// photoPic fits an image in w×h real pixels with the best filter there is.
func photoPic(im *image.RGBA, w, h int) *Pic {
	iw, ih := im.Rect.Dx(), im.Rect.Dy()
	if iw == 0 || ih == 0 || w < 1 || h < 1 {
		return nil
	}
	s := math.Min(float64(w)/float64(iw), float64(h)/float64(ih))
	if s > 1 && iw*2 < w { // tiny images grow by whole steps
		s = math.Min(4, math.Floor(s))
	}
	dw, dh := max(1, int(float64(iw)*s+.5)), max(1, int(float64(ih)*s+.5))
	dw, dh = min(dw, w), min(dh, h)
	p := newPic(w, h)
	out := &image.RGBA{Pix: p.p, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	x, y := (w-dw)/2, (h-dh)/2
	r := image.Rect(x, y, x+dw, y+dh)
	if s > 1 {
		xdraw.NearestNeighbor.Scale(out, r, im, im.Rect, xdraw.Src, nil)
	} else if dw == iw && dh == ih {
		xdraw.Copy(out, r.Min, im, im.Rect, xdraw.Src, nil)
	} else {
		xdraw.CatmullRom.Scale(out, r, im, im.Rect, xdraw.Src, nil)
	}
	return p
}

// pic lays a picture on the grid, each cell pointing at its own piece.
func (b *Buf) pic(x, y, cw, ch int, p *Pic) {
	if p == nil || b.alpha < .04 {
		return
	}
	for j := 0; j*ch < p.h; j++ {
		for i := 0; i*cw < p.w; i++ {
			if !b.clip.has(x+i, y+j) {
				continue
			}
			c := &b.c[(y+j)*b.w+x+i]
			var under *Cell
			if c.pic != nil || c.r != ' ' && c.r != 0 {
				seen, solid := p.look(i*cw, j*ch, cw, ch)
				if !seen {
					continue
				}
				if !solid || b.alpha < 1 {
					under = c.kept(3)
				}
			}
			b.put(x+i, y+j, ' ', "", 0, 0, 0, 1)
			c.under = under
			c.pic, c.sx, c.sy, c.sw, c.sh, c.pa, c.tk = p, int16(i*cw), int16(j*ch), int16(cw), int16(ch), uint8(b.alpha*255), 0
		}
	}
}

// look tells whether a piece of the picture shows anything, and whether it hides everything.
func (p *Pic) look(x, y, w, h int) (seen, solid bool) {
	solid = x+w <= p.w && y+h <= p.h
	for j := y; j < min(y+h, p.h); j++ {
		row := p.p[(j*p.w+x)*4 : (j*p.w+min(x+w, p.w))*4]
		for i := 3; i < len(row); i += 4 {
			seen = seen || row[i] != 0
			solid = solid && row[i] == 255
			if seen && !solid {
				return
			}
		}
	}
	return
}

// kept copies a cell that goes under a picture, with at most n more below it.
func (c *Cell) kept(n int) *Cell {
	u := *c
	if u.w != 1 { // half of a wide character
		u.r, u.x, u.w = ' ', "", 1
	}
	if n == 0 {
		u.under = nil
	} else if u.under != nil {
		u.under = u.under.kept(n - 1)
	}
	return &u
}

// paste copies a cell from another buffer, picture included.
func (b *Buf) paste(x, y int, c Cell) {
	b.put(x, y, c.r, c.x, c.fg, c.bg, c.at, int(max(1, c.w)))
	if c.pic != nil && b.clip.has(x, y) && b.alpha >= .04 {
		p := &b.c[y*b.w+x]
		p.pic, p.sx, p.sy, p.sw, p.sh, p.tc, p.tk = c.pic, c.sx, c.sy, c.sw, c.sh, c.tc, c.tk
		p.pa = uint8(float64(c.pa) * b.alpha)
		if p.under = c.under; p.under != nil && b.alpha < 1 {
			u := *c.under
			u.r, u.under, u.pa = ' ', nil, uint8(float64(u.pa)*b.alpha)
			p.under = &u
		}
	}
}
func (c *Cell) veil(col Color, t float64) {
	if c.pic == nil || t <= 0 {
		return
	}
	o := float64(c.tk) / 255
	n := 1 - (1-o)*(1-t)
	if c.tk == 0 {
		c.tc = col
	} else {
		c.tc = mix(c.tc, col, t/n)
	}
	c.tk = uint8(n * 255)
	if c.under != nil {
		u := *c.under
		u.fg = mix(u.fg, col, t)
		u.veil(col, t)
		c.under = &u
	}
}

// tile draws the piece of a picture that belongs to a cell.
func (r *Raster) tile(x, y int, c *Cell) {
	p := c.pic
	tr, tg, tb, tk := uint32(c.tc>>16&255), uint32(c.tc>>8&255), uint32(c.tc&255), uint32(c.tk)
	same := int(c.sw) == r.cw && int(c.sh) == r.ch
	for j := 0; j < r.ch && y+j < r.h; j++ {
		sy := int(c.sy) + j
		if !same {
			sy = int(c.sy) + (j*2+1)*int(c.sh)/(2*r.ch)
		}
		if sy < 0 || sy >= p.h {
			continue
		}
		row := r.pix[(y+j)*r.stride:]
		for i := 0; i < r.cw && x+i < r.w; i++ {
			sx := int(c.sx) + i
			if !same {
				sx = int(c.sx) + (i*2+1)*int(c.sw)/(2*r.cw)
			}
			if sx < 0 || sx >= p.w {
				continue
			}
			s := p.p[(sy*p.w+sx)*4 : (sy*p.w+sx)*4+4]
			al := uint32(s[3])
			if al == 0 {
				continue
			}
			R, G, B := uint32(s[0]), uint32(s[1]), uint32(s[2])
			if tk > 0 {
				k := 255 - tk
				R, G, B = (R*k+tr*tk*al/255)/255, (G*k+tg*tk*al/255)/255, (B*k+tb*tk*al/255)/255
			}
			if c.pa < 255 {
				q := uint32(c.pa)
				R, G, B, al = R*q/255, G*q/255, B*q/255, al*q/255
			}
			d := row[(x+i)*4 : (x+i)*4+4]
			k := 255 - al
			d[0], d[1], d[2] = uint8(min(255, B+uint32(d[0])*k/255)), uint8(min(255, G+uint32(d[1])*k/255)), uint8(min(255, R+uint32(d[2])*k/255))
		}
	}
}
