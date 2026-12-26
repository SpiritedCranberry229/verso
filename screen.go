package main

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Color: 0 = transparent (keeps what is below), otherwise 0x1RRGGBB.
type Color uint32

func hex(u uint32) Color { return Color(u | 1<<24) }
func rgb(r, g, b float64) Color {
	c := func(f float64) uint32 { return uint32(math.Max(0, math.Min(255, f+.5))) }
	return hex(c(r)<<16 | c(g)<<8 | c(b))
}
func (c Color) f() (r, g, b float64) {
	return float64(c >> 16 & 255), float64(c >> 8 & 255), float64(c & 255)
}
func mix(a, b Color, t float64) Color {
	if t <= 0 || b == 0 {
		return a
	}
	if t >= 1 || a == 0 {
		return b
	}
	ar, ag, ab := a.f()
	br, bg, bb := b.f()
	return rgb(ar+(br-ar)*t, ag+(bg-ag)*t, ab+(bb-ab)*t)
}
func shade(c Color, f float64) Color {
	if c == 0 {
		return 0
	}
	r, g, b := c.f()
	return rgb(r*f, g*f, b*f)
}
func lum(c Color) float64 {
	r, g, b := c.f()
	return (.299*r + .587*g + .114*b) / 255
}

// contrast: readable text on a solid colour
func onColor(c Color) Color {
	if lum(c) > .55 {
		return hex(0x141824)
	}
	return hex(0xffffff)
}

const (
	Bold = 1 << iota
	Italic
	Under
	Strike
)

type Rect struct{ x, y, w, h int }

func (r Rect) has(x, y int) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }
func (r Rect) inset(dx, dy int) Rect {
	return Rect{r.x + dx, r.y + dy, max(0, r.w-2*dx), max(0, r.h-2*dy)}
}
func (r Rect) and(o Rect) Rect {
	x, y := max(r.x, o.x), max(r.y, o.y)
	return Rect{x, y, max(0, min(r.x+r.w, o.x+o.w)-x), max(0, min(r.y+r.h, o.y+o.h)-y)}
}
func lerpRect(a, b Rect, t float64) Rect {
	l := func(p, q int) int { return int(math.Round(float64(p) + float64(q-p)*t)) }
	return Rect{l(a.x, b.x), l(a.y, b.y), l(a.w, b.w), l(a.h, b.h)}
}

type Cell struct {
	r      rune // 0 = second half of a wide character
	x      string
	fg, bg Color
	at     uint8
	w      uint8

	pic            *Pic // a picture under the character
	sx, sy, sw, sh int16
	pa, tk         uint8 // its opacity, and how much of tc covers it
	tc             Color
	under          *Cell // what is seen through the picture; never changed, only replaced
}

type Buf struct {
	w, h  int
	c     []Cell
	clip  Rect
	alpha float64
}

func newBuf(w, h int, bg Color) *Buf {
	b := &Buf{w: w, h: h, c: make([]Cell, w*h), clip: Rect{0, 0, w, h}, alpha: 1}
	for i := range b.c {
		b.c[i] = Cell{r: ' ', fg: bg, bg: bg, w: 1}
	}
	return b
}
func (b *Buf) copy() *Buf {
	n := *b
	n.c = append([]Cell(nil), b.c...)
	return &n
}

// within runs fn with a temporary clip and opacity.
func (b *Buf) within(r Rect, alpha float64, fn func()) {
	oc, oa := b.clip, b.alpha
	b.clip, b.alpha = oc.and(r), oa*alpha
	fn()
	b.clip, b.alpha = oc, oa
}

func (b *Buf) put(x, y int, r rune, x2 string, fg, bg Color, at uint8, w int) {
	if !b.clip.has(x, y) || b.alpha < .04 {
		return
	}
	if w == 2 && !b.clip.has(x+1, y) {
		r, w, x2 = ' ', 1, ""
	}
	i := y*b.w + x
	p := &b.c[i]
	if p.w == 0 && x > 0 { // splitting a wide character
		b.c[i-1].r, b.c[i-1].w, b.c[i-1].x = ' ', 1, ""
	}
	if p.w == 2 && w == 1 && x+1 < b.w {
		n := &b.c[i+1]
		n.r, n.w = ' ', 1
	}
	under := p.bg
	nb := under
	if bg != 0 {
		nb = mix(under, bg, b.alpha)
	}
	if fg == 0 {
		fg = p.fg
	}
	nf := fg
	if b.alpha < 1 {
		nf = mix(nb, fg, b.alpha)
	}
	if bg != 0 && (b.alpha >= 1 || p.pic == nil) {
		*p = Cell{}
	} else if bg != 0 { // half-transparent: the picture still shows
		p.veil(bg, b.alpha)
	}
	p.r, p.x, p.fg, p.bg, p.at, p.w = r, x2, nf, nb, at, uint8(w)
	if w == 2 {
		n := &b.c[i+1]
		if n.w == 2 && x+2 < b.w {
			b.c[i+2].r, b.c[i+2].w = ' ', 1
		}
		*n = Cell{fg: nf, bg: nb, at: at}
	}
}

