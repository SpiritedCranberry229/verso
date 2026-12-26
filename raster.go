package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Raster draws the cell grid in pixels.

//go:embed fonts/JetBrainsMono-Regular.ttf
var fontRegular []byte

//go:embed fonts/JetBrainsMono-Bold.ttf
var fontBold []byte

//go:embed fonts/JetBrainsMono-Italic.ttf
var fontItalic []byte

//go:embed fonts/DejaVuSansMono.ttf
var fontSymbols []byte

//go:embed fonts/symbols.ttf
var fontMore []byte // three DejaVu Sans signs the others lack

const baseText = 15.0

type face struct {
	f     *sfnt.Font
	color *bitmapFont
	fh    *os.File
}

type glyphKey struct {
	r  rune
	at uint8
	w  uint8
}
type glyph struct {
	mask  *image.Alpha
	color *image.RGBA
}

type Raster struct {
	px     float64 // font height
	cw, ch int
	base   int
	faces  [3]*face // regular, bold, italic
	sym    *face
	more   *face
	cache  map[glyphKey]*glyph
	loaded func() // a system font is ready: redraw

	mu     sync.Mutex // guards what follows
	extra  []*face
	asked  map[rune]bool
	files  map[string]*face
	pix    []byte // BGRX
	w, h   int
	stride int
}

func newRaster(px float64) *Raster {
	r := &Raster{asked: map[rune]bool{}, files: map[string]*face{}}
	for i, b := range [][]byte{fontRegular, fontBold, fontItalic} {
		r.faces[i] = parseFace(b)
	}
	r.sym, r.more = parseFace(fontSymbols), parseFace(fontMore)
	r.resize(px)
	return r
}
func parseFace(b []byte) *face {
	f, err := sfnt.Parse(b)
	if err != nil {
		panic(err) // font embedded in the program: cannot happen
	}
	return &face{f: f}
}

func (r *Raster) resize(px float64) {
	r.px = px
	r.cw = max(4, int(math.Round(px*.6)))
	r.ch = max(8, int(math.Round(px*1.3)))
	r.base = int(math.Round((float64(r.ch)-px*1.32)/2 + px*1.02))
	r.cache = map[glyphKey]*glyph{}
}

func (r *Raster) glyph(c Cell) *glyph {
	k := glyphKey{c.r, c.at & (Bold | Italic), max(1, c.w)}
	if g, ok := r.cache[k]; ok {
		return g
	}
	g := &glyph{}
	w := r.cw * int(k.w)
	if g.mask = lineGlyph(k.r, w, r.ch, r.px); g.mask == nil {
		r.outline(g, k, w)
	}
	r.cache[k] = g
	return g
}

func (r *Raster) outline(g *glyph, k glyphKey, w int) {
	first := r.faces[0]
	if k.at&Bold != 0 {
		first = r.faces[1]
	} else if k.at&Italic != 0 {
		first = r.faces[2]
	}
	emoji := k.w == 2 && (k.r >= 0x1f000 || k.r < 0x2e80)
	r.mu.Lock()
	list := append([]*face{first, r.faces[0], r.sym, r.more}, r.extra...)
	if emoji { // colour ones first
		list = append(append([]*face{}, r.extra...), list...)
	}
	r.mu.Unlock()
	if emoji {
		r.ask(k.r)
	}
	var buf sfnt.Buffer
	for _, f := range list {
		gi, err := f.f.GlyphIndex(&buf, k.r)
		if err != nil || gi == 0 {
			continue
		}
		if f.color != nil {
			if im := f.color.glyph(int(gi)); im != nil {
				g.color = fitImage(im, w, r.ch)
				return
			}
			continue
		}
		if m := r.fill(f.f, gi, w); m != nil {
			g.mask = m
			return
		}
	}
	// no font has it yet: a box meanwhile
	g.mask = image.NewAlpha(image.Rect(0, 0, w, r.ch))
	x0, x1, y0, y1 := 1, w-2, r.base-int(r.px*.65), r.base
	for x := x0; x <= x1; x++ {
		g.mask.Pix[y0*w+x], g.mask.Pix[y1*w+x] = 110, 110
	}
	for y := y0; y <= y1; y++ {
		g.mask.Pix[y*w+x0], g.mask.Pix[y*w+x1] = 110, 110
	}
	r.ask(k.r)
}

