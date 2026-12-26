package main

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// The frameworks of macOS, called without a C compiler.

type nsPoint struct {
	_    structs.HostLayout
	X, Y float64
}
type nsSize struct {
	_    structs.HostLayout
	W, H float64
}
type nsRect struct {
	_ structs.HostLayout
	O nsPoint
	S nsSize
}
type cfRange struct {
	_    structs.HostLayout
	P, N int
}

func rectOf(x, y, w, h float64) nsRect {
	return nsRect{O: nsPoint{X: x, Y: y}, S: nsSize{W: w, H: h}}
}

var (
	cfRelease     func(uintptr)
	cfDataCreate  func(uintptr, unsafe.Pointer, int) uintptr
	cfDataPtr     func(uintptr) unsafe.Pointer
	cfDictCreate  func(uintptr, unsafe.Pointer, unsafe.Pointer, int, uintptr, uintptr) uintptr
	cfAttrCreate  func(uintptr, uintptr, uintptr) uintptr
	cfURLCreate   func(uintptr, *byte, int, bool) uintptr
	cgProvider    func(uintptr) uintptr
	cgImage       func(w, h, bpc, bpp, stride uintptr, cs uintptr, info uint32, prov uintptr, dec uintptr, interp bool, intent int32) uintptr
	cgBitmap      func(unsafe.Pointer, uintptr, uintptr, uintptr, uintptr, uintptr, uint32) uintptr
	cgSpace       func(uintptr) uintptr
	cgScale       func(uintptr, float64, float64)
	cgMove        func(uintptr, float64, float64)
	cgFill        func(uintptr, float64, float64, float64, float64)
	cgFillRect    func(uintptr, nsRect)
	cgTextPos     func(uintptr, float64, float64)
	cgDrawImage   func(uintptr, nsRect, uintptr)
	cgImageW      func(uintptr) uintptr
	cgImageH      func(uintptr) uintptr
	pdfOpen       func(uintptr) uintptr
	pdfCount      func(uintptr) uintptr
	pdfPage       func(uintptr, uintptr) uintptr
	pdfBox        func(uintptr, int32) nsRect
	pdfAngle      func(uintptr) int32
	pdfDraw       func(uintptr, uintptr)
	pdfRelease    func(uintptr)
	ctFont        func(uintptr, float64, uintptr) uintptr
	ctLine        func(uintptr) uintptr
	ctWidth       func(uintptr, *float64, *float64, *float64) float64
	ctDraw        func(uintptr, uintptr)
	ioSource      func(uintptr, uintptr) uintptr
	ioThumb       func(uintptr, uintptr, uintptr) uintptr
	tisLayout     func() uintptr
	tisProp       func(uintptr, uintptr) uintptr
	kbdType       func() uint8
	ucKey         func(layout unsafe.Pointer, code, action uint16, mods, kbd, opts uint32, dead *uint32, max uint64, n *uint64, out *uint16) int32
	rgbSpace      uintptr
	keyLayoutData uintptr
	ctFontKey     uintptr
	ctFromContext uintptr
	cfTrue        uintptr
	dictKeys      uintptr
	dictValues    uintptr
	thumbAlways   uintptr
	thumbMax      uintptr
	thumbTurn     uintptr
	mainQueue     uintptr
	queueAsync    func(queue, ctx, fn uintptr)
	pumpC         uintptr // runPump, for C
	errFrameworks error
	selectors     sync.Map
	mainMu        sync.Mutex
	mainFns       []func()
	events        = make(chan Event, 1024)
	fontMu        sync.Mutex
)

func init() {
	runtime.LockOSThread()                                              // the window belongs to the first thread
	for _, d := range []string{"/usr/local/bin", "/opt/homebrew/bin"} { // the Finder starts programs without them
		if p := os.Getenv("PATH"); isDir(d) && !contains(strings.Split(p, ":"), d) {
			os.Setenv("PATH", d+":"+p)
		}
	}
	load()
	if os.Getenv("LANG") == "" && os.Getenv("LC_ALL") == "" {
		os.Setenv("LANG", map[string]string{"it": "it_IT.UTF-8"}[desktopLang()])
		if os.Getenv("LANG") == "" {
			os.Setenv("LANG", "en_US.UTF-8")
		}
	}
}