func (b *Buf) set(x, y int, r rune, fg, bg Color) { b.put(x, y, r, "", fg, bg, 0, 1) }

func (b *Buf) fill(r Rect, bg Color) {
	r = r.and(b.clip)
	for y := r.y; y < r.y+r.h; y++ {
		for x := r.x; x < r.x+r.w; x++ {
			b.put(x, y, ' ', "", bg, bg, 0, 1)
		}
	}
}

// tint colours the background without touching the characters.
func (b *Buf) tint(r Rect, c Color, t float64) {
	r = r.and(b.clip)
	for y := r.y; y < r.y+r.h; y++ {
		for x := r.x; x < r.x+r.w; x++ {
			p := &b.c[y*b.w+x]
			p.bg, p.fg = mix(p.bg, c, t), mix(p.fg, c, t)
			p.veil(c, t)
		}
	}
}

// text writes a line; control characters never get through.
func (b *Buf) text(x, y int, s string, fg, bg Color, at uint8) int {
	last := -1
	for _, r := range s {
		w := runeW(r)
		if w == 0 {
			if last >= 0 && unicode.Is(unicode.Mn, r) && b.clip.has(last, y) && b.alpha >= .04 {
				p := &b.c[y*b.w+last]
				if len(p.x) < 12 {
					p.x += string(r)
				}
			}
			continue
		}
		if r < 32 || r >= 0x7f && r < 0xa0 || r == utf8.RuneError {
			r = '·'
		}
		b.put(x, y, r, "", fg, bg, at, w)
		last = x
		x += w
	}
	return x
}

func (b *Buf) center(r Rect, y int, s string, fg, bg Color, at uint8) {
	s = fit(s, r.w)
	b.text(r.x+(r.w-strW(s))/2, y, s, fg, bg, at)
}
func (b *Buf) right(xEnd, y int, s string, fg, bg Color, at uint8) int {
	x := xEnd - strW(s)
	b.text(x, y, s, fg, bg, at)
	return x
}

// box: a frame with round corners
func (b *Buf) box(r Rect, fg, bg Color) {
	if r.w < 2 || r.h < 2 {
		return
	}
	if bg != 0 {
		b.fill(r, bg)
	}
	for x := r.x + 1; x < r.x+r.w-1; x++ {
		b.set(x, r.y, '─', fg, bg)
		b.set(x, r.y+r.h-1, '─', fg, bg)
	}
	for y := r.y + 1; y < r.y+r.h-1; y++ {
		b.set(r.x, y, '│', fg, bg)
		b.set(r.x+r.w-1, y, '│', fg, bg)
	}
	b.set(r.x, r.y, '╭', fg, bg)
	b.set(r.x+r.w-1, r.y, '╮', fg, bg)
	b.set(r.x, r.y+r.h-1, '╰', fg, bg)
	b.set(r.x+r.w-1, r.y+r.h-1, '╯', fg, bg)
}

func (b *Buf) shadow(r Rect) {
	for y := r.y + 1; y <= r.y+r.h; y++ {
		for x := r.x + 2; x < r.x+r.w+2; x++ {
			if !r.has(x, y) && b.clip.has(x, y) {
				p := &b.c[y*b.w+x]
				f := .6
				if lum(p.bg) > .5 {
					f = .86
				}
				p.bg, p.fg = shade(p.bg, f), shade(p.fg, f)
				p.veil(hex(0), 1-f)
			}
		}
	}
}

// ---- character width

