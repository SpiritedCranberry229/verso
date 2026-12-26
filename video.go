package main

import (
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Video plays films inside a tab: the picture is mpv's, the controls are ours.
type Video struct {
	m        *MPV
	list     []string
	i        int
	pos, dur float64
	pause    bool
	ended    bool
	loaded   bool
	mute     bool
	vol      float64
	speed    float64
	tracks   []any
	chaps    []any
	fail     string
	area     Rect
	seen     time.Time // last movement of the mouse, in full screen
	mx, my   int
	clickAt  time.Time
}

func (a *App) playVideo(path string) {
	v := &Video{vol: 100, speed: 1}
	at := -1
	for i, t := range a.tabs { // one player is enough: a new video takes the place of the old one
		if o, ok := t.stage.(*Video); ok {
			v, at = o, i
		}
	}
	v.list, v.i = nil, 0
	if a.cfg.Volume > 0 {
		v.vol = float64(a.cfg.Volume)
	}
	for _, e := range a.pane().items {
		if e.kind == KVideo && !e.arc {
			if e.path == path {
				v.i = len(v.list)
			}
			v.list = append(v.list, e.path)
		}
	}
	if !contains(v.list, path) {
		v.list, v.i = []string{path}, 0
	}
	if at >= 0 {
		if a.music != nil {
			a.music.eng.pause(true)
		}
		v.load(a, 0)
		a.setTab(at)
		return
	}
	args := []string{"--keep-open=yes", "--osc=no", "--osd-level=1", "--stop-screensaver=yes", "--hwdec=" + map[bool]string{true: "no", false: safeDecoder}[a.cfg.NoHWDec], "--volume-max=130",
		"--watch-later-dir=" + filepath.Join(stateDir(), "watch"), "--screenshot-directory=" + a.shotDir(), "--sub-auto=fuzzy", "--audio-display=no",
		fmt.Sprintf("--volume=%.0f", v.vol)}
	if a.cfg.SubLang != "" {
		args = append(args, "--slang="+a.cfg.SubLang)
	}
	if a.cfg.AudioLang != "" {
		args = append(args, "--alang="+a.cfg.AudioLang)
	}
	args = append(args, strings.Fields(a.cfg.MPVArgs)...)
	m, err := a.startVideoMPV(args, []string{"time-pos", "duration", "pause", "eof-reached", "mute", "volume", "speed", "track-list", "chapter-list"}, func(e mpvEvent) { v.event(a, e) })
	if err != nil {
		if errors.Is(err, errNoMPV) {
			a.needMPV(path)
		} else {
			a.warn(T("It does not start: ") + err.Error())
		}
		return
	}
	v.m = m
	if a.music != nil {
		a.music.eng.pause(true)
	}
	v.load(a, 0)
	a.openStage(v)
}

// needMPV says what is missing and waits: another program opened by itself would cover the message.
func (a *App) needMPV(path string) {
	b := []Btn{{T("Close"), nil, false}, {T("Open elsewhere"), func() { a.openSystem(path) }, false}}
	lines := []string{T("They play inside verso through a free program, mpv."), howToGet("mpv")}
	if getMPV != "" {
		lines = []string{lines[0], T("To install it, write this in the terminal:"), "", getMPV}
		if _, err := exec.LookPath("brew"); err != nil {
			lines = append(lines, "", T("It needs Homebrew first: see brew.sh"))
		}
		b = append([]Btn{{T("Copy the command"), func() { a.copyText(getMPV) }, false}}, b...)
	}
	a.push(&Ask{title: T("Music and videos need mpv"), lines: lines, btns: b})
}

func (a *App) shotDir() string {
	for _, d := range xdgDirs() {
		if d.sym == "picture" {
			return d.path
		}
	}
	return home
}

func (v *Video) load(a *App, d int) {
	if v.i+d < 0 || v.i+d >= len(v.list) {
		return
	}
	if v.loaded && !a.cfg.NoResume {
		v.m.do("write-watch-later-config")
	}
	v.i += d
	v.pos, v.dur, v.loaded, v.ended, v.fail = 0, 0, false, false, ""
	v.m.set("resume-playback", !a.cfg.NoResume)
	v.m.do("loadfile", v.list[v.i], "replace")
	v.m.set("pause", false)
	a.remember(v.list[v.i])
}

func (v *Video) event(a *App, e mpvEvent) {
	switch e.Event {
	case "file-loaded":
		v.loaded = true
	case "end-file":
		if e.Reason == "error" {
			v.fail = e.Error
		}
	case "property-change":
		switch e.Name {
		case "time-pos":
			v.pos = num(e.Data)
		case "duration":
			v.dur = num(e.Data)
		case "pause":
			v.pause = yes(e.Data)
		case "mute":
			v.mute = yes(e.Data)
		case "volume":
			v.vol = num(e.Data)
		case "speed":
			v.speed = num(e.Data)
		case "track-list":
			v.tracks, _ = e.Data.([]any)
		case "chapter-list":
			v.chaps, _ = e.Data.([]any)
		case "eof-reached":
			v.ended = yes(e.Data)
			if v.ended && a.cfg.VideoNext && v.i+1 < len(v.list) {
				v.load(a, 1)
			}
		}
	}
}

func (v *Video) title() (string, string) { return filepath.Base(v.list[v.i]), "video" }

func (v *Video) close(a *App) bool {
	v.finish(a)
	return true
}
func (v *Video) finish(a *App) {
	if v.loaded && !v.ended && !a.cfg.NoResume && v.pos > 20 {
		v.m.do("quit-watch-later")
	} else {
		v.m.do("quit")
	}
	a.cfg.Volume = int(v.vol)
	a.win.hideVideo()
}
func (v *Video) kill() { v.m.do("quit-watch-later") }

func clockText(s float64) string {
	n := int(math.Max(0, s))
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func (v *Video) draw(a *App, r Rect) {
	b, t := a.buf, a.th
	const strip = 3
	b.fill(r, hex(0))
	bars := true
	pic := Rect{r.x, r.y, r.w, r.h - strip}
	if a.fullOn {
		if a.mx != v.mx || a.my != v.my {
			v.mx, v.my, v.seen = a.mx, a.my, a.now
		}
		bars = v.pause || v.ended || a.now.Sub(v.seen).Seconds() < 2.5 || a.my >= a.h-strip && a.mx >= 0
		pic = r
		if bars && !v.pause {
			a.again = true
		}
	}
	v.area = pic
	if v.fail != "" {
		b.center(pic, pic.y+pic.h/2, T("mpv cannot play this file: ")+v.fail, t.red, 0, 0)
		a.win.hideVideo()
	} else {
		// menus and sheets must be seen: while one is open the picture steps aside
		clip := pic
		if a.fullOn && bars {
			clip.h -= strip
		}
		a.videoAt = [2]Rect{pic, clip}
		a.videoOn = len(a.modals) == 0 && a.cmd == nil
		if !a.videoOn {
			b.center(pic, pic.y+pic.h/2, "▸", t.dim, 0, 0)
		}
	}
	a.win.hideCursor(a.fullOn && !bars)
	if !bars {
		return
	}
	y := r.y + r.h - strip
	b.fill(Rect{r.x, y, r.w, strip}, t.panel)
	cur, tot := clockText(v.pos), clockText(v.dur)
	if v.dur > 0 {
		tot = "-" + clockText(v.dur-v.pos)
	}
	b.text(r.x+2, y, cur, t.fg, 0, Bold)
	b.right(r.x+r.w-2, y, tot, t.dim, 0, 0)
	var marks []float64
	for _, c := range v.chaps {
		if m, ok := c.(map[string]any); ok && v.dur > 0 {
			marks = append(marks, num(m["time"])/v.dur)
		}
	}
	a.slider(Rect{r.x + strW(cur) + 4, y, r.w - strW(cur) - strW(tot) - 8, 1}, v.pos/math.Max(v.dur, .01), marks, t.accent, func(k float64, done bool) string {
		if done || a.now.Sub(a.grabAt) > 60*time.Millisecond {
			a.grabAt = a.now
			v.m.do("seek", k*v.dur, map[bool]string{true: "absolute+exact", false: "absolute+keyframes"}[done])
			v.pos = k * v.dur
		}
		return clockText(k * v.dur)
	})
	y++
	x := r.x + 1
	btn := func(l, tip string, on bool, fn func()) { x = a.button(x, y, l, tip, on, func(Event) { fn() }) }
	if len(v.list) > 1 {
		btn("@prev", T("Previous")+" (P)", false, func() { v.load(a, -1) })
	}
	btn("−10", T("Back 10 seconds")+" (←)", false, func() { v.m.do("seek", -10, "relative") })
	if v.pause || v.ended {
		btn("@play", T("Play")+" ("+T("Space")+")", true, func() { v.toggle() })
	} else {
		btn("@pause", T("Pause")+" ("+T("Space")+")", true, func() { v.toggle() })
	}
	btn("+10", T("Forward 10 seconds")+" (→)", false, func() { v.m.do("seek", 10, "relative") })
	if len(v.list) > 1 {
		btn("@next", T("Next")+" (N)", false, func() { v.load(a, 1) })
	}
	x++
	na, ns := v.count("audio"), v.count("sub")
	if ns > 0 {
		btn(v.trackLabel("sub"), T("Subtitles")+" (V)", v.track("sub") != nil, func() { v.m.do("cycle", "sub"); v.osd("sub") })
	}
	if na > 1 {
		btn(v.trackLabel("audio"), T("Audio track")+" (A)", false, func() { v.m.do("cycle", "audio"); v.osd("audio") })
	}
	btn(strings.TrimSuffix(fmt.Sprintf("%.2f", v.speed), "0")+"×", T("Speed")+" ([ ])", v.speed != 1, func() {
		n := 1.0
		for _, s := range []float64{.5, .75, 1, 1.25, 1.5, 2} {
			if s > v.speed+.01 {
				n = s
				break
			}
			n = .5
		}
		v.m.set("speed", n)
	})
	btn("@camera", T("Save this frame as a picture")+" (S)", false, func() { v.shot(a) })
	// right: volume and full screen
	x = r.x + r.w - 28
	btn("@full", T("Full screen")+" (F)", a.fullOn, func() { a.full(!a.fullOn); v.seen = a.now })
	g := "@volume"
	if v.mute {
		g = "@mute"
	}
	btn(g, T("Mute")+" (M)", v.mute, func() { v.m.do("cycle", "mute") })
	a.slider(Rect{x + 1, y, 12, 1}, v.vol/130, []float64{100.0 / 130}, t.green, func(k float64, _ bool) string {
		v.vol = math.Round(k * 130)
		v.m.set("volume", v.vol)
		return fmt.Sprintf("%.0f%%", v.vol)
	})
	b.right(r.x+r.w-1, y, fmt.Sprintf("%.0f%%", v.vol), t.dim, 0, 0)
	name, _ := v.title()
	b.text(r.x+2, y+1, fit(name, r.w-4), t.dim, 0, 0)
}

func (v *Video) shot(a *App) {
	v.m.do("screenshot")
	a.say(T("Frame saved in ")+tilde(a.shotDir()), "", nil)
}
func (v *Video) osd(kind string) {
	v.m.do("show-text", map[string]string{"sub": "${sub}: ${current-tracks/sub/lang} ${current-tracks/sub/title}", "audio": "${audio}: ${current-tracks/audio/lang} ${current-tracks/audio/title}"}[kind])
}
func (v *Video) toggle() {
	if v.ended {
		v.m.do("seek", 0, "absolute")
		v.m.set("pause", false)
		return
	}
	v.m.do("cycle", "pause")
}
func (v *Video) count(typ string) (n int) {
	for _, t := range v.tracks {
		if m, _ := t.(map[string]any); str(m["type"]) == typ {
			n++
		}
	}
	return
}
func (v *Video) track(typ string) map[string]any {
	for _, t := range v.tracks {
		if m, _ := t.(map[string]any); str(m["type"]) == typ && yes(m["selected"]) {
			return m
		}
	}
	return nil
}
func (v *Video) trackLabel(typ string) string {
	s := map[string]string{"sub": T("Subtitles"), "audio": T("Audio")}[typ]
	if m := v.track(typ); m == nil {
		return s + ": " + T("off")
	} else if l := str(m["lang"]); l != "" {
		return s + ": " + l
	} else {
		return fmt.Sprintf("%s: %.0f", s, num(m["id"]))
	}
}

func (v *Video) key(a *App, ev Event) {
	v.seen = a.now
	switch ev.key {
	case "space", "k":
		v.toggle()
	case "left":
		v.m.do("seek", -10, "relative")
	case "right":
		v.m.do("seek", 10, "relative")
	case "shift+left":
		v.m.do("seek", -1, "relative+exact")
	case "shift+right":
		v.m.do("seek", 1, "relative+exact")
	case "pgup", "pgdown":
		v.m.do("add", "chapter", map[string]int{"pgup": -1, "pgdown": 1}[ev.key])
	case "home":
		v.m.do("seek", 0, "absolute")
	case "up":
		v.m.do("add", "volume", 5)
	case "down":
		v.m.do("add", "volume", -5)
	case "m":
		v.m.do("cycle", "mute")
	case "v":
		v.m.do("cycle", "sub")
		v.osd("sub")
	case "a":
		v.m.do("cycle", "audio")
		v.osd("audio")
	case "f", "f11", "enter":
		a.full(!a.fullOn)
	case "n":
		v.load(a, 1)
	case "p":
		v.load(a, -1)
	case "s":
		v.shot(a)
	case "[":
		v.m.do("multiply", "speed", 1/1.1)
	case "]":
		v.m.do("multiply", "speed", 1.1)
	case "esc", "q", "ctrl+w":
		if a.fullOn && ev.key == "esc" {
			a.full(false)
		} else {
			a.closeTab(a.tab)
		}
	default:
		if k := ev.text; len(k) == 1 { // the rest of mpv's own shortcuts
			v.m.do("keypress", k)
		}
	}
}

func (v *Video) mouse(a *App, ev Event) bool {
	if !v.area.has(ev.x, ev.y) || a.fullOn && ev.y >= a.h-3 {
		return false
	}
	switch {
	case ev.act != "press":
		return ev.act == "move"
	case ev.btn == "up":
		v.m.do("add", "volume", 5)
	case ev.btn == "down":
		v.m.do("add", "volume", -5)
	case ev.btn == "left":
		if a.now.Sub(v.clickAt) < 350*time.Millisecond {
			a.full(!a.fullOn)
			v.clickAt = time.Time{}
		} else {
			v.clickAt = a.now
		}
		v.toggle()
	}
	return true
}
