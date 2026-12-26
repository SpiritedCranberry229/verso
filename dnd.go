package main

import (
	"encoding/binary"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	xrender "github.com/jezek/xgb/render"
	"github.com/jezek/xgb/xproto"
)

// Trascinamento fra verso e le altre applicazioni (protocollo XDND 5) e appunti.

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

// ---- da verso verso fuori

// setOffer dice alla finestra che cosa si sta trascinando dentro l'app (nil = niente).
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

// under trova che cosa c'è sotto il puntatore: noi, oppure una finestra che accetta file.
func (w *Window) under(x, y int16) (own bool, target, proxy xproto.Window, ver uint32) {
	aware := func(id xproto.Window) (uint32, xproto.Window) {
		px := id
		if t, b := w.read(id, w.atom("XdndProxy"), false); t != 0 && len(b) >= 4 {
			p := xproto.Window(binary.LittleEndian.Uint32(b))
			if t2, b2 := w.read(p, w.atom("XdndProxy"), false); t2 != 0 && len(b2) >= 4 && xproto.Window(binary.LittleEndian.Uint32(b2)) == p {
				px = p
			}
		}
		if t, b := w.read(px, w.atom("XdndAware"), false); t != 0 && len(b) >= 4 {
			return binary.LittleEndian.Uint32(b), px
		}
		return 0, 0
	}
	id := w.root
	for i := 0; i < 32; i++ {
		r, err := xproto.TranslateCoordinates(w.x, w.root, id, x, y).Reply()
		if err != nil || r.Child == 0 {
			break
		}
		if id = r.Child; id == w.id {
			return true, 0, 0, 0
		}
		if v, p := aware(id); v > 0 {
			return false, id, p, min(v, 5)
		}
	}
	if v, p := aware(w.root); v > 0 && p != w.root {
		return false, w.root, p, min(v, 5)
	}
	return
}

// dragMotion: vero se il trascinamento è fuori dalla nostra finestra e se ne occupa lui.
func (w *Window) dragMotion(e xproto.MotionNotifyEvent) bool {
	d := &w.out
	paths := w.offered()
	if len(paths) == 0 {
		if d.on {
			w.dragCancel()
		}
		return false
	}
	own, target, proxy, ver := w.under(e.RootX, e.RootY)
	if own {
		if d.on {
			w.dragCancel()
		}
		return false
	}
	if !d.on {
		w.mu.Lock()
		w.sent = paths
		w.mu.Unlock()
		*d = dragOut{on: true}
		xproto.SetSelectionOwner(w.x, w.id, w.atom("XdndSelection"), e.Time)
		xproto.GrabPointer(w.x, false, w.id, xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, w.setCursor("no"), e.Time)
		w.prop32(w.id, "XdndTypeList", xproto.AtomAtom, w.dragTypes()...)
		w.prop32(w.id, "XdndActionList", xproto.AtomAtom, uint32(w.atom("XdndActionCopy")), uint32(w.atom("XdndActionMove")), uint32(w.atom("XdndActionLink")))
		w.dragIcon(paths, e.RootX, e.RootY)
	}
	xproto.ConfigureWindow(w.x, d.icon, xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowStackMode,
		[]uint32{uint32(int32(e.RootX) + 14), uint32(int32(e.RootY) + 14), xproto.StackModeAbove})
	d.x, d.y, d.state, d.time = e.RootX, e.RootY, e.State, e.Time
	if target != d.target {
		if d.target != 0 {
			w.message(d.sendTo, d.target, "XdndLeave", uint32(w.id))
		}
		d.target, d.sendTo, d.ver, d.waiting, d.again = target, proxy, ver, false, false
		w.dragAccepted(false)
		if target != 0 {
			t := w.dragTypes()
			w.message(proxy, target, "XdndEnter", uint32(w.id), ver<<24|1, t[0], t[1], t[2])
		}
	}
	w.dragPosition()
	return true
}
func (w *Window) dragTypes() []uint32 {
	return []uint32{uint32(w.atom("text/uri-list")), uint32(w.atom("UTF8_STRING")), uint32(w.atom("text/plain;charset=utf-8")), uint32(w.atom("text/plain"))}
}
func (w *Window) dragPosition() {
	d := &w.out
	if d.target == 0 {
		return
	}
	if d.waiting {
		d.again = true
		return
	}
	act := "XdndActionCopy"
	if d.state&xproto.ModMaskShift != 0 {
		act = "XdndActionMove"
	}
	if d.state&xproto.ModMaskShift != 0 && d.state&xproto.ModMaskControl != 0 {
		act = "XdndActionLink"
	}
	d.waiting, d.again = true, false
	w.message(d.sendTo, d.target, "XdndPosition", uint32(w.id), 0, uint32(uint16(d.x))<<16|uint32(uint16(d.y)), uint32(d.time), uint32(w.atom(act)))
}
func (w *Window) dragAccepted(ok bool) {
	d := &w.out
	d.accepted = ok
	n := "no"
	if ok {
		n = "copy"
	}
	xproto.ChangeActivePointerGrab(w.x, w.setCursor(n), 0, xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion)
}

