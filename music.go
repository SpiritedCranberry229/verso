package main

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strings"
	"time"
)

// Song is what is known about a file of the list.
type Song struct {
	path                 string
	title, artist, album string
	dur                  float64
	cover                *image.RGBA
	wave                 []float64
	asked, drawn         bool
}

// Music is the player at the bottom of the window.
type Music struct {
	eng   Engine
	list  []*Song
	i     int
	st    AudioState
	stAt  time.Time
	tap   *Tap
	bars  []float64
	peaks []float64
	fall  [][]float64 // recent spectra, for the waterfall
	born  time.Time
	gain  float64
	small bool
	gone  bool
}

var visNames = []string{"bars", "mirror", "wave", "waterfall", "off"}
var visTitles = []string{"Bars", "Mirror", "Wave", "Waterfall", "None"}
var eqFreq = []int{31, 63, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}
var eqPresets = []struct {
	name string
	v    []float64
}{{"Flat", make([]float64, 10)}, {"Bass", []float64{7, 6, 5, 3, 1, 0, 0, 0, 0, 0}}, {"Rock", []float64{5, 4, 3, 1, -1, -1, 1, 3, 4, 5}},
	{"Pop", []float64{-1, 0, 2, 4, 5, 4, 2, 0, -1, -1}}, {"Classical", []float64{4, 3, 2, 2, -1, -1, 0, 2, 3, 4}}, {"Voice", []float64{-4, -3, -1, 2, 4, 5, 4, 3, 1, -1}}, {"Treble", []float64{0, 0, 0, 0, 0, 1, 3, 5, 6, 7}}}

func (a *App) playMusic(path string) {
	var l []string
	at := 0
	for _, e := range a.pane().items {
		if e.kind == KAudio && !e.arc && e.trash == nil {
			if e.path == path {
				at = len(l)
			}
			l = append(l, e.path)
		}
	}
	if !contains(l, path) {
		l, at = []string{path}, 0
	}
	a.playList(l, at)
}

func (a *App) playList(l []string, at int) {
	if len(l) == 0 {
		return
	}
	for _, t := range a.tabs {
		if v, ok := t.stage.(*Video); ok {
			v.m.set("pause", true)
		}
	}
	m := a.music
	if m == nil {
		m = &Music{tap: newTap(), born: a.now}
		if !a.startEngine(m, a.cfg.AudioEngine != "mpv") {
			a.warn(T("Install audacious or mpv to play music inside verso"))
			a.openSystem(l[at])
			return
		}
		a.music = m
	}
	m.list = nil
	for _, p := range l {
		m.list = append(m.list, &Song{path: p, title: strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))})
	}
	m.i, m.st = at, AudioState{i: at, playing: true}
	m.stAt = a.now
	m.eng.play(l, at)
	a.remember(l[at])
}

func (a *App) startEngine(m *Music, aud bool) bool {
	on := func(s AudioState) {
		if a.music != m {
			return
		}
		m.st, m.stAt = s, a.now
		if s.i >= 0 && s.i < len(m.list) {
			m.i = s.i
		}
	}
	var err error
	if aud {
		var e *audacious
		e, err = startAudacious(func(s AudioState) { a.post(func() { on(s) }) }, func() {
			a.post(func() { // Audacious cannot play here: go on with mpv
				if a.music == m && !m.gone && a.startEngine(m, false) {
					var l []string
					for _, s := range m.list {
						l = append(l, s.path)
					}
					m.eng.play(l, m.i)
				}
			})
		})
		if err == nil {
			m.eng = e
		}
	}
	if !aud || err != nil {
		var e *mpvAudio
		if e, err = a.startMPVAudio(on); err == nil {
			m.eng = e
		}
	}
	if err != nil {
		return false
	}
	if a.cfg.Volume == 0 {
		a.cfg.Volume = 80
	}
	m.eng.volume(min(100, a.cfg.Volume))
	m.eng.order(a.cfg.Shuffle, a.cfg.Repeat)
	if a.cfg.EQ && len(a.cfg.EQBands) == 10 {
		m.eng.eq(true, a.cfg.EQPre, a.cfg.EQBands)
	}
	return true
}

func (a *App) stopMusic() {
	if m := a.music; m != nil {
		m.gone = true
		m.tap.close()
		m.eng.quit()
		a.music = nil
	}
}

