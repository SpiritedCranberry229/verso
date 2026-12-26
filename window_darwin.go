package main

import (
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/ebitengine/purego/objc"
)

// Window is the real window: a plain Cocoa one, so border, title and buttons
// belong to macOS.
type Window struct {
	events chan Event
	size   atomic.Uint64 // width<<32 | height, in pixels
	cell   atomic.Uint64 // same, for a cell
	scale  float64
	ras    *Raster
	prev   *Buf
	fresh  atomic.Bool // redraw everything
	reload atomic.Bool
	fine   atomic.Bool // every movement counts, not only from cell to cell
	hidden atomic.Bool // minimised or covered
	title  string
	shown  chan bool // one token: the last frame reached the screen
	video  videoLayer

	mu    sync.Mutex
	offer []string // files the app is dragging

	dropOK  atomic.Bool // the app likes the place under the dragged files
	pointer bool        // the pointer is hidden

	// from here on only the thread of the window uses them
	win, view, layer objc.ID
	dots             float64 // pixels per point
	btn              string
	lastX, lastY     int
	roll             float64
	dead             uint32
	inFiles          []string
	outside          bool // our files are being dragged out
	landed           bool
}

var theWindow *Window

func openWindow(cfg *Config) (*Window, error) {
	w := &Window{events: events, lastX: -1, lastY: -1, shown: make(chan bool, 1), scale: 1, dots: 1}
	theWindow = w
	w.shown <- true
	res := make(chan error)
	onMain(func() { res <- w.create(cfg) })
	if err := <-res; err != nil {
		return nil, err
	}
	w.scale = w.dots
	w.ras = newRaster(baseText * w.scale * textZoom(cfg.Text))
	w.setCell()
	onMain(func() {
		send(w.win, "setContentMinSize:", nsSize{W: 40 * float64(w.ras.cw) / w.dots, H: 12 * float64(w.ras.ch) / w.dots})
	})
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	go func() {
		for range ch {
			w.events <- Event{kind: "quit"}
		}
	}()
	return w, nil
}

func (w *Window) create(cfg *Config) error {
	c, err := objc.RegisterClass("VersoView", objc.GetClass("NSView"), nil, nil, w.methods())
	if err != nil {
		return err
	}
	scr := send(class("NSScreen"), "mainScreen")
	room := rectOf(0, 0, 1280, 800)
	if scr != 0 {
		room = ask[nsRect](scr, "visibleFrame")
		w.dots = ask[float64](scr, "backingScaleFactor")
	}
	ww, wh := float64(cfg.WinW)/w.dots, float64(cfg.WinH)/w.dots
	if ww < 200 || wh < 150 {
		ww, wh = 1200, 780
	}
	ww, wh = math.Min(ww, room.S.W*.95), math.Min(wh, room.S.H*.92)
	const titled, closable, small, sized = 1, 2, 4, 8
	w.win = send(alloc("NSWindow"), "initWithContentRect:styleMask:backing:defer:", rectOf(0, 0, ww, wh), uint(titled|closable|small|sized), uint(2), false)
	send(w.win, "setReleasedWhenClosed:", false)
	send(w.win, "setTabbingMode:", 2) // verso has tabs of its own
	send(w.win, "setCollectionBehavior:", uint(1<<7))
	send(w.win, "setRestorable:", false)

	w.view = send(send(objc.ID(c), "alloc"), "initWithFrame:", rectOf(0, 0, ww, wh))
	w.layer = send(send(class("CALayer"), "layer"), "retain")
	send(w.layer, "setContentsGravity:", ns("topLeft"))
	send(w.layer, "setMasksToBounds:", true)
	send(w.view, "setLayer:", w.layer) // before wantsLayer: the layer is ours
	send(w.view, "setWantsLayer:", true)
	const moved, inOut, inKey, visible = 2, 1, 0x20, 0x200
	area := send(alloc("NSTrackingArea"), "initWithRect:options:owner:userInfo:", rectOf(0, 0, 0, 0), uint(moved|inOut|inKey|visible), w.view, objc.ID(0))
	send(w.view, "addTrackingArea:", area)
	send(w.view, "registerForDraggedTypes:", send(class("NSArray"), "arrayWithObject:", ns("public.file-url")))
	send(w.win, "setContentView:", w.view)
	send(w.win, "setDelegate:", w.view)
	send(w.win, "center")
	send(w.win, "makeFirstResponder:", w.view)
	w.measure()
	send(w.win, "makeKeyAndOrderFront:", objc.ID(0))
	send(send(class("NSApplication"), "sharedApplication"), "activateIgnoringOtherApps:", true)
	return nil
}