// dragCancel: si rientra in finestra, si preme Esc, o si lascia dove nessuno accetta.
func (w *Window) dragCancel() {
	d := &w.out
	if d.target != 0 {
		w.message(d.sendTo, d.target, "XdndLeave", uint32(w.id))
	}
	w.dragEnd()
}
func (w *Window) dragEnd() {
	d := &w.out
	if d.icon != 0 {
		xproto.DestroyWindow(w.x, d.icon)
	}
	xproto.UngrabPointer(w.x, 0)
	w.setCursor("left_ptr")
	w.lastX = -1
	*d = dragOut{}
}

func (w *Window) dragRelease(e xproto.ButtonReleaseEvent) bool {
	out := w.dragMotion(xproto.MotionNotifyEvent{RootX: e.RootX, RootY: e.RootY, State: e.State, Time: e.Time})
	d := &w.out
	if !out || !d.on {
		return false
	}
	d.time = e.Time
	if d.target == 0 {
		w.dragEnd()
		return true
	}
	if d.waiting { // l'altra applicazione non ha ancora detto se accetta
		d.dropping = true
		if d.icon != 0 {
			xproto.UnmapWindow(w.x, d.icon)
		}
		xproto.UngrabPointer(w.x, 0)
		w.setCursor("left_ptr")
		return true
	}
	w.dragDrop()
	return true
}
func (w *Window) dragDrop() {
	d := &w.out
	if d.accepted {
		w.message(d.sendTo, d.target, "XdndDrop", uint32(w.id), 0, uint32(d.time))
		w.dragEnd()
	} else {
		w.dragCancel()
	}
}

// dragIcon: un cartellino che segue il puntatore fuori dalla finestra
func (w *Window) dragIcon(paths []string, x, y int16) {
	r := newRaster(w.ras.px)
	s := " " + fit(filepath.Base(paths[0]), 32) + " "
	if len(paths) > 1 {
		s = " " + strconv.Itoa(len(paths)) + " elementi "
	}
	t := themes[0]
	b := newBuf(strW(s), 1, t.accent)
	b.text(0, 0, s, onColor(t.accent), t.accent, Bold)
	r.w, r.h = b.w*r.cw, r.ch
	r.stride = r.w * 4
	r.pix = make([]byte, r.stride*r.h)
	for i, c := range b.c {
		if c.w > 0 {
			r.cell(i*r.cw, 0, c)
		}
	}
	id, _ := xproto.NewWindowId(w.x)
	pm, _ := xproto.NewPixmapId(w.x)
	xproto.CreatePixmap(w.x, w.depth, pm, xproto.Drawable(w.id), uint16(r.w), uint16(r.h))
	xproto.PutImage(w.x, xproto.ImageFormatZPixmap, xproto.Drawable(pm), w.gc, uint16(r.w), uint16(r.h), 0, 0, 0, w.depth, r.pix)
	attr, err := xproto.GetWindowAttributes(w.x, w.id).Reply()
	if err != nil {
		return
	}
	xproto.CreateWindow(w.x, w.depth, id, w.root, x+14, y+14, uint16(r.w), uint16(r.h), 0, xproto.WindowClassInputOutput, attr.Visual,
		xproto.CwBackPixmap|xproto.CwBorderPixel|xproto.CwOverrideRedirect|xproto.CwColormap, []uint32{uint32(pm), 0, 1, uint32(attr.Colormap)})
	xproto.FreePixmap(w.x, pm)
	w.prop32(id, "_NET_WM_WINDOW_TYPE", xproto.AtomAtom, uint32(w.atom("_NET_WM_WINDOW_TYPE_DND")))
	xproto.MapWindow(w.x, id)
	w.out.icon = id
}