func (m *Music) song() *Song { return m.list[max(0, min(m.i, len(m.list)-1))] }

// pos is the position now, guessed between two reports of the engine.
func (m *Music) pos(a *App) float64 {
	p := m.st.pos
	if m.st.playing && p > 0 {
		p += math.Min(1, a.now.Sub(m.stAt).Seconds())
	}
	return p
}

// know reads titles, cover and outline of a song in the background.
func (a *App) know(s *Song, full bool) {
	if full && !s.drawn {
		s.drawn = true
		path, dur := s.path, s.dur
		go func() {
			if dur == 0 {
				fmt.Sscan(string(run(4*time.Second, "ffprobe", "-v", "error", "-protocol_whitelist", "file,crypto", "-show_entries", "format=duration", "-of", "csv=p=0", "file:"+path)), &dur)
			}
			w := waveform(path, dur, 600)
			a.post(func() { s.wave = w })
		}()
	}
	if s.asked {
		return
	}
	s.asked = true
	go func() {
		a.pvSem <- true
		out := run(4*time.Second, "ffprobe", "-v", "error", "-protocol_whitelist", "file,crypto", "-show_entries", "format=duration:format_tags=title,artist,album:stream_tags=title,artist,album", "-of", "default=nw=1", "file:"+s.path)
		im := grab(s.path, "0", 512)
		<-a.pvSem
		n := *s
		for _, l := range strings.Split(string(out), "\n") {
			k, v, _ := strings.Cut(l, "=")
			if v == "" || v == "N/A" {
				continue
			}
			switch strings.ToLower(k) {
			case "duration":
				fmt.Sscan(v, &n.dur)
			case "tag:title":
				n.title = v
			case "tag:artist":
				n.artist = v
			case "tag:album":
				n.album = v
			}
		}
		a.post(func() { s.title, s.artist, s.album, s.dur, s.cover = n.title, n.artist, n.album, n.dur, im })
	}()
}

// panelH: rows taken by the player.
func (a *App) panelH() int {
	if a.music == nil || a.fullOn {
		return 0
	}
	if a.music.small || a.h < 26 {
		return 3
	}
	return 9
}

