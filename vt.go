package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// VT is a terminal screen: it reads what programs such as vim write and keeps
// the resulting grid. It understands what xterm-256color promises.
type VT struct {
	w, h     int
	c        []Cell // colours here: 0 default, palIdx|n palette, otherwise a real colour
	other    []Cell // the screen not in use (main or alternate)
	alt      bool
	x, y     int
	wrap     bool // the cursor is past the last column
	fg, bg   Color
	at       uint8
	rev, dim bool
	saved    [2]vtCursor
	top, bot int // scrolling region, bot excluded
	hist     [][]Cell

	noWrap, origin, insert       bool
	appCur, bracket, sgr, hidden bool
	mouse                        int // 0, 1000, 1002, 1003
	shape                        int
	title                        string
	line                         bool // line drawing characters
	g0, g1                       bool
	shift                        bool
	tabs                         map[int]bool
	last                         rune

	buf   []byte
	reply func(string)
	clip  func(string)
}
type vtCursor struct {
	x, y     int
	fg, bg   Color
	at       uint8
	rev, dim bool
	g0, g1   bool
	shift    bool
}

const palIdx Color = 0x2000000

func newVT(w, h int) *VT {
	v := &VT{w: w, h: h, c: make([]Cell, w*h), other: make([]Cell, w*h), bot: h, reply: func(string) {}, clip: func(string) {}}
	v.erase(v.c)
	v.erase(v.other)
	return v
}
func (v *VT) blank() Cell { return Cell{r: ' ', w: 1, bg: v.bg} }
func (v *VT) erase(c []Cell) {
	b := v.blank()
	for i := range c {
		c[i] = b
	}
}

func (v *VT) resize(w, h int) {
	if w == v.w && h == v.h || w < 2 || h < 2 {
		return
	}
	off := 0
	if !v.alt && v.y >= h { // keep the cursor in sight
		off = v.y - h + 1
		for i := 0; i < off; i++ {
			v.remember(v.c[i*v.w : (i+1)*v.w])
		}
	}
	fit := func(o []Cell, off int) []Cell {
		n := make([]Cell, w*h)
		for i := range n {
			n[i] = Cell{r: ' ', w: 1}
		}
		for y := 0; y < h && y+off < v.h; y++ {
			copy(n[y*w:(y+1)*w], o[(y+off)*v.w:(y+off)*v.w+min(w, v.w)])
		}
		return n
	}
	v.c, v.other = fit(v.c, off), fit(v.other, 0)
	v.w, v.h, v.top, v.bot = w, h, 0, h
	v.x, v.y, v.wrap = min(v.x, w-1), min(max(0, v.y-off), h-1), false
}

func (v *VT) remember(row []Cell) {
	v.hist = append(v.hist, append([]Cell(nil), row...))
	if len(v.hist) > 5000 {
		v.hist = append([][]Cell(nil), v.hist[1000:]...)
	}
}

func (v *VT) scroll(top, bot, n int) { // n > 0: up
	if bot <= top {
		return
	}
	n = max(top-bot, min(bot-top, n))
	if n > 0 {
		if top == 0 && !v.alt {
			for i := 0; i < n; i++ {
				v.remember(v.c[i*v.w : (i+1)*v.w])
			}
		}
		copy(v.c[top*v.w:bot*v.w], v.c[(top+n)*v.w:bot*v.w])
		v.erase(v.c[(bot-n)*v.w : bot*v.w])
	} else if n < 0 {
		copy(v.c[(top-n)*v.w:bot*v.w], v.c[top*v.w:(bot+n)*v.w])
		v.erase(v.c[top*v.w : (top-n)*v.w])
	}
}
func (v *VT) down() {
	if v.y == v.bot-1 {
		v.scroll(v.top, v.bot, 1)
	} else if v.y < v.h-1 {
		v.y++
	}
}