// ---- da fuori verso verso

func (w *Window) dndMessage(typ xproto.Atom, m []uint32) {
	in, d := &w.in, &w.out
	from := xproto.Window(m[0])
	switch typ {
	case w.atom("XdndStatus"):
		if !d.on || from != d.target && from != d.sendTo {
			return
		}
		d.waiting = false
		if ok := m[1]&1 != 0; d.dropping {
			d.accepted = ok
			w.dragDrop()
			return
		} else if ok != d.accepted {
			w.dragAccepted(ok)
		}
		if d.again {
			w.dragPosition()
		}
	case w.atom("XdndEnter"):
		*in = dragIn{src: from}
		types := m[2:5]
		if m[1]&1 != 0 {
			_, b := w.read(from, w.atom("XdndTypeList"), false)
			for ; len(b) >= 4; b = b[4:] {
				types = append(types, binary.LittleEndian.Uint32(b))
			}
		}
		for _, t := range types {
			in.files = in.files || xproto.Atom(t) == w.atom("text/uri-list")
		}
	case w.atom("XdndPosition"):
		if from != in.src {
			return
		}
		if !in.files {
			w.dropStatus(from, false)
			return
		}
		r, err := xproto.TranslateCoordinates(w.x, w.root, w.id, int16(m[2]>>16), int16(m[2])).Reply()
		if err != nil {
			return
		}
		in.x, in.y = w.at(int(r.DstX), int(r.DstY))
		in.copy, in.placed = xproto.Atom(m[4]) != w.atom("XdndActionMove"), true
		if !in.asked {
			in.asked = true
			xproto.ConvertSelection(w.x, w.id, w.atom("XdndSelection"), w.atom("text/uri-list"), w.atom("VERSO_DND"), xproto.Timestamp(m[3]))
		} else if in.paths != nil {
			w.dropEvent("dropmove")
		}
	case w.atom("XdndLeave"):
		if from == in.src {
			*in = dragIn{}
			w.events <- Event{kind: "dropleave"}
		}
	case w.atom("XdndDrop"):
		if from != in.src {
			return
		}
		if !in.placed || !in.files {
			w.dropDone(from, false)
			*in = dragIn{}
		} else if in.paths != nil {
			w.dropEvent("drop")
			*in = dragIn{}
		} else {
			in.drop = true
		}
	}
}
func (w *Window) dropEvent(kind string) {
	in := &w.in
	w.events <- Event{kind: kind, x: in.x, y: in.y, ctrl: in.copy, files: in.paths, from: uint32(in.src)}
}

// received: sono arrivati i dati chiesti a un'altra applicazione
func (w *Window) received(prop xproto.Atom, b []byte) {
	switch prop {
	case w.atom("VERSO_CLIP"):
		if len(b) > 0 {
			w.events <- Event{kind: "paste", text: string(b)}
		}
	case w.atom("VERSO_DND"), w.atom("XdndSelection"):
		in := &w.in
		if in.src == 0 {
			return
		}
		if in.paths = parseURIs(string(b)); len(in.paths) == 0 {
			in.files = false
			if in.drop {
				w.dropDone(in.src, false)
				*in = dragIn{}
			} else {
				w.dropStatus(in.src, false)
			}
			return
		}
		w.dropEvent("dropmove")
		if in.drop {
			w.dropEvent("drop")
			*in = dragIn{}
		}
	}
}