func (a *App) drawMusic(r Rect) {
	m := a.music
	b, t := a.buf, a.th
	s := m.song()
	a.know(s, true)
	if m.i+1 < len(m.list) {
		a.know(m.list[m.i+1], true)
	}
	b.fill(r, t.panel)
	a.hot(r, "", func(Event) {})
	small := r.h < 6
	y := r.y
	if !small {
		vr := Rect{r.x, y, r.w, 5}
		b.fill(vr, mix(t.panel, hex(0), .25))
		if t.light {
			b.fill(vr, mix(t.panel, t.bg, .5))
		}
		a.visual(m, vr)
		a.hot(vr, "", func(Event) { a.cfg.Vis = (a.cfg.Vis + 1) % len(visNames) })
		y += 5
	}
	// timeline
	pos, dur := m.pos(a), m.st.dur
	if dur <= 0 {
		dur = s.dur
	}
	cur, tot := clockText(pos), clockText(dur)
	b.text(r.x+2, y, cur, t.fg, 0, Bold)
	b.right(r.x+r.w-2, y, tot, t.dim, 0, 0)
	tl := Rect{r.x + strW(cur) + 4, y, r.w - strW(cur) - strW(tot) - 8, 1}
	seek := func(k float64, done bool) string {
		if dur > 0 {
			m.st.pos, m.stAt = k*dur, a.now
			if done {
				m.eng.seek(k * dur)
			}
		}
		return clockText(k * dur)
	}
	k := pos / math.Max(dur, .01)
	if s.wave != nil && !a.cfg.NoWave {
		a.waveline(tl, k, s.wave)
		a.slideHot(tl, seek)
	} else {
		a.slider(tl, k, nil, t.accent, seek)
	}
	y++
	// cover, title
	x := r.x + 2
	if !small && s.cover != nil {
		a.lay(x, y, a.imgPix("cover:"+s.path, s.cover, 6, 3))
		x += 8
	} else if !small {
		a.lay(x, y, a.icon(&Entry{kind: KAudio, name: "x"}, Look{}, 6, 3, 0))
		x += 8
	}
	mid := r.x + r.w/2
	// what does not fit goes: first shuffle, stop and repeat, then the volume slider
	all, slide := r.w >= 92, r.w >= 68
	right := r.x + r.w - 40
	if !slide {
		right += 15
	}
	start := min(mid-16, right-27)
	if !all {
		start = min(mid-6, right-14)
	}
	nw := max(0, start-2-x)
	b.text(x, y, fit(s.title, nw), t.fg, 0, Bold)
	sub := s.artist
	if s.album != "" {
		if sub != "" {
			sub += ", "
		}
		sub += s.album
	}
	if small && sub != "" {
		b.text(x, y+1, fit(sub, nw), t.dim, 0, 0)
	} else if !small {
		b.text(x, y+1, fit(sub, nw), t.dim, 0, 0)
		n := fmt.Sprintf(T("%d of %d"), m.i+1, len(m.list))
		b.text(x, y+2, fit(n, nw), t.dim, 0, 0)
	}
	// controls, in the middle
	cy := y
	if !small {
		cy = y + 1
	}
	cx := start
	btn := func(l, tip string, on bool, fn func()) { cx = a.button(cx, cy, l, tip, on, func(Event) { fn() }) }
	if all {
		btn("@shuffle", T("Shuffle"), a.cfg.Shuffle, func() { a.cfg.Shuffle = !a.cfg.Shuffle; m.eng.order(a.cfg.Shuffle, a.cfg.Repeat) })
		cx++
	}
	btn("@prev", T("Previous"), false, func() {
		if m.pos(a) > 4 {
			m.eng.seek(0)
		} else {
			m.eng.prev()
		}
	})
	if m.st.playing {
		btn("@pause", T("Pause"), true, func() { a.musicToggle() })
	} else {
		btn("@play", T("Play"), true, func() { a.musicToggle() })
	}
	btn("@next", T("Next"), false, func() { m.eng.next() })
	if all {
		btn("@stop", T("Stop"), false, func() { m.eng.pause(true); m.eng.seek(0) })
		cx++
		btn([]string{"@repeat", "@repeat", "@repeat1"}[a.cfg.Repeat], T("Repeat: ")+T([]string{"off", "all", "one"}[a.cfg.Repeat]), a.cfg.Repeat != repOff, func() {
			a.cfg.Repeat = (a.cfg.Repeat + 1) % 3
			m.eng.order(a.cfg.Shuffle, a.cfg.Repeat)
		})
	}
	// volume and the rest, on the right
	cx = right
	btn("@list", T("Playlist"), false, func() { a.musicList() })
	btn("@eq", T("Equalizer"), a.cfg.EQ, func() { a.push(&EQ{}) })
	if !small {
		btn("@bars", T("Visualizer: ")+T(visTitles[a.cfg.Vis%len(visTitles)]), false, func() { a.cfg.Vis = (a.cfg.Vis + 1) % len(visNames) })
	}
	if slide {
		cx++
		a.sign(cx, cy, "volume", t.dim)
		vol := min(100, a.cfg.Volume)
		a.slider(Rect{cx + 3, cy, 10, 1}, float64(vol)/100, nil, t.green, func(k float64, _ bool) string {
			a.setVolume(int(k*100 + .5))
			return fmt.Sprintf("%d%%", a.cfg.Volume)
		})
		b.text(cx+14, cy, fmt.Sprintf("%d%%", vol), t.dim, 0, 0)
		a.hots = append(a.hots, Hot{r: Rect{cx, cy, 18, 1}, wheel: func(d int) { a.setVolume(a.cfg.Volume - d*5) }})
	}
	cx = r.x + r.w - 7
	if a.h >= 26 {
		btn(map[bool]string{true: "▴", false: "▾"}[small], map[bool]string{true: T("Enlarge the player"), false: T("Shrink the player")}[small], false, func() { m.small = !m.small })
	}
	btn("×", T("Close the player"), false, func() { a.stopMusic() })
	if !small {
		b.right(r.x+r.w-2, y+2, T("Sound by ")+m.eng.name(), t.dim, 0, 0)
	}
}

func (a *App) setVolume(v int) {
	a.cfg.Volume = max(1, min(100, v))
	if a.music != nil {
		a.music.eng.volume(a.cfg.Volume)
	}
}
func (a *App) musicToggle() {
	m := a.music
	if m.st.playing {
		m.st.pos = m.pos(a)
	}
	m.st.playing = !m.st.playing
	m.stAt = a.now
	m.eng.pause(!m.st.playing)
}