var wide = [][2]rune{{0x1100, 0x115f}, {0x231a, 0x231b}, {0x23e9, 0x23ec}, {0x23f0, 0x23f0}, {0x23f3, 0x23f3},
	{0x25fd, 0x25fe}, {0x2614, 0x2615}, {0x2630, 0x2637}, {0x2648, 0x2653}, {0x267f, 0x267f}, {0x2693, 0x2693},
	{0x26a1, 0x26a1}, {0x26aa, 0x26ab}, {0x26bd, 0x26be}, {0x26c4, 0x26c5}, {0x26ce, 0x26ce}, {0x26d4, 0x26d4},
	{0x26ea, 0x26ea}, {0x26f2, 0x26f3}, {0x26f5, 0x26f5}, {0x26fa, 0x26fa}, {0x26fd, 0x26fd}, {0x2705, 0x2705},
	{0x270a, 0x270b}, {0x2728, 0x2728}, {0x274c, 0x274c}, {0x274e, 0x274e}, {0x2753, 0x2755}, {0x2757, 0x2757},
	{0x2795, 0x2797}, {0x27b0, 0x27b0}, {0x27bf, 0x27bf}, {0x2b1b, 0x2b1c}, {0x2b50, 0x2b50}, {0x2b55, 0x2b55},
	{0x2e80, 0x303e}, {0x3041, 0x33ff}, {0x3400, 0x4dbf}, {0x4e00, 0xa4cf}, {0xa960, 0xa97f}, {0xac00, 0xd7a3},
	{0xf900, 0xfaff}, {0xfe30, 0xfe6f}, {0xff00, 0xff60}, {0xffe0, 0xffe6}, {0x16fe0, 0x18cff}, {0x1aff0, 0x1b2ff},
	{0x1f004, 0x1f004}, {0x1f0cf, 0x1f0cf}, {0x1f18e, 0x1f18e}, {0x1f191, 0x1f19a}, {0x1f200, 0x1f320},
	{0x1f32d, 0x1f335}, {0x1f337, 0x1f37c}, {0x1f37e, 0x1f393}, {0x1f3a0, 0x1f3ca}, {0x1f3cf, 0x1f3d3},
	{0x1f3e0, 0x1f3f0}, {0x1f3f4, 0x1f3f4}, {0x1f3f8, 0x1f43e}, {0x1f440, 0x1f440}, {0x1f442, 0x1f4fc},
	{0x1f4ff, 0x1f53d}, {0x1f54b, 0x1f54e}, {0x1f550, 0x1f567}, {0x1f57a, 0x1f57a}, {0x1f595, 0x1f596},
	{0x1f5a4, 0x1f5a4}, {0x1f5fb, 0x1f64f}, {0x1f680, 0x1f6c5}, {0x1f6cc, 0x1f6cc}, {0x1f6d0, 0x1f6d2},
	{0x1f6d5, 0x1f6d7}, {0x1f6dc, 0x1f6df}, {0x1f6eb, 0x1f6ec}, {0x1f6f4, 0x1f6fc}, {0x1f7e0, 0x1f7f0},
	{0x1f90c, 0x1f93a}, {0x1f93c, 0x1f945}, {0x1f947, 0x1f9ff}, {0x1fa70, 0x1faff}, {0x20000, 0x3fffd}}

func runeW(r rune) int {
	if r < 0x300 {
		if r == 0xad {
			return 0
		}
		return 1
	}
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) || r >= 0x1160 && r <= 0x11ff {
		return 0
	}
	if r < 0x1100 {
		return 1
	}
	lo, hi := 0, len(wide)
	for lo < hi {
		m := (lo + hi) / 2
		if r > wide[m][1] {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(wide) && r >= wide[lo][0] {
		return 2
	}
	return 1
}
func strW(s string) (n int) {
	for _, r := range s {
		n += runeW(r)
	}
	return
}

// fit cuts at the end with "…"
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if strW(s) <= w {
		return s
	}
	n := 0
	for i, r := range s {
		if n += runeW(r); n > w-1 {
			return s[:i] + "…"
		}
	}
	return s
}
func fitLeft(s string, w int) string {
	if strW(s) <= w {
		return s
	}
	if w <= 1 {
		return fit(s, w)
	}
	rs := []rune(s)
	n, i := 0, len(rs)
	for i > 0 && n+runeW(rs[i-1]) <= w-1 {
		i--
		n += runeW(rs[i])
	}
	return "…" + string(rs[i:])
}

// fitName cuts in the middle, so the extension stays visible
func fitName(s string, w int) string {
	if strW(s) <= w || w < 8 {
		return fit(s, w)
	}
	tail := fitLeft(s, min(w/3+1, 9))[len("…"):]
	head := fit(s, w-strW(tail))
	return head + tail
}
func pad(s string, w int) string {
	s = fit(s, w)
	return s + strings.Repeat(" ", max(0, w-strW(s)))
}

// wrapName breaks a name in at most n lines
func wrapName(s string, w, n int) []string {
	var out []string
	for len(out) < n-1 && strW(s) > w {
		k, cut, soft := 0, 0, 0
		for i, r := range s {
			if k += runeW(r); k > w {
				break
			}
			cut = i + utf8.RuneLen(r)
			if strings.ContainsRune(" -_.", r) && k > w/2 {
				soft = cut
				if r == '.' {
					soft = i
				}
			}
		}
		if soft > 0 {
			cut = soft
		}
		if cut == 0 {
			break
		}
		out = append(out, strings.TrimSpace(s[:cut]))
		s = strings.TrimLeft(s[cut:], " ")
	}
	return append(out, fitName(s, w))
}

func iabs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
