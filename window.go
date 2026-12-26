package main

import (
	"errors"
	"image"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode"
	"unsafe"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/shm"
	"github.com/jezek/xgb/xproto"
)

// Window è la finestra vera: un normale cliente X11, quindi bordi, titolo e
// pulsanti sono quelli del gestore di finestre. Su Wayland passa da XWayland.
type Window struct {
	x      *xgb.Conn
	id     xproto.Window
	root   xproto.Window
	gc     xproto.Gcontext
	depth  byte
	events chan Event
	size   atomic.Uint64 // larghezza<<32 | altezza, in pixel
	cell   atomic.Uint64 // idem, per una cella
	scale  float64
	ras    *Raster
	prev   *Buf
	fresh  atomic.Bool // ridisegna tutto
	reload atomic.Bool // è arrivato un carattere nuovo
	hasShm bool
	seg    shm.Seg
	mem    []byte
	title  string

	// da qui in poi li usa solo la lettura degli eventi
	keys     []xproto.Keysym
	perCode  int
	minCode  xproto.Keycode
	dead     rune
	btn      string
	lastX    int
	lastY    int
	cursors  map[string]xproto.Cursor
	incoming map[xproto.Atom]*[]byte

	atoms   map[string]xproto.Atom
	atomsMu sync.Mutex

	mu    sync.Mutex
	offer []string // file che l'app sta trascinando
	sent  []string // file promessi all'altra applicazione
	clip  string
	out   dragOut
	in    dragIn
}

type dragOut struct {
	on       bool
	target   xproto.Window // chi riceve
	sendTo   xproto.Window // a chi si scrive (di solito lo stesso)
	ver      uint32
	waiting  bool
	accepted bool
	again    bool // il puntatore si è mosso mentre aspettavo risposta
	dropping bool
	x, y     int16
	state    uint16
	time     xproto.Timestamp
	icon     xproto.Window
}
type dragIn struct {
	src    xproto.Window
	files  bool
	asked  bool
	paths  []string
	x, y   int
	copy   bool
	drop   bool
	placed bool
}

