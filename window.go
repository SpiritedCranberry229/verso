package main

import (
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func textZoom(n int) float64 { return math.Pow(1.1, float64(max(-6, min(16, n)))) }

func (w *Window) setCell() { w.cell.Store(uint64(w.ras.cw)<<32 | uint64(w.ras.ch)) }

func split(v uint64) (int, int) {
	return int(v >> 32), int(uint32(v))
}

func (w *Window) grid() (int, int) {
	pw, ph := split(w.size.Load())
	cw, ch := split(w.cell.Load())
	return max(1, pw/cw), max(1, ph/ch)
}

func (w *Window) zoomText(n int) {
	w.ras.resize(baseText * w.scale * textZoom(n))
	w.setCell()
	w.fresh.Store(true)
}

func (w *Window) at(x, y int) (int, int) {
	cw, ch := split(w.cell.Load())
	gw, gh := w.grid()
	f := func(v, c, n int) int {
		if v < 0 {
			return (v+1)/c - 1
		}
		if k := v / c; k == n { // the margin belongs to the last cell
			return n - 1
		} else {
			return k
		}
	}
	return f(x, cw, gw), f(y, ch, gh)
}

func fileURIs(paths []string) string {
	var sb strings.Builder
	for _, p := range paths {
		sb.WriteString((&url.URL{Scheme: "file", Path: p}).String() + "\r\n")
	}
	return sb.String()
}

func parseURIs(s string) (out []string) {
	host, _ := os.Hostname()
	for _, l := range strings.Split(s, "\n") {
		u, err := url.Parse(strings.TrimRight(l, "\r\x00"))
		if err != nil || u.Scheme != "file" || !filepath.IsAbs(u.Path) || u.Host != "" && u.Host != "localhost" && u.Host != host {
			continue
		}
		out = append(out, filepath.Clean(u.Path))
	}
	return
}

// winEvent handles what only a window has. True = the event ends here.
func (a *App) winEvent(ev Event) bool {
	w := a.win
	switch ev.kind {
	case "redraw":
		return true
	case "scale": // moved to a screen with other pixels
		w.scale = float64(ev.px) / 100
		w.zoomText(a.cfg.Text)
		return true
	case "unfull": // the system left the full screen by itself
		a.fullOn = false
		return true
	case "open": // folders and files other programs ask to open
		for _, f := range ev.files {
			if isDir(f) {
				a.addTab(f)
			} else if exists(f) {
				a.addTab(filepath.Dir(f))
				a.reveal(a.pane(), f)
			}
		}
		return true
	case "close":
		a.tryQuit()
		return true
	case "dropleave":
		if a.drag != nil && a.drag.ext {
			a.drag, a.press = nil, nil
		}
		return true
	case "dropmove", "drop":
		ok := false
		if len(a.modals) == 0 && a.cmd == nil {
			if a.drag == nil || !a.drag.ext {
				if e, err := newEntry(ev.files[0]); err == nil {
					a.press = &Press{p: a.pane()}
					a.drag = &Drag{paths: ev.files, e: e, from: a.pane(), ext: true}
				}
			}
			if a.drag != nil {
				m := Event{kind: "mouse", act: "drag", btn: "left", x: ev.x, y: ev.y, ctrl: ev.ctrl}
				a.mouse(m)
				ok = a.drag.over != ""
				if ev.kind == "drop" {
					m.act = "release"
					a.mouse(m)
				}
			}
		} else if a.drag != nil && a.drag.ext {
			a.drag, a.press = nil, nil
		}
		if ev.kind == "drop" {
			w.dropDone(ev.from, ok)
		} else {
			w.dropStatus(ev.from, ok)
		}
		return true
	case "mouse":
		if a.drag != nil && a.drag.ext { // the other application vanished without a word
			a.drag, a.press = nil, nil
		}
		if a.drag != nil && a.drag.arc && ev.act == "release" && ev.x < 0 {
			a.warn(T("To take them out, extract them from the archive first"))
		}
	case "key":
		switch ev.key {
		case "ctrl++", "ctrl+=":
			a.textSize(1)
			return true
		case "ctrl+-":
			a.textSize(-1)
			return true
		case "ctrl+0":
			a.textSize(0)
			return true
		case "ctrl+v":
			if len(a.modals) > 0 || a.cmd != nil || a.input != nil { // in a text field, paste text
				w.paste(0)
				return true
			}
		}
	}
	return false
}

// textSize scales the text of the window (0 = normal size).
func (a *App) textSize(d int) {
	if d == 0 {
		a.cfg.Text = 0
	} else {
		a.cfg.Text = max(-6, min(16, a.cfg.Text+d))
	}
	a.win.zoomText(a.cfg.Text)
}

// afterEvent keeps the window informed about what is being dragged.
func (a *App) afterEvent() {
	w := a.win
	if d := a.drag; d != nil && !d.ext && !d.arc {
		w.setOffer(d.paths)
	} else {
		w.setOffer(nil)
	}
}

// setOffer tells the window what is being dragged inside the app (nil = nothing).
func (w *Window) setOffer(p []string) {
	w.mu.Lock()
	w.offer = p
	w.mu.Unlock()
}

func (w *Window) offered() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.offer
}

