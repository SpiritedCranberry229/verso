package main

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
)

// Viewer shows pictures and PDF pages in a tab, at the full resolution of the screen.
type Viewer struct {
	list     []string // files, for pictures
	i        int
	pdf      bool
	page, n  int
	im       *image.RGBA
	err      string
	busy     bool
	gen      int
	zoom     float64 // 0 = fit
	ox, oy   float64 // centre, in picture pixels
	rot      int
	area     Rect
	drag     bool
	px, py   int
	pic      *Pic
	picKey   string
	sharpFor float64 // PDF: scale the page was made for
	play     time.Time
}

func (a *App) viewImage(path string) {
	v := &Viewer{}
	for _, e := range a.pane().items {
		if e.kind == KImage && !e.arc {
			if e.path == path {
				v.i = len(v.list)
			}
			v.list = append(v.list, e.path)
		}
	}
	if !contains(v.list, path) {
		v.list, v.i = []string{path}, 0
	}
	v.load(a)
	a.openStage(v)
}
func (a *App) viewPDF(path string) {
	v := &Viewer{list: []string{path}, pdf: true, page: 1, n: 1}
	go func() {
		if n := nativePages(path); n > 0 {
			a.post(func() { v.n = n })
			return
		}
		out := run(6*time.Second, "pdfinfo", path)
		for _, l := range strings.Split(string(out), "\n") {
			if s, ok := strings.CutPrefix(l, "Pages:"); ok {
				n, _ := strconv.Atoi(strings.TrimSpace(s))
				a.post(func() { v.n = max(1, n) })
			}
		}
	}()
	v.load(a)
	a.openStage(v)
}

func (v *Viewer) load(a *App) {
	v.gen++
	g := v.gen
	path, page := v.list[v.i], v.page
	v.busy = true
	size := 1800
	if v.pdf {
		pw, ph := split(a.win.size.Load())
		size = max(1200, max(pw, ph))
		if v.zoom > 0 {
			size = min(6000, int(float64(size)*2))
		}
	}
	go func() {
		var im *image.RGBA
		if v.pdf {
			if im = nativePage(path, page, size); im != nil {
			} else if out := run(20*time.Second, "pdftoppm", "-png", "-f", fmt.Sprint(page), "-l", fmt.Sprint(page), "-singlefile", "-scale-to", fmt.Sprint(size), path); out != nil {
				im = decode(bytes.NewReader(out), 8000)
			}
		} else if e, err := newEntry(path); err == nil {
			im = fullImage(e, 8000)
		}
		a.post(func() {
			if v.gen != g {
				return
			}
			v.busy = false
			if im == nil {
				v.err = T("This file cannot be shown.")
				if v.pdf {
					v.err = T("This page cannot be shown: is poppler-utils installed?")
				}
				v.im = nil
				return
			}
			if v.pdf && v.im != nil && v.zoom > 0 {
				k := float64(im.Rect.Dx()) / float64(v.im.Rect.Dx())
				v.zoom, v.ox, v.oy = v.zoom/k, v.ox*k, v.oy*k
			}
			v.err, v.im, v.pic = "", im, nil
		})
	}()
}

func (v *Viewer) go_(a *App, d int) {
	if v.pdf {
		if p := v.page + d; p >= 1 && p <= v.n {
			v.page = p
			if v.zoom > 0 && v.im != nil {
				v.oy = 0
			}
			v.load(a)
		}
		return
	}
	if len(v.list) > 1 {
		v.i = (v.i + d + len(v.list)) % len(v.list)
		v.zoom, v.rot = 0, 0
		v.load(a)
	}
}

func (v *Viewer) title() (string, string) {
	s := "picture"
	if v.pdf {
		s = "document"
	}
	return filepath.Base(v.list[v.i]), s
}
func (v *Viewer) close(a *App) bool { v.gen++; return true }
func (v *Viewer) kill()             {}

// fitScale: the zoom that shows the whole picture.
func (v *Viewer) fitScale(a *App) float64 {
	cw, ch := a.cell()
	w, h := float64(v.im.Rect.Dx()), float64(v.im.Rect.Dy())
	if v.rot%2 == 1 {
		w, h = h, w
	}
	return math.Min(math.Min(float64(v.area.w*cw)/w, float64(v.area.h*ch)/h), 4)
}
func (v *Viewer) scale(a *App) float64 {
	if v.zoom > 0 {
		return v.zoom
	}
	k := v.fitScale(a)
	if !v.pdf && k > 1 { // a small picture is not blown up on its own
		k = 1
	}
	return k
}