func openWindow(cfg *Config) (*Window, error) {
	if os.Getenv("DISPLAY") == "" {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			return nil, errors.New("manca XWayland (la variabile DISPLAY è vuota)")
		}
		return nil, errors.New("qui non c'è un desktop grafico")
	}
	xgb.Logger.SetOutput(discard{})
	x, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	w := &Window{x: x, events: make(chan Event, 256), atoms: map[string]xproto.Atom{}, cursors: map[string]xproto.Cursor{},
		incoming: map[xproto.Atom]*[]byte{}, lastX: -1, lastY: -1}
	setup := xproto.Setup(x)
	scr := setup.DefaultScreen(x)
	w.root, w.minCode = scr.Root, setup.MinKeycode
	visual, cmap := scr.RootVisual, scr.DefaultColormap
	w.depth = scr.RootDepth
	if w.depth != 24 {
		w.depth = 0
		for _, d := range scr.AllowedDepths {
			for _, v := range d.Visuals {
				if d.Depth == 24 && v.Class == xproto.VisualClassTrueColor && w.depth == 0 {
					w.depth, visual = 24, v.VisualId
				}
			}
		}
		if w.depth == 0 {
			return nil, errors.New("lo schermo non è a colori pieni")
		}
		cmap, _ = xproto.NewColormapId(x)
		xproto.CreateColormap(x, xproto.ColormapAllocNone, cmap, w.root, visual)
	}
	res := w.resources()
	w.scale = 1
	if d, err := strconv.ParseFloat(res["Xft.dpi"], 64); err == nil && d >= 48 && d <= 600 {
		w.scale = d / 96
	}
	w.ras = newRaster(baseText * w.scale * textZoom(cfg.Text))
	w.setCell()
	sw, sh := int(scr.WidthInPixels), int(scr.HeightInPixels)
	ww, wh := cfg.WinW, cfg.WinH
	if ww < 200 || wh < 150 {
		ww, wh = int(1200*w.scale), int(780*w.scale)
	}
	ww, wh = min(ww, sw*9/10), min(wh, sh*85/100)
	w.size.Store(uint64(ww)<<32 | uint64(wh))

	w.id, _ = xproto.NewWindowId(x)
	mask := uint32(xproto.EventMaskExposure | xproto.EventMaskStructureNotify | xproto.EventMaskKeyPress | xproto.EventMaskButtonPress |
		xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion | xproto.EventMaskLeaveWindow | xproto.EventMaskPropertyChange)
	err = xproto.CreateWindowChecked(x, w.depth, w.id, w.root, 0, 0, uint16(ww), uint16(wh), 0, xproto.WindowClassInputOutput, visual,
		xproto.CwBorderPixel|xproto.CwBitGravity|xproto.CwEventMask|xproto.CwColormap,
		[]uint32{0, xproto.GravityNorthWest, mask, uint32(cmap)}).Check()
	if err != nil {
		return nil, err
	}
	w.gc, _ = xproto.NewGcontextId(x)
	xproto.CreateGC(x, w.gc, xproto.Drawable(w.id), xproto.GcGraphicsExposures, []uint32{0})
	w.hasShm = shm.Init(x) == nil

	host, _ := os.Hostname()
	w.prop(w.id, "WM_CLASS", xproto.AtomString, []byte("verso\x00verso\x00"))
	w.prop(w.id, "WM_CLIENT_MACHINE", xproto.AtomString, []byte(host))
	w.prop32(w.id, "_NET_WM_PID", xproto.AtomCardinal, uint32(os.Getpid()))
	w.prop32(w.id, "WM_PROTOCOLS", xproto.AtomAtom, uint32(w.atom("WM_DELETE_WINDOW")), uint32(w.atom("_NET_WM_PING")))
	w.prop32(w.id, "_NET_WM_WINDOW_TYPE", xproto.AtomAtom, uint32(w.atom("_NET_WM_WINDOW_TYPE_NORMAL")))
	w.prop32(w.id, "XdndAware", xproto.AtomAtom, 5)
	// WM_HINTS: accetta la tastiera; WM_NORMAL_HINTS: dimensione minima
	w.prop32(w.id, "WM_HINTS", w.atom("WM_HINTS"), 1, 1, 0, 0, 0, 0, 0, 0, 0)
	hints := make([]uint32, 18)
	hints[0], hints[5], hints[6] = 1<<4, uint32(40*w.ras.cw), uint32(12*w.ras.ch)
	w.prop32(w.id, "WM_NORMAL_HINTS", w.atom("WM_SIZE_HINTS"), hints...)
	var icon []uint32
	for _, n := range []int{128, 48, 32} {
		im := appIcon(n)
		icon = append(icon, uint32(n), uint32(n))
		for i := 0; i < len(im.Pix); i += 4 {
			p := im.Pix[i:]
			icon = append(icon, uint32(p[3])<<24|uint32(p[0])<<16|uint32(p[1])<<8|uint32(p[2]))
		}
	}
	w.prop32(w.id, "_NET_WM_ICON", xproto.AtomCardinal, icon...)
	w.setTitle("verso")
	w.setCursor("left_ptr")
	w.readKeys()
	xproto.MapWindow(x, w.id)
	go w.loop()
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	go func() {
		for range ch {
			w.events <- Event{kind: "quit"}
		}
	}()
	return w, nil
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }

func textZoom(n int) float64 { return math.Pow(1.1, float64(max(-6, min(16, n)))) }

// appIcon: la cartella di verso, socchiusa
func appIcon(n int) *image.NRGBA {
	t := themes[0]
	const k = 4 // disegnata più grande e poi rimpicciolita, per i bordi morbidi
	px := folderArt(n*k/2, n*k/2, .55, t.fold, hex(0xf7f1e3), true)
	im := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a float64
			for i := 0; i < k*k; i++ {
				if c := px.p[(y*k+i/k)*px.w+x*k+i%k]; c != 0 {
					cr, cg, cb := c.f()
					r, g, b, a = r+cr, g+cg, b+cb, a+1
				}
			}
			if a > 0 {
				o := im.Pix[y*im.Stride+x*4:]
				o[0], o[1], o[2], o[3] = uint8(r/a), uint8(g/a), uint8(b/a), uint8(255*a/(k*k))
			}
		}
	}
	return im
}