func (a *App) musicList() {
	m := a.music
	mn := &Menu{x: -1, title: T("Playlist")}
	for i, s := range m.list {
		if i < 60 {
			a.know(s, false)
		}
		l := s.title
		if s.artist != "" {
			l = s.artist + ": " + s.title
		}
		k := ""
		if s.dur > 0 {
			k = clockText(s.dur)
		}
		mn.items = append(mn.items, Item{label: fit(l, 60), key: k, mark: i == m.i, fn: func() { m.eng.jump(i) }})
	}
	mn.sel = m.i
	a.push(mn)
}

// waveline: the timeline drawn as the outline of the song.
func (a *App) waveline(r Rect, k float64, w []float64) {
	if r.w < 4 {
		return
	}
	cw, ch := a.cell()
	t := a.th
	p := newPic(r.w*cw, ch)
	step := 3
	for x := 0; x < p.w; x += step {
		v := w[min(len(w)-1, x*len(w)/p.w)]
		h := max(2, int(v*float64(ch-2)))
		c := t.line
		if float64(x) < k*float64(p.w) {
			c = t.accent
		}
		p.rect(x, (ch-h)/2, step-1, h, c)
	}
	p.rect(int(k*float64(p.w))-1, 0, 2, ch, t.fg)
	a.lay(r.x, r.y, p)
}

// visual draws the sound across the whole width.
func (a *App) visual(m *Music, r Rect) {
	style := visNames[a.cfg.Vis%len(visNames)]
	if style == "off" {
		return
	}
	cw, ch := a.cell()
	t := a.th
	p := newPic(r.w*cw, r.h*ch)
	defer func() { a.lay(r.x, r.y, p) }()
	s := make([]float64, 2048)
	ok := m.st.playing && m.tap.at(m.song().path, m.pos(a), s)
	if m.st.playing {
		a.slow = true
	}
	unit := max(2, ch/6) // the size of a dot: pixel art here too
	if style == "wave" {
		mid := p.h / 2
		last := mid
		for _, v := range s { // quiet music fills the height too
			m.gain = math.Max(m.gain*.99998, math.Abs(v))
		}
		k := .46 / math.Max(.08, m.gain)
		for x := 0; x < p.w; x += unit {
			v := 0.0
			if ok {
				v = s[x*(len(s)-1)/p.w]
			}
			y := mid - int(v*float64(p.h)*k/float64(unit))*unit
			y = max(0, min(p.h-unit, y))
			lo, hi := min(y, last), max(y, last)
			p.rect(x, lo, unit, max(unit, hi-lo), mix(t.accent, t.violet, clamp01(math.Abs(v)*k*2)))
			last = y
		}
		return
	}
	bw := unit * 3
	n := p.w / (bw + unit)
	if style == "waterfall" {
		n = 96
	}
	if len(m.bars) != n {
		m.bars, m.peaks, m.fall = make([]float64, n), make([]float64, n), nil
	}
	var now []float64
	if ok {
		now = bands(s, n)
	} else {
		now = make([]float64, n)
	}
	for i, v := range now {
		if v > m.bars[i] {
			m.bars[i] += (v - m.bars[i]) * .6
		} else if m.st.playing || m.bars[i] > .001 {
			m.bars[i] = math.Max(v, m.bars[i]-a.dt*1.6)
			if !m.st.playing {
				a.again = a.again || m.bars[i] > .01
			}
		}
		m.peaks[i] = math.Max(m.bars[i], m.peaks[i]-a.dt*.45)
	}
	heat := func(v float64) Color {
		if v < .5 {
			return mix(t.accent, t.violet, v*2)
		}
		return mix(t.violet, t.orange, v*2-1)
	}
	if style == "waterfall" {
		if m.st.playing {
			m.fall = append(m.fall, append([]float64(nil), m.bars...))
			if len(m.fall) > p.w/unit {
				m.fall = m.fall[1:]
			}
		}
		rows := p.h / unit
		for c, sp := range m.fall {
			x := p.w - (len(m.fall)-c)*unit
			for y := 0; y < rows; y++ {
				if v := sp[(rows-1-y)*n/rows]; v > .12 {
					p.rect(x, y*unit, unit, unit, mix(t.panel, heat(v), clamp01(v*1.5)))
				}
			}
		}
		return
	}
	x0 := (p.w - n*(bw+unit) + unit) / 2
	seg := unit + max(1, unit/2)
	rows := p.h / seg
	base := p.h
	if style == "mirror" {
		rows, base = p.h*2/3/seg, p.h*2/3
	}
	for i := range m.bars {
		x := x0 + i*(bw+unit)
		k := int(m.bars[i]*float64(rows) + .5)
		for y := 0; y < max(1, k); y++ {
			c := heat(float64(y) / float64(rows))
			p.rect(x, base-(y+1)*seg, bw, unit, c)
			if style == "mirror" && y < rows/2 {
				p.rect(x, base+y*seg+max(1, unit/2), bw, unit, mix(c, t.panel, .55+.4*float64(y)/float64(max(1, rows/2))))
			}
		}
		if q := int(m.peaks[i]*float64(rows) + .5); q > k {
			p.rect(x, base-(q+1)*seg, bw, unit, t.fg)
		}
	}
}