func load() {
	lib := map[string]uintptr{}
	for _, n := range []string{"Cocoa", "QuartzCore", "CoreText", "CoreGraphics", "CoreFoundation", "ImageIO", "Carbon", "System"} {
		path := "/System/Library/Frameworks/" + n + ".framework/" + n
		if n == "System" {
			path = "/usr/lib/libSystem.B.dylib"
		}
		h, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			errFrameworks = err
			return
		}
		lib[n] = h
	}
	for _, f := range []struct {
		fn       any
		in, name string
	}{
		{&cfRelease, "CoreFoundation", "CFRelease"}, {&cfDataCreate, "CoreFoundation", "CFDataCreate"}, {&cfDataPtr, "CoreFoundation", "CFDataGetBytePtr"},
		{&cfDictCreate, "CoreFoundation", "CFDictionaryCreate"}, {&cfAttrCreate, "CoreFoundation", "CFAttributedStringCreate"},
		{&cfURLCreate, "CoreFoundation", "CFURLCreateFromFileSystemRepresentation"},
		{&cgProvider, "CoreGraphics", "CGDataProviderCreateWithCFData"}, {&cgImage, "CoreGraphics", "CGImageCreate"},
		{&cgBitmap, "CoreGraphics", "CGBitmapContextCreate"}, {&cgSpace, "CoreGraphics", "CGColorSpaceCreateWithName"},
		{&cgScale, "CoreGraphics", "CGContextScaleCTM"}, {&cgMove, "CoreGraphics", "CGContextTranslateCTM"},
		{&cgFill, "CoreGraphics", "CGContextSetRGBFillColor"}, {&cgFillRect, "CoreGraphics", "CGContextFillRect"},
		{&cgTextPos, "CoreGraphics", "CGContextSetTextPosition"}, {&cgDrawImage, "CoreGraphics", "CGContextDrawImage"},
		{&cgImageW, "CoreGraphics", "CGImageGetWidth"}, {&cgImageH, "CoreGraphics", "CGImageGetHeight"},
		{&pdfOpen, "CoreGraphics", "CGPDFDocumentCreateWithURL"}, {&pdfCount, "CoreGraphics", "CGPDFDocumentGetNumberOfPages"},
		{&pdfPage, "CoreGraphics", "CGPDFDocumentGetPage"}, {&pdfBox, "CoreGraphics", "CGPDFPageGetBoxRect"},
		{&pdfAngle, "CoreGraphics", "CGPDFPageGetRotationAngle"}, {&pdfDraw, "CoreGraphics", "CGContextDrawPDFPage"}, {&pdfRelease, "CoreGraphics", "CGPDFDocumentRelease"},
		{&ctFont, "CoreText", "CTFontCreateWithName"}, {&ctLine, "CoreText", "CTLineCreateWithAttributedString"},
		{&ctWidth, "CoreText", "CTLineGetTypographicBounds"}, {&ctDraw, "CoreText", "CTLineDraw"},
		{&ioSource, "ImageIO", "CGImageSourceCreateWithURL"}, {&ioThumb, "ImageIO", "CGImageSourceCreateThumbnailAtIndex"},
		{&tisLayout, "Carbon", "TISCopyCurrentKeyboardLayoutInputSource"}, {&tisProp, "Carbon", "TISGetInputSourceProperty"},
		{&kbdType, "Carbon", "LMGetKbdType"}, {&ucKey, "Carbon", "UCKeyTranslate"},
		{&queueAsync, "System", "dispatch_async_f"},
	} {
		purego.RegisterLibFunc(f.fn, lib[f.in], f.name)
	}
	value := func(in, name string, follow bool) uintptr {
		p, err := purego.Dlsym(lib[in], name)
		if err != nil {
			errFrameworks = err
			return 0
		}
		if follow {
			return **(**uintptr)(unsafe.Pointer(&p))
		}
		return p
	}
	mainQueue = value("System", "_dispatch_main_q", false)
	pumpC = purego.NewCallback(func(uintptr) uintptr { runPump(); return 0 })
	rgbSpace = cgSpace(value("CoreGraphics", "kCGColorSpaceSRGB", true))
	keyLayoutData = value("Carbon", "kTISPropertyUnicodeKeyLayoutData", true)
	ctFontKey, ctFromContext = value("CoreText", "kCTFontAttributeName", true), value("CoreText", "kCTForegroundColorFromContextAttributeName", true)
	cfTrue = value("CoreFoundation", "kCFBooleanTrue", true)
	dictKeys, dictValues = value("CoreFoundation", "kCFTypeDictionaryKeyCallBacks", false), value("CoreFoundation", "kCFTypeDictionaryValueCallBacks", false)
	thumbAlways, thumbMax = value("ImageIO", "kCGImageSourceCreateThumbnailFromImageAlways", true), value("ImageIO", "kCGImageSourceThumbnailMaxPixelSize", true)
	thumbTurn = value("ImageIO", "kCGImageSourceCreateThumbnailWithTransform", true)
}

