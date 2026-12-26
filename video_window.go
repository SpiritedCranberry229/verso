package main

import "github.com/jezek/xgb/xproto"

// The picture of a video lives in windows of its own inside ours: the outer one
// clips, the inner one belongs to mpv, and a transparent one above them lets
// mouse and keyboard through to verso.
type videoWin struct {
	clip, pic, glass xproto.Window
	at               [2][4]int
	shown            bool
	noCursor         bool
}

func (w *Window) videoWindow() xproto.Window {
	if w.video.pic != 0 {
		return w.video.pic
	}
	mk := func(parent xproto.Window, class uint16, depth byte, mask uint32, v ...uint32) xproto.Window {
		id, _ := xproto.NewWindowId(w.x)
		xproto.CreateWindow(w.x, depth, id, parent, 0, 0, 16, 16, 0, class, 0, mask, v)
		return id
	}
	w.video.clip = mk(w.id, xproto.WindowClassInputOutput, w.depth, xproto.CwBackPixel, 0)
	w.video.pic = mk(w.video.clip, xproto.WindowClassInputOutput, w.depth, xproto.CwBackPixel, 0)
	w.video.glass = mk(w.id, xproto.WindowClassInputOnly, 0, 0)
	xproto.MapWindow(w.x, w.video.pic)
	w.video.at = [2][4]int{}
	return w.video.pic
}

func (w *Window) showVideo(pic, clip Rect) {
	v := &w.video
	if v.pic == 0 {
		return
	}
	px := func(r Rect) [4]int {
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
	at := [2][4]int{px(pic), px(clip)}
	if at != v.at {
		v.at = at
		set := func(id xproto.Window, x, y, ww, h int) {
			xproto.ConfigureWindow(w.x, id, xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
				[]uint32{uint32(int32(x)), uint32(int32(y)), uint32(ww), uint32(h)})
		}
		p, c := at[0], at[1]
		set(v.clip, c[0], c[1], c[2], c[3])
		set(v.pic, p[0]-c[0], p[1]-c[1], p[2], p[3])
		set(v.glass, c[0], c[1], c[2], c[3])
	}
	if !v.shown {
		v.shown = true
		xproto.MapWindow(w.x, v.clip)
		xproto.ConfigureWindow(w.x, v.glass, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
		xproto.MapWindow(w.x, v.glass)
	}
}

func (w *Window) hideVideo() {
	if w.video.shown {
		w.video.shown = false
		xproto.UnmapWindow(w.x, w.video.glass)
		xproto.UnmapWindow(w.x, w.video.clip)
		w.hideCursor(false)
	}
}

func (w *Window) hideCursor(on bool) {
	v := &w.video
	if v.noCursor == on || v.glass == 0 {
		return
	}
	v.noCursor = on
	c := xproto.Cursor(0)
	if on {
		pm, _ := xproto.NewPixmapId(w.x)
		xproto.CreatePixmap(w.x, 1, pm, xproto.Drawable(w.id), 1, 1)
		gc, _ := xproto.NewGcontextId(w.x)
		xproto.CreateGC(w.x, gc, xproto.Drawable(pm), xproto.GcForeground, []uint32{0})
		xproto.PolyFillRectangle(w.x, xproto.Drawable(pm), gc, []xproto.Rectangle{{Width: 1, Height: 1}})
		c, _ = xproto.NewCursorId(w.x)
		xproto.CreateCursor(w.x, c, pm, pm, 0, 0, 0, 0, 0, 0, 0, 0)
		xproto.FreePixmap(w.x, pm)
		xproto.FreeGC(w.x, gc)
	}
	xproto.ChangeWindowAttributes(w.x, v.glass, xproto.CwCursor, []uint32{uint32(c)})
	if on {
		xproto.FreeCursor(w.x, c)
	}
}

func (w *Window) fullscreen(on bool) {
	w.message2(w.root, "_NET_WM_STATE", uint32(b2i(on)), uint32(w.atom("_NET_WM_STATE_FULLSCREEN")), 0, 1)
}

// message2 talks to the window manager about our window.
func (w *Window) message2(to xproto.Window, name string, d ...uint32) {
	for len(d) < 5 {
		d = append(d, 0)
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: w.id, Type: w.atom(name), Data: xproto.ClientMessageDataUnionData32New(d)}
	xproto.SendEvent(w.x, false, to, xproto.EventMaskSubstructureRedirect|xproto.EventMaskSubstructureNotify, string(ev.Bytes()))
}