// Si risponde sempre «copia»: spostare è compito nostro, e chi ha dato i file non deve mai cancellarli per conto suo.
func (w *Window) dropStatus(to xproto.Window, ok bool) {
	var f, act uint32 = 2, 0
	if ok {
		f, act = 3, uint32(w.atom("XdndActionCopy"))
	}
	w.message(to, to, "XdndStatus", uint32(w.id), f, 0, 0, act)
}
func (w *Window) dropDone(to xproto.Window, ok bool) {
	var f, act uint32
	if ok {
		f, act = 1, uint32(w.atom("XdndActionCopy"))
	}
	w.message(to, to, "XdndFinished", uint32(w.id), f, act)
}

// ---- appunti

func (w *Window) setClip(s string) {
	w.mu.Lock()
	w.clip = s
	w.mu.Unlock()
	xproto.SetSelectionOwner(w.x, w.id, w.atom("CLIPBOARD"), xproto.TimeCurrentTime)
}
func (w *Window) paste(t xproto.Timestamp) {
	xproto.ConvertSelection(w.x, w.id, w.atom("CLIPBOARD"), w.atom("UTF8_STRING"), w.atom("VERSO_CLIP"), t)
}

// serve consegna a un'altra applicazione ciò che ha chiesto
func (w *Window) serve(e xproto.SelectionRequestEvent) {
	w.mu.Lock()
	files, text := w.sent, w.clip
	w.mu.Unlock()
	prop := e.Property
	if prop == 0 {
		prop = e.Target
	}
	dnd := e.Selection == w.atom("XdndSelection")
	if dnd {
		text = strings.Join(files, "\n")
	}
	ok := true
	put32 := func(l []uint32) {
		b := make([]byte, 0, 4*len(l))
		for _, a := range l {
			b = binary.LittleEndian.AppendUint32(b, a)
		}
		w.setProp(e.Requestor, prop, xproto.AtomAtom, 32, b)
	}
	switch e.Target {
	case w.atom("TARGETS"):
		l := w.dragTypes()
		if !dnd {
			l = append(l[1:], uint32(xproto.AtomString))
		}
		put32(append(l, uint32(w.atom("TARGETS"))))
	case w.atom("text/uri-list"):
		if ok = dnd; ok {
			w.setProp(e.Requestor, prop, e.Target, 8, []byte(fileURIs(files)))
		}
	case w.atom("UTF8_STRING"), w.atom("text/plain;charset=utf-8"), w.atom("text/plain"), xproto.AtomString:
		w.setProp(e.Requestor, prop, e.Target, 8, []byte(text))
	default:
		ok = false
	}
	if !ok {
		prop = 0
	}
	n := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: prop}
	xproto.SendEvent(w.x, false, e.Requestor, 0, string(n.Bytes()))
}

// ---- cursori del tema (file Xcursor)