func (v *VT) colors() (Color, Color) {
	fg, bg := v.fg, v.bg
	if v.at&Bold != 0 && fg&palIdx != 0 && fg&^palIdx < 8 {
		fg += 8
	}
	if v.rev {
		fg, bg = bg|vtRev, fg|vtRev
	}
	return fg, bg
}

const vtRev, vtDim Color = 0x4000000, 0x8000000 // "the other default colour", "half strength"

func (v *VT) put(r rune) {
	if v.line && r >= 0x60 && r < 0x7f {
		r = []rune("◆▒␉␌␍␊°±␤␋┘┐┌└┼▔▔─▁▁├┤┴┬│≤≥π≠£·")[r-0x60]
	}
	w := runeW(r)
	if w == 0 {
		x := v.x
		if !v.wrap {
			x--
		}
		if x >= 0 {
			if p := &v.c[v.y*v.w+x]; len(p.x) < 12 {
				p.x += string(r)
			}
		}
		return
	}
	if v.wrap || v.x+w > v.w {
		if !v.noWrap {
			v.x = 0
			v.down()
		} else {
			v.x = v.w - w
		}
		v.wrap = false
	}
	row := v.c[v.y*v.w : (v.y+1)*v.w]
	if v.insert {
		copy(row[min(v.w, v.x+w):], row[v.x:])
	}
	if row[v.x].w == 0 && v.x > 0 {
		row[v.x-1] = Cell{r: ' ', w: 1, bg: row[v.x-1].bg}
	}
	if e := v.x + w; e < v.w && row[e].w == 0 {
		row[e] = Cell{r: ' ', w: 1, bg: row[e].bg}
	}
	fg, bg := v.colors()
	if v.dim {
		fg |= vtDim
	}
	row[v.x] = Cell{r: r, w: uint8(w), fg: fg, bg: bg, at: v.at}
	if w == 2 {
		row[v.x+1] = Cell{fg: fg, bg: bg}
	}
	v.last = r
	if v.x += w; v.x >= v.w {
		v.x, v.wrap = v.w-1, true
	}
}

func (v *VT) save() {
	v.saved[b2i(v.alt)] = vtCursor{v.x, v.y, v.fg, v.bg, v.at, v.rev, v.dim, v.g0, v.g1, v.shift}
}
func (v *VT) restore() {
	s := v.saved[b2i(v.alt)]
	v.x, v.y, v.fg, v.bg, v.at, v.rev, v.dim, v.g0, v.g1, v.shift = min(s.x, v.w-1), min(s.y, v.h-1), s.fg, s.bg, s.at, s.rev, s.dim, s.g0, s.g1, s.shift
	v.wrap, v.line = false, map[bool]bool{false: v.g0, true: v.g1}[v.shift]
}
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (v *VT) write(p []byte) {
	b := append(v.buf, p...)
	for len(b) > 0 {
		n := v.step(b)
		if n == 0 {
			break
		}
		b = b[n:]
	}
	if len(b) > 1<<20 { // an endless sequence: give up on it
		b = nil
	}
	v.buf = append([]byte(nil), b...)
}

// step reads one character or sequence and returns its length, 0 if incomplete.
func (v *VT) step(b []byte) int {
	c := b[0]
	switch {
	case c == 0x1b:
		return v.escape(b)
	case c < 32 || c == 127:
		switch c {
		case '\r':
			v.x, v.wrap = 0, false
		case '\n', 11, 12:
			v.down()
			v.wrap = false
		case 8:
			if v.x > 0 && !v.wrap {
				v.x--
			}
			v.wrap = false
		case '\t':
			v.x, v.wrap = min(v.w-1, (v.x/8+1)*8), false
		case 14, 15:
			v.shift = c == 14
			v.line = map[bool]bool{false: v.g0, true: v.g1}[v.shift]
		}
		return 1
	case c < 0x80:
		v.put(rune(c))
		return 1
	}
	if !utf8.FullRune(b) {
		return 0
	}
	r, n := utf8.DecodeRune(b)
	if r >= 0x80 && r < 0xa0 {
		return n
	}
	v.put(r)
	return n
}