// measure reads the size of the window and the pixels of its screen.
func (w *Window) measure() {
	b := ask[nsRect](w.view, "bounds")
	if d := ask[float64](w.win, "backingScaleFactor"); d > 0 && d != w.dots {
		w.dots = d
		w.events <- Event{kind: "scale", px: int(d * 100)}
	}
	send(w.layer, "setContentsScale:", w.dots)
	n := uint64(b.S.W*w.dots+.5)<<32 | uint64(b.S.H*w.dots+.5)
	if w.size.Swap(n) != n {
		w.events <- Event{kind: "resize"}
	}
}

func (w *Window) setTitle(s string) {
	if s != w.title {
		w.title = s
		onMain(func() { send(w.win, "setTitle:", ns(s)) })
	}
}

func (w *Window) close() {
	w.hideCursor(false)
	done := make(chan bool, 1)
	onMain(func() { send(w.win, "orderOut:", objc.ID(0)); done <- true })
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
	}
}

// ---- drawing (only the app calls it)

func (w *Window) present(b *Buf) {
	r := w.ras
	if pw, ph := split(w.size.Load()); r.w != pw || r.h != ph {
		r.pix = nil
	}
	if !w.paint(b, func(x, y, pw, ph int) {}) || len(r.pix) == 0 {
		return
	}
	select { // no more frames than the screen takes
	case <-w.shown:
	case <-time.After(100 * time.Millisecond):
	}
	im := imageOf(r.pix, r.w, r.h, r.stride, bgrx)
	onMain(func() {
		still(func() { send(w.layer, "setContents:", objc.ID(im)) })
		cfRelease(im)
		select {
		case w.shown <- true:
		default:
		}
	})
}

// alloc is the memory of the picture of the window.
func (w *Window) alloc(pw, ph int) {
	r := w.ras
	r.w, r.h, r.stride = pw, ph, pw*4
	r.pix = make([]byte, r.stride*ph)
}

// still changes layers without the animations of the system.
func still(fn func()) {
	t := class("CATransaction")
	send(t, "begin")
	send(t, "setDisableActions:", true)
	fn()
	send(t, "commit")
}

func (w *Window) fullscreen(on bool) {
	onMain(func() {
		if (ask[uint](w.win, "styleMask")&(1<<14) != 0) != on {
			send(w.win, "toggleFullScreen:", objc.ID(0))
		}
	})
}

func (w *Window) hideCursor(on bool) {
	if w.pointer != on {
		w.pointer = on
		onMain(func() { send(class("NSCursor"), map[bool]string{true: "hide", false: "unhide"}[on]) })
	}
}

// ---- clipboard

func (w *Window) setClip(s string) {
	onMain(func() {
		pb := send(class("NSPasteboard"), "generalPasteboard")
		send(pb, "clearContents")
		send(pb, "setString:forType:", ns(s), ns("public.utf8-plain-text"))
	})
}
func (w *Window) paste(int) {
	onMain(func() {
		s := goString(send(send(class("NSPasteboard"), "generalPasteboard"), "stringForType:", ns("public.utf8-plain-text")))
		if s != "" {
			w.events <- Event{kind: "paste", text: s}
		}
	})
}

// ---- events

const maskShift, maskCtrl, maskAlt, maskCmd, maskCaps = 1 << 17, 1 << 18, 1 << 19, 1 << 20, 1 << 16

func flags(ev objc.ID) uint { return ask[uint](ev, "modifierFlags") }

// place of a point of the window, in pixels from the top left.
func (w *Window) place(p nsPoint) (int, int) {
	_, ph := split(w.size.Load())
	return int(math.Floor(p.X * w.dots)), ph - 1 - int(math.Floor(p.Y*w.dots))
}

func (w *Window) send(act, btn string, px, py int, f uint) {
	cx, cy := w.at(px, py)
	ev := Event{kind: "mouse", act: act, btn: btn, x: cx, y: cy, px: px, py: py, shift: f&maskShift != 0, ctrl: f&maskCmd != 0, alt: f&maskAlt != 0}
	if act == "drag" || act == "release" { // Option copies, as in the Finder
		ev.ctrl = ev.ctrl || ev.alt
	}
	if act == "press" || act == "release" {
		w.events <- ev
	} else {
		emit(ev)
	}
}