// ---- piccole comodità X11

func (w *Window) atom(n string) xproto.Atom {
	w.atomsMu.Lock()
	defer w.atomsMu.Unlock()
	if a, ok := w.atoms[n]; ok {
		return a
	}
	r, err := xproto.InternAtom(w.x, false, uint16(len(n)), n).Reply()
	if err != nil {
		return 0
	}
	w.atoms[n] = r.Atom
	return r.Atom
}
func (w *Window) atomName(a xproto.Atom) string {
	r, err := xproto.GetAtomName(w.x, a).Reply()
	if err != nil {
		return ""
	}
	return r.Name
}

// setProp scrive a pezzi: così un elenco di migliaia di file non supera il limite di una richiesta.
func (w *Window) setProp(id xproto.Window, name, typ xproto.Atom, format byte, data []byte) {
	const chunk = 200000
	mode := byte(xproto.PropModeReplace)
	for {
		n := min(chunk, len(data))
		xproto.ChangeProperty(w.x, mode, id, name, typ, format, uint32(n/int(format/8)), data[:n])
		data, mode = data[n:], xproto.PropModeAppend
		if len(data) == 0 {
			return
		}
	}
}
func (w *Window) prop(id xproto.Window, name string, typ xproto.Atom, data []byte) {
	w.setProp(id, w.atom(name), typ, 8, data)
}
func (w *Window) prop32(id xproto.Window, name string, typ xproto.Atom, v ...uint32) {
	b := make([]byte, 4*len(v))
	for i, n := range v {
		xgb.Put32(b[4*i:], n)
	}
	w.setProp(id, w.atom(name), typ, 32, b)
}
func (w *Window) read(id xproto.Window, name xproto.Atom, del bool) (xproto.Atom, []byte) {
	var out []byte
	for {
		r, err := xproto.GetProperty(w.x, del, id, name, xproto.GetPropertyTypeAny, uint32(len(out)/4), 1<<18).Reply()
		if err != nil || r.Type == 0 {
			return 0, out
		}
		out = append(out, r.Value...)
		if r.BytesAfter == 0 || len(out) > 64<<20 {
			return r.Type, out
		}
	}
}
func (w *Window) resources() map[string]string {
	_, b := w.read(w.root, xproto.AtomResourceManager, false)
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}
func (w *Window) message(to, about xproto.Window, name string, d ...uint32) {
	for len(d) < 5 {
		d = append(d, 0)
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: about, Type: w.atom(name), Data: xproto.ClientMessageDataUnionData32New(d)}
	xproto.SendEvent(w.x, false, to, 0, string(ev.Bytes()))
}

func (w *Window) setTitle(s string) {
	if s != w.title {
		w.title = s
		w.prop(w.id, "_NET_WM_NAME", w.atom("UTF8_STRING"), []byte(s))
		w.prop(w.id, "WM_NAME", w.atom("UTF8_STRING"), []byte(s))
	}
}

func (w *Window) close() {
	w.x.Sync()
	w.x.Close()
}

// ---- disegno (lo chiama solo l'app)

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

func (w *Window) alloc(pw, ph int) {
	r := w.ras
	r.w, r.h, r.stride = pw, ph, pw*4
	n := r.stride * ph
	if n <= len(w.mem) {
		r.pix = w.mem[:n]
		return
	}
	n += n / 4
	if w.seg != 0 {
		shm.Detach(w.x, w.seg)
		w.x.Sync()
		detachMem(w.mem)
		w.seg = 0
	}
	if w.hasShm {
		if mem, id, err := sharedMem(n); err == nil {
			seg, _ := shm.NewSegId(w.x)
			if shm.AttachChecked(w.x, seg, uint32(id), true).Check() == nil {
				w.seg, w.mem = seg, mem
			} else {
				detachMem(mem)
				w.hasShm = false // schermo remoto: si passa dalla rete
			}
			dropMem(id)
		} else {
			w.hasShm = false
		}
	}
	if w.seg == 0 {
		w.mem = make([]byte, n)
	}
	r.pix = w.mem[:r.stride*ph]
}

