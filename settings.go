package main

import (
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Opt is one line of the settings.
type Opt struct {
	label, help string
	adv, head   bool
	h           int
	draw        func(r Rect, on bool) // r: the space for the control
	key         func(ev Event)        // left, right, enter, space
	wide        bool                  // the control takes the whole width
}

type Settings struct {
	start  time.Time
	cat    int
	sel    int
	scroll float64
	to     int
	max    int
	follow bool
	regia  bool // the desktop settings of Regia are installed
}

var setCats = []struct{ name, sym string }{{"General", "home"}, {"Colours", "brush"}, {"Icons", "star"}, {"Files", "document"}, {"Opening files", "puzzle"},
	{"Music and video", "music"}, {"Text editor", "pencil"}, {"System", "gear"}}

func (m *Settings) close(a *App) { a.drop(m); a.save() }

// ---- the kinds of control

func optBool(a *App, label, help string, v *bool, neg bool, fn func()) Opt {
	set := func() {
		*v = !*v
		if fn != nil {
			fn()
		}
	}
	return Opt{label: label, help: help, key: func(Event) { set() }, draw: func(r Rect, _ bool) {
		on := *v != neg
		a.toggle(r.x, r.y, on, set)
		a.buf.text(r.x+6, r.y, map[bool]string{true: T("on"), false: T("off")}[on], a.th.dim, 0, 0)
	}}
}

func optPick(a *App, label, help string, names []string, cur int, set func(int)) Opt {
	step := func(d int) { set((cur + d + len(names)) % len(names)) }
	return Opt{label: label, help: help, key: func(ev Event) {
		if ev.key == "left" {
			step(-1)
		} else {
			step(1)
		}
	}, draw: func(r Rect, _ bool) {
		w := 0
		for _, n := range names {
			w += strW(n) + 2
		}
		if w > r.w { // too many: a list
			s := T("Choose…")
			if cur >= 0 && cur < len(names) {
				s = names[cur]
			}
			optMenu(a, r, s, names, cur, set)
			return
		}
		b, t := a.buf, a.th
		b.fill(Rect{r.x, r.y, w, 1}, t.hover)
		x := r.x
		for i, n := range names {
			x = a.button(x, r.y, n, "", i == cur, func(Event) { set(i) })
		}
	}}
}
func optMenu(a *App, r Rect, s string, names []string, cur int, set func(int)) {
	a.buf.fill(Rect{r.x, r.y, min(r.w, max(24, strW(s)+5)), 1}, a.th.hover)
	w := min(r.w, max(24, strW(s)+5))
	a.buf.text(r.x+1, r.y, fit(s, w-4), a.th.fg, 0, 0)
	a.buf.set(r.x+w-2, r.y, '▾', a.th.accent, 0)
	a.hot(Rect{r.x, r.y, w, 1}, "", func(ev Event) {
		mn := &Menu{x: r.x, y: r.y + 1, sel: max(0, cur)}
		for i, n := range names {
			mn.items = append(mn.items, Item{label: n, mark: i == cur, fn: func() { set(i) }})
		}
		a.push(mn)
	})
}

func optSlide(a *App, label, help string, lo, hi, step, v float64, show func(float64) string, set func(v float64, done bool)) Opt {
	put := func(x float64, done bool) { set(math.Max(lo, math.Min(hi, math.Round(x/step)*step)), done) }
	return Opt{label: label, help: help, key: func(ev Event) {
		if ev.key == "left" {
			put(v-step, true)
		} else {
			put(v+step, true)
		}
	}, draw: func(r Rect, _ bool) {
		w := min(34, r.w-12)
		a.slider(Rect{r.x, r.y, w, 1}, (v-lo)/(hi-lo), nil, a.th.accent, func(k float64, done bool) string {
			x := lo + k*(hi-lo)
			put(x, done)
			return show(math.Round(x/step) * step)
		})
		a.buf.text(r.x+w+2, r.y, show(v), a.th.fg, 0, 0)
	}}
}

var swatches = []Color{cRed, cOrange, cYellow, cGreen, cTeal, cBlue, cViolet, cPink, cSteel}

func hexText(c Color) string { return fmt.Sprintf("#%06x", uint32(c)&0xffffff) }

// colorRow: automatic, the ready-made ones, any other.
func (a *App) colorRow(x, y int, cur string, auto Color, set func(string)) int {
	x = a.swatch(x, y, auto, cur == "", T("Automatic"), func() { set("") })
	a.buf.set(x-2, y, 'A', onColor(auto), 0)
	seen := cur == ""
	for _, c := range swatches {
		h := hexText(c)
		seen = seen || h == cur
		x = a.swatch(x, y, c, h == cur, h, func() { set(h) })
	}
	if !seen {
		x = a.swatch(x, y, parseHex(cur), true, cur, func() {})
	}
	return a.button(x+1, y, T("Other…"), T("Type a colour, for example #ff8800"), false, func(Event) {
		s := cur
		if s == "" {
			s = hexText(auto)
		}
		f := newField("hex", s)
		f.all, f.keep = true, len(f.s)
		a.push(&Prompt{title: T("Colour"), f: f, btn: T("Use it"), hint: func(s string) string {
			if parseHex(s) == 0 {
				return T("Six digits after #, for example #ff8800")
			}
			return ""
		}, ok: func(s string) { set(hexText(parseHex(s))) }})
	})
}
func optColor(a *App, label, help, cur string, auto Color, set func(string)) Opt {
	return Opt{label: label, help: help, draw: func(r Rect, _ bool) { a.colorRow(r.x, r.y, cur, auto, set) }, key: func(ev Event) {
		l := []string{""}
		at := 0
		for i, c := range swatches {
			l = append(l, hexText(c))
			if hexText(c) == cur {
				at = i + 1
			}
		}
		d := 1
		if ev.key == "left" {
			d = len(l) - 1
		}
		set(l[(at+d)%len(l)])
	}}
}

func optDo(a *App, label, help, btn string, fn func()) Opt {
	return Opt{label: label, help: help, key: func(ev Event) {
		if ev.key != "left" && ev.key != "right" {
			fn()
		}
	}, draw: func(r Rect, _ bool) {
		a.buf.fill(Rect{r.x, r.y, min(r.w, strW(btn)+2), 1}, a.th.hover)
		a.button(r.x, r.y, fit(btn, r.w-2), "", false, func(Event) { fn() })
	}}
}
func optText(a *App, label, help, v, empty string, set func(string)) Opt {
	s := v
	if s == "" {
		s = empty
	}
	return optDo(a, label, help, s, func() {
		f := newField("opt", v)
		f.all, f.keep = v != "", len(f.s)
		a.push(&Prompt{title: label, f: f, btn: T("Apply"), hint: func(string) string { return "" }, ok: func(s string) { set(strings.TrimSpace(s)) }})
	})
}

// ---- the content

func (m *Settings) opts(a *App) (l []Opt) {
	c := &a.cfg
	add := func(o Opt) { l = append(l, o) }
	adv := func(o Opt) { o.adv = true; l = append(l, o) }
	head := func(s string) { l = append(l, Opt{label: s, head: true, h: 2}) }
	redraw := func() { a.pix = map[string]*Pic{} }
	refilter := func() { a.eachPane(a.refilter) }
	tr := func(s ...string) (o []string) {
		for _, x := range s {
			o = append(o, T(x))
		}
		return
	}
	idx := func(l []string, s string) int {
		for i, x := range l {
			if x == s {
				return i
			}
		}
		return 0
	}
	switch m.cat {
	case 0:
		langs := []string{"", "en", "it"}
		add(optPick(a, T("Language"), T("The whole application changes at once"), []string{T("System"), "English", "Italiano"}, idx(langs, c.Lang), func(i int) { a.setLanguage(langs[i]) }))
		add(optPick(a, T("Mode"), T("Basic is simple, advanced adds details, git and shortcuts"), tr("Basic", "Advanced"), b2i(c.Advanced), func(i int) { a.setMode(i == 1) }))
		at := 0
		if c.StartAt == "home" {
			at = 1
		} else if c.StartAt != "" {
			at = 2
		}
		add(optPick(a, T("When it starts"), T("What to show at the beginning"), []string{T("The last tabs"), T("Home"), T("This folder")}, at, func(i int) {
			c.StartAt = []string{"", "home", a.tabLoc()}[i]
		}))
		if at == 2 {
			add(optText(a, T("First folder"), T("The folder shown at the start"), c.StartAt, "", func(s string) { c.StartAt = s }))
		}
		add(optBool(a, T("Open with one click"), T("Instead of a double click"), &c.OneClick, false, nil))
		add(optBool(a, T("Sidebar"), T("Places, bookmarks, drives and tags (F9)"), &c.NoSide, true, nil))
		add(optBool(a, T("Drive lights"), T("Next to each drive: green when it reads, red when it writes"), &c.NoLights, true, func() { a.lightsOff.Store(c.NoLights) }))
		adv(optBool(a, T("Details panel"), T("On the right, in advanced mode (F11)"), &c.Info, false, nil))
		adv(optDo(a, T("Recent files"), T("Empties the list; the files stay where they are"), T("Forget them"), func() {
			c.Recent = nil
			a.eachPane(func(p *Pane) {
				if p.loc == lRecent {
					a.goTo(p, lRecent, "morph")
				}
			})
			a.say(T("Recent files forgotten"), "", nil)
		}))
		adv(optDo(a, T("Visited folders and commands"), T("What verso suggests while you type"), T("Forget them"), func() {
			c.Visits, c.CmdHist = map[string]Visit{}, nil
			a.say(T("History forgotten"), "", nil)
		}))
	case 1:
		pick := func(label string, list []*Theme) {
			l = append(l, Opt{label: label, h: (len(list)+2)/3*3 + 1, wide: true, draw: func(r Rect, on bool) { m.themes(a, r, list) }, key: func(ev Event) {
				d, at := 1, -1
				if ev.key == "left" {
					d = len(list) - 1
				}
				for i, t := range list {
					if t.id == c.Theme {
						at = i
					}
				}
				if at < 0 { // it was in the other group: start from the first
					d, at = 0, 0
				}
				c.Theme = list[(at+d)%len(list)].id
				a.applyTheme()
			}})
		}
		pick(T("Theme"), themes)
		add(optColor(a, T("Accent colour"), T("Selection, buttons, bars"), c.Accent, themeBy(c.Theme).accent, func(s string) { c.Accent = s; a.applyTheme() }))
		add(optSlide(a, T("Text size"), T("Everything grows with it (Ctrl+wheel changes only the icons)"), -6, 16, 1, float64(c.Text), func(v float64) string { return fmt.Sprintf("%.0f%%", 100*textZoom(int(v))) }, func(v float64, done bool) {
			if done { // the sheet must not move under the pointer
				c.Text = int(v)
				a.textSize(0)
				redraw()
			} else {
				a.grabAt = a.now
			}
		}))
		add(optPick(a, T("Animations"), T("How fast sheets and folders move"), []string{cmdWord(animNames[0]), cmdWord(animNames[1]), cmdWord(animNames[2]), cmdWord(animNames[3])}, c.Anim, func(i int) { c.Anim = i }))
		add(optBool(a, T("Sidebar icons in one colour"), T("With the accent colour instead of their own"), &c.SideMono, false, nil))
		more := extras
		if t := systemTheme(); t != nil {
			more = append([]*Theme{t}, extras...)
		}
		pick(T("Extras"), more)
		if strings.HasPrefix(c.Theme, "cathode-") && m.regia {
			add(optDo(a, T("The rest of the desktop"), T("Windows, Dock, icons and the others, through Regia"), T("Use this theme everywhere"), a.themeEverywhere))
		}
	case 2:
		l = append(l, Opt{label: "", h: 6, wide: true, draw: func(r Rect, on bool) { m.sample(a, r) }})
		add(optSlide(a, T("Pixels"), T("Dots per side: fewer is chunkier, more is finer"), float64(minDots), float64(maxDots), 4, float64(a.dots()), func(v float64) string { return fmt.Sprintf("%.0f × %.0f", v, v) }, func(v float64, _ bool) { c.Dots = int(v) }))
		add(optPick(a, T("Icon size"), T("Also with + and −, or Ctrl and the wheel"), tr("Small", "Medium", "Large", "Huge"), c.Zoom, func(i int) { a.zoom(i - c.Zoom) }))
		add(optPick(a, T("Icon colours"), T("Which palette the kinds of file use"), tr("Theme", "Vivid", "Pastel", "One colour"), idx(palettes, c.Palette), func(i int) { c.Palette = palettes[i]; redraw() }))
		add(optColor(a, T("Folder colour"), T("For every folder without one of its own"), c.FolderColor, a.th.fold, func(s string) { c.FolderColor = s; redraw() }))
		add(optBool(a, T("Drawings on folders"), T("Music, Pictures, Code and so on, from their name"), &c.NoEmblems, true, redraw))
		add(optDo(a, T("One file or folder"), T("Choose the icon and the colour of the selected items"), T("Change the icon…"), func() {
			if l := a.pane().targets(); len(l) > 0 && !l[0].arc && l[0].trash == nil {
				a.push(newIconBox(l))
			} else {
				a.say(T("First select a file or a folder"), "", nil)
			}
		}))
		add(optBool(a, T("Previews"), T("Pictures, videos, PDF and album covers instead of icons"), &c.NoThumbs, true, nil))
		if !c.NoThumbs {
			adv(optSlide(a, T("Preview files up to"), T("Larger ones keep their icon"), 10, 2000, 10, float64(a.thumbMax()), func(v float64) string { return fmt.Sprintf("%.0f MB", v) }, func(v float64, _ bool) { c.ThumbMax = int(v) }))
		}
	case 3:
		var vn []string
		for _, n := range viewNames {
			vn = append(vn, cmdWord(n))
		}
		add(optPick(a, T("View in basic mode"), "", vn[:5], int(c.BaseView), func(i int) {
			if c.BaseView = View(i); !c.Advanced {
				a.eachPane(func(p *Pane) { a.setView(p, View(i)) })
			}
		}))
		add(optPick(a, T("View in advanced mode"), "", vn, int(c.AdvView), func(i int) {
			if c.AdvView = View(i); c.Advanced {
				a.eachPane(func(p *Pane) { a.setView(p, View(i)) })
			}
		}))
		by := []string{"name", "size", "date", "type"}
		add(optPick(a, T("Sort by"), "", []string{sortName("name"), sortName("size"), sortName("date"), sortName("type")}, idx(by, c.Sort), func(i int) {
			if c.Sort != by[i] {
				a.setSort(by[i])
			}
		}))
		add(optBool(a, T("Reversed"), T("From the last to the first"), &c.Desc, false, refilter))
		add(optBool(a, T("Hidden files"), T("Those whose name begins with a dot"), &c.Hidden, false, refilter))
		head(T("Bookmarks"))
		for i, b := range c.Bookmarks {
			add(optDo(a, filepath.Base(b), tilde(b), T("Remove"), func() {
				c.Bookmarks = append(c.Bookmarks[:i:i], c.Bookmarks[i+1:]...)
				a.refreshSide()
			}))
		}
		add(optDo(a, T("Add here"), tilde(a.tabLoc()), T("Add"), func() {
			if !contains(c.Bookmarks, a.tabLoc()) {
				a.toggleBookmark(a.tabLoc())
			}
		}))
	case 4:
		add(optBool(a, T("Prefer ArtCraft for documents"), T("PDF, office files and drawings, when the right app is installed"), &c.NoCraft, true, nil))
		head(T("Which program opens what"))
		for _, f := range families {
			v := c.Openers[f.id]
			vals := []string{"", "craft", "system"}
			names := []string{T("Automatic"), "ArtCraft", T("System default")}
			if f.builtin != "" {
				vals = append([]string{"", "builtin"}, vals[1:]...)
				names = append([]string{names[0], T(f.builtin) + T(" (inside verso)")}, names[1:]...)
			}
			if strings.HasPrefix(v, "app:") {
				vals, names = append(vals, v), append(names, a.openerName(v))
			}
			vals, names = append(vals, "?"), append(names, T("Other program…"))
			cur := idx(vals, v)
			help := T("Automatic: ") + m.auto(a, f.id)
			set := func(i int) {
				if vals[i] == "?" {
					a.pickApp(func(d deskApp) { a.setOpener(f.id, "app:"+d.id) })
				} else {
					a.setOpener(f.id, vals[i])
				}
			}
			add(Opt{label: T(f.name), help: help, draw: func(r Rect, _ bool) { optMenu(a, r, names[cur], names, cur, set) }, key: func(ev Event) {
				d := 1
				if ev.key == "left" {
					d = len(vals) - 2
				}
				set((cur + d) % (len(vals) - 1))
			}})
		}
		var ext []string
		for k := range c.Openers {
			if strings.HasPrefix(k, ".") {
				ext = append(ext, k)
			}
		}
		sort.Strings(ext)
		if len(ext) > 0 || c.AdvSettings {
			head(T("Exceptions"))
		}
		for _, k := range ext {
			add(optDo(a, fmt3(T("Files %s"), k, ""), a.openerName(c.Openers[k]), T("Remove"), func() { a.setOpener(k, "") }))
		}
		adv(optDo(a, T("New exception"), T("A program for one extension only"), T("Add…"), func() {
			a.push(&Prompt{title: T("Extension, for example csv"), f: newField("ext", ""), btn: T("Choose a program"), ok: func(s string) {
				if s = strings.ToLower(strings.Trim(s, ". *")); s != "" {
					a.pickApp(func(d deskApp) { a.setOpener("."+s, "app:"+d.id) })
				}
			}})
		}))
	case 5:
		head(T("Music"))
		add(optPick(a, T("Visualizer"), T("Also by clicking on it"), tr(visTitles...), c.Vis%len(visTitles), func(i int) { c.Vis = i }))
		add(optBool(a, T("Timeline with the shape of the sound"), T("Loud and quiet parts at a glance"), &c.NoWave, true, nil))
		add(optDo(a, T("Equalizer"), T("Ten bands and some ready-made settings"), T("Adjust…"), func() { a.push(&EQ{}) }))
		add(optPick(a, T("Repeat"), "", tr("off", "all", "one"), c.Repeat, func(i int) {
			if c.Repeat = i; a.music != nil {
				a.music.eng.order(c.Shuffle, c.Repeat)
			}
		}))
		if audioPlayer != "mpv" {
			adv(optPick(a, T("Audio engine"), T("Takes effect with the next song you open"), []string{"Audacious", "mpv"}, b2i(c.AudioEngine == "mpv"), func(i int) {
				c.AudioEngine = []string{"", "mpv"}[i]
				a.stopMusic()
			}))
		}

		head(T("Video"))
		add(optBool(a, T("Resume where I left off"), T("Remembers the position in films"), &c.NoResume, true, nil))
		add(optBool(a, T("Go on with the next video"), T("At the end, the next one in the folder starts"), &c.VideoNext, false, nil))
		add(optText(a, T("Subtitles language"), T("Two letters, more than one separated by commas: it,en"), c.SubLang, T("the first there is"), func(s string) { c.SubLang = s }))
		add(optText(a, T("Audio language"), T("For films with more than one track"), c.AudioLang, T("the first there is"), func(s string) { c.AudioLang = s }))
		adv(optBool(a, T("Use the graphics card"), T("Turn it off if videos show wrong colours"), &c.NoHWDec, true, nil))
		adv(optText(a, T("Options for mpv"), T("As on its command line, for example --gamma=5"), c.MPVArgs, T("none"), func(s string) { c.MPVArgs = s }))
		head(T("Pictures"))
		add(optSlide(a, T("Slide show"), T("Time for each picture"), 2, 30, 1, float64(max(2, c.SlideSecs)), func(v float64) string { return fmt.Sprintf(T("%.0f seconds"), v) }, func(v float64, _ bool) { c.SlideSecs = int(v) }))
	case 6:
		eds := editors()
		cur := -1
		for i, e := range eds {
			if e == a.editorName() {
				cur = i
			}
		}
		if len(eds) > 0 {
			add(optPick(a, T("Editor"), T("It opens in a tab of verso"), eds, cur, func(i int) { c.Editor = eds[i] }))
		}
		if isVim(a.editorName()) {
			add(optBool(a, T("Easy vim"), T("Type at once, with Ctrl+C, Ctrl+V, Ctrl+S and Ctrl+Z like elsewhere"), &c.EasyVim, false, nil))
			adv(optBool(a, T("verso's settings for vim"), T("Mouse, colours, line numbers; your vimrc has the last word"), &c.PlainVim, true, nil))
		}
		adv(optText(a, T("Command"), T("Any editor for the terminal, with its options"), c.Editor, T("automatic"), func(s string) { c.Editor = s }))
	case 7:
		if canBeDefault {
			add(optDo(a, T("Default file manager"), T("Folders opened by other programs will open in verso"), T("Use verso"), func() {
				if err := makeDefault(); err != nil {
					a.warn(T("Not changed: ") + err.Error())
				} else {
					a.say(T("verso now opens the folders"), "", nil)
				}
			}))
		}

		adv(optDo(a, T("Settings file"), tilde(cfgPath()), T("Show it"), func() { a.save(); m.close(a); a.reveal(a.pane(), cfgPath()) }))
		adv(optDo(a, T("Start from scratch"), T("Every setting back to the beginning; bookmarks and tags stay"), T("Reset…"), func() {
			a.push(&Ask{title: T("Reset every setting?"), lines: []string{T("Bookmarks, tags and icons you chose are kept.")}, btns: []Btn{{T("Cancel"), nil, false}, {T("Reset"), func() {
				o := a.cfg
				a.cfg = Config{Theme: "ink", Anim: 2, Zoom: 1, AdvView: VList, Sort: "name", Info: true, Welcomed: true, Lang: o.Lang, Advanced: o.Advanced,
					Bookmarks: o.Bookmarks, Tagged: o.Tagged, Looks: o.Looks, Visits: o.Visits, Recent: o.Recent, WinW: o.WinW, WinH: o.WinH, AdvSettings: o.AdvSettings}
				a.applyTheme()
				a.textSize(0)
				refilter()
			}, true}}})
		}))
		head(T("What works inside verso"))
		for _, x := range partners() {
			ok := false
			for _, p := range strings.Fields(x[1]) {
				if _, err := exec.LookPath(p); err == nil {
					ok = true
				}
			}
			add(Opt{label: x[0], help: x[2], draw: func(r Rect, _ bool) {
				if ok {
					a.buf.text(r.x, r.y, "✓ "+T("installed"), a.th.green, 0, 0)
				} else {
					a.buf.text(r.x, r.y, "× "+howToGet(x[1]), a.th.orange, 0, 0)
				}
			}})
		}
		add(Opt{label: about(), help: "github.com/SpiritedCranberry229/verso", draw: func(Rect, bool) {}})
	}
	return
}

// auto says what the automatic choice is, right now.
func (m *Settings) auto(a *App, fam string) string {
	x, k := map[string]string{"image": "png", "video": "mp4", "audio": "mp3", "text": "txt", "code": "py", "pdf": "pdf", "office": "docx", "web": "html", "other": ""}[fam], KOther
	k = extKind[x]
	if fam == "web" || fam == "other" {
		return T("System default")
	}
	e := &Entry{name: "a." + x, path: "/a." + x, kind: k}
	if fam == "pdf" || fam == "office" {
		if c := a.craftFor(e); c != nil {
			return c.name
		}
	}
	if n, fn := a.builtin(e); fn != nil {
		return n
	}
	return T("System default")
}

func (m *Settings) themes(a *App, r Rect, list []*Theme) {
	b := a.buf
	w := r.w / 3
	for i, t := range list {
		c := Rect{r.x + i%3*w, r.y + i/3*3, w - 1, 2}
		b.fill(c, t.bg)
		b.fill(Rect{c.x, c.y, 2, 2}, t.panel)
		b.text(c.x+3, c.y, fit(T(t.name), c.w-4-2*b2i(t.id == a.cfg.Theme)), t.fg, 0, Bold)
		x := c.x + 3
		for _, k := range []Color{t.accent, t.fold, t.green, t.yellow, t.orange, t.red, t.violet} {
			b.set(x, c.y+1, '●', k, 0)
			x += 2
		}
		if t.id == a.cfg.Theme {
			for y := 0; y < 2; y++ {
				b.set(c.x, c.y+y, '▌', a.th.accent, 0)
			}
			b.set(c.x+c.w-2, c.y, '✓', t.accent, 0)
		} else if a.over(c) {
			for y := 0; y < 2; y++ {
				b.set(c.x, c.y+y, '▌', a.th.dim, 0)
			}
		}
		a.hot(c, "", func(Event) { a.cfg.Theme = t.id; a.applyTheme() })
	}
}

// sample shows what the choices on this page do.
func (m *Settings) sample(a *App, r Rect) {
	a.buf.fill(Rect{r.x, r.y, r.w, r.h - 1}, a.th.bg)
	x := r.x + 2
	for _, e := range []*Entry{{name: "a", isDir: true, kind: KDir}, {name: "Music", path: "/x/music", isDir: true, kind: KDir}, {name: "a.go", kind: KCode}, {name: "a.mp3", kind: KAudio},
		{name: "a.zip", kind: KArchive}, {name: "a.pdf", kind: KPDF}, {name: "a", kind: KVideo}, {name: "a", kind: KImage}} {
		if x+9 > r.x+r.w {
			break
		}
		a.lay(x, r.y+r.h/2-3, a.icon(e, Look{}, 10, 5, 0))
		x += 11
	}
}

func (m *Settings) list(a *App) (l []Opt) {
	for _, o := range m.opts(a) {
		if o.adv && !a.cfg.AdvSettings {
			continue
		}
		if o.h == 0 {
			o.h = 3
		}
		l = append(l, o)
	}
	return
}

func (m *Settings) draw(a *App) {
	if m.start.IsZero() {
		m.start, m.regia = a.now, hasRegia()
		m.skip(m.list(a), 1)
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { m.close(a) })
	r, ok := a.sheet(m.start, 112, min(40, a.h-2), T("Settings"))
	if !ok {
		return
	}
	b, t := a.buf, a.th
	// categories
	const cw = 24
	b.fill(Rect{r.x + 1, r.y + 3, cw, r.h - 4}, mix(t.panel, t.bg, .5))
	for i, c := range setCats {
		cr := Rect{r.x + 1, r.y + 4 + i*2, cw, 1}
		if cr.y >= r.y+r.h-2 {
			break
		}
		fg := t.dim
		if i == m.cat {
			fg = t.fg
			b.fill(cr, t.hover)
			b.set(cr.x, cr.y, '▌', t.accent, 0)
		} else if a.over(cr) {
			b.fill(cr, mix(t.panel, t.hover, .6))
		}
		a.mini(cr.x+2, cr.y, c.sym, 0)
		b.text(cr.x+5, cr.y, T(c.name), fg, 0, uint8(b2i(i == m.cat))*Bold)
		a.hot(cr, "", func(Event) { m.go_(a, i) })
	}
	// all the options, or only the usual ones
	s := T("Advanced options")
	x := r.x + r.w - 7 - 5 - strW(s) - 2
	b.text(x, r.y+1, s, t.dim, 0, 0)
	a.toggle(x+strW(s)+1, r.y+1, a.cfg.AdvSettings, func() { a.cfg.AdvSettings = !a.cfg.AdvSettings })
	c := Rect{r.x + r.w - 5, r.y + 1, 3, 1}
	b.text(c.x+1, c.y, "×", t.fg, 0, Bold)
	a.hot(c, T("Close"), func(Event) { m.close(a) })

	in := Rect{r.x + cw + 4, r.y + 3, r.w - cw - 7, r.h - 4}
	l := m.list(a)
	m.sel = max(0, min(m.sel, len(l)-1))
	tot, at := 0, 0
	for i, o := range l {
		if i == m.sel {
			at = tot
		}
		tot += o.h
	}
	m.max = max(0, tot-in.h+1)
	if m.follow {
		m.follow = false
		if at < m.to {
			m.to = at
		} else if at+l[m.sel].h > m.to+in.h {
			m.to = at + l[m.sel].h - in.h
		}
	}
	m.to = max(0, min(m.to, m.max))
	m.scroll = a.spring("settings", float64(m.to), 20)
	a.hots = append(a.hots, Hot{r: Rect{in.x - 2, in.y, in.w + 4, in.h}, wheel: func(d int) { m.to += d * 3 }})
	y := in.y + 1 - int(math.Round(m.scroll))
	h0 := len(a.hots)
	b.within(in, 1, func() {
		for i, o := range l {
			if y+o.h > in.y && y < in.y+in.h {
				lw := min(38, in.w*2/5)
				switch {
				case o.head:
					b.text(in.x, y, o.label, t.accent, 0, Bold)
				case o.wide:
					if o.label != "" {
						b.text(in.x, y, o.label, t.fg, 0, Bold)
						o.draw(Rect{in.x + 12, y, in.w - 12, o.h}, i == m.sel)
					} else {
						o.draw(Rect{in.x, y, in.w, o.h}, i == m.sel)
					}
				default:
					fg := t.fg
					if i == m.sel {
						fg = t.accent
					}
					b.text(in.x, y, fit(o.label, lw-1), fg, 0, 0)
					b.text(in.x, y+1, fit(o.help, in.w), t.dim, 0, 0)
					o.draw(Rect{in.x + lw, y, in.w - lw, 1}, i == m.sel)
				}
			}
			y += o.h
		}
	})
	keep := a.hots[:h0]
	for _, h := range a.hots[h0:] { // what is scrolled away cannot be clicked
		if q := h.r.and(in); q.w > 0 && q.h > 0 {
			if h.slide == nil {
				h.r = q
			}
			keep = append(keep, h)
		}
	}
	a.hots = keep
	if m.max > 0 {
		h := max(2, in.h*in.h/tot)
		p := in.y + int(m.scroll/float64(m.max)*float64(in.h-h))
		for i := 0; i < h; i++ {
			b.set(r.x+r.w-2, p+i, '▐', t.line, 0)
		}
	}
}

func (m *Settings) go_(a *App, i int) {
	m.cat, m.sel, m.to = (i+len(setCats))%len(setCats), 0, 0
	a.springs["settings"] = 0
	m.skip(m.list(a), 1)
}

// skip leaves titles and lines that do nothing.
func (m *Settings) skip(l []Opt, d int) {
	for i := m.sel; i >= 0 && i < len(l); i += d {
		if l[i].key != nil {
			m.sel = i
			return
		}
	}
}

func (m *Settings) key(a *App, ev Event) {
	l := m.list(a)
	switch ev.key {
	case "esc", "ctrl+,", "q", "ctrl+w":
		m.close(a)
	case "tab", "pgdown":
		m.go_(a, m.cat+1)
	case "shift+tab", "pgup":
		m.go_(a, m.cat-1)
	case "down", "j":
		o := m.sel
		m.sel = min(m.sel+1, len(l)-1)
		m.skip(l, 1)
		if l[m.sel].key == nil {
			m.sel = o
			m.to += 3
			return
		}
		m.follow = true
	case "up", "k":
		o := m.sel
		m.sel = max(0, m.sel-1)
		m.skip(l, -1)
		if l[m.sel].key == nil {
			m.sel = o
			m.to -= 3
			return
		}
		m.follow = true
	case "left", "right", "enter", "space":
		if m.sel < len(l) && l[m.sel].key != nil {
			l[m.sel].key(ev)
		}
	}
}