func (w *Window) mouse(ev objc.ID, act, btn string) {
	x, y := w.place(ask[nsPoint](ev, "locationInWindow"))
	f := flags(ev)
	switch act {
	case "press":
		if btn == "left" && f&maskCtrl != 0 { // the other way to say right button
			btn = "right"
		}
		w.btn, w.lastX, w.lastY = btn, -1, -1
	case "release":
		if w.btn == "" {
			return
		}
		btn, w.btn = w.btn, ""
	default:
		if w.btn != "" {
			act, btn = "drag", w.btn
		} else {
			act, btn = "move", "none"
		}
		if act == "drag" && btn == "left" && w.dragOut(ev, x, y) {
			return
		}
		cx, cy := w.at(x, y)
		if cx == w.lastX && cy == w.lastY && !w.fine.Load() {
			return
		}
		w.lastX, w.lastY = cx, cy
	}
	w.send(act, btn, x, y, f)
}

func (w *Window) wheel(ev objc.ID) {
	x, y := w.place(ask[nsPoint](ev, "locationInWindow"))
	d := ask[float64](ev, "scrollingDeltaY")
	if ask[bool](ev, "hasPreciseScrollingDeltas") { // trackpad: many small movements
		if d*w.roll < 0 {
			w.roll = 0
		}
		w.roll += d / 24
	} else if d != 0 {
		w.roll = math.Copysign(math.Max(1, math.Min(4, math.Abs(d))), d)
	}
	for ; math.Abs(w.roll) >= 1; w.roll -= math.Copysign(1, w.roll) {
		w.send("press", map[bool]string{true: "up", false: "down"}[w.roll > 0], x, y, flags(ev))
	}
	if !ask[bool](ev, "hasPreciseScrollingDeltas") {
		w.roll = 0
	}
}

func otherButton(ev objc.ID) string {
	return map[int]string{2: "middle", 3: "back", 4: "fwd"}[ask[int](ev, "buttonNumber")]
}

func (w *Window) methods() []objc.MethodDef {
	type S = objc.SEL
	type I = objc.ID
	m := func(name string, fn any) objc.MethodDef { return objc.MethodDef{Cmd: sel(name), Fn: fn} }
	on := func(name string, fn func(ev I)) objc.MethodDef {
		return m(name, func(_ I, _ S, ev I) { fn(ev) })
	}
	say := func(name string, v bool) objc.MethodDef { return m(name, func(I, S) bool { return v }) }
	move := func(ev I) { w.mouse(ev, "move", "") }
	return []objc.MethodDef{
		say("acceptsFirstResponder", true), say("isOpaque", true), say("canBecomeKeyView", true),
		m("acceptsFirstMouse:", func(I, S, I) bool { return true }),
		on("mouseDown:", func(ev I) { w.mouse(ev, "press", "left") }), on("mouseUp:", func(ev I) { w.mouse(ev, "release", "left") }),
		on("rightMouseDown:", func(ev I) { w.mouse(ev, "press", "right") }), on("rightMouseUp:", func(ev I) { w.mouse(ev, "release", "right") }),
		on("otherMouseDown:", func(ev I) {
			switch b := otherButton(ev); b {
			case "middle":
				w.mouse(ev, "press", b)
			case "back", "fwd":
				x, y := w.place(ask[nsPoint](ev, "locationInWindow"))
				w.send("press", b, x, y, 0)
			}
		}),
		on("otherMouseUp:", func(ev I) { w.mouse(ev, "release", "middle") }),
		on("mouseMoved:", move), on("mouseDragged:", move), on("rightMouseDragged:", move), on("otherMouseDragged:", move),
		on("mouseEntered:", func(I) {}),
		on("mouseExited:", func(ev I) {
			if w.btn == "" {
				w.lastX = -1
				w.send("move", "none", -1, -1, 0)
			}
		}),
		on("scrollWheel:", w.wheel),
		on("keyDown:", w.key),
		m("performKeyEquivalent:", func(_ I, _ S, ev I) bool {
			f, c := flags(ev), strings.ToLower(goString(send(ev, "charactersIgnoringModifiers")))
			if f&maskCmd == 0 || c == "q" || c == "h" || c == "m" || c == "f" && f&maskCtrl != 0 || c == "`" {
				return false // the menu, or the system
			}
			w.key(ev)
			return true
		}),
		on("windowDidResize:", func(I) { w.measure() }),
		on("windowDidChangeBackingProperties:", func(I) { w.measure() }),
		on("windowDidExitFullScreen:", func(I) { w.events <- Event{kind: "unfull"} }),
		on("windowDidResignKey:", func(I) {
			if w.btn != "" {
				w.btn = ""
				w.send("release", "left", -1, -1, 0)
			}
		}),
		on("windowDidChangeOcclusionState:", func(I) {
			seen := ask[uint](w.win, "occlusionState")&2 != 0
			if w.hidden.Swap(!seen) && seen {
				w.events <- Event{kind: "redraw"}
			}
		}),
		m("windowShouldClose:", func(I, S, I) bool { w.events <- Event{kind: "close"}; return false }),
		// files dragged from here
		m("draggingSession:sourceOperationMaskForDraggingContext:", func(_ I, _ S, _ I, where int) uintptr {
			return 1 | 2 | 4 | 16 // copy, link, generic, move: who receives chooses
		}),
		m("draggingSession:endedAtPoint:operation:", func(_ I, _ S, _ I, x, y float64, op uintptr) {
			w.btn, w.outside = "", false
			if !w.landed { // somewhere else, or nowhere
				w.send("release", "left", -1, -1, 0)
			}
		}),
		// files dragged to here
		m("draggingEntered:", func(_ I, _ S, d I) uintptr { return w.over(d, "dropmove") }),
		m("draggingUpdated:", func(_ I, _ S, d I) uintptr { return w.over(d, "dropmove") }),
		on("draggingExited:", func(I) {
			w.lastX = -1
			if w.outside {
				w.send("drag", "left", -1, -1, 0)
			} else {
				w.events <- Event{kind: "dropleave"}
			}
		}),
		m("prepareForDragOperation:", func(I, S, I) bool { return true }),
		m("performDragOperation:", func(_ I, _ S, d I) bool { w.over(d, "drop"); return true }),
	}
}