func (v *Viewer) draw(a *App, r Rect) {
	b, t := a.buf, a.th
	bar := Rect{r.x, r.y + r.h - 1, r.w, 1}
	if a.fullOn {
		v.area = r
	} else {
		v.area = Rect{r.x, r.y, r.w, r.h - 1}
	}
	b.fill(v.area, mix(t.bg, hex(0), .35))
	if v.err != "" {
		b.center(v.area, r.y+r.h/2, v.err, t.dim, 0, 0)
	}
	if v.im != nil {
		v.render(a)
		a.lay(v.area.x, v.area.y, v.pic)
	}
	if v.busy {
		a.spinner(r.x+r.w-3, r.y)
	}
	if !v.play.IsZero() {
		a.again = true
		if a.now.Sub(v.play) > time.Duration(max(2, a.cfg.SlideSecs))*time.Second {
			v.play = a.now
			v.go_(a, 1)
		}
	}
	if a.fullOn {
		return
	}
	b.fill(bar, t.panel)
	x := 1
	y := bar.y
	btn := func(l, tip string, on bool, fn func()) { x = a.button(x, y, l, tip, on, func(Event) { fn() }) }
	btn("@left", T("Previous")+" (←)", false, func() { v.go_(a, -1) })
	btn("@right", T("Next")+" (→)", false, func() { v.go_(a, 1) })
	btn("−", T("Smaller")+" (−)", false, func() { v.zoomBy(a, 1/1.25, -1, -1) })
	z := "100%"
	if v.im != nil {
		z = fmt.Sprintf("%.0f%%", v.scale(a)*100)
		if v.pdf { // for a page, 100% is the whole page
			z = fmt.Sprintf("%.0f%%", v.scale(a)/v.fitScale(a)*100)
		}
	}
	btn(z, T("Real size or whole picture")+" (Z)", false, func() { v.toggleZoom(a) })
	btn("+", T("Larger")+" (+)", false, func() { v.zoomBy(a, 1.25, -1, -1) })
	if !v.pdf {
		btn("@rotate", T("Rotate the view")+" (R)", false, func() { v.rot = (v.rot + 3) % 4 })
		if len(v.list) > 1 {
			btn(map[bool]string{true: "@pause", false: "@play"}[!v.play.IsZero()], T("Slide show")+" (S)", !v.play.IsZero(), func() { v.slides(a) })
		}
	}
	btn("@full", T("Full screen")+" (F)", false, func() { a.full(true) })
	x++
	ext := T("Edit in PhotoCraft")
	if v.pdf {
		ext = T("Open in PdfCraft")
	}
	if e, err := newEntry(v.list[v.i]); err == nil {
		if c := a.craftFor(e); c != nil {
			btn(ext, "", false, func() { a.detach(c.argv...) })
		}
	}
	btn(T("Open with…"), "", false, func() {
		if e, err := newEntry(v.list[v.i]); err == nil {
			a.openWith(e)
		}
	})
	s := ""
	if v.pdf {
		s = fmt.Sprintf(T("page %d of %d"), v.page, v.n)
	} else if v.im != nil {
		s = fmt.Sprintf("%d × %d", v.im.Rect.Dx(), v.im.Rect.Dy())
		if len(v.list) > 1 {
			s += ", " + fmt.Sprintf(T("%d of %d"), v.i+1, len(v.list))
		}
	}
	b.right(r.x+r.w-2, y, fit(s, r.w-x-3), t.dim, 0, 0)
}

func (v *Viewer) slides(a *App) {
	if v.play.IsZero() {
		v.play = a.now
	} else {
		v.play = time.Time{}
	}
}

func (v *Viewer) render(a *App) {
	cw, ch := a.cell()
	W, H := v.area.w*cw, v.area.h*ch
	k := v.scale(a)
	im := v.im
	iw, ih := float64(im.Rect.Dx()), float64(im.Rect.Dy())
	rw, rh := iw, ih
	if v.rot%2 == 1 {
		rw, rh = ih, iw
	}
	if v.zoom == 0 {
		v.ox, v.oy = rw/2, rh/2
	}
	half := func(o, full, view float64) float64 { // no empty borders beyond what is needed
		if full*k <= view {
			return full / 2
		}
		return math.Max(view/2/k, math.Min(full-view/2/k, o))
	}
	v.ox, v.oy = half(v.ox, rw, float64(W)), half(v.oy, rh, float64(H))
	key := fmt.Sprintf("%d %d %.4f %.1f %.1f %d %p %v", W, H, k, v.ox, v.oy, v.rot, im, v.drag)
	if v.pic != nil && v.picKey == key {
		return
	}
	v.picKey, v.pic = key, newPic(W, H)
	out := &image.RGBA{Pix: v.pic.p, Stride: W * 4, Rect: image.Rect(0, 0, W, H)}
	tx, ty := float64(W)/2-v.ox*k, float64(H)/2-v.oy*k
	m := [6]float64{k, 0, math.Round(tx), 0, k, math.Round(ty)}
	switch v.rot {
	case 1:
		m = [6]float64{0, -k, math.Round(tx) + ih*k, k, 0, math.Round(ty)}
	case 2:
		m = [6]float64{-k, 0, math.Round(tx) + iw*k, 0, -k, math.Round(ty) + ih*k}
	case 3:
		m = [6]float64{0, k, math.Round(tx), -k, 0, math.Round(ty) + iw*k}
	}
	var q xdraw.Interpolator = xdraw.CatmullRom
	if v.drag {
		q = xdraw.ApproxBiLinear
	}
	if k >= 3 && !v.pdf {
		q = xdraw.NearestNeighbor
	}
	src := im.Rect
	if v.rot == 0 { // only what is seen
		src = image.Rect(int(-tx/k)-3, int(-ty/k)-3, int((float64(W)-tx)/k)+4, int((float64(H)-ty)/k)+4).Intersect(im.Rect)
	}
	q.Transform(out, m, im, src, xdraw.Src, nil)
}