func sharedMem(n int) ([]byte, uintptr, error) {
	id, _, e := syscall.Syscall(syscall.SYS_SHMGET, 0, uintptr(n), 0o1600)
	if e != 0 {
		return nil, 0, e
	}
	at, _, e := syscall.Syscall(syscall.SYS_SHMAT, id, 0, 0)
	if e != 0 {
		dropMem(id)
		return nil, 0, e
	}
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&at)), n), id, nil
}
func dropMem(id uintptr) { syscall.Syscall(syscall.SYS_SHMCTL, id, 0, 0) }
func detachMem(b []byte) { syscall.Syscall(syscall.SYS_SHMDT, uintptr(unsafe.Pointer(&b[0])), 0, 0) }

func (w *Window) present(b *Buf) {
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
	// le celle non riempiono sempre la finestra al pixel: ai bordi si prolunga lo sfondo
	restX, restY := pw-b.w*r.cw, ph-b.h*r.ch
	sent := false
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
		w.put(lo*r.cw, y*r.ch, min(pw, x1)-lo*r.cw, min(ph-y*r.ch, h))
		sent = true
	}
	w.prev = b
	if sent { // il server legge la memoria condivisa: aspetto che abbia finito
		w.x.Sync()
	}
}

func (w *Window) put(x, y, pw, ph int) {
	r := w.ras
	if pw <= 0 || ph <= 0 {
		return
	}
	d := xproto.Drawable(w.id)
	if w.seg != 0 {
		shm.PutImage(w.x, d, w.gc, uint16(r.w), uint16(r.h), uint16(x), uint16(y), uint16(pw), uint16(ph), int16(x), int16(y), w.depth, xproto.ImageFormatZPixmap, 0, w.seg, 0)
		return
	}
	rows := max(1, 200000/(pw*4))
	for ph > 0 {
		n := min(rows, ph)
		buf := make([]byte, 0, n*pw*4)
		for j := y; j < y+n; j++ {
			buf = append(buf, r.pix[j*r.stride+x*4:j*r.stride+(x+pw)*4]...)
		}
		xproto.PutImage(w.x, xproto.ImageFormatZPixmap, d, w.gc, uint16(pw), uint16(n), int16(x), int16(y), 0, w.depth, buf)
		y, ph = y+n, ph-n
	}
}

// ---- eventi

func (w *Window) loop() {
	for {
		ev, err := w.x.WaitForEvent()
		if ev == nil && err == nil {
			w.events <- Event{kind: "quit"} // il desktop si è chiuso
			return
		}
		batch := []xgb.Event{ev}
		for {
			e, er := w.x.PollForEvent()
			if e == nil && er == nil {
				break
			}
			batch = append(batch, e)
		}
		for i, e := range batch {
			if _, ok := e.(xproto.MotionNotifyEvent); ok && i+1 < len(batch) {
				if _, ok := batch[i+1].(xproto.MotionNotifyEvent); ok {
					continue
				}
			}
			if e != nil {
				w.handle(e)
			}
		}
	}
}

func (w *Window) at(x, y int) (int, int) {
	cw, ch := split(w.cell.Load())
	gw, gh := w.grid()
	f := func(v, c, n int) int {
		if v < 0 {
			return (v+1)/c - 1
		}
		if k := v / c; k == n { // il margine appartiene all'ultima cella
			return n - 1
		} else {
			return k
		}
	}
	return f(x, cw, gw), f(y, ch, gh)
}