// paint brings the pixels up to date, calling put for every strip that changed.
func (w *Window) paint(b *Buf, put func(x, y, pw, ph int)) (sent bool) {
	pw, ph := split(w.size.Load())
	r := w.ras
	full := w.fresh.Swap(false) || w.prev == nil || w.prev.w != b.w || w.prev.h != b.h
	if w.reload.Swap(false) {
		r.cache, full = map[glyphKey]*glyph{}, true
	}
	if r.w != pw || r.h != ph || r.pix == nil {
		w.alloc(pw, ph)
		full = true
	}
	// cells do not always fill the window exactly: the background extends to the edges
	restX, restY := pw-b.w*r.cw, ph-b.h*r.ch
	for y := 0; y < b.h; y++ {
		lo, hi := -1, -1
		for x := 0; x < b.w; x++ {
			i := y*b.w + x
			c := b.c[i]
			if !full && c == w.prev.c[i] {
				continue
			}
			if lo < 0 {
				lo = x
			}
			hi = x + max(1, int(c.w))
			if c.w > 0 {
				r.cell(x*r.cw, y*r.ch, c)
			}
		}
		if lo < 0 {
			continue
		}
		lo = max(0, lo-1)
		x1, h := hi*r.cw, r.ch
		if hi >= b.w {
			r.rect(b.w*r.cw, y*r.ch, restX, r.ch, b.c[(y+1)*b.w-1].bg)
			x1 = pw
		}
		if y == b.h-1 && restY > 0 {
			for x := lo; x < min(hi, b.w); x++ {
				r.rect(x*r.cw, b.h*r.ch, r.cw, restY, b.c[y*b.w+x].bg)
			}
			r.rect(b.w*r.cw, b.h*r.ch, restX, restY, b.c[len(b.c)-1].bg)
			h += restY
		}
		put(lo*r.cw, y*r.ch, min(pw, x1)-lo*r.cw, min(ph-y*r.ch, h))
		sent = true
	}
	w.prev = b
	return
}

// pixels: where some cells are in the window; those on the edge reach the very edge.
func (w *Window) pixels(r Rect) [4]int {
	x, y, ww, h := r.x*w.ras.cw, r.y*w.ras.ch, r.w*w.ras.cw, r.h*w.ras.ch
	pw, ph := split(w.size.Load())
	gw, gh := w.grid()
	if r.x+r.w >= gw { // up to the very edge
		ww = pw - x
	}
	if r.y+r.h >= gh {
		h = ph - y
	}
	return [4]int{x, y, max(1, ww), max(1, h)}
}