func (v *VT) escape(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				v.csi(string(b[2:i]), b[i])
				return i + 1
			}
			if b[i] < 0x20 {
				return i // broken sequence
			}
		}
		return 0
	case ']', 'P', '_', '^', 'X':
		for i := 2; i < len(b); i++ {
			if b[i] == 7 || b[i] == 0x1b {
				n := i + 1
				if b[i] == 0x1b {
					if i+1 >= len(b) {
						return 0
					}
					if b[i+1] != '\\' {
						return i
					}
					n++
				}
				if b[1] == ']' {
					v.osc(string(b[2:i]))
				} else if b[1] == 'P' {
					v.dcs(string(b[2:i]))
				}
				return n
			}
		}
		return 0
	case '(', ')', '*', '+', '#', '%', ' ':
		if len(b) < 3 {
			return 0
		}
		if b[1] == '(' {
			v.g0 = b[2] == '0'
		} else if b[1] == ')' {
			v.g1 = b[2] == '0'
		}
		v.line = map[bool]bool{false: v.g0, true: v.g1}[v.shift]
		if b[1] == '#' && b[2] == '8' {
			for i := range v.c {
				v.c[i] = Cell{r: 'E', w: 1}
			}
		}
		return 3
	case '7':
		v.save()
	case '8':
		v.restore()
	case 'D':
		v.down()
	case 'E':
		v.x = 0
		v.down()
	case 'M':
		if v.y == v.top {
			v.scroll(v.top, v.bot, -1)
		} else if v.y > 0 {
			v.y--
		}
	case 'c':
		n := newVT(v.w, v.h)
		n.reply, n.clip, n.hist = v.reply, v.clip, v.hist
		*v = *n
	}
	return 2
}

func (v *VT) osc(s string) {
	n, t, _ := strings.Cut(s, ";")
	switch n {
	case "0", "2":
		v.title = t
	case "10":
		if t == "?" {
			v.reply("\x1b]10;rgb:dddd/dddd/dddd\x1b\\")
		}
	case "11":
		if t == "?" {
			v.reply("\x1b]11;rgb:2020/2020/2020\x1b\\")
		}
	case "52":
		if _, d, ok := strings.Cut(t, ";"); ok && d != "?" {
			v.clip(d)
		}
	}
}

// dcs answers the questions about capabilities and settings asked by vim.
func (v *VT) dcs(s string) {
	if q, ok := strings.CutPrefix(s, "$q"); ok {
		switch q {
		case "m":
			v.reply("\x1bP1$r0m\x1b\\")
		case " q":
			v.reply(fmt.Sprintf("\x1bP1$r%d q\x1b\\", v.shape))
		default:
			v.reply("\x1bP0$r\x1b\\")
		}
	} else if strings.HasPrefix(s, "+q") {
		v.reply("\x1bP0+r\x1b\\")
	}
}

