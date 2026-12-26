package main

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// On macOS another process cannot draw in our window: the player runs in here,
// as a library, and hands over its pictures. Commands go through the same socket.

const safeDecoder = "auto-copy-safe"

type videoLayer struct {
	clip, pic objc.ID // only for the thread of the window
	at        [2][4]int
	shown     bool

	mu   sync.Mutex
	w, h int // pixels wanted, 0 while hidden
}

var (
	mpvMu       sync.Mutex
	mpvReady    bool
	mpvCreate   func() uintptr
	mpvOption   func(uintptr, string, string) int32
	mpvInit     func(uintptr) int32
	mpvWait     func(uintptr, float64) *int32
	mpvDestroy  func(uintptr)
	mpvRender   func(*uintptr, uintptr, *mpvParam) int32
	mpvUpdate   func(uintptr) uint64
	mpvDraw     func(uintptr, *mpvParam) int32
	mpvFree     func(uintptr)
	mpvErrorStr func(int32) string
)

type mpvParam struct {
	kind int32
	data unsafe.Pointer
}

func loadMPV() error {
	mpvMu.Lock()
	defer mpvMu.Unlock()
	if mpvReady { // when it is missing, look again: it may have been installed meanwhile
		return nil
	}
	var lib uintptr
	var err error
	for _, d := range []string{"/opt/homebrew/lib/", "/usr/local/lib/", "/opt/local/lib/", "/opt/homebrew/opt/mpv/lib/", "/usr/local/opt/mpv/lib/"} {
		for _, n := range []string{"libmpv.2.dylib", "libmpv.dylib"} {
			if exists(d+n) && lib == 0 {
				lib, err = purego.Dlopen(d+n, purego.RTLD_LAZY|purego.RTLD_LOCAL)
			}
		}
	}
	if lib == 0 {
		if err == nil {
			err = errNoMPV
		}
		return err
	}
	for n, f := range map[string]any{"mpv_create": &mpvCreate, "mpv_set_option_string": &mpvOption, "mpv_initialize": &mpvInit, "mpv_wait_event": &mpvWait,
		"mpv_terminate_destroy": &mpvDestroy, "mpv_render_context_create": &mpvRender, "mpv_render_context_update": &mpvUpdate,
		"mpv_render_context_render": &mpvDraw, "mpv_render_context_free": &mpvFree, "mpv_error_string": &mpvErrorStr} {
		purego.RegisterLibFunc(f, lib, n)
	}
	mpvReady = true
	return nil
}

func (a *App) startVideoMPV(args []string, props []string, on func(mpvEvent)) (*MPV, error) {
	if err := loadMPV(); err != nil {
		return nil, err
	}
	return a.talkMPV(props, on, func(m *MPV, base []string) error {
		h := mpvCreate()
		if h == 0 {
			return errors.New("mpv")
		}
		for _, o := range append(append([]string{"--config=yes", "--vo=libmpv", "--input-media-keys=no"}, base...), args...) {
			k, v, ok := strings.Cut(strings.TrimPrefix(o, "--"), "=")
			if !ok {
				if v = "yes"; strings.HasPrefix(k, "no-") {
					k, v = k[3:], "no"
				}
			}
			if e := mpvOption(h, k, v); e < 0 {
				os.Stderr.WriteString("mpv: --" + k + "=" + v + ": " + mpvErrorStr(e) + "\n")
			}
		}
		if e := mpvInit(h); e < 0 {
			mpvDestroy(h)
			return errors.New(mpvErrorStr(e))
		}
		rc := new(uintptr)
		api := append([]byte("sw"), 0)
		p := []mpvParam{{1, unsafe.Pointer(&api[0])}, {}}
		e := mpvRender(rc, h, &p[0])
		runtime.KeepAlive(p)
		runtime.KeepAlive(api)
		if e < 0 {
			mpvDestroy(h)
			return errors.New(mpvErrorStr(e))
		}
		stop, stopped := make(chan bool), make(chan bool)
		go a.win.play(*rc, stop, stopped)
		go func() {
			for *mpvWait(h, -1) != 1 { // until it shuts down
			}
			close(stop)
			<-stopped
			mpvFree(*rc)
			mpvDestroy(h)
			m.ended()
		}()
		return nil
	})
}