func (w *Window) handle(e xgb.Event) {
	mouse := func(act, btn string, x, y int, st uint16) {
		cx, cy := w.at(x, y)
		w.events <- Event{kind: "mouse", act: act, btn: btn, x: cx, y: cy, shift: st&xproto.ModMaskShift != 0, ctrl: st&xproto.ModMaskControl != 0, alt: st&xproto.ModMask1 != 0}
	}
	switch e := e.(type) {
	case xproto.ExposeEvent:
		if e.Count == 0 {
			w.fresh.Store(true)
			w.events <- Event{kind: "redraw"}
		}
	case xproto.ConfigureNotifyEvent:
		n := uint64(e.Width)<<32 | uint64(e.Height)
		if e.Window == w.id && w.size.Swap(n) != n {
			w.events <- Event{kind: "resize"}
		}
	case xproto.MappingNotifyEvent:
		w.readKeys()
	case xproto.KeyPressEvent:
		w.key(e)
	case xproto.ButtonPressEvent:
		names := []string{"", "left", "middle", "right", "up", "down", "wleft", "wright", "back", "fwd"}
		if int(e.Detail) >= len(names) {
			return
		}
		b := names[e.Detail]
		mouse("press", b, int(e.EventX), int(e.EventY), e.State)
		if e.Detail <= 3 {
			w.btn, w.lastX, w.lastY = b, -1, -1
		}
	case xproto.ButtonReleaseEvent:
		if e.Detail > 3 {
			return
		}
		w.btn = ""
		if e.Detail == 1 && w.dragRelease(e) {
			mouse("release", "left", -1, -1, e.State)
			return
		}
		mouse("release", []string{"", "left", "middle", "right"}[e.Detail], int(e.EventX), int(e.EventY), e.State)
	case xproto.MotionNotifyEvent:
		if w.btn == "left" && w.dragMotion(e) {
			if w.lastX != -9 {
				w.lastX = -9
				mouse("drag", "left", -1, -1, e.State)
			}
			return
		}
		x, y := w.at(int(e.EventX), int(e.EventY))
		if x == w.lastX && y == w.lastY {
			return
		}
		w.lastX, w.lastY = x, y
		if w.btn != "" {
			mouse("drag", w.btn, int(e.EventX), int(e.EventY), e.State)
		} else {
			mouse("move", "none", int(e.EventX), int(e.EventY), e.State)
		}
	case xproto.LeaveNotifyEvent:
		if w.btn == "" && e.Mode == xproto.NotifyModeNormal {
			w.lastX = -1
			mouse("move", "none", -1, -1, e.State)
		}
	case xproto.ClientMessageEvent:
		w.clientMessage(e)
	case xproto.SelectionRequestEvent:
		w.serve(e)
	case xproto.SelectionNotifyEvent:
		if e.Property == 0 {
			w.received(e.Selection, nil)
			return
		}
		typ, b := w.read(w.id, e.Property, true)
		if typ == w.atom("INCR") {
			w.incoming[e.Property] = &[]byte{}
			return
		}
		w.received(e.Property, b)
	case xproto.PropertyNotifyEvent:
		if b := w.incoming[e.Atom]; b != nil && e.Window == w.id && e.State == xproto.PropertyNewValue {
			_, p := w.read(w.id, e.Atom, true)
			if *b = append(*b, p...); len(p) == 0 || len(*b) > 64<<20 {
				delete(w.incoming, e.Atom)
				w.received(e.Atom, *b)
			}
		}
	}
}

func (w *Window) clientMessage(e xproto.ClientMessageEvent) {
	d := e.Data.Data32
	if len(d) < 5 {
		return
	}
	switch e.Type {
	case w.atom("WM_PROTOCOLS"):
		switch xproto.Atom(d[0]) {
		case w.atom("WM_DELETE_WINDOW"):
			w.events <- Event{kind: "close"}
		case w.atom("_NET_WM_PING"):
			e.Window = w.root
			xproto.SendEvent(w.x, false, w.root, xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(e.Bytes()))
		}
	default:
		w.dndMessage(e.Type, d)
	}
}

// ---- tastiera