func (v *VT) csi(s string, f byte) {
	priv := byte(0)
	if s != "" && s[0] >= '<' && s[0] <= '?' {
		priv, s = s[0], s[1:]
	}
	inter := byte(0)
	if n := len(s); n > 0 && s[n-1] >= 0x20 && s[n-1] <= 0x2f {
		inter, s = s[n-1], s[:n-1]
	}
	var ps []int
	for _, q := range strings.Split(s, ";") {
		q, _, _ = strings.Cut(q, ":")
		n, _ := strconv.Atoi(q)
		ps = append(ps, min(n, 1<<16))
	}
	p := func(i, d int) int {
		if i < len(ps) && ps[i] > 0 {
			return ps[i]
		}
		return d
	}
	if f == 'h' || f == 'l' {
		for _, n := range ps {
			v.mode(priv, n, f == 'h')
		}
		return
	}
	if inter != 0 {
		if inter == ' ' && f == 'q' {
			v.shape = p(0, 0)
		} else if inter == '$' && f == 'p' {
			v.reply(fmt.Sprintf("\x1b[?%d;0$y", p(0, 0)))
		}
		return
	}
	if priv != 0 {
		if priv == '>' && f == 'c' {
			v.reply("\x1b[>41;354;0c")
		}
		return
	}
	row := v.c[v.y*v.w : (v.y+1)*v.w]
	goY := func(y int) {
		lo, hi := 0, v.h-1
		if v.origin {
			y, lo, hi = y+v.top, v.top, v.bot-1
		}
		v.y = max(lo, min(hi, y))
	}
	if f != 'm' && f != 'n' && f != 'c' && f != 't' && f != 'b' {
		v.wrap = false
	}
	switch f {
	case 'A':
		lo := 0
		if v.y >= v.top {
			lo = v.top
		}
		v.y = max(lo, v.y-p(0, 1))
	case 'B', 'e':
		hi := v.h - 1
		if v.y < v.bot {
			hi = v.bot - 1
		}
		v.y = min(hi, v.y+p(0, 1))
	case 'C', 'a':
		v.x = min(v.w-1, v.x+p(0, 1))
	case 'D':
		v.x = max(0, v.x-p(0, 1))
	case 'E':
		v.x, v.y = 0, min(v.h-1, v.y+p(0, 1))
	case 'F':
		v.x, v.y = 0, max(0, v.y-p(0, 1))
	case 'G', '`':
		v.x = min(v.w, p(0, 1)) - 1
	case 'd':
		goY(p(0, 1) - 1)
	case 'H', 'f':
		goY(p(0, 1) - 1)
		v.x = min(v.w, p(1, 1)) - 1
	case 'I':
		v.x = min(v.w-1, (v.x/8+p(0, 1))*8)
	case 'Z':
		v.x = max(0, ((v.x+7)/8-p(0, 1))*8)
	case 'J':
		i := v.y*v.w + v.x
		switch p(0, 0) {
		case 0:
			v.erase(v.c[i:])
		case 1:
			v.erase(v.c[:i+1])
		case 3:
			v.hist = nil
		default:
			v.erase(v.c)
		}
	case 'K':
		switch p(0, 0) {
		case 0:
			v.erase(row[v.x:])
		case 1:
			v.erase(row[:v.x+1])
		default:
			v.erase(row)
		}
	case 'X':
		v.erase(row[v.x:min(v.w, v.x+p(0, 1))])
	case '@':
		n := min(p(0, 1), v.w-v.x)
		copy(row[v.x+n:], row[v.x:])
		v.erase(row[v.x : v.x+n])
	case 'P':
		n := min(p(0, 1), v.w-v.x)
		copy(row[v.x:], row[v.x+n:])
		v.erase(row[v.w-n:])
	case 'L', 'M':
		if v.y >= v.top && v.y < v.bot {
			n := p(0, 1)
			if f == 'L' {
				n = -n
			}
			t := v.alt // deleted lines are not history
			v.alt = true
			v.scroll(v.y, v.bot, n)
			v.alt, v.x = t, 0
		}
	case 'S':
		v.scroll(v.top, v.bot, p(0, 1))
	case 'T':
		v.scroll(v.top, v.bot, -p(0, 1))
	case 'b':
		for i := 0; i < min(p(0, 1), v.w*v.h) && v.last != 0; i++ {
			v.put(v.last)
		}
	case 'r':
		t, b := p(0, 1)-1, min(v.h, p(1, v.h))
		if t < b-1 {
			v.top, v.bot = t, b
			v.x = 0
			goY(0)
		}
	case 's':
		v.save()
	case 'u':
		v.restore()
	case 'n':
		if p(0, 0) == 6 {
			v.reply(fmt.Sprintf("\x1b[%d;%dR", v.y+1, v.x+1))
		} else {
			v.reply("\x1b[0n")
		}
	case 'c':
		v.reply("\x1b[?62;22c")
	case 'm':
		v.sgrSet(s)
	}
}