func (r *Raster) fill(f *sfnt.Font, gi sfnt.GlyphIndex, w int) *image.Alpha {
	var buf sfnt.Buffer
	px := r.px
	adv := func() float64 {
		a, err := f.GlyphAdvance(&buf, gi, fixed.Int26_6(px*64), font.HintingNone)
		if err != nil {
			return 0
		}
		return float64(a) / 64
	}
	a := adv()
	if lim := float64(w) * 1.04; a > lim { // a sign from another font too wide for the cell
		px *= lim / a
		a = lim
	}
	segs, err := f.LoadGlyph(&buf, gi, fixed.Int26_6(px*64), nil)
	if err != nil {
		return nil
	}
	dx, dy := 0.0, float64(r.base)
	if a > 0 {
		dx = (float64(w) - a) / 2
	}
	z := vector.NewRasterizer(w, r.ch)
	p := func(q fixed.Point26_6) (float32, float32) {
		return float32(float64(q.X)/64 + dx), float32(float64(q.Y)/64 + dy)
	}
	for _, s := range segs {
		x, y := p(s.Args[0])
		switch s.Op {
		case sfnt.SegmentOpMoveTo:
			z.ClosePath()
			z.MoveTo(x, y)
		case sfnt.SegmentOpLineTo:
			z.LineTo(x, y)
		case sfnt.SegmentOpQuadTo:
			x2, y2 := p(s.Args[1])
			z.QuadTo(x, y, x2, y2)
		case sfnt.SegmentOpCubeTo:
			x2, y2 := p(s.Args[1])
			x3, y3 := p(s.Args[2])
			z.CubeTo(x, y, x2, y2, x3, y3)
		}
	}
	z.ClosePath()
	m := image.NewAlpha(image.Rect(0, 0, w, r.ch))
	z.DrawOp = draw.Src
	z.Draw(m, m.Bounds(), image.Opaque, image.Point{})
	return m
}

// ask looks in the background for a system font able to draw r.
func (r *Raster) ask(c rune) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked[c] {
		return
	}
	r.asked[c] = true
	go func() {
		pat := ":charset=" + strconv.FormatInt(int64(c), 16)
		if c >= 0x1f000 {
			pat = "emoji" + pat
		}
		out, err := exec.Command("fc-match", "-s", "-f", "%{file}\t%{index}\n", pat).Output()
		if err != nil {
			return
		}
		found := false
		for i, l := range strings.Split(string(out), "\n") {
			name, idx, _ := strings.Cut(l, "\t")
			n, err := strconv.Atoi(idx)
			if err != nil || found || i > 40 {
				break
			}
			key := name + "\t" + strconv.Itoa(n&0xffff)
			r.mu.Lock()
			f, known := r.files[key]
			r.mu.Unlock()
			if !known {
				f = loadFace(name, n&0xffff)
			}
			ok := f != nil && f.draws(c)
			r.mu.Lock()
			if _, again := r.files[key]; !again && (ok || f == nil) {
				if r.files[key] = f; ok {
					r.extra = append(r.extra, f)
				}
			} else if !again {
				f.fh.Close()
			}
			found = ok
			r.mu.Unlock()
		}
		if !found {
			return
		}
		if r.loaded != nil {
			r.loaded()
		}
	}()
}

func (f *face) draws(c rune) bool {
	var buf sfnt.Buffer
	gi, err := f.f.GlyphIndex(&buf, c)
	if err != nil || gi == 0 {
		return false
	}
	if f.color != nil {
		return f.color.glyph(int(gi)) != nil
	}
	_, err = f.f.LoadGlyph(&buf, gi, 16*64, nil)
	return err == nil
}

func loadFace(name string, idx int) *face {
	fh, err := os.Open(name) // stays open: glyphs are read when needed
	if err != nil {
		return nil
	}
	c, err := sfnt.ParseCollectionReaderAt(fh)
	if err != nil || idx >= c.NumFonts() {
		fh.Close()
		return nil
	}
	f, err := c.Font(idx)
	if err != nil {
		fh.Close()
		return nil
	}
	return &face{f: f, color: openBitmapFont(fh), fh: fh}
}

func fitImage(im image.Image, w, h int) *image.RGBA {
	b := im.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return nil
	}
	k := math.Min(float64(w)/float64(b.Dx()), float64(h)*.92/float64(b.Dy()))
	iw, ih := max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	o := image.Pt((w-iw)/2, (h-ih)/2)
	xdraw.CatmullRom.Scale(out, image.Rectangle{Min: o, Max: o.Add(image.Pt(iw, ih))}, im, b, xdraw.Src, nil)
	return out
}

// ---- drawing

// cell draws one cell at pixel (x, y).
func (r *Raster) cell(x, y int, c Cell) {
	w := r.cw * int(max(1, c.w))
	r.rect(x, y, w, r.ch, c.bg)
	r.over(x, y, w, &c)
}