// EQ is the equalizer sheet.
type EQ struct {
	start time.Time
	sel   int
}

func (m *EQ) bands(a *App) []float64 {
	if len(a.cfg.EQBands) != 10 {
		a.cfg.EQBands = make([]float64, 10)
	}
	return a.cfg.EQBands
}
func (m *EQ) apply(a *App) {
	if a.music != nil {
		a.music.eng.eq(a.cfg.EQ, a.cfg.EQPre, append([]float64(nil), m.bands(a)...))
	}
}
func (m *EQ) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	r, ok := a.sheet(m.start, 74, 19, T("Equalizer"))
	if !ok {
		return
	}
	b, t := a.buf, a.th
	a.toggle(r.x+r.w-9, r.y+1, a.cfg.EQ, func() { a.cfg.EQ = !a.cfg.EQ; m.apply(a) })
	bs := m.bands(a)
	row := func(i, y int, l string, v *float64) {
		fg := t.dim
		if m.sel == i {
			fg = t.accent
		}
		b.right(r.x+13, y, l, fg, 0, 0)
		a.slider(Rect{r.x + 15, y, r.w - 26, 1}, (*v+12)/24, []float64{.5}, t.accent, func(k float64, _ bool) string {
			*v = math.Round((k*24-12)*2) / 2
			a.cfg.EQ, m.sel = true, i
			m.apply(a)
			return fmt.Sprintf("%+.1f dB", *v)
		})
		b.right(r.x+r.w-3, y, fmt.Sprintf("%+.1f", *v), t.fg, 0, 0)
	}
	row(0, r.y+3, T("Volume"), &a.cfg.EQPre)
	for i := range bs {
		l := fmt.Sprintf("%d Hz", eqFreq[i])
		if eqFreq[i] >= 1000 {
			l = fmt.Sprintf("%d kHz", eqFreq[i]/1000)
		}
		row(i+1, r.y+4+i, l, &bs[i])
	}
	x := r.x + 3
	for _, p := range eqPresets {
		x = a.button(x, r.y+15, T(p.name), "", false, func(Event) {
			copy(m.bands(a), p.v)
			a.cfg.EQ, a.cfg.EQPre = true, 0
			for _, v := range p.v {
				a.cfg.EQPre = math.Min(a.cfg.EQPre, -v/2)
			}
			m.apply(a)
		})
	}
	a.button(r.x+3, r.y+17, T("Close"), "Esc", true, func(Event) { a.drop(m) })
}
func (m *EQ) key(a *App, ev Event) {
	switch ev.key {
	case "esc", "enter", "q":
		a.drop(m)
	case "up", "k":
		m.sel = max(0, m.sel-1)
	case "down", "j":
		m.sel = min(10, m.sel+1)
	case "space":
		a.cfg.EQ = !a.cfg.EQ
		m.apply(a)
	case "left", "right", "h", "l":
		d := map[string]float64{"left": -.5, "h": -.5, "right": .5, "l": .5}[ev.key]
		v := &a.cfg.EQPre
		if m.sel > 0 {
			v = &m.bands(a)[m.sel-1]
		}
		*v = math.Max(-12, math.Min(12, *v+d))
		a.cfg.EQ = true
		m.apply(a)
	}
}