func (v *VT) mode(priv byte, n int, on bool) {
	if priv == 0 {
		if n == 4 {
			v.insert = on
		}
		return
	}
	switch n {
	case 1:
		v.appCur = on
	case 6:
		v.origin = on
		v.x, v.y = 0, 0
		if on {
			v.y = v.top
		}
	case 7:
		v.noWrap = !on
	case 25:
		v.hidden = !on
	case 1000, 1002, 1003:
		v.mouse = 0
		if on {
			v.mouse = n
		}
	case 1006:
		v.sgr = on
	case 2004:
		v.bracket = on
	case 47, 1047, 1049:
		if on == v.alt {
			return
		}
		if on && n == 1049 {
			v.save()
		}
		v.c, v.other, v.alt = v.other, v.c, on
		if on {
			v.erase(v.c)
		} else if n == 1049 {
			v.restore()
		}
		v.top, v.bot = 0, v.h
	case 1048:
		if on {
			v.save()
		} else {
			v.restore()
		}
	}
}

func (v *VT) sgrSet(s string) {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ';' })
	if len(f) == 0 {
		f = []string{"0"}
	}
	num := func(i int) int {
		if i < len(f) {
			n, _ := strconv.Atoi(f[i])
			return n
		}
		return 0
	}
	ext := func(q []int) (Color, int) { // after 38 or 48
		if len(q) > 1 && q[0] == 5 {
			return palIdx | Color(q[1]&255), 2
		}
		if len(q) > 3 && q[0] == 2 {
			return hex(uint32(q[1]&255)<<16 | uint32(q[2]&255)<<8 | uint32(q[3]&255)), 4
		}
		return 0, len(q)
	}
	for i := 0; i < len(f); i++ {
		if h := strings.Split(f[i], ":"); len(h) > 1 { // 38:2::r:g:b
			var q []int
			for j, x := range h[1:] {
				if x == "" && j == 1 {
					continue
				}
				n, _ := strconv.Atoi(x)
				q = append(q, n)
			}
			switch h[0] {
			case "38":
				v.fg, _ = ext(q)
			case "48":
				v.bg, _ = ext(q)
			case "4":
				v.at &^= Under
				if q[0] > 0 {
					v.at |= Under
				}
			}
			continue
		}
		n := num(i)
		switch {
		case n == 0:
			v.fg, v.bg, v.at, v.rev, v.dim = 0, 0, 0, false, false
		case n == 1:
			v.at |= Bold
		case n == 2:
			v.dim = true
		case n == 3:
			v.at |= Italic
		case n == 4:
			v.at |= Under
		case n == 7:
			v.rev = true
		case n == 9:
			v.at |= Strike
		case n == 22:
			v.at &^= Bold
			v.dim = false
		case n == 23:
			v.at &^= Italic
		case n == 24:
			v.at &^= Under
		case n == 27:
			v.rev = false
		case n == 29:
			v.at &^= Strike
		case n >= 30 && n < 38:
			v.fg = palIdx | Color(n-30)
		case n >= 40 && n < 48:
			v.bg = palIdx | Color(n-40)
		case n >= 90 && n < 98:
			v.fg = palIdx | Color(n-82)
		case n >= 100 && n < 108:
			v.bg = palIdx | Color(n-92)
		case n == 39:
			v.fg = 0
		case n == 49:
			v.bg = 0
		case n == 38 || n == 48 || n == 58:
			var q []int
			for j := i + 1; j < len(f) && j < i+5; j++ {
				q = append(q, num(j))
			}
			c, k := ext(q)
			i += k
			if n == 38 {
				v.fg = c
			} else if n == 48 {
				v.bg = c
			}
		}
	}
}