// over draws what stands on the background: what is under the picture, the picture, the character.
func (r *Raster) over(x, y, w int, k *Cell) {
	c := *k
	if c.pic != nil {
		if c.under != nil {
			r.over(x, y, w, c.under)
		}
		r.tile(x, y, &c)
	}
	if c.r != ' ' && c.r != 0 {
		if c.x != "" { // detached accents (names coming from macOS)
			rs := []rune(c.x)
			if k := compose(c.r, rs[0]); k != 0 {
				c.r, rs = k, rs[1:]
			}
			for _, m := range rs {
				r.blend(x, y, w, r.glyph(Cell{r: m, w: c.w, at: c.at}), c.fg)
			}
		}
		r.blend(x, y, w, r.glyph(c), c.fg)
	}
	t := max(1, int(r.px/14))
	if c.at&Under != 0 {
		r.rect(x, y+min(r.ch-t, r.base+t+1), w, t, c.fg)
	}
	if c.at&Strike != 0 {
		r.rect(x, y+r.base-int(r.px*.27), w, t, c.fg)
	}
}

func (r *Raster) rect(x, y, w, h int, c Color) {
	x1, y1 := min(r.w, x+w), min(r.h, y+h)
	x, y = max(0, x), max(0, y)
	if x >= x1 || y >= y1 {
		return
	}
	v := uint32(c)&0xffffff | 0xff000000
	first := r.pix[y*r.stride+x*4 : y*r.stride+x1*4]
	for i := 0; i < len(first); i += 4 {
		binary.LittleEndian.PutUint32(first[i:], v)
	}
	for j := y + 1; j < y1; j++ {
		copy(r.pix[j*r.stride+x*4:], first)
	}
}

func (r *Raster) blend(x, y, w int, g *glyph, fg Color) {
	fr, fgr, fb := uint32(fg>>16&255), uint32(fg>>8&255), uint32(fg&255)
	for j := 0; j < r.ch && y+j < r.h; j++ {
		if y+j < 0 {
			continue
		}
		n := min(w, r.w-x)
		if n <= 0 {
			return
		}
		row := r.pix[(y+j)*r.stride+x*4:]
		if g.color != nil {
			src := g.color.Pix[j*g.color.Stride:]
			for i := 0; i < n; i++ {
				s, d := src[i*4:i*4+4], row[i*4:i*4+4]
				if s[3] == 0 {
					continue
				}
				k := 255 - uint32(s[3])
				d[0], d[1], d[2] = s[2]+uint8(uint32(d[0])*k/255), s[1]+uint8(uint32(d[1])*k/255), s[0]+uint8(uint32(d[2])*k/255)
			}
			continue
		}
		if g.mask == nil {
			return
		}
		src := g.mask.Pix[j*g.mask.Stride:]
		for i := 0; i < n; i++ {
			k := uint32(src[i])
			if k == 0 {
				continue
			}
			d := row[i*4 : i*4+4]
			d[0] = uint8((fb*k + uint32(d[0])*(255-k) + 127) / 255)
			d[1] = uint8((fgr*k + uint32(d[1])*(255-k) + 127) / 255)
			d[2] = uint8((fr*k + uint32(d[2])*(255-k) + 127) / 255)
		}
	}
}

// ---- lines and blocks: drawn here so they tile to the pixel between cells

