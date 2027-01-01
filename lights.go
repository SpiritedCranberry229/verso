package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---- the lights of the drives: green when one is being read, red when it is being
// written, drawn like those of the disk dockapp of Fondale.

const (
	ledGreen  Color = 0x0122e03a
	ledYellow Color = 0x01e8d020
	ledRed    Color = 0x01ff3020
	ledSteps        = 4
)

type lights struct {
	mu      sync.Mutex
	names   map[string]string   // "/dev/mapper/data" -> "dm-1"
	was     map[string][2]int64 // sectors read and written so far
	lit     map[string][2]uint8 // 0 off … ledSteps
	pending atomic.Bool
}

// readStats is the kernel's own count: nothing is asked of the drives.
func readStats(s string) map[string][2]int64 {
	out := map[string][2]int64{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		if len(f) < 10 {
			continue
		}
		r, e1 := strconv.ParseInt(f[5], 10, 64)
		w, e2 := strconv.ParseInt(f[9], 10, 64)
		if e1 == nil && e2 == nil {
			out[f[2]] = [2]int64{r, w}
		}
	}
	return out
}

// step moves the lights on by a tenth of a second and tells whether anything looks different.
func (k *lights) step(now map[string][2]int64) (changed bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.lit == nil {
		k.lit = map[string][2]uint8{}
	}
	for n, v := range now {
		old, known := k.was[n]
		l := k.lit[n]
		was := l
		for i := range v {
			if known && v[i] > old[i] {
				l[i] = ledSteps
			} else if l[i] > 0 {
				l[i]-- // it goes out slowly, like a real one
			}
		}
		if l != was {
			k.lit[n], changed = l, true
		}
	}
	k.was = now
	return
}