func (w *Window) themeCursor(name string) xproto.Cursor {
	res := w.resources()
	size := 24 * w.scale
	for _, v := range []string{res["Xcursor.size"], os.Getenv("XCURSOR_SIZE")} {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
			size = n
			break
		}
	}
	p := ""
	for _, t := range []string{os.Getenv("XCURSOR_THEME"), res["Xcursor.theme"], "default", "Adwaita", "breeze_cursors"} {
		if p = cursorFile(t, name, 0); p != "" {
			break
		}
	}
	b, err := os.ReadFile(p)
	le := binary.LittleEndian
	if err != nil || len(b) < 16 || string(b[:4]) != "Xcur" || xrender.Init(w.x) != nil {
		return 0
	}
	at, best := 0, math.Inf(1)
	for i := 0; i < int(le.Uint32(b[12:])) && 16+12*i+12 <= len(b); i++ {
		t := b[16+12*i:]
		if d := math.Abs(float64(le.Uint32(t[4:])) - size); le.Uint32(t) == 0xfffd0002 && d < best {
			best, at = d, int(le.Uint32(t[8:]))
		}
	}
	if at == 0 || at+36 > len(b) {
		return 0
	}
	h := b[at:]
	cw, ch := int(le.Uint32(h[16:])), int(le.Uint32(h[20:]))
	if cw < 1 || ch < 1 || cw > 256 || ch > 256 || len(h) < 36+cw*ch*4 {
		return 0
	}
	f, err := xrender.QueryPictFormats(w.x).Reply()
	if err != nil {
		return 0
	}
	var fm xrender.Pictformat
	for _, x := range f.Formats {
		if x.Depth == 32 && x.Direct.AlphaMask == 0xff && x.Direct.AlphaShift == 24 && x.Direct.RedShift == 16 {
			fm = x.Id
		}
	}
	if fm == 0 {
		return 0
	}
	pm, _ := xproto.NewPixmapId(w.x)
	xproto.CreatePixmap(w.x, 32, pm, xproto.Drawable(w.id), uint16(cw), uint16(ch))
	gc, _ := xproto.NewGcontextId(w.x)
	xproto.CreateGC(w.x, gc, xproto.Drawable(pm), 0, nil)
	for y := 0; y < ch; y += 64 {
		n := min(64, ch-y)
		xproto.PutImage(w.x, xproto.ImageFormatZPixmap, xproto.Drawable(pm), gc, uint16(cw), uint16(n), 0, int16(y), 0, 32, h[36+y*cw*4:36+(y+n)*cw*4])
	}
	pic, _ := xrender.NewPictureId(w.x)
	xrender.CreatePicture(w.x, pic, xproto.Drawable(pm), fm, 0, nil)
	c, _ := xproto.NewCursorId(w.x)
	err = xrender.CreateCursorChecked(w.x, c, pic, uint16(le.Uint32(h[24:])), uint16(le.Uint32(h[28:]))).Check()
	xrender.FreePicture(w.x, pic)
	xproto.FreeGC(w.x, gc)
	xproto.FreePixmap(w.x, pm)
	if err != nil {
		return 0
	}
	return c
}

// ---- lato app

// winEvent gestisce ciò che esiste solo nella finestra. Vero = l'evento è finito qui.
func (a *App) winEvent(ev Event) bool {
	w := a.term.win
	switch ev.kind {
	case "redraw":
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
			w.dropDone(xproto.Window(ev.from), ok)
		} else {
			w.dropStatus(xproto.Window(ev.from), ok)
		}
		return true
	case "mouse":
		if a.drag != nil && a.drag.ext { // l'altra applicazione è sparita senza avvisare
			a.drag, a.press = nil, nil
		}
		if a.drag != nil && a.drag.arc && ev.act == "release" && ev.x < 0 {
			a.warn("Per portarli fuori, prima estraili dall'archivio")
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
			if len(a.modals) > 0 || a.cmd != nil || a.input != nil { // in un campo di testo incolla testo
				w.paste(0)
				return true
			}
		}
	}
	return false
}

// textSize ingrandisce il testo della finestra (0 = misura normale).
func (a *App) textSize(d int) {
	if a.term.win == nil {
		a.warn("Nel terminale la dimensione del testo la decide il terminale")
		return
	}
	if d == 0 {
		a.cfg.Text = 0
	} else {
		a.cfg.Text = max(-6, min(16, a.cfg.Text+d))
	}
	a.term.win.zoomText(a.cfg.Text)
}

// afterEvent tiene la finestra al corrente di ciò che si trascina.
func (a *App) afterEvent() {
	w := a.term.win
	if w == nil {
		return
	}
	if d := a.drag; d != nil && !d.ext && !d.arc {
		w.setOffer(d.paths)
	} else {
		w.setOffer(nil)
	}
}

// inTerminal apre un programma da terminale in una finestra di terminale del desktop.
func (a *App) inTerminal(dir string, argv []string, hold bool) {
	if hold {
		argv = append([]string{"sh", "-c", `"$@"; printf '\n[Finito: premi Invio per chiudere] '; read -r _`, "verso"}, argv...)
	}
	t := terminalFor(argv)
	if t == nil {
		a.warn("Non trovo un terminale: imposta la variabile TERMINAL")
		return
	}
	c := newDetached(dir, t)
	start := time.Now()
	if err := c.Start(); err != nil {
		a.warn("Non parte: " + err.Error())
		return
	}
	go func() {
		err := c.Wait()
		a.post(func() {
			if err != nil && time.Since(start) < 2*time.Second {
				a.warn("Il terminale " + filepath.Base(t[0]) + " non è partito")
			}
			a.reload()
		})
	}()
}