// ---- dragging files

// dragOut hands the files to macOS as soon as the pointer leaves the window.
func (w *Window) dragOut(ev objc.ID, x, y int) bool {
	pw, ph := split(w.size.Load())
	files := w.offered()
	if len(files) == 0 || w.outside || x >= 0 && y >= 0 && x < pw && y < ph {
		return w.outside
	}
	items := send(class("NSMutableArray"), "array")
	p := ask[nsPoint](ev, "locationInWindow")
	ws := send(class("NSWorkspace"), "sharedWorkspace")
	for i, f := range files {
		it := send(send(alloc("NSDraggingItem"), "initWithPasteboardWriter:", urlOf(f)), "autorelease")
		k := float64(min(i, 4)) * 4
		im := objc.ID(0)
		if i < 5 {
			im = send(ws, "iconForFile:", ns(f))
		}
		send(it, "setDraggingFrame:contents:", rectOf(p.X-24+k, p.Y-24-k, 48, 48), im)
		send(items, "addObject:", it)
	}
	w.outside, w.landed = true, false
	w.send("drag", "left", -1, -1, 0)
	if send(w.view, "beginDraggingSessionWithItems:event:source:", items, ev, w.view) == 0 {
		w.outside = false
	}
	return true
}

func (w *Window) over(d objc.ID, kind string) uintptr {
	x, y := w.place(ask[nsPoint](d, "draggingLocation"))
	mask := uint(ask[uint](d, "draggingSourceOperationMask"))
	cx, cy := w.at(x, y)
	same := cx == w.lastX && cy == w.lastY && kind == "dropmove"
	first := w.lastX < 0
	w.lastX, w.lastY = cx, cy
	if w.outside { // our own files came back
		f := uint(0)
		if mask&16 == 0 {
			f = maskAlt
		}
		if kind == "drop" {
			w.landed = true
			w.send("release", "left", x, y, f)
		} else if !same {
			w.send("drag", "left", x, y, f)
		}
		return 16
	}
	if first || w.inFiles == nil || kind == "drop" {
		w.inFiles = nil
		opt := send(class("NSDictionary"), "dictionaryWithObject:forKey:", send(class("NSNumber"), "numberWithBool:", true), ns("NSPasteboardURLReadingFileURLsOnlyKey"))
		each(send(send(d, "draggingPasteboard"), "readObjectsForClasses:options:", send(class("NSArray"), "arrayWithObject:", class("NSURL")), opt), func(u objc.ID) {
			if p := goString(send(send(u, "filePathURL"), "path")); p != "" {
				w.inFiles = append(w.inFiles, filepath.Clean(p))
			}
		})
	}
	if len(w.inFiles) == 0 {
		return 0
	}
	if !same {
		w.events <- Event{kind: kind, x: cx, y: cy, px: x, py: y, files: w.inFiles, ctrl: mask&16 == 0}
	}
	if kind == "drop" {
		w.inFiles, w.lastX = nil, -1
	}
	switch {
	case !w.dropOK.Load():
		return 0
	case mask&16 != 0:
		return 16
	}
	return uintptr(mask & 1)
}
func (w *Window) dropStatus(_ uint32, ok bool) { w.dropOK.Store(ok) }
func (w *Window) dropDone(_ uint32, ok bool)   { w.dropOK.Store(false) }