func (w *Window) readKeys() {
	s := xproto.Setup(w.x)
	r, err := xproto.GetKeyboardMapping(w.x, s.MinKeycode, byte(s.MaxKeycode-s.MinKeycode+1)).Reply()
	if err == nil {
		w.keys, w.perCode = r.Keysyms, int(r.KeysymsPerKeycode)
	}
}

func (w *Window) keysym(code xproto.Keycode, st uint16) xproto.Keysym {
	at := func(col int) xproto.Keysym {
		if i := int(code-w.minCode)*w.perCode + col; col < w.perCode && i < len(w.keys) {
			return w.keys[i]
		}
		return 0
	}
	shift, group := 0, int(st>>13&3)
	if st&xproto.ModMaskShift != 0 {
		shift = 1
	}
	col := 0
	if group > 0 && at(2) != 0 { // seconda disposizione di tastiera
		col = 2
	}
	base := col
	if st&xproto.ModMask5 != 0 { // AltGr
		col += 4
	}
	k := at(col + shift)
	if k == 0 {
		k = at(col)
	}
	if k == 0 && col != base {
		k = at(base + shift)
	}
	if k1 := at(1); k1 >= 0xff80 && k1 <= 0xffbd { // tastierino: Bloc Num scambia i due livelli
		if k = at(0); (st&xproto.ModMask2 != 0) != (shift == 1) {
			k = k1
		}
	}
	return k
}

var keyNames = map[xproto.Keysym]string{0xff08: "backspace", 0xff09: "tab", 0xfe20: "tab", 0xff0d: "enter", 0xff8d: "enter", 0xff1b: "esc",
	0xff50: "home", 0xff51: "left", 0xff52: "up", 0xff53: "right", 0xff54: "down", 0xff55: "pgup", 0xff56: "pgdown", 0xff57: "end",
	0xff63: "insert", 0xffff: "delete", 0xff95: "home", 0xff96: "left", 0xff97: "up", 0xff98: "right", 0xff99: "down",
	0xff9a: "pgup", 0xff9b: "pgdown", 0xff9c: "end", 0xff9e: "insert", 0xff9f: "delete", 0xff9d: "center",
	0xffbe: "f1", 0xffbf: "f2", 0xffc0: "f3", 0xffc1: "f4", 0xffc2: "f5", 0xffc3: "f6", 0xffc4: "f7", 0xffc5: "f8", 0xffc6: "f9",
	0xffc7: "f10", 0xffc8: "f11", 0xffc9: "f12"}

var deadKeys = map[xproto.Keysym][2]rune{0xfe50: {0x300, '`'}, 0xfe51: {0x301, '´'}, 0xfe52: {0x302, '^'}, 0xfe53: {0x303, '~'}, 0xfe54: {0x304, '¯'},
	0xfe55: {0x306, '˘'}, 0xfe56: {0x307, '˙'}, 0xfe57: {0x308, '¨'}, 0xfe58: {0x30a, '°'}, 0xfe59: {0x30b, '˝'}, 0xfe5a: {0x30c, 'ˇ'},
	0xfe5b: {0x327, '¸'}, 0xfe5c: {0x328, '˛'}}

var oldKeys = sync.OnceValue(func() map[xproto.Keysym]rune {
	m := map[xproto.Keysym]rune{}
	for _, f := range strings.Fields(oldKeysyms) {
		k, v, _ := strings.Cut(f, ":")
		a, _ := strconv.ParseUint(k, 16, 32)
		b, _ := strconv.ParseUint(v, 16, 32)
		m[xproto.Keysym(a)] = rune(b)
	}
	return m
})

func keyRune(k xproto.Keysym) rune {
	switch {
	case k >= 0x20 && k < 0x7f || k >= 0xa0 && k <= 0xff:
		return rune(k)
	case k >= 0x1000100 && k <= 0x110ffff:
		return rune(k - 0x1000000)
	case k >= 0xffaa && k <= 0xffb9: // tastierino
		return rune(k - 0xff80)
	}
	return oldKeys()[k]
}