// real turns a colour of the screen into one that can be drawn, with the theme's palette.
func (t *Theme) real(c Color, fg bool) Color {
	half := c&vtDim != 0
	c &^= vtDim
	if c&vtRev != 0 { // colours swapped by reverse video
		if c &^= vtRev; c == 0 {
			fg = !fg
		}
	}
	switch {
	case c == 0 && fg:
		c = t.fg
	case c == 0:
		c = t.bg
	case c&palIdx != 0:
		n := int(c & 255)
		switch {
		case n < 16:
			dk, wh := mix(t.bg, hex(0), .35), mix(t.fg, t.bg, .18)
			if t.light {
				dk, wh = t.fg, t.hover
			}
			l := []Color{dk, t.red, t.green, t.yellow, t.accent, t.violet, mix(t.accent, t.green, .5), wh}
			if c = l[n%8]; n >= 8 {
				c = mix(c, t.fg, .25)
				if n == 8 {
					c = t.dim
				}
				if n == 15 {
					c = t.fg
				}
			}
		case n < 232:
			v := func(k int) uint32 {
				if k == 0 {
					return 0
				}
				return uint32(55 + 40*k)
			}
			n -= 16
			c = hex(v(n/36)<<16 | v(n/6%6)<<8 | v(n%6))
		default:
			g := uint32(8 + 10*(n-232))
			c = hex(g<<16 | g<<8 | g)
		}
	}
	if half {
		c = mix(c, t.bg, .45)
	}
	return c
}

// vtKey: what a terminal sends for a key.
func vtKey(ev Event, app bool) string {
	k := ev.key
	if ev.text != "" && !strings.HasPrefix(k, "ctrl+") && !strings.HasPrefix(k, "alt+") {
		return ev.text
	}
	mod := 1
	for _, m := range []struct {
		p string
		n int
	}{{"ctrl+", 4}, {"alt+", 2}, {"shift+", 1}} {
		if r, ok := strings.CutPrefix(k, m.p); ok && r != "" {
			k, mod = r, mod+m.n
		}
	}
	esc := ""
	if (mod-1)&2 != 0 {
		esc = "\x1b"
	}
	switch k {
	case "enter":
		return esc + "\r"
	case "tab":
		if (mod-1)&1 != 0 {
			return "\x1b[Z"
		}
		return "\t"
	case "backspace":
		return esc + "\x7f"
	case "esc":
		return "\x1b"
	case "space":
		if (mod-1)&4 != 0 {
			return "\x00"
		}
		return esc + " "
	}
	if l, ok := map[string]string{"up": "A", "down": "B", "right": "C", "left": "D", "home": "H", "end": "F", "f1": "P", "f2": "Q", "f3": "R", "f4": "S"}[k]; ok {
		if mod > 1 {
			return fmt.Sprintf("\x1b[1;%d%s", mod, l)
		}
		if app || k[0] == 'f' {
			return "\x1bO" + l
		}
		return "\x1b[" + l
	}
	if n, ok := map[string]int{"insert": 2, "delete": 3, "pgup": 5, "pgdown": 6, "f5": 15, "f6": 17, "f7": 18, "f8": 19, "f9": 20, "f10": 21, "f11": 23, "f12": 24}[k]; ok {
		if mod > 1 {
			return fmt.Sprintf("\x1b[%d;%d~", n, mod)
		}
		return fmt.Sprintf("\x1b[%d~", n)
	}
	if (mod-1)&4 != 0 && len(k) == 1 {
		switch c := k[0]; {
		case c >= 'a' && c <= 'z':
			return esc + string(rune(c-'a'+1))
		case c == '@':
			return esc + "\x00"
		case c >= '[' && c <= '_':
			return esc + string(rune(c-'@'))
		case c == '/':
			return esc + "\x1f"
		}
	}
	if utf8.RuneCountInString(k) == 1 {
		return esc + k
	}
	return ""
}