func lineGlyph(r rune, w, h int, px float64) *image.Alpha {
	if (r < 0x2500 || r > 0x259f) && r != '⧉' {
		return nil
	}
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	if r == '⧉' { // two overlapping sheets: none of the embedded fonts has it
		t, n := max(1, int(math.Round(px/15))), max(4, w*2/3)
		y := h/2 - (w-1)/2
		for _, o := range [][2]int{{w - n, y}, {0, y + w - n}} {
			for j := 0; j < n; j++ {
				for i := 0; i < n; i++ {
					a := uint8(0)
					if i < t || j < t || i >= n-t || j >= n-t {
						a = 255
					}
					m.Pix[(o[1]+j)*w+o[0]+i] = a
				}
			}
		}
		return m
	}
	fill := func(x0, y0, x1, y1 int, a uint8) *image.Alpha {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				m.Pix[y*w+x] = a
			}
		}
		return m
	}
	part := func(n, k, of int) int { return int(math.Round(float64(n) * float64(k) / float64(of))) }
	switch {
	case r == '▀':
		return fill(0, 0, w, h/2, 255)
	case r >= 0x2581 && r <= 0x2588:
		if r == '▄' {
			return fill(0, h/2, w, h, 255)
		}
		return fill(0, h-max(1, part(h, int(r-0x2580), 8)), w, h, 255)
	case r >= 0x2589 && r <= 0x258f:
		if r == '▌' {
			return fill(0, 0, w/2, h, 255)
		}
		return fill(0, 0, max(1, part(w, int(0x2590-r), 8)), h, 255)
	case r == '▐':
		return fill(w/2, 0, w, h, 255)
	case r >= 0x2591 && r <= 0x2593:
		return fill(0, 0, w, h, uint8(64*(r-0x2590)))
	case r == '▔':
		return fill(0, 0, w, max(1, part(h, 1, 8)), 255)
	case r == '▕':
		return fill(w-max(1, part(w, 1, 8)), 0, w, h, 255)
	case r >= 0x2596 && r <= 0x259f:
		// bits: 1 top left, 2 top right, 4 bottom left, 8 bottom right
		q := []int{4, 8, 1, 13, 9, 7, 11, 2, 6, 14}[r-0x2596]
		for i, c := range [][4]int{{0, 0, w / 2, h / 2}, {w / 2, 0, w, h / 2}, {0, h / 2, w / 2, h}, {w / 2, h / 2, w, h}} {
			if q&(1<<i) != 0 {
				fill(c[0], c[1], c[2], c[3], 255)
			}
		}
		return m
	}
	t := max(1, int(math.Round(px/15)))
	x0, y0 := (w-t)/2, (h-t)/2
	hv := 2*t + t%2
	switch r {
	case '╭', '╮', '╰', '╯':
		cx, cy := float64(x0)+float64(t)/2, float64(y0)+float64(t)/2
		rad := math.Min(float64(w)-cx, float64(h)-cy)
		sx, sy := 1.0, 1.0 // where the two arms go
		if r == '╮' || r == '╯' {
			sx = -1
			rad = math.Min(cx, float64(h)-cy)
		}
		if r == '╰' || r == '╯' {
			sy = -1
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				u, v := (float64(x)+.5-cx)*sx, (float64(y)+.5-cy)*sy
				var d float64
				switch {
				case u >= rad:
					d = math.Abs(v)
				case v >= rad:
					d = math.Abs(u)
				default:
					d = math.Abs(math.Hypot(u-rad, v-rad) - rad)
				}
				m.Pix[y*w+x] = uint8(255 * clamp01(float64(t)/2+.5-d))
			}
		}
		return m
	case '┄', '┅':
		n := t
		if r == '┅' {
			n = hv
		}
		for i := 0; i < 3; i++ {
			a, b := part(w, i, 3), part(w, i+1, 3)
			fill(a, (h-n)/2, max(a+1, b-max(1, w/9)), (h-n)/2+n, 255)
		}
		return m
	}
	// arms: left, right, up, down (1 thin, 2 thick)
	arms, ok := map[rune][4]int{'─': {1, 1, 0, 0}, '━': {2, 2, 0, 0}, '│': {0, 0, 1, 1}, '┃': {0, 0, 2, 2},
		'┌': {0, 1, 0, 1}, '┐': {1, 0, 0, 1}, '└': {0, 1, 1, 0}, '┘': {1, 0, 1, 0},
		'├': {0, 1, 1, 1}, '┤': {1, 0, 1, 1}, '┬': {1, 1, 0, 1}, '┴': {1, 1, 1, 0}, '┼': {1, 1, 1, 1},
		'╴': {1, 0, 0, 0}, '╶': {0, 1, 0, 0}, '╵': {0, 0, 1, 0}, '╷': {0, 0, 0, 1},
		'╸': {2, 0, 0, 0}, '╺': {0, 2, 0, 0}, '╹': {0, 0, 2, 0}, '╻': {0, 0, 0, 2}}[r]
	if !ok {
		return nil
	}
	for i, k := range arms {
		n := t
		if k == 2 {
			n = hv
		}
		xa, ya := (w-n)/2, (h-n)/2
		if k == 0 {
			continue
		}
		switch i {
		case 0:
			fill(0, ya, x0+t, ya+n, 255)
		case 1:
			fill(x0, ya, w, ya+n, 255)
		case 2:
			fill(xa, 0, xa+n, y0+t, 255)
		case 3:
			fill(xa, y0, xa+n, h, 255)
		}
	}
	return m
}

// ---- accents