func (w *Window) key(e xproto.KeyPressEvent) {
	k := w.keysym(e.Detail, e.State)
	shift, ctrl, alt := e.State&xproto.ModMaskShift != 0, e.State&xproto.ModMaskControl != 0, e.State&xproto.ModMask1 != 0
	send := func(name, text string) { w.events <- Event{kind: "key", key: name, text: text} }
	if d, ok := deadKeys[k]; ok {
		if w.dead == d[0] { // due volte: l'accento da solo
			w.dead = 0
			send(string(d[1]), string(d[1]))
			return
		}
		w.dead = d[0]
		return
	}
	mods := ""
	if ctrl {
		mods += "ctrl+"
	}
	if alt {
		mods += "alt+"
	}
	if n := keyNames[k]; n != "" {
		w.dead = 0
		if shift && n != "enter" && n != "backspace" && n != "esc" {
			mods += "shift+"
		}
		send(strings.Replace(mods, "ctrl+", map[bool]string{true: "", false: "ctrl+"}[n == "enter" || n == "backspace" || n == "tab" || n == "esc"], 1)+n, "")
		return
	}
	r := keyRune(k)
	if r == 0 {
		return
	}
	if w.dead != 0 {
		c := compose(r, w.dead)
		for _, d := range deadKeys {
			if d[0] == w.dead && c == 0 {
				if r != ' ' {
					send(string(d[1]), string(d[1]))
				} else {
					r = d[1]
				}
			}
		}
		if w.dead = 0; c != 0 {
			r = c
		}
	}
	if e.State&xproto.ModMaskLock != 0 && !ctrl && !alt {
		if u := unicode.ToUpper(r); shift && u == r {
			r = unicode.ToLower(r)
		} else {
			r = u
		}
	}
	if ctrl && shift && unicode.ToLower(r) == 'v' {
		w.paste(e.Time)
		return
	}
	name := string(r)
	if r == ' ' {
		name = "space"
	}
	if ctrl || alt {
		if ctrl {
			name = strings.ToLower(name)
		}
		w.events <- Event{kind: "key", key: mods + name}
		return
	}
	send(name, string(r))
}

// ---- puntatore

// setCursor usa il tema dei cursori del desktop; se manca, quelli di base di X.
func (w *Window) setCursor(name string) xproto.Cursor {
	c, ok := w.cursors[name]
	if !ok {
		alias := map[string][]string{"left_ptr": {"left_ptr", "default", "arrow"}, "copy": {"dnd-copy", "copy", "grabbing"}, "no": {"dnd-no-drop", "no-drop", "dnd-none", "not-allowed", "crossed_circle"}}
		for _, n := range alias[name] {
			if c = w.themeCursor(n); c != 0 {
				break
			}
		}
		if c == 0 {
			f, _ := xproto.NewFontId(w.x)
			xproto.OpenFont(w.x, f, 6, "cursor")
			c, _ = xproto.NewCursorId(w.x)
			g := map[string]uint16{"left_ptr": 68, "copy": 58, "no": 0}[name]
			xproto.CreateGlyphCursor(w.x, c, f, f, g, g+1, 0, 0, 0, 65535, 65535, 65535)
		}
		w.cursors[name] = c
	}
	xproto.ChangeWindowAttributes(w.x, w.id, xproto.CwCursor, []uint32{uint32(c)})
	return c
}

func cursorFile(theme, name string, depth int) string {
	if theme == "" || depth > 5 {
		return ""
	}
	dirs := []string{filepath.Join(home, ".local/share/icons"), filepath.Join(home, ".icons"), "/usr/share/icons", "/usr/local/share/icons", "/usr/share/pixmaps"}
	if p := os.Getenv("XCURSOR_PATH"); p != "" {
		dirs = append(strings.Split(p, ":"), dirs...)
	}
	for _, d := range dirs {
		if p := filepath.Join(d, theme, "cursors", name); exists(p) {
			return p
		}
	}
	for _, d := range dirs {
		b, _ := os.ReadFile(filepath.Join(d, theme, "index.theme"))
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == "Inherits" {
				for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
					if p := cursorFile(t, name, depth+1); p != "" {
						return p
					}
				}
			}
		}
	}
	return ""
}