// ---- keyboard

var macKeys = map[uint16]string{36: "enter", 76: "enter", 48: "tab", 51: "backspace", 53: "esc", 117: "delete", 115: "home", 119: "end", 116: "pgup", 121: "pgdown",
	123: "left", 124: "right", 125: "down", 126: "up", 114: "insert", 122: "f1", 120: "f2", 99: "f3", 118: "f4", 96: "f5", 97: "f6", 98: "f7", 100: "f8", 101: "f9", 109: "f10", 103: "f11", 111: "f12"}

func (w *Window) key(ev objc.ID) {
	f, code := flags(ev), ask[uint16](ev, "keyCode")
	shift, ctrl, alt, cmd := f&maskShift != 0, f&maskCtrl != 0, f&maskAlt != 0, f&maskCmd != 0
	put := func(name, text string) { w.events <- Event{kind: "key", key: name, text: text, cmd: cmd} }
	if n := macKeys[code]; n != "" {
		w.dead = 0
		mods := ""
		if cmd {
			mods += "cmd+"
		} else if ctrl && n != "enter" && n != "backspace" && n != "tab" && n != "esc" {
			mods += "ctrl+"
		}
		if alt {
			mods += "alt+"
		}
		if shift && n != "enter" && n != "backspace" && n != "esc" {
			mods += "shift+"
		}
		put(mods+n, "")
		return
	}
	if cmd {
		c := strings.ToLower(goString(send(ev, "characters")))
		if c == "" {
			c = strings.ToLower(goString(send(ev, "charactersIgnoringModifiers")))
		}
		if c == " " {
			c = "space"
		}
		if c != "" {
			put("cmd+"+map[bool]string{true: "shift+"}[shift && unicode.IsLetter([]rune(c)[0])]+c, "")
		}
		return
	}
	mods := uint32(0)
	if shift {
		mods |= 2
	}
	if f&maskCaps != 0 && !ctrl {
		mods |= 4
	}
	if alt && !ctrl { // Option writes the other characters of the key
		mods |= 8
	}
	s, ok := w.typed(code, mods, ctrl)
	if !ok {
		s = goString(send(ev, "characters"))
	}
	for _, r := range s {
		if r < 32 || r == 127 || r >= 0xf700 && r <= 0xf8ff {
			continue
		}
		name := string(r)
		if r == ' ' {
			name = "space"
		}
		if ctrl {
			put("ctrl+"+map[bool]string{true: "alt+"}[alt]+strings.ToLower(name), "")
			continue
		}
		put(name, string(r))
	}
}

// typed asks the keyboard layout what a key writes, accents in two strokes included.
func (w *Window) typed(code uint16, mods uint32, plain bool) (string, bool) {
	src := tisLayout()
	if src == 0 {
		return "", false
	}
	defer cfRelease(src)
	d := tisProp(src, keyLayoutData)
	if d == 0 {
		return "", false
	}
	var out [8]uint16
	var n uint64
	opts := uint32(0)
	if plain {
		opts, w.dead = 1, 0
	}
	if ucKey(cfDataPtr(d), code, 0, mods, uint32(kbdType()), opts, &w.dead, uint64(len(out)), &n, &out[0]) != 0 {
		return "", false
	}
	return utf16Text(out[:min(n, 8)]), true
}