var accents = map[rune][2]string{
	0x300: {"aeiouAEIOUnN", "àèìòùÀÈÌÒÙǹǸ"}, 0x301: {"aeiouyAEIOUYcnszCNSZ", "áéíóúýÁÉÍÓÚÝćńśźĆŃŚŹ"},
	0x302: {"aeiouAEIOUcghjswyCGHJSWY", "âêîôûÂÊÎÔÛĉĝĥĵŝŵŷĈĜĤĴŜŴŶ"}, 0x303: {"anoiuANOIU", "ãñõĩũÃÑÕĨŨ"},
	0x308: {"aeiouyAEIOUY", "äëïöüÿÄËÏÖÜŸ"}, 0x30a: {"aAuU", "åÅůŮ"}, 0x327: {"cCsStT", "çÇşŞţŢ"},
	0x30c: {"cCsSzZeErRnNdDtT", "čČšŠžŽěĚřŘňŇďĎťŤ"}, 0x328: {"aeiuAEIU", "ąęįųĄĘĮŲ"}, 0x304: {"aeiouAEIOU", "āēīōūĀĒĪŌŪ"},
	0x306: {"aAgGuU", "ăĂğĞŭŬ"}, 0x307: {"zZeEgGcCI", "żŻėĖġĠċĊİ"}, 0x30b: {"oOuU", "őŐűŰ"}}

func compose(base, mark rune) rune {
	p, ok := accents[mark]
	if !ok {
		return 0
	}
	from, to := []rune(p[0]), []rune(p[1])
	for i, r := range from {
		if r == base {
			return to[i]
		}
	}
	return 0
}

// ---- colour emoji (CBLC/CBDT tables, the Noto Color Emoji format)

type bitmapFont struct {
	fh        *os.File
	loc, data int64 // start of CBLC and CBDT
	subs      []bitmapRange
}
type bitmapRange struct {
	first, last int
	at          int64
}

func openBitmapFont(fh *os.File) *bitmapFont {
	rd := func(at int64, n int) []byte {
		b := make([]byte, n)
		if _, err := fh.ReadAt(b, at); err != nil {
			return nil
		}
		return b
	}
	be := binary.BigEndian
	h := rd(0, 12)
	if h == nil || string(h[:4]) == "ttcf" {
		return nil
	}
	b := &bitmapFont{fh: fh}
	dir := rd(12, 16*int(be.Uint16(h[4:])))
	for i := 0; i+16 <= len(dir); i += 16 {
		switch string(dir[i : i+4]) {
		case "CBLC":
			b.loc = int64(be.Uint32(dir[i+8:]))
		case "CBDT":
			b.data = int64(be.Uint32(dir[i+8:]))
		}
	}
	if b.loc == 0 || b.data == 0 {
		return nil
	}
	size := rd(b.loc+8, 48) // the first size available
	if size == nil {
		return nil
	}
	arr, n := b.loc+int64(be.Uint32(size)), int(be.Uint32(size[8:]))
	if n > 4096 {
		return nil
	}
	l := rd(arr, 8*n)
	for i := 0; i+8 <= len(l); i += 8 {
		b.subs = append(b.subs, bitmapRange{int(be.Uint16(l[i:])), int(be.Uint16(l[i+2:])), arr + int64(be.Uint32(l[i+4:]))})
	}
	return b
}

func (b *bitmapFont) glyph(g int) image.Image {
	be := binary.BigEndian
	rd := func(at int64, n int) []byte {
		p := make([]byte, n)
		if _, err := b.fh.ReadAt(p, at); err != nil {
			return make([]byte, n)
		}
		return p
	}
	for _, s := range b.subs {
		if g < s.first || g > s.last {
			continue
		}
		h := rd(s.at, 8)
		index, format, data := be.Uint16(h), be.Uint16(h[2:]), b.data+int64(be.Uint32(h[4:]))
		var off, end int64
		switch index {
		case 1:
			p := rd(s.at+8+int64(g-s.first)*4, 8)
			off, end = int64(be.Uint32(p)), int64(be.Uint32(p[4:]))
		case 3:
			p := rd(s.at+8+int64(g-s.first)*2, 4)
			off, end = int64(be.Uint16(p)), int64(be.Uint16(p[2:]))
		default:
			continue
		}
		skip := map[uint16]int64{17: 5, 18: 8, 19: 0}[format]
		if format < 17 || format > 19 || end-off <= skip+4 || end-off > 1<<20 {
			return nil
		}
		p := rd(data+off+skip, int(end-off-skip))
		im, err := png.Decode(bytes.NewReader(p[4:]))
		if err != nil {
			return nil
		}
		return im
	}
	return nil
}