// play copies the pictures of the player to the window until stop.
func (w *Window) play(rc uintptr, stop, stopped chan bool) {
	defer close(stopped)
	var pix []byte
	size, stride, zero := new([2]int32), new(uint64), new(int32)
	format := append([]byte("bgr0"), 0)
	var lw, lh int
	ready := make(chan bool, 1)
	ready <- true
	tick := time.NewTicker(4 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		v := &w.video
		v.mu.Lock()
		pw, ph := v.w, v.h
		v.mu.Unlock()
		fresh := mpvUpdate(rc)&1 != 0
		if pw < 2 || ph < 2 { // hidden: the frames go by unseen
			if fresh {
				skip := new(int32)
				*skip = 1
				p := []mpvParam{{13, unsafe.Pointer(skip)}, {12, unsafe.Pointer(zero)}, {}}
				mpvDraw(rc, &p[0])
				runtime.KeepAlive(p)
			}
			lw = 0
			continue
		}
		if pw > 1920 { // the screen enlarges it: the processor has less to do
			ph, pw = ph*1920/pw, 1920
		}
		if !fresh && pw == lw && ph == lh {
			continue
		}
		select {
		case <-ready:
		case <-time.After(100 * time.Millisecond):
		}
		lw, lh = pw, ph
		*size, *stride = [2]int32{int32(pw), int32(ph)}, uint64((pw*4+63)&^63)
		if n := int(*stride) * ph; len(pix) != n {
			pix = make([]byte, n)
		}
		p := []mpvParam{{17, unsafe.Pointer(size)}, {18, unsafe.Pointer(&format[0])}, {19, unsafe.Pointer(stride)}, {20, unsafe.Pointer(&pix[0])}, {12, unsafe.Pointer(zero)}, {}}
		e := mpvDraw(rc, &p[0])
		runtime.KeepAlive(p)
		if e < 0 {
			ready <- true
			continue
		}
		im := imageOf(pix, pw, ph, int(*stride), bgrx)
		onMain(func() {
			if v.pic != 0 {
				still(func() { send(v.pic, "setContents:", objc.ID(im)) })
			}
			cfRelease(im)
			select {
			case ready <- true:
			default:
			}
		})
	}
}

func (w *Window) showVideo(pic, clip Rect) {
	v := &w.video
	at := [2][4]int{w.pixels(pic), w.pixels(clip)}
	if v.shown && at == v.at {
		return
	}
	v.at, v.shown = at, true
	v.mu.Lock()
	v.w, v.h = at[0][2], at[0][3]
	v.mu.Unlock()
	_, ph := split(w.size.Load())
	onMain(func() {
		still(func() {
			if v.clip == 0 {
				v.clip, v.pic = send(send(class("CALayer"), "layer"), "retain"), send(send(class("CALayer"), "layer"), "retain")
				send(v.clip, "setMasksToBounds:", true)
				send(v.pic, "setContentsGravity:", ns("resize"))
				send(v.pic, "setOpaque:", true)
				send(v.clip, "addSublayer:", v.pic)
				send(w.layer, "addSublayer:", v.clip)
			}
			d := w.dots
			p, c := at[0], at[1]
			send(v.clip, "setFrame:", rectOf(float64(c[0])/d, float64(ph-c[1]-c[3])/d, float64(c[2])/d, float64(c[3])/d))
			send(v.pic, "setFrame:", rectOf(float64(p[0]-c[0])/d, float64(c[1]+c[3]-p[1]-p[3])/d, float64(p[2])/d, float64(p[3])/d))
			send(v.clip, "setHidden:", false)
		})
	})
}

func (w *Window) hideVideo() {
	v := &w.video
	if !v.shown {
		return
	}
	v.shown = false
	v.mu.Lock()
	v.w, v.h = 0, 0
	v.mu.Unlock()
	w.hideCursor(false)
	onMain(func() { still(func() { send(v.clip, "setHidden:", true) }) })
}

func utf16Text(u []uint16) string { return string(utf16.Decode(u)) }