// of gives the two lights of a device; false if the kernel does not count for it (network drives).
func (k *lights) of(dev string) (l [2]uint8, ok bool) {
	if !strings.HasPrefix(dev, "/dev/") {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	n, known := k.names[dev]
	if !known {
		if n = filepath.Base(dev); strings.Contains(dev[5:], "/") {
			if p, err := filepath.EvalSymlinks(dev); err == nil {
				n = filepath.Base(p)
			}
		}
		if k.names == nil {
			k.names = map[string]string{}
		}
		k.names[dev] = n
	}
	_, ok = k.was[n]
	return k.lit[n], ok
}

func (a *App) watchLights() {
	for {
		time.Sleep(100 * time.Millisecond)
		if a.win.hidden.Load() || a.lightsOff.Load() {
			time.Sleep(400 * time.Millisecond)
			continue
		}
		b, err := os.ReadFile("/proc/diskstats")
		if err != nil {
			return
		}
		if a.lights.step(readStats(string(b))) && a.lights.pending.CompareAndSwap(false, true) {
			a.post(func() { a.lights.pending.Store(false) }) // whatever arrives redraws the window
		}
	}
}

// ledDot is a light four units wide, with its reflection; k tells how bright it is.
func ledDot(p *Pic, x, y, u int, glass, c Color, k float64) {
	off := .22
	if lum(glass) > .5 {
		off = .35
	}
	on := mix(mix(glass, c, off), c, k)
	p.rect(x+u, y, 2*u, 4*u, on)
	p.rect(x, y+u, 4*u, 2*u, on)
	p.rect(x+u, y+u, u, u, mix(on, hex(0xffffff), .25+.5*k))
	p.rect(x+3*u, y+2*u, u, u, shade(on, .75))
	p.rect(x+2*u, y+3*u, u, u, shade(on, .75))
}

// ledBox draws lights in their sunken frame, in as many cells as they need: 2 for one, 3 for two.
func (a *App) ledBox(x, y int, cs []Color, ls ...uint8) int {
	cw, ch := a.cell()
	cells := len(cs) + 1
	t := a.th
	a.lay(x, y, a.cachePix(fmt.Sprintf("led:%s:%v:%v", t.id, cs, ls), func() *Pic {
		p := newPic(cells*cw, ch)
		u := max(1, min(ch/8, cells*cw/(3+5*len(cs))))
		w, h := (3+5*len(cs))*u, 8*u
		ox, oy := (p.w-w)/2, (p.h-h)/2
		glass := shade(t.bg, .8)
		if t.light {
			glass = t.bg
		}
		p.rect(ox, oy, w, h, mix(t.panel, hex(0xffffff), .22))
		p.rect(ox, oy, w-u, h-u, shade(t.panel, .45))
		p.rect(ox+u, oy+u, w-2*u, h-2*u, glass)
		for i, c := range cs {
			ledDot(p, ox+(2+5*i)*u, oy+2*u, u, glass, c, float64(ls[i])/ledSteps)
		}
		return p
	}))
	return cells
}

// driveLights draws the two lights of a drive; 0 cells if there is nothing to show.
func (a *App) driveLights(x, y int, dev string) int {
	l, ok := a.lights.of(dev)
	if !ok || a.cfg.NoLights {
		return 0
	}
	return a.ledBox(x, y, []Color{ledGreen, ledRed}, l[0], l[1])
}

// driveOf finds the drive of a path in the sidebar's list, without touching it.
func (a *App) driveOf(p string) (s Side) {
	n := -1
	for _, x := range a.side {
		if x.dev != "" && x.loc != "" && len(x.loc) > n && inside(p, x.loc) {
			s, n = x, len(x.loc)
		}
	}
	return
}

// taskLight: yellow while it works, green when it is done, red if something went wrong.
func (a *App) taskLight(x, y int, k *Task) {
	c, l := ledGreen, uint8(ledSteps)
	k.mu.Lock()
	bad := len(k.errs) > 0
	k.mu.Unlock()
	switch {
	case bad || k.finished && k.ctx.Err() != nil:
		c = ledRed
	case !k.finished:
		c = ledYellow
		l = uint8(math.Round(ledSteps * (.5 + .5*math.Sin(float64(a.now.UnixMilli())/130))))
	}
	a.ledBox(x, y, []Color{c}, l)
}

// ---- a task, seen from the side: the files come out of one folder and go into the other

const flights = 3

type flight struct {
	lap int
	e   *Entry
}

// add lays a picture over another, mixing what is not solid.
func (p *Pic) add(q *Pic, x, y int, keep func(i, j int) bool) {
	for j := max(0, -y); j < q.h && y+j < p.h; j++ {
		for i := max(0, -x); i < q.w && x+i < p.w; i++ {
			s := q.p[(j*q.w+i)*4:]
			if s[3] == 0 || keep != nil && !keep(x+i, y+j) {
				continue
			}
			d, n := p.p[((y+j)*p.w+x+i)*4:], 255-uint32(s[3])
			for c := 0; c < 4; c++ {
				d[c] = uint8(uint32(s[c]) + uint32(d[c])*n/255)
			}
		}
	}
}

// taskEnd is one end of the journey: what is behind the files, and what they slip behind.
func (a *App) taskEnd(k *Task, to bool) (back, front *Pic, lip float64) {
	cw, ch := a.cell()
	s := 6 * ch
	sym, col := "", Color(0)
	switch {
	case to && k.op == "trash":
		sym = "trash"
	case to && k.op == "delete":
		sym, col = "trash", a.th.red
	case !to && k.op == "extract", to && k.op == "compress":
		sym, col = "archive", a.kindCol(KArchive)
	}
	if sym != "" {
		return nil, a.cachePix(fmt.Sprintf("end:%s:%x:%d:%d", sym, uint32(col), s, a.dots()), func() *Pic {
			return iconPic(s, s, a.dots(), func(c *Canvas) { symbolByID[sym].paint(c, col); c.edge(.6) })
		}), .30
	}
	_ = cw
	col = a.kindCol(KDir)
	mk := func(part string, full bool) *Pic {
		return a.cachePix(fmt.Sprintf("end:%s:%x:%v:%d:%d:%s", part, uint32(col), full, s, a.dots(), a.th.id), func() *Pic {
			return iconPic(s, s, a.dots(), func(c *Canvas) {
				if part == "front" {
					drawFlap(c, .55, col, nil)
				} else {
					drawFolder(c, .55, col, a.th.paper, full, nil)
				}
				c.edge(.62)
			})
		})
	}
	return mk("back", !to), mk("front", false), .52
}

// taskLane draws the scene w cells wide and 6 high. Everything moves by real pixels, not by cells.
func (a *App) taskLane(x, y, w int, k *Task) {
	cw, ch := a.cell()
	p := newPic(w*cw, 6*ch)
	s := 6 * ch
	b0, f0, lip0 := a.taskEnd(k, false)
	b1, f1, lip1 := a.taskEnd(k, true)
	right := p.w - s
	for i, b := range []*Pic{b0, b1} {
		if b != nil {
			p.add(b, i*right, 0, nil)
		}
	}
	k.mu.Lock()
	cur := k.cur
	k.mu.Unlock()
	side := s * 5 / 8
	floor := int(.86 * float64(s)) // nothing shows under the folders
	el := a.now.Sub(k.start).Seconds() / 2.1
	type sheet struct {
		at float64
		e  *Entry
	}
	var l [flights]sheet
	for i := range l {
		at := el - float64(i)/flights
		if at < 0 {
			continue
		}
		fl := &k.air[i]
		if lap := int(at) + 1; fl.lap != lap { // it leaves now: with the file of this moment
			fl.lap, fl.e = lap, flyingEntry(cur)
		}
		l[i] = sheet{at - math.Floor(at), fl.e}
	}
	for _, q := range l {
		if q.e == nil {
			continue
		}
		f := q.at
		go_ := easeInOut(clamp01((f - .20) / .56))
		lip := lip0 + (lip1-lip0)*go_
		low := lip * float64(s)
		px := float64(s-side)/2 + go_*float64(right)
		py := low - (low-float64(ch)*.25)*math.Pow(math.Sin(math.Pi*f), .42)
		im := a.sheetPic(q.e, side, int(math.Round(5*math.Sin(2*math.Pi*clamp01((f-.20)/.56)))))
		gone := 0.0
		if k.op == "delete" {
			gone = clamp01((f - .45) / .4)
		}
		dot := dotSize(side, a.dots())
		p.add(im, int(px), int(py), func(i, j int) bool {
			if j >= floor && (i < s || i >= right) {
				return false
			}
			return gone == 0 || dither(i/dot, j/dot) >= gone // what is deleted crumbles on the way
		})
	}
	for i, f := range []*Pic{f0, f1} {
		p.add(f, i*right, 0, nil)
	}
	a.lay(x, y, p)
}

func flyingEntry(cur string) *Entry {
	e := &Entry{name: filepath.Base(cur), path: cur}
	if cur == "" {
		e.name = "a.txt"
	}
	e.kind = kindOf(e)
	if e.kind == KOther || e.kind == KBroken {
		e.kind = KText
	}
	return e
}

func dither(x, y int) float64 { return (bayer[(y%4)*4+x%4] + .5) / 16 }

// sheetPic is the icon of a file leaning by some dots, the way paper does when it is thrown.
func (a *App) sheetPic(e *Entry, side, lean int) *Pic {
	col := a.kindCol(e.kind)
	return a.cachePix(fmt.Sprintf("fly:%s:%d:%x:%d:%d:%d", a.th.id, e.kind, uint32(col), side, lean, a.dots()), func() *Pic {
		q := iconPic(side, side, a.dots(), func(c *Canvas) {
			sym := symbolByID[kindSym[e.kind]]
			drawPage(c, e.kind, col, a.th.paper, false, sym)
			c.edge(.5)
		})
		if lean == 0 {
			return q
		}
		d := dotSize(side, a.dots())
		p := newPic(side, side)
		for j := 0; j < side; j++ {
			o := int(math.Round(float64(lean)*(.5-float64(j/d*d)/float64(side)))) * d
			for i := 0; i < side; i++ {
				if i-o >= 0 && i-o < side {
					copy(p.p[(j*side+i)*4:(j*side+i)*4+4], q.p[(j*side+i-o)*4:])
				}
			}
		}
		return p
	})
}

// taskDrives names the two drives under their folders, each with its lights.
func (a *App) taskDrives(x, y, w int, k *Task) bool {
	t, any := a.th, false
	if d := a.driveOf(k.src); k.src != "" && d.dev != "" {
		any = true
		n := a.driveLights(x, y, d.dev)
		a.buf.text(x+n+b2i(n > 0), y, fit(d.label, w/2-8), t.dim, 0, 0)
	}
	if d := a.driveOf(k.dst); k.dst != "" && d.dev != "" {
		any = true
		n := a.driveLights(x+w-3, y, d.dev)
		a.buf.right(x+w-n-b2i(n > 0), y, fit(d.label, w/2-8), t.dim, 0, 0)
	}
	return any
}