// ---- Objective-C

func sel(s string) objc.SEL {
	if v, ok := selectors.Load(s); ok {
		return v.(objc.SEL)
	}
	v := objc.RegisterName(s)
	selectors.Store(s, v)
	return v
}
func class(n string) objc.ID                        { return objc.ID(objc.GetClass(n)) }
func send(o objc.ID, s string, args ...any) objc.ID { return o.Send(sel(s), args...) }
func ask[T any](o objc.ID, s string, args ...any) T { return objc.Send[T](o, sel(s), args...) }
func alloc(n string) objc.ID                        { return send(class(n), "alloc") }

// ns makes a string that lives until the pool is emptied.
func ns(s string) objc.ID {
	b := append([]byte(s), 0)
	o := send(alloc("NSString"), "initWithUTF8String:", unsafe.Pointer(&b[0]))
	runtime.KeepAlive(b)
	if o == 0 { // a name that is not UTF-8
		return send(class("NSString"), "string")
	}
	return send(o, "autorelease")
}
func goString(o objc.ID) string {
	if o == 0 {
		return ""
	}
	return ask[string](o, "UTF8String")
}
func each(l objc.ID, fn func(objc.ID)) {
	if l == 0 {
		return
	}
	for i, n := 0, ask[int](l, "count"); i < n; i++ {
		fn(send(l, "objectAtIndex:", i))
	}
}

// pooled runs fn on this goroutine and frees what the system made for it.
func pooled(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := send(alloc("NSAutoreleasePool"), "init")
	defer send(p, "drain")
	fn()
}

// onMain runs fn on the thread of the window, soon.
func onMain(fn func()) {
	mainMu.Lock()
	mainFns = append(mainFns, fn)
	first := len(mainFns) == 1
	mainMu.Unlock()
	if first {
		queueAsync(mainQueue, 0, pumpC)
	}
}
func runPump() {
	mainMu.Lock()
	l := mainFns
	mainFns = nil
	mainMu.Unlock()
	for _, f := range l {
		f()
	}
}

// ---- the application

// runMain gives the first thread to the desktop and runs the program beside it.
func runMain(app func()) {
	if errFrameworks != nil {
		os.Stderr.WriteString("verso: " + errFrameworks.Error() + "\n")
		os.Exit(1)
	}
	p := send(alloc("NSAutoreleasePool"), "init")
	d := send(class("NSDictionary"), "dictionaryWithObject:forKey:", ns("NO"), ns("NSTreatUnknownArgumentsAsOpen"))
	send(send(class("NSUserDefaults"), "standardUserDefaults"), "registerDefaults:", d)
	nsApp := send(class("NSApplication"), "sharedApplication")
	send(nsApp, "setActivationPolicy:", 0)
	c, err := objc.RegisterClass("VersoApp", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("applicationShouldTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) uintptr {
			emit(Event{kind: "close"}) // the program decides: something may be unsaved
			return 0
		}},
		{Cmd: sel("application:openFiles:"), Fn: func(_ objc.ID, _ objc.SEL, app, files objc.ID) {
			var l []string
			each(files, func(f objc.ID) { l = append(l, goString(f)) })
			emit(Event{kind: "open", files: l})
			send(app, "replyToOpenOrPrint:", 0)
		}},
		{Cmd: sel("applicationSupportsSecureRestorableState:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool { return true }},
		{Cmd: sel("applicationDidFinishLaunching:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			go func() {
				app()
				os.Exit(0)
			}()
		}},
	})
	if err != nil {
		os.Stderr.WriteString("verso: " + err.Error() + "\n")
		os.Exit(1)
	}
	send(nsApp, "setDelegate:", send(send(objc.ID(c), "alloc"), "init"))
	menuBar(nsApp)
	send(p, "drain")
	send(nsApp, "run")
}