// zoomBy keeps the point under the mouse (in pixels of the window) where it is.
func (v *Viewer) zoomBy(a *App, f float64, px, py int) {
	if v.im == nil {
		return
	}
	k := v.scale(a)
	n := math.Max(.02, math.Min(32, k*f))
	if min := v.fitScale(a); n <= min*1.001 && f < 1 && k > min {
		v.zoom = 0
		return
	}
	if px >= 0 {
		cw, ch := a.cell()
		dx, dy := float64(px-v.area.x*cw)-float64(v.area.w*cw)/2, float64(py-v.area.y*ch)-float64(v.area.h*ch)/2
		v.ox, v.oy = v.ox+dx/k-dx/n, v.oy+dy/k-dy/n
	}
	first := v.zoom == 0
	v.zoom = n
	if v.pdf && first {
		v.load(a) // the same page, with more pixels
	}
}
func (v *Viewer) toggleZoom(a *App) {
	if v.zoom > 0 {
		v.zoom = 0
	} else if v.im != nil {
		v.zoomBy(a, 1/v.scale(a), -1, -1)
	}
}

func (v *Viewer) pan(a *App, dx, dy float64) {
	k := v.scale(a)
	v.ox, v.oy = v.ox+dx/k, v.oy+dy/k
}
func (v *Viewer) zoomed(a *App) bool { return v.im != nil && v.zoom > v.fitScale(a)*1.001 }

func (v *Viewer) key(a *App, ev Event) {
	k := ev.key
	if v.zoomed(a) {
		if d, ok := map[string][2]float64{"left": {-80, 0}, "right": {80, 0}, "up": {0, -80}, "down": {0, 80}}[k]; ok {
			v.pan(a, d[0], d[1])
			return
		}
	}
	switch k {
	case "right", "down", "space", "pgdown", "n":
		v.go_(a, 1)
	case "left", "up", "backspace", "pgup", "p":
		v.go_(a, -1)
	case "home", "end":
		if v.pdf {
			v.go_(a, map[string]int{"home": 1 - v.page, "end": v.n - v.page}[k])
		} else {
			v.go_(a, map[string]int{"home": -v.i, "end": len(v.list) - 1 - v.i}[k])
		}
	case "+", "=":
		v.zoomBy(a, 1.25, -1, -1)
	case "-":
		v.zoomBy(a, 1/1.25, -1, -1)
	case "z", "0", "1":
		v.toggleZoom(a)
	case "r":
		if !v.pdf {
			v.rot = (v.rot + 3) % 4
		}
	case "s":
		if !v.pdf {
			v.slides(a)
		}
	case "f", "f11", "enter":
		a.full(!a.fullOn)
	case "ctrl+c":
		a.win.setClip(v.list[v.i])
		a.say(T("Path copied"), "", nil)
	case "esc", "q", "ctrl+w":
		if a.fullOn {
			a.full(false)
		} else {
			a.closeTab(a.tab)
		}
	}
}

func (v *Viewer) mouse(a *App, ev Event) bool {
	if ev.act == "drag" && v.drag {
		v.pan(a, float64(v.px-ev.px), float64(v.py-ev.py))
		v.px, v.py = ev.px, ev.py
		return true
	}
	if ev.act == "release" && v.drag {
		v.drag = false
		a.win.fine.Store(false)
		return true
	}
	if !v.area.has(ev.x, ev.y) || ev.act != "press" {
		return false
	}
	switch ev.btn {
	case "up", "down":
		f := 1.15
		if ev.btn == "down" {
			f = 1 / f
		}
		if v.pdf && !ev.ctrl {
			if v.zoomed(a) {
				v.pan(a, 0, map[string]float64{"up": -90, "down": 90}[ev.btn])
			} else {
				v.go_(a, map[string]int{"up": -1, "down": 1}[ev.btn])
			}
			return true
		}
		v.zoomBy(a, f, ev.px, ev.py)
	case "left":
		if a.now.Sub(a.clickAt) < 350*time.Millisecond {
			a.full(!a.fullOn)
			return true
		}
		a.clickAt = a.now
		v.drag, v.px, v.py = true, ev.px, ev.py
		a.win.fine.Store(true)
	case "back":
		v.go_(a, -1)
	case "fwd":
		v.go_(a, 1)
	}
	return true
}