// emit hands an event to the program without ever blocking the desktop.
func emit(ev Event) {
	select {
	case events <- ev:
	default:
	}
}

func menuBar(app objc.ID) {
	bar := send(alloc("NSMenu"), "init")
	sub := func(title string) objc.ID {
		it := send(send(alloc("NSMenuItem"), "init"), "autorelease")
		send(bar, "addItem:", it)
		m := send(send(alloc("NSMenu"), "initWithTitle:", ns(title)), "autorelease")
		send(it, "setSubmenu:", m)
		return m
	}
	add := func(m objc.ID, title, action, key string, mods uint) {
		it := send(m, "addItemWithTitle:action:keyEquivalent:", ns(title), sel(action), ns(key))
		send(it, "setKeyEquivalentModifierMask:", mods)
	}
	const cmd, alt, ctrl = 1 << 20, 1 << 19, 1 << 18
	m := sub("verso")
	add(m, T("Hide verso"), "hide:", "h", cmd)
	add(m, T("Hide the others"), "hideOtherApplications:", "h", cmd|alt)
	add(m, T("Show all"), "unhideAllApplications:", "", cmd)
	send(m, "addItem:", send(class("NSMenuItem"), "separatorItem"))
	add(m, T("Quit verso"), "terminate:", "q", cmd)
	m = sub(T("Window"))
	add(m, T("Minimise"), "performMiniaturize:", "m", cmd)
	add(m, T("Zoom"), "performZoom:", "", cmd)
	add(m, T("Full screen"), "toggleFullScreen:", "f", cmd|ctrl)
	send(app, "setMainMenu:", bar)
	send(app, "setWindowsMenu:", m)
}

func desktopLang() string {
	l := ""
	if errFrameworks == nil {
		pooled(func() { l = goString(send(send(class("NSLocale"), "preferredLanguages"), "firstObject")) })
	}
	if strings.HasPrefix(l, "it") {
		return "it"
	}
	return "en"
}

// ---- pixels

// imageOf copies pixels (BGRX, or RGBA with 8 bits each) into an image of the system.
func imageOf(pix []byte, w, h, stride int, info uint32) uintptr {
	d := cfDataCreate(0, unsafe.Pointer(&pix[0]), stride*h)
	p := cgProvider(d)
	im := cgImage(uintptr(w), uintptr(h), 8, 32, uintptr(stride), rgbSpace, info, p, 0, true, 0)
	cfRelease(p)
	cfRelease(d)
	return im
}

const bgrx, rgba = 2<<12 | 6, 1

// canvasRGBA draws into a Go picture; the origin is at the bottom left.
func canvasRGBA(w, h int, fn func(c uintptr)) *image.RGBA {
	if w < 1 || h < 1 || w > 20000 || h > 20000 {
		return nil
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	c := cgBitmap(unsafe.Pointer(&im.Pix[0]), uintptr(w), uintptr(h), 8, uintptr(im.Stride), rgbSpace, rgba)
	if c == 0 {
		return nil
	}
	fn(c)
	cfRelease(c)
	runtime.KeepAlive(im)
	return im
}

func fileURL(path string) uintptr {
	b := append([]byte(path), 0)
	u := cfURLCreate(0, &b[0], len(path), false)
	runtime.KeepAlive(b)
	return u
}

func withPDF(path string, fn func(doc uintptr)) {
	u := fileURL(path)
	if u == 0 {
		return
	}
	defer cfRelease(u)
	if d := pdfOpen(u); d != 0 {
		fn(d)
		pdfRelease(d)
	}
}
func nativePages(path string) (n int) {
	withPDF(path, func(d uintptr) { n = int(pdfCount(d)) })
	return
}

// nativePage draws a page of a PDF, m pixels on its long side.
func nativePage(path string, page, m int) (out *image.RGBA) {
	withPDF(path, func(d uintptr) {
		p := pdfPage(d, uintptr(page))
		if p == 0 {
			return
		}
		b := pdfBox(p, 1) // the crop box
		if b.S.W < 1 || b.S.H < 1 {
			return
		}
		turn := (int(pdfAngle(p))%360 + 360) % 360
		pw, ph := b.S.W, b.S.H
		if turn%180 == 90 {
			pw, ph = ph, pw
		}
		k := float64(m) / math.Max(pw, ph)
		out = canvasRGBA(max(1, int(pw*k+.5)), max(1, int(ph*k+.5)), func(c uintptr) {
			cgFill(c, 1, 1, 1, 1)
			cgFillRect(c, rectOf(0, 0, pw*k+1, ph*k+1))
			cgScale(c, k, k)
			switch turn { // clockwise
			case 90:
				cgTurn(c, 0, -1, 1, 0, 0, ph)
			case 180:
				cgTurn(c, -1, 0, 0, -1, pw, ph)
			case 270:
				cgTurn(c, 0, 1, -1, 0, pw, 0)
			}
			cgMove(c, -b.O.X, -b.O.Y)
			pdfDraw(c, p)
		})
	})
	return
}

type affine struct {
	_                  structs.HostLayout
	A, B, C, D, TX, TY float64
}

var cgConcat func(uintptr, affine)

func cgTurn(c uintptr, a, b, cc, d, tx, ty float64) {
	fontMu.Lock()
	if cgConcat == nil {
		h, _ := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		purego.RegisterLibFunc(&cgConcat, h, "CGContextConcatCTM")
	}
	fontMu.Unlock()
	cgConcat(c, affine{A: a, B: b, C: cc, D: d, TX: tx, TY: ty})
}

func dict(k, v []uintptr) uintptr {
	d := cfDictCreate(0, unsafe.Pointer(&k[0]), unsafe.Pointer(&v[0]), len(k), dictKeys, dictValues)
	runtime.KeepAlive(k)
	runtime.KeepAlive(v)
	return d
}

// nativeImage reads what the system can: HEIC, AVIF, camera files…
func nativeImage(path string, m int) (out *image.RGBA) {
	u := fileURL(path)
	if u == 0 {
		return nil
	}
	defer cfRelease(u)
	src := ioSource(u, 0)
	if src == 0 {
		return nil
	}
	defer cfRelease(src)
	pooled(func() {
		n := send(class("NSNumber"), "numberWithInt:", int32(m))
		d := dict([]uintptr{thumbAlways, thumbTurn, thumbMax}, []uintptr{cfTrue, cfTrue, uintptr(n)})
		defer cfRelease(d)
		im := ioThumb(src, 0, d)
		if im == 0 {
			return
		}
		defer cfRelease(im)
		w, h := int(cgImageW(im)), int(cgImageH(im))
		out = canvasRGBA(w, h, func(c uintptr) { cgDrawImage(c, rectOf(0, 0, float64(w), float64(h)), im) })
	})
	return
}

// ---- characters the bundled fonts lack, emoji included

func (r *Raster) ask(rune) {}

func (r *Raster) sysGlyph(g *glyph, k glyphKey, w int) bool {
	var im *image.RGBA
	pooled(func() {
		f := ctFont(uintptr(ns("Menlo")), r.px, 0)
		at := dict([]uintptr{ctFontKey, ctFromContext}, []uintptr{f, cfTrue})
		s := cfAttrCreate(0, uintptr(ns(string(k.r))), at)
		l := ctLine(s)
		var up, down, lead float64
		tw := ctWidth(l, &up, &down, &lead)
		z := 1.0
		if tw > float64(w)*1.04 {
			z = float64(w) * 1.04 / tw
		}
		im = canvasRGBA(w, r.ch, func(c uintptr) {
			cgFill(c, 1, 1, 1, 1)
			cgMove(c, (float64(w)-tw*z)/2, float64(r.ch-r.base))
			cgScale(c, z, z)
			cgTextPos(c, 0, 0)
			ctDraw(l, c)
		})
		for _, o := range []uintptr{l, s, at, f} {
			cfRelease(o)
		}
	})
	if im == nil {
		return false
	}
	m := image.NewAlpha(im.Rect)
	for i := 0; i < len(im.Pix); i += 4 {
		p := im.Pix[i : i+4]
		if absInt(int(p[0])-int(p[1])) > 3 || absInt(int(p[1])-int(p[2])) > 3 {
			g.color = im
			return true
		}
		m.Pix[i/4] = p[3]
	}
	g.mask = m
	return true
}
func absInt(n int) int { return max(n, -n) }

// ---- programs

func appDirs() []string {
	return []string{"/Applications", "/System/Applications", "/System/Applications/Utilities", "/Applications/Utilities", filepath.Join(home, "Applications")}
}
