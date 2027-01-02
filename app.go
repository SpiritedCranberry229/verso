package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type View int

const (
	VIcons View = iota
	VCompact
	VList
	VColumns
	VGallery
	VMap
)

var viewNames = []string{"icons|icone", "compact|compatta", "list|elenco", "columns|colonne", "gallery|galleria", "map|mappa"}
var viewGlyph = []string{"▦", "▤", "≡", "▥", "▣", "◫"}

type Visit struct {
	N    float64
	Last int64
}
type Config struct {
	Advanced, Hidden, NoSide, Info bool
	Welcomed                       bool
	Theme                          string
	Anim                           int // 0 off, 1 fast, 2 normal, 3 slow
	Zoom                           int
	BaseView, AdvView              View
	Sort                           string
	Desc                           bool
	Bookmarks                      []string
	Tabs                           []string
	Visits                         map[string]Visit
	Recent                         []string
	Tagged                         map[string][]string
	CmdHist                        []string
	Text, WinW, WinH               int  // window: text size and geometry
	NoCraft                        bool // do not prefer the ArtCraft apps

	Lang                  string            // en, it; empty = the desktop's language
	Openers               map[string]string // kind or ".ext" -> builtin, craft, system, app:<desktop file>
	OneClick, AdvSettings bool
	StartAt               string // "" the tabs of last time, home, or a folder

	// looks
	Accent, FolderColor, Palette  string
	Dots                          int
	Looks                         map[string]string // icons of items on drives without extended attributes
	NoEmblems, SideMono, NoThumbs bool
	NoLights                      bool // no lights next to the drives
	ThumbMax                      int

	// player
	Volume, Repeat, Vis, SlideSecs                    int
	Shuffle, NoWave, EQ, NoResume, VideoNext, NoHWDec bool
	EQPre                                             float64
	EQBands                                           []float64
	AudioEngine, SubLang, AudioLang, MPVArgs          string

	// editor
	Editor            string
	PlainVim, EasyVim bool
}

func cfgPath() string {
	d := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".config")
	}
	return filepath.Join(d, "verso", "config.json")
}
func loadConfig() Config {
	c := Config{Theme: "ink", Anim: 2, Zoom: 1, AdvView: VList, Sort: "name", Info: true}
	b, err := os.ReadFile(cfgPath())
	if err == nil && json.Unmarshal(b, &c) != nil {
		os.Rename(cfgPath(), cfgPath()+".broken")
	}
	if c.Visits == nil {
		c.Visits = map[string]Visit{}
	}
	if c.Tagged == nil {
		c.Tagged = map[string][]string{}
	}
	if err == nil && c.Lang == "" && len(b) > 0 && !strings.Contains(string(b), `"Lang"`) {
		c.Lang = "it" // written by 1.1, which only spoke Italian
	}
	c.Theme, c.Sort = newID(c.Theme), newID(c.Sort)
	for i, r := range c.Tabs {
		c.Tabs[i] = newLoc(r)
	}
	for t, l := range c.Tagged {
		if id := tagID(t); id != t {
			c.Tagged[id] = append(c.Tagged[id], l...)
			delete(c.Tagged, t)
		}
	}
	if c.Dots != 0 {
		c.Dots = max(minDots, min(maxDots, c.Dots))
	}
	c.Repeat, c.Vis, c.Volume = max(0, min(2, c.Repeat)), max(0, c.Vis), max(0, min(130, c.Volume))
	c.Zoom, c.Anim = max(0, min(3, c.Zoom)), max(0, min(3, c.Anim))
	c.BaseView, c.AdvView = max(0, min(VMap, c.BaseView)), max(0, min(VMap, c.AdvView))
	return c
}
func (a *App) save() {
	a.cfg.Tabs = nil
	for _, t := range a.tabs {
		if l := t.pane().loc; isReal(l) && t.stage == nil {
			a.cfg.Tabs = append(a.cfg.Tabs, l)
		}
	}
	writeConfig(a.cfg)
}
func writeConfig(c Config) bool {
	b, _ := json.MarshalIndent(c, "", " ")
	os.MkdirAll(filepath.Dir(cfgPath()), 0o700)
	tmp := cfgPath() + ".tmp"
	return os.WriteFile(tmp, b, 0o600) == nil && os.Rename(tmp, cfgPath()) == nil
}

type placed struct {
	e *Entry
	i int
	r Rect
}
type Trans struct {
	kind   string // enter, leave, morph
	start  time.Time
	dur    float64
	origin Rect
	old    []placed
	from   map[string]Rect
	path   string // the folder being opened or left
	oldV   View
	empty  bool
	here   map[string]bool // items still there, computed once
	look   string          // icon chosen by hand for that folder
}

type Pane struct {
	loc             string
	all, items      []*Entry
	cur, anchor     int
	sel             map[string]bool
	view            View
	query           string
	hist            []string
	hp              int
	mem             map[string]string
	open            map[string][]*Entry
	scroll          float64
	target          int
	tr              *Trans
	vis             []placed
	area            Rect
	loading         bool
	gen             int
	git             *Git
	stamp           time.Time
	parent          []*Entry
	cancel          context.CancelFunc
	scanning        bool
	scanned         int
	cols, cw, ch    int
	contentH, viewH int
	rects           []Rect
	want            string
	follow          bool
	mapFor          Rect
	mapOK           bool
}
type Tab struct {
	panes  [2]*Pane
	split  bool
	active int
	stage  Stage // a tool instead of the files
	back   *Tab  // where to return when the tool closes
}

func (t *Tab) pane() *Pane { return t.panes[t.active] }

type Hot struct {
	r     Rect
	tip   string
	click func(Event)
	right func(Event)
	wheel func(int)
	drop  string
	slide func(k float64, done bool) string
}
type Toast struct {
	text, act string
	fn        func()
	start     time.Time
	bad       bool
	life      float64
}
type Drag struct {
	paths []string
	e     *Entry
	from  *Pane
	x, y  int
	over  string
	since time.Time
	ctrl  bool
	arc   bool
	ext   bool // comes from another application
}
type Press struct {
	p       *Pane
	i       int
	x, y    int
	keep    bool
	band    bool
	bandSel map[string]bool
}

type App struct {
	win       *Window
	buf       *Buf
	th        *Theme
	cfg       Config
	cfgTheme  string    // the theme last seen in the file
	cfgSeen   time.Time // and when it was written
	lights    lights
	lightsOff atomic.Bool
	sysSeen   time.Time // the same for the theme of the desktop
	langSeen  string    // and for its language
	w, h      int
	now, last time.Time
	dt        float64
	again     bool
	dirty     bool
	tabs      []*Tab
	tab       int
	posts     chan func()
	springs   map[string]float64
	mx, my    int
	hover     bool
	hots      []Hot
	drag      *Drag
	press     *Press
	modals    []Modal
	cmd       *CmdLine
	input     *Field // search or path being edited
	toasts    []*Toast
	tasks     []*Task
	undo      []*Record
	redo      []*Record
	clip      []string
	cut       bool
	pv        map[string]*Preview
	pvSem     chan bool
	pix       map[string]*Pic
	sizes     map[string]int64
	sizing    map[string]bool
	flash     map[string]time.Time
	side      []Side
	sideFocus int // -1 = none
	sideTop   int // rows scrolled away
	sideSeen  int // the last sideFocus drawn
	typed     string
	typedAt   time.Time
	clickAt   time.Time
	clickI    int
	clickP    *Pane
	moveAt    time.Time
	quit      bool
	infoE     *Entry
	infoOld   *Entry
	infoAt    time.Time
	pending   string // first key of a sequence (g…)
	chooser   string
	cdFile    string
	tabAt     time.Time
	tabDir    int
	compared  map[string]Color
	disk      map[string][2]uint64
	diskAt    time.Time

	music    *Music
	fullOn   bool
	slow     bool // something moves, but thirty frames a second are enough
	grab     *Hot // the slider being dragged
	grabText string
	grabAt   time.Time
	stPress  bool // the button was pressed inside the tool
	videoOn  bool
	videoAt  [2]Rect
	big      []bigPic
}

func (a *App) post(fn func()) { a.posts <- fn }
func (a *App) pane() *Pane    { return a.tabs[a.tab].pane() }
func (a *App) other() *Pane {
	t := a.tabs[a.tab]
	if !t.split {
		return nil
	}
	return t.panes[1-t.active]
}

// ms turns a nominal duration into the chosen speed.
func (a *App) ms(n float64) float64 {
	return n / 1000 * []float64{0, .55, 1, 1.9}[a.cfg.Anim]
}
func (a *App) prog(start time.Time, dur float64) float64 {
	if dur <= 0 {
		return 1
	}
	t := a.now.Sub(start).Seconds() / dur
	if t < 1 {
		a.again = true
	}
	return clamp01(t)
}

// spring eases a value towards its target.
func (a *App) spring(k string, to, rate float64) float64 {
	v, ok := a.springs[k]
	if a.cfg.Anim == 0 {
		v = to
	} else {
		v += (to - v) * (1 - math.Exp(-a.dt*rate/[]float64{1, .55, 1, 1.9}[a.cfg.Anim]))
	}
	if math.Abs(to-v) < .004 {
		v = to
	}
	if v != to {
		a.again = true
	}
	if v == 0 && to == 0 {
		if ok {
			delete(a.springs, k)
		}
		return 0
	}
	a.springs[k] = v
	return v
}

func (a *App) newPane(v View) *Pane {
	return &Pane{sel: map[string]bool{}, mem: map[string]string{}, open: map[string][]*Entry{}, view: v, cur: 0, area: Rect{0, 3, a.w, a.h - 5}}
}
func (a *App) defView() View {
	if a.cfg.Advanced {
		return a.cfg.AdvView
	}
	return a.cfg.BaseView
}
func (a *App) addTab(loc string) {
	t := &Tab{}
	t.panes[0] = a.newPane(a.defView())
	a.tabs = append(a.tabs, t)
	a.tab = len(a.tabs) - 1
	a.tabAt, a.tabDir = a.now, 1
	a.goTo(t.panes[0], loc, "jump")
}
func (a *App) closeTab(i int) {
	if s := a.tabs[i].stage; s != nil {
		if s.close(a) {
			a.closeStage(s)
		} else {
			a.setTab(i)
		}
		return
	}
	if len(a.tabs) == 1 {
		a.tryQuit()
		return
	}
	a.dropTab(i)
}

// dropTab removes a tab without asking anything.
func (a *App) dropTab(i int) {
	if len(a.tabs) == 1 { // the tool was the last tab: the files take its place
		p := a.tabs[0].pane()
		a.goTo(p, p.loc, "jump")
		return
	}
	back := a.tabs[i].back
	cur := a.tabs[a.tab]
	for _, p := range a.tabs[i].panes {
		if p != nil && p.cancel != nil {
			p.cancel()
		}
	}
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	a.tab = max(0, min(a.tab, len(a.tabs)-1))
	for j, t := range a.tabs { // stay where we are, or go back where the tool was opened
		if t == cur || cur.stage == nil && t == back {
			a.tab = j
		}
	}
	if a.tab == i && i > 0 && back == nil {
		a.tab--
	}
	a.tabAt, a.tabDir = a.now, -1
}
func (a *App) setTab(i int) {
	if i < 0 || i >= len(a.tabs) || i == a.tab {
		return
	}
	if v, ok := a.stage().(*Video); ok && !v.pause { // nobody is watching any more
		v.m.set("pause", true)
	}
	a.full(false)
	a.tabDir = 1
	if i < a.tab {
		a.tabDir = -1
	}
	a.tab, a.tabAt = i, a.now
}
func (a *App) toggleSplit() {
	t := a.tabs[a.tab]
	t.split = !t.split
	if t.split && t.panes[1-t.active] == nil {
		n := a.newPane(t.pane().view)
		t.panes[1-t.active] = n
		loc := t.pane().loc
		if !strings.HasPrefix(loc, "/") {
			loc = home
		}
		a.goTo(n, loc, "jump")
	}
	for _, p := range t.panes {
		a.morph(p)
	}
}

// ---- lists and places

const (
	lTrash   = "trash:"
	lRecent  = "recent:"
	lAddBook = "addbookmark:" // the entry of the sidebar that adds one
)

func isReal(loc string) bool { return strings.HasPrefix(loc, "/") }

func (a *App) locName(loc string) string {
	switch {
	case loc == lTrash:
		return T("Trash")
	case loc == lRecent:
		return T("Recent")
	case strings.HasPrefix(loc, "tag:"):
		return T("Tag ") + T(loc[4:])
	case strings.HasPrefix(loc, "search:"):
		_, q, _ := strings.Cut(loc[7:], "\x00")
		return T("Search: ") + q
	case strings.HasPrefix(loc, "dupes:"):
		return T("Duplicates in ") + filepath.Base(loc[6:])
	case strings.HasPrefix(loc, "arc:"):
		f, in := arcSplit(loc)
		if in != "" {
			return filepath.Base(in)
		}
		return filepath.Base(f)
	case loc == home:
		return T("Home")
	case loc == "/":
		return T("System")
	}
	return filepath.Base(loc)
}

func listLoc(loc string) ([]*Entry, error) {
	if strings.HasPrefix(loc, "arc:") {
		return arcList(loc)
	}
	if loc == lTrash {
		l, _ := trashGather(trashPatience)
		return l, trashClosed()
	}
	return readDir(loc)
}
func fromPaths(ps []string) (out []*Entry) {
	for _, p := range ps {
		if e, err := newEntry(p); err == nil {
			e.note = tilde(filepath.Dir(p))
			out = append(out, e)
		}
	}
	return
}

func parentLoc(loc string) string {
	if strings.HasPrefix(loc, "arc:") {
		f, in := arcSplit(loc)
		if in == "" {
			return filepath.Dir(f)
		}
		d := filepath.Dir(in)
		if d == "." {
			d = ""
		}
		return "arc:" + f + "!" + d
	}
	if strings.HasPrefix(loc, "search:") {
		r, _, _ := strings.Cut(loc[7:], "\x00")
		return r
	}
	if strings.HasPrefix(loc, "dupes:") {
		return loc[6:]
	}
	if !isReal(loc) {
		return home
	}
	return filepath.Dir(loc)
}

type loaded struct {
	l      []*Entry
	parent []*Entry
	err    error
	stamp  time.Time
	late   []*trashRead // drives that have not answered yet
}

// goTo navigates; how: enter, leave, jump, morph (reload), hist (leaves history alone)
func (a *App) goTo(p *Pane, loc, how string) {
	if isReal(loc) {
		loc = filepath.Clean(loc)
	}
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithCancel(context.Background())
	recent, tagged := append([]string(nil), a.cfg.Recent...), []string(nil)
	if t, ok := strings.CutPrefix(loc, "tag:"); ok {
		tagged = append(tagged, a.cfg.Tagged[t]...)
	}
	live := strings.HasPrefix(loc, "search:") || strings.HasPrefix(loc, "dupes:")
	if live && how == "morph" {
		// results are not recomputed: only vanished files are dropped
		var keep []*Entry
		for _, e := range p.all {
			if exists(e.path) {
				keep = append(keep, e)
			}
		}
		p.all = keep
		a.refilter(p)
		cancel()
		return
	}
	ch := make(chan loaded, 1)
	go func() {
		var r loaded
		switch {
		case live:
		case loc == lTrash:
			r.l, r.late = trashGather(trashPatience)
			r.err = trashClosed()
		case loc == lRecent:
			r.l = fromPaths(recent)
		case strings.HasPrefix(loc, "tag:"):
			r.l = fromPaths(tagged)
		default:
			if fi, err := os.Stat(loc); isReal(loc) && err == nil {
				r.stamp = fi.ModTime()
			}
			r.l, r.err = listLoc(loc)
			if isReal(loc) && loc != "/" {
				r.parent, _ = readDir(filepath.Dir(loc))
			}
		}
		ch <- r
	}()
	done := func(r loaded) {
		if gen != p.gen {
			cancel()
			return
		}
		p.loading = false
		if r.err != nil {
			cancel()
			if how == "morph" && errors.Is(r.err, os.ErrNotExist) { // the folder was deleted elsewhere
				up := parentLoc(loc)
				for isReal(up) && up != "/" && !exists(up) {
					up = filepath.Dir(up)
				}
				a.goTo(p, up, "leave")
				return
			}
			a.warn(T("Cannot open ") + a.locName(loc) + ": " + why(r.err))
			if p.loc == "" {
				if loc != "/" {
					a.goTo(p, "/", "jump")
				} else {
					p.loc = "/"
				}
			}
			return
		}
		if p.cancel != nil {
			p.cancel()
		}
		p.cancel, p.scanning = cancel, false
		a.arrive(p, loc, how, r, ctx)
		a.trashLate(p, gen, r.late)
	}
	select {
	case r := <-ch:
		done(r)
	case <-time.After(70 * time.Millisecond):
		p.loading = true
		go func() { r := <-ch; a.post(func() { done(r) }) }()
	}
}

// trashLate adds the trash of the slow drives when they wake up.
func (a *App) trashLate(p *Pane, gen int, late []*trashRead) {
	n := len(late)
	if n == 0 {
		return
	}
	p.scanning, p.scanned = true, 0
	for _, r := range late {
		go func() {
			<-r.done
			a.post(func() {
				if gen != p.gen || p.loc != lTrash {
					return
				}
				if n--; n == 0 {
					p.scanning = false
				}
				if len(r.l) > 0 {
					p.all = append(append([]*Entry(nil), p.all...), r.l...)
					a.refilter(p)
				}
			})
		}()
	}
}

func (a *App) snapshot(p *Pane) []placed { return append([]placed(nil), p.vis...) }

func (a *App) arrive(p *Pane, loc, how string, r loaded, ctx context.Context) {
	oldLoc, old := p.loc, a.snapshot(p)
	same := oldLoc == loc && how == "morph"
	curPath := ""
	if e := p.current(); e != nil {
		curPath = e.path
	}
	if !same {
		if e := p.current(); e != nil {
			p.mem[oldLoc] = e.name
		}
		a.compared = nil
		p.sel, p.query, p.open, p.git = map[string]bool{}, "", map[string][]*Entry{}, nil
		if how != "hist" && how != "histback" {
			if p.hp < len(p.hist)-1 {
				p.hist = p.hist[:p.hp+1]
			}
			p.hist = append(p.hist, loc)
			p.hp = len(p.hist) - 1
		}
		if isReal(loc) {
			v := a.cfg.Visits[loc]
			a.cfg.Visits[loc] = Visit{v.N + 1, time.Now().Unix()}
			if len(a.cfg.Visits) > 600 {
				a.pruneVisits()
			}
		}
	}
	counts := map[string]int{}
	for _, e := range p.all {
		if e.isDir && e.nItems >= 0 {
			counts[e.path] = e.nItems
		}
	}
	for _, e := range r.l {
		if n, ok := counts[e.path]; ok {
			e.nItems = n
		}
	}
	p.loc, p.all, p.parent, p.stamp = loc, r.l, r.parent, r.stamp
	if same {
		for d := range p.open {
			if l, err := readDir(d); err == nil {
				p.open[d] = l
			} else {
				delete(p.open, d)
			}
		}
	}
	p.rebuild(a)
	name := p.mem[loc]
	if how == "leave" || how == "histback" {
		for _, e := range p.items {
			if e.path == oldLoc || inside(strings.TrimSuffix(oldLoc, "!"), e.path) || strings.HasPrefix(oldLoc, "arc:"+e.path+"!") {
				name = e.name
			}
		}
	}
	p.cur = 0
	for i, e := range p.items {
		if same && e.path == curPath || !same && e.name == name || p.want != "" && e.path == p.want {
			p.cur = i
			if e.path == p.want {
				a.flash[e.path] = a.now
				p.want = ""
				break
			}
		}
	}
	p.want = ""
	p.anchor = p.cur
	for s := range p.sel {
		if !exists(s) {
			delete(p.sel, s)
		}
	}
	if !same {
		p.scroll, p.target = 0, 0
		p.follow = true
	}
	tr := &Trans{start: a.now, old: old, oldV: p.view, dur: a.ms(420)}
	switch how {
	case "enter":
		tr.kind, tr.path, tr.origin = "enter", loc, Rect{p.area.x + p.area.w/2 - 5, p.area.y + p.area.h/2 - 3, 10, 6}
		for _, o := range old {
			if o.e.path == loc || "arc:"+o.e.path+"!" == loc {
				tr.origin, tr.path, tr.look = o.r, o.e.path, a.lookOf(o.e).String()
			}
		}
		tr.empty = len(p.items) == 0
	case "leave", "histback":
		tr.kind, tr.path = "leave", oldLoc
		tr.empty = len(old) == 0
	case "jump", "hist":
		tr.kind, tr.origin = "enter", Rect{p.area.x + p.area.w/2 - 5, p.area.y + p.area.h/2 - 3, 10, 6}
		tr.empty = len(p.items) == 0
	default:
		a.morph(p)
		tr = nil
	}
	if tr != nil && tr.dur > 0 {
		p.tr = tr
	}
	a.background(p, ctx)
	if q, ok := strings.CutPrefix(loc, "search:"); ok {
		root, qs, _ := strings.Cut(q, "\x00")
		p.scanning, p.scanned = true, 0
		hid := a.cfg.Hidden
		go func() {
			search(ctx, root, parseQuery(qs), hid, func(l []*Entry) {
				a.post(func() {
					if ctx.Err() == nil {
						p.all = append(p.all, l...)
						a.refilter(p)
					}
				})
			}, func(n int) { a.post(func() { p.scanned = n }) })
			a.post(func() {
				if ctx.Err() == nil {
					p.scanning = false
				}
			})
		}()
	}
	if root, ok := strings.CutPrefix(loc, "dupes:"); ok {
		p.scanning = true
		hid := a.cfg.Hidden
		go func() {
			l := duplicates(ctx, root, hid, func(string) {})
			a.post(func() {
				if ctx.Err() == nil {
					p.scanning, p.all = false, l
					a.refilter(p)
					var waste int64
					for i := 1; i < len(l); i++ {
						if l[i].group == l[i-1].group {
							waste += l[i].size
						}
					}
					if len(l) > 0 {
						a.say(fmt.Sprintf(T("Duplicates waste %s"), human(waste)), "", nil)
					}
				}
			})
		}()
	}
}

// background fills in slowly: item counts, git state, sizes.
func (a *App) background(p *Pane, ctx context.Context) {
	loc, l := p.loc, p.all
	if !isReal(loc) {
		return
	}
	go func() {
		type cnt struct {
			e *Entry
			n int
		}
		var res []cnt
		last := time.Now()
		flush := func() {
			r := res
			res = nil
			last = time.Now()
			if len(r) > 0 {
				a.post(func() {
					for _, c := range r {
						c.e.nItems = c.n
					}
				})
			}
		}
		for i, e := range l {
			if ctx.Err() != nil || i > 20000 {
				return
			}
			if e.isDir {
				res = append(res, cnt{e, countDir(e.path)})
			}
			if time.Since(last) > 80*time.Millisecond {
				flush()
			}
		}
		flush()
	}()
	if a.cfg.Advanced {
		go func() {
			g := gitStatus(loc)
			a.post(func() {
				if p.loc == loc {
					p.git = g
				}
			})
		}()
	}
	if p.view == VMap {
		a.measure(p)
	}
}

// measure computes the real size of the visible folders.
func (a *App) measure(p *Pane) {
	for _, e := range p.items {
		if !e.isDir || e.isLink || e.arc || a.sizing[e.path] {
			continue
		}
		if _, ok := a.sizes[e.path]; ok {
			continue
		}
		a.sizing[e.path] = true
		path := e.path
		go func() {
			a.pvSem <- true
			s, _ := treeSize(context.Background(), path)
			<-a.pvSem
			a.post(func() {
				delete(a.sizing, path)
				a.sizes[path] = s
				if p.view == VMap || a.cfg.Sort == "size" {
					a.refilter(p)
				}
			})
		}()
	}
}

func (a *App) pruneVisits() {
	type kv struct {
		k string
		s float64
	}
	var l []kv
	for k := range a.cfg.Visits {
		l = append(l, kv{k, a.frecency(k)})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].s < l[j].s })
	for _, x := range l[:len(l)/3] {
		delete(a.cfg.Visits, x.k)
	}
}
func (a *App) frecency(p string) float64 {
	v := a.cfg.Visits[p]
	h := time.Since(time.Unix(v.Last, 0)).Hours()
	return v.N / (1 + h/48)
}

func (p *Pane) current() *Entry {
	if p.cur < 0 || p.cur >= len(p.items) {
		return nil
	}
	return p.items[p.cur]
}
func (p *Pane) targets() (out []*Entry) {
	for _, e := range p.items {
		if p.sel[e.path] {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		if e := p.current(); e != nil {
			out = append(out, e)
		}
	}
	return
}
func paths(l []*Entry) (out []string) {
	for _, e := range l {
		out = append(out, e.path)
	}
	return
}

// rebuild applies filter, sorting and expanded folders.
func (p *Pane) rebuild(a *App) {
	q := parseQuery(p.query)
	keepOrder := strings.HasPrefix(p.loc, "dupes:") || p.loc == lRecent
	var add func(l []*Entry, depth int)
	p.items, p.mapOK = nil, false
	add = func(l []*Entry, depth int) {
		var k []*Entry
		for _, e := range l {
			if e.hidden() && !a.cfg.Hidden && p.loc != lTrash && !strings.HasPrefix(p.query, ".") {
				continue
			}
			if strings.HasPrefix(e.name, ".verso-") {
				continue
			}
			if p.query != "" && q.score(e) == 0 {
				continue
			}
			k = append(k, e)
		}
		if !keepOrder || a.cfg.Sort != "name" {
			sortEntries(k, a.cfg.Sort, a.cfg.Desc, a.sizes)
		}
		for _, e := range k {
			e.depth = depth
			p.items = append(p.items, e)
			if c, ok := p.open[e.path]; ok && p.view == VList {
				add(c, depth+1)
			}
		}
	}
	add(p.all, 0)
}
func (a *App) refilter(p *Pane) {
	cur := ""
	if e := p.current(); e != nil {
		cur = e.path
	}
	a.morph(p)
	p.rebuild(a)
	n := p.cur
	p.cur = -1
	vis := map[string]bool{}
	for i, e := range p.items {
		vis[e.path] = true
		if e.path == cur {
			p.cur = i
		}
	}
	for k := range p.sel { // never act on files that cannot be seen
		if !vis[k] {
			delete(p.sel, k)
		}
	}
	if p.cur < 0 && len(p.items) > 0 {
		p.cur = max(0, min(n, len(p.items)-1))
	}
	p.follow = true
}

// morph: every item slides from its old position to the new one.
func (a *App) morph(p *Pane) {
	if p == nil || a.cfg.Anim == 0 {
		return
	}
	m := map[string]Rect{}
	for _, v := range p.vis {
		m[v.e.path] = v.r
	}
	if p.tr != nil && p.tr.kind == "morph" && len(p.vis) == 0 {
		return
	}
	p.tr = &Trans{kind: "morph", start: a.now, dur: a.ms(260), from: m, old: a.snapshot(p), oldV: p.view}
}

func (a *App) setView(p *Pane, v View) {
	if p.view == v {
		return
	}
	a.morph(p)
	old := p.view
	p.view = v
	if a.cfg.Advanced {
		a.cfg.AdvView = v
	} else {
		a.cfg.BaseView = v
	}
	if old == VList || v == VList {
		cur := p.current()
		p.rebuild(a)
		for i, e := range p.items {
			if e == cur {
				p.cur = i
			}
		}
	}
	if v == VMap {
		a.measure(p)
	}
	p.follow = true
}
func (a *App) setSort(by string) {
	if a.cfg.Sort == by {
		a.cfg.Desc = !a.cfg.Desc
	} else {
		a.cfg.Sort, a.cfg.Desc = by, by == "size" || by == "date"
	}
	if by == "size" && a.cfg.Advanced && isReal(a.pane().loc) {
		a.measure(a.pane())
	}
	a.eachPane(a.refilter)
}
func (a *App) eachPane(fn func(*Pane)) {
	for _, t := range a.tabs {
		for _, p := range t.panes {
			if p != nil {
				fn(p)
			}
		}
	}
}
func (a *App) setMode(adv bool) {
	if a.cfg.Advanced == adv {
		return
	}
	a.cfg.Advanced = adv
	a.eachPane(func(p *Pane) {
		a.setView(p, a.defView())
		if adv && isReal(p.loc) && p.git == nil {
			loc := p.loc
			go func() {
				g := gitStatus(loc)
				a.post(func() {
					if p.loc == loc {
						p.git = g
					}
				})
			}()
		}
	})
	if !adv {
		for _, t := range a.tabs {
			if t.split {
				t.split = false
			}
		}
		if a.cfg.Hidden {
			a.cfg.Hidden = false
			a.eachPane(a.refilter)
		}
		a.say(T("Basic mode: click, double click, buttons. Tab flips a file."), "", nil)
	} else {
		a.say(T("Advanced mode: keyboard shortcuts are on, press ? to see them"), "", nil)
	}
	a.save()
}

// ---- navigation

func (a *App) up(p *Pane) {
	if p.query != "" {
		p.query = ""
		a.refilter(p)
		return
	}
	if u := parentLoc(p.loc); u != p.loc {
		a.goTo(p, u, "leave")
	}
}
func (a *App) back(p *Pane, d int) {
	n := p.hp + d
	if n < 0 || n >= len(p.hist) {
		return
	}
	how := "hist"
	if parentLoc(p.loc) == p.hist[n] {
		how = "histback"
	}
	h := p.hp
	p.hp = n
	loc := p.hist[n]
	if isReal(loc) && !exists(loc) {
		p.hp = h
		p.hist = append(p.hist[:n], p.hist[n+1:]...)
		if n < h {
			p.hp--
		}
		a.warn(a.locName(loc) + T(" no longer exists"))
		return
	}
	a.goTo(p, loc, how)
}

func (a *App) reveal(p *Pane, path string) {
	p.want = path
	d := filepath.Dir(path)
	if p.loc == d {
		a.goTo(p, d, "morph")
	} else {
		a.goTo(p, d, "jump")
	}
}

func (a *App) openEntry(p *Pane, e *Entry) {
	switch {
	case e == nil:
	case e.trash != nil:
		a.showCard(p, e, true)
	case e.isDir && !e.arc && isProgram(e.path):
		a.openSystem(e.path)
	case e.isDir:
		a.goTo(p, e.path, "enter")
	case e.arc:
		a.showCard(p, e, false)
	case browsable(e.name) && e.kind != KExec:
		a.goTo(p, "arc:"+e.path+"!", "enter")
	default:
		a.openFile(e)
	}
}

func (a *App) detach(argv ...string) error {
	dir := ""
	if isReal(a.pane().loc) {
		dir = a.pane().loc
	}
	c := newDetached(dir, argv)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func newDetached(dir string, argv []string) *exec.Cmd {
	c := exec.Command(argv[0], argv[1:]...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Dir = dir
	return c
}

func (a *App) remember(path string) {
	l := []string{path}
	for _, r := range a.cfg.Recent {
		if r != path && len(l) < 60 {
			l = append(l, r)
		}
	}
	a.cfg.Recent = l
}

func (a *App) openFile(e *Entry) {
	if a.chooser != "" {
		var out []string
		for _, t := range a.pane().targets() {
			out = append(out, t.path)
		}
		os.WriteFile(a.chooser, []byte(strings.Join(out, "\n")+"\n"), 0o600)
		a.quit = true
		return
	}
	a.remember(e.path)
	if e.kind == KBroken {
		a.warn(T("The link points to ") + e.target + T(", which does not exist"))
		return
	}
	if e.kind == KExec && e.mode&0o111 != 0 {
		lines, run := []string{T("This is a program. It will run in the built-in terminal.")}, func() { a.runIn(filepath.Dir(e.path), []string{e.path}, true) }
		a.push(&Ask{title: T("Run ") + e.name + "?", lines: lines,
			btns: []Btn{{T("Run it"), run, false}, {T("Show details"), func() { a.showCard(a.pane(), e, true) }, false}, {T("Cancel"), nil, false}}})
		return
	}
	a.open(e)
}

func (a *App) reload() {
	t := a.tabs[a.tab]
	for _, p := range t.panes {
		if p != nil && p.loc != "" {
			a.goTo(p, p.loc, "morph")
		}
	}
}

// ---- messages and tasks

func (a *App) say(s, act string, fn func()) {
	life := 3.2
	if act == T("Undo") { // the button only covers the last operation
		a.staleUndo()
	}
	if act != "" {
		life = 6
	}
	a.toasts = append(a.toasts, &Toast{text: s, act: act, fn: fn, start: a.now, life: life})
	if len(a.toasts) > 4 {
		a.toasts = a.toasts[1:]
	}
}
func (a *App) warn(s string) {
	a.toasts = append(a.toasts, &Toast{text: s, start: a.now, bad: true, life: 6})
	if len(a.toasts) > 4 {
		a.toasts = a.toasts[1:]
	}
}

func (a *App) run(t *Task, okMsg string, fn func() *Record, after func(*Record)) {
	a.tasks = append(a.tasks, t)
	if len(a.tasks) > 30 {
		for i, x := range a.tasks {
			if x.finished {
				a.tasks = append(a.tasks[:i], a.tasks[i+1:]...)
				break
			}
		}
	}
	go func() {
		rec := fn()
		a.post(func() {
			t.finished, t.end = true, time.Now()
			if rec != nil && !rec.empty() && t.op != "undo" {
				t.rec = rec
				a.undo = append(a.undo, rec)
				if len(a.undo) > 100 {
					a.undo = a.undo[1:]
				}
				a.redo = nil
			}
			a.sizes = map[string]int64{}
			if after != nil {
				after(rec)
			}
			a.reload()
			switch {
			case t.ctx.Err() != nil:
				if rec != nil && !rec.empty() {
					a.say(T("Stopped. What was already done stays"), T("Undo"), a.doUndo)
				} else {
					a.say(T("Stopped"), "", nil)
				}
			case len(t.errs) > 0:
				m := t.errs[0]
				if len(t.errs) > 1 {
					m += fmt.Sprintf(T(" (and %d more problems)"), len(t.errs)-1)
				}
				a.warn(m)
			case okMsg != "":
				if rec != nil && !rec.empty() && t.op != "undo" {
					a.say(okMsg, T("Undo"), a.doUndo)
				} else {
					a.say(okMsg, "", nil)
				}
			}
		})
	}()
}
func (a *App) staleUndo() {
	for _, t := range a.toasts {
		if t.act == T("Undo") {
			t.act, t.fn = "", nil
			t.life = min(t.life, a.now.Sub(t.start).Seconds()+.3)
		}
	}
}
func (a *App) doUndo() {
	a.staleUndo()
	if len(a.undo) == 0 {
		a.say(T("Nothing to undo"), "", nil)
		return
	}
	r := a.undo[len(a.undo)-1]
	a.undo = a.undo[:len(a.undo)-1]
	t := newTask("undo", T("Undoing: ")+r.label)
	a.run(t, T("Undone: ")+r.label, func() *Record { return t.invert(r) }, func(n *Record) {
		if n != nil && !n.empty() {
			a.redo = append(a.redo, n)
		}
	})
}
func (a *App) doRedo() {
	if len(a.redo) == 0 {
		a.say(T("Nothing to redo"), "", nil)
		return
	}
	r := a.redo[len(a.redo)-1]
	a.redo = a.redo[:len(a.redo)-1]
	t := newTask("undo", T("Redoing: ")+r.label)
	a.run(t, T("Redone: ")+r.label, func() *Record { return t.invert(r) }, func(n *Record) {
		if n != nil && !n.empty() {
			a.undo = append(a.undo, n)
		}
	})
}

func nameOf(l []string) string {
	if len(l) == 1 {
		return filepath.Base(l[0])
	}
	return plural(len(l), T("item"), T("items"))
}

func (a *App) transfer(srcs []string, dir string, move bool) {
	if len(srcs) == 0 {
		return
	}
	var arcs, real []string
	for _, s := range srcs {
		if strings.HasPrefix(s, "arc:") {
			arcs = append(arcs, s)
		} else if !(move && filepath.Dir(s) == dir) {
			real = append(real, s)
		}
	}
	if !isReal(dir) {
		a.warn(T("You cannot write in here"))
		return
	}
	if len(arcs) > 0 {
		file, _ := arcSplit(arcs[0])
		var only []string
		strip := ""
		for _, s := range arcs {
			_, in := arcSplit(s)
			only = append(only, in)
			if d := filepath.Dir(in); d != "." {
				strip = d
			}
		}
		t := newTask("extract", T("Extracting from ")+filepath.Base(file))
		t.src, t.dst = file, dir
		a.run(t, T("Extracted to ")+a.locName(dir), func() *Record { return t.extractSome(file, dir, only, strip) }, a.flashRec)
	}
	if len(real) == 0 {
		return
	}
	verb, done, op := T("Copying "), T("Copied: "), "copy"
	if move {
		verb, done, op = T("Moving "), T("Moved: "), "move"
	}
	start := func(pol Policy) {
		t := newTask(op, verb+nameOf(real)+T(" to ")+a.locName(dir))
		t.src, t.dst = real[0], dir
		a.run(t, done+nameOf(real)+T(" to ")+a.locName(dir), func() *Record { return t.transfer(real, dir, move, pol) }, a.flashRec)
	}
	c := conflicts(real, dir)
	if len(c) == 0 {
		start(KeepBoth)
		return
	}
	dirs := false
	for _, s := range c {
		dirs = dirs || isRealDir(s) && isRealDir(filepath.Join(dir, filepath.Base(s)))
	}
	lines := []string{T("In ") + a.locName(dir) + T(" already has:")}
	for i, s := range c {
		if i == 5 {
			lines = append(lines, fmt.Sprintf(T("and %d more"), len(c)-5))
			break
		}
		lines = append(lines, "  "+filepath.Base(s))
	}
	lines = append(lines, "", T("Whatever is replaced goes to the trash."))
	b := []Btn{{T("Keep both"), func() { start(KeepBoth) }, false}, {T("Replace"), func() { start(Replace) }, true}, {T("Skip"), func() { start(Skip) }, false}}
	if dirs {
		b = append(b[:1], append([]Btn{{T("Merge"), func() { start(Merge) }, false}}, b[1:]...)...)
	}
	a.push(&Ask{title: plural(len(c), T("name already there"), T("names already there")), lines: lines, btns: append(b, Btn{T("Cancel"), nil, false})})
}
func (a *App) flashRec(r *Record) {
	if r == nil {
		return
	}
	mark := func(p string) {
		a.flash[p] = a.now
		for _, q := range a.tabs[a.tab].panes {
			if q != nil && q.loc == filepath.Dir(p) && q.want == "" {
				q.want = p
			}
		}
	}
	for _, p := range r.created {
		mark(p)
	}
	for _, m := range r.moved {
		mark(m.to)
	}
}

func (a *App) doCopy(cut bool) {
	l := a.pane().targets()
	if len(l) == 0 {
		return
	}
	if cut && l[0].arc {
		a.warn(T("Archives can only be copied from"))
		return
	}
	if l[0].trash != nil {
		a.warn(T("Restore the files from the trash first"))
		return
	}
	a.clip, a.cut = paths(l), cut
	if cut {
		a.say(T("Cut: ")+nameOf(a.clip)+T(". Go where you want them and paste"), "", nil)
	} else {
		a.say(T("Copied: ")+nameOf(a.clip), "", nil)
	}
	for _, p := range a.clip {
		a.flash[p] = a.now
	}
}
func (a *App) doPaste() {
	if len(a.clip) == 0 {
		a.say(T("The clipboard is empty: copy something first"), "", nil)
		return
	}
	a.transfer(a.clip, a.pane().loc, a.cut)
	if a.cut {
		a.clip = nil
	}
}
func (a *App) doTrash(l []string) {
	if len(l) == 0 {
		return
	}
	p := a.pane()
	if p.loc == lTrash {
		a.doDelete(p.targets())
		return
	}
	if strings.HasPrefix(l[0], "arc:") {
		a.warn(T("Archives are read-only"))
		return
	}
	t := newTask("trash", T("Trash ")+nameOf(l))
	t.src = l[0]
	t.nTotal.Store(int64(len(l)))
	a.run(t, T("Moved to trash: ")+nameOf(l), func() *Record {
		rec := &Record{label: "trash " + nameOf(l)}
		for _, s := range l {
			t.at(filepath.Base(s))
			tr, err := trashPut(s)
			t.fail(s, err)
			if err == nil {
				rec.trashed = append(rec.trashed, tr)
			}
			t.n.Add(1)
		}
		return rec
	}, nil)
}
func (a *App) doDelete(l []*Entry) {
	if len(l) == 0 || l[0].arc {
		return
	}
	a.push(&Ask{title: T("Delete forever ") + nameOf(paths(l)) + "?", lines: []string{T("This skips the trash and cannot be undone.")},
		btns: []Btn{{T("Cancel"), nil, false}, {T("Delete forever"), func() {
			t := newTask("delete", T("Deleting ")+nameOf(paths(l)))
			t.nTotal.Store(int64(len(l)))
			a.run(t, T("Deleted: ")+nameOf(paths(l)), func() *Record {
				for _, e := range l {
					if t.ctx.Err() != nil {
						break
					}
					err := t.removeForever(e.path)
					t.fail(e.name, err)
					if err == nil && e.trash != nil {
						os.Remove(e.trash.info)
					}
					t.n.Add(1)
				}
				return nil
			}, nil)
		}, true}}})
}
func (a *App) doRestore(l []*Entry) {
	t := newTask("undo", T("Restoring"))
	a.run(t, T("Restored: ")+plural(len(l), T("item"), T("items")), func() *Record {
		for _, e := range l {
			if e.trash != nil {
				_, err := trashRestore(*e.trash, t)
				t.fail(e.name, err)
			}
		}
		return nil
	}, nil)
}
func (a *App) emptyTrash() {
	go func() { // a drive may need seconds to wake up: not with the window waiting
		l := trashList()
		a.post(func() {
			if len(l) == 0 {
				a.say(T("The trash is already empty"), "", nil)
				return
			}
			a.doDelete(l)
		})
	}()
}

func badName(n string) string {
	switch {
	case strings.TrimSpace(n) == "":
		return T("Type a name")
	case strings.ContainsAny(n, "/\x00"):
		return T("A name cannot contain /")
	case n == "." || n == "..":
		return T("This name is reserved")
	case len(n) > 255:
		return T("Name too long")
	}
	return ""
}
func (a *App) create(name string, dir bool) {
	p := a.pane()
	if !isReal(p.loc) {
		a.warn(T("Nothing can be created in here"))
		return
	}
	full := filepath.Join(p.loc, name)
	if badName(filepath.Base(name)) != "" || !inside(full, p.loc) || full == p.loc {
		a.warn(T("Invalid name"))
		return
	}
	if exists(full) {
		a.warn(name + T(" already exists"))
		return
	}
	top := full // the first new folder: undo removes everything
	for filepath.Dir(top) != p.loc && !exists(filepath.Dir(top)) {
		top = filepath.Dir(top)
	}
	err := os.MkdirAll(filepath.Dir(full), 0o755)
	if err == nil && dir {
		err = os.Mkdir(full, 0o755)
	} else if err == nil {
		var f *os.File
		if f, err = os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
			f.Close()
		}
	}
	if err != nil {
		a.warn(T("Not created: ") + why(err))
		return
	}
	a.pushRec(&Record{label: T("create ") + name, created: []string{top}})
	p.want = top
	a.reload()
	a.say(T("Created: ")+name, T("Undo"), a.doUndo)
}
func (a *App) pushRec(r *Record) { a.undo, a.redo = append(a.undo, r), nil }

// rename renames several files at once through temporary names, so a→b and b→a works.
func (a *App) rename(ps []pair) {
	var l []pair
	src := map[string]bool{}
	dst := map[string]bool{}
	for _, p := range ps {
		if p.from != p.to {
			l = append(l, p)
			src[p.from] = true
		}
	}
	for _, p := range l {
		if m := badName(filepath.Base(p.to)); m != "" {
			a.warn(m)
			return
		}
		if dst[p.to] || exists(p.to) && !src[p.to] {
			a.warn(filepath.Base(p.to) + T(" already exists"))
			return
		}
		dst[p.to] = true
	}
	if len(l) == 0 {
		return
	}
	rec := &Record{label: T("rename ") + nameOf([]string{l[0].to})}
	if len(l) > 1 {
		rec.label = T("rename ") + plural(len(l), T("item"), T("items"))
	}
	tmps := make([]string, len(l))
	for i, p := range l {
		if len(l) == 1 {
			tmps[i] = p.from
			continue
		}
		tmps[i] = filepath.Join(filepath.Dir(p.from), fmt.Sprintf(".verso-r%d-%d", os.Getpid(), i))
		if err := os.Rename(p.from, tmps[i]); err != nil {
			for j := 0; j < i; j++ {
				os.Rename(tmps[j], l[j].from)
			}
			a.warn(T("Not renamed: ") + why(err))
			return
		}
	}
	for i, p := range l {
		if err := os.Rename(tmps[i], p.to); err != nil {
			if tmps[i] != p.from {
				os.Rename(tmps[i], p.from)
			}
			a.warn(filepath.Base(p.from) + ": " + why(err))
			continue
		}
		rec.moved = append(rec.moved, p)
		for t, ps := range a.cfg.Tagged {
			for k := range ps {
				if ps[k] == p.from {
					a.cfg.Tagged[t][k] = p.to
				}
			}
		}
	}
	if rec.empty() {
		a.reload()
		return
	}
	a.pushRec(rec)
	a.flashRec(rec)
	a.reload()
	if len(rec.moved) == 1 {
		a.say(T("Renamed to ")+filepath.Base(rec.moved[0].to), T("Undo"), a.doUndo)
	} else {
		a.say(fmt.Sprintf(T("Renamed %d items"), len(rec.moved)), T("Undo"), a.doUndo)
	}
}

func (a *App) chmod(e *Entry, m os.FileMode) {
	if e.arc || e.trash != nil {
		return
	}
	fi, err := os.Stat(e.path)
	if err == nil {
		err = os.Chmod(e.path, m)
	}
	if err != nil {
		a.warn(T("Permissions not changed: ") + why(err))
		return
	}
	a.pushRec(&Record{label: T("permissions of ") + e.name, modes: []modeRec{{e.path, fi.Mode()}}})
	e.mode = e.mode&^(os.ModePerm|os.ModeSetuid|os.ModeSetgid|os.ModeSticky) | m
	e.kind = kindOf(e)
}

func (a *App) toggleTag(l []*Entry, tag string) {
	add := false
	for _, e := range l {
		if !contains(e.tags, tag) {
			add = true
		}
	}
	for _, e := range l {
		if e.arc || e.trash != nil {
			continue
		}
		var n []string
		for _, t := range e.tags {
			if t != tag {
				n = append(n, t)
			}
		}
		if add {
			n = append(n, tag)
		}
		var names []string
		for _, t := range n {
			names = append(names, T(t))
		}
		if err := setX(e.path, xTags, strings.Join(names, ",")); err != nil {
			a.warn(T("Tag not saved: ") + why(err))
			return
		}
		e.tags = n
		var idx []string
		for _, p := range a.cfg.Tagged[tag] {
			if p != e.path {
				idx = append(idx, p)
			}
		}
		if add {
			idx = append(idx, e.path)
		}
		a.cfg.Tagged[tag] = idx
	}
}
func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (a *App) toggleBookmark(path string) {
	for i, b := range a.cfg.Bookmarks {
		if b == path {
			a.cfg.Bookmarks = append(a.cfg.Bookmarks[:i], a.cfg.Bookmarks[i+1:]...)
			a.say(T("Bookmark removed"), "", nil)
			a.refreshSide()
			return
		}
	}
	a.cfg.Bookmarks = append(a.cfg.Bookmarks, path)
	a.say(T("Bookmarked: ")+filepath.Base(path), "", nil)
	a.refreshSide()
}

func (a *App) toggleExpand(p *Pane, e *Entry) {
	if e == nil || !e.isDir || e.trash != nil {
		return
	}
	from := map[string]Rect{}
	var er Rect
	for _, v := range p.vis {
		from[v.e.path] = v.r
		if v.e == e {
			er = v.r
		}
	}
	if _, ok := p.open[e.path]; ok {
		for k := range p.open {
			if inside(k, e.path) {
				delete(p.open, k)
			}
		}
	} else {
		l, err := listLoc(e.path)
		if err != nil {
			a.warn(T("Cannot open it: ") + why(err))
			return
		}
		p.open[e.path] = l
		for _, c := range l {
			from[c.path] = er
			if c.isDir && len(l) < 300 {
				c.nItems = countDir(c.path)
			}
		}
	}
	a.refilter(p)
	if p.tr != nil {
		p.tr.from = from
	}
}

// ---- shared previews

func (a *App) preview(e *Entry) *Preview {
	pv := a.pv[e.path]
	if pv != nil && (!pv.ready || pv.stamp.Equal(e.mtime)) {
		pv.used = a.now
		return pv
	}
	if len(a.pv) > 400 {
		for k, v := range a.pv {
			if v.ready && a.now.Sub(v.used) > 5*time.Second {
				delete(a.pv, k)
			}
		}
	}
	n := &Preview{used: a.now}
	a.pv[e.path] = n
	c := *e
	go func() {
		a.pvSem <- true
		r := makePreview(&c)
		<-a.pvSem
		a.post(func() {
			r.used = a.now
			a.pv[c.path] = r
			for k := range a.pix {
				if strings.HasPrefix(k, "i:"+c.path+":") {
					delete(a.pix, k)
				}
			}
		})
	}()
	if pv != nil {
		return pv
	}
	return n
}

func (a *App) cachePix(k string, fn func() *Pic) *Pic {
	if p, ok := a.pix[k]; ok {
		return p
	}
	if len(a.pix) > 1500 {
		a.pix = map[string]*Pic{}
	}
	p := fn()
	a.pix[k] = p
	return p
}
func (a *App) imgPix(path string, im *image.RGBA, w, h int) *Pic {
	cw, ch := a.cell()
	return a.cachePix(fmt.Sprintf("i:%s:%d:%d:%p", path, w, h, im), func() *Pic { return photoPic(im, w*cw, h*ch) })
}

// ---- sidebar

type Side struct {
	label, sym, loc string
	head            bool
	col             Color
	used            float64
	bar             bool
	dev             string
	rem             bool
	bm              bool
	look            string
}

type xdgDir struct{ label, sym, path string }

var xdgSeen atomic.Pointer[[]xdgDir]

// xdgDirs: the user's standard folders, as read last.
func xdgDirs() []xdgDir {
	if l := xdgSeen.Load(); l != nil {
		return *l
	}
	return readXDG()
}
func readXDG() (out []xdgDir) {
	conf := map[string]string{}
	d := os.Getenv("XDG_CONFIG_HOME")
	if d == "" {
		d = filepath.Join(home, ".config")
	}
	b, _ := os.ReadFile(filepath.Join(d, "user-dirs.dirs"))
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if ok {
			conf[strings.TrimSuffix(strings.TrimPrefix(k, "XDG_"), "_DIR")] = strings.Replace(strings.Trim(v, `"`), "$HOME", home, 1)
		}
	}
	for _, x := range [][3]string{{"DESKTOP", "Desktop", "desktop"}, {"DOCUMENTS", "Documents", "document"}, {"DOWNLOAD", "Downloads", "download"},
		{"PICTURES", "Pictures", "picture"}, {"MUSIC", "Music", "music"}, {"VIDEOS", "Videos", "video"}} {
		for _, c := range []string{conf[x[0]], filepath.Join(home, x[1]), filepath.Join(home, italian[x[1]]), filepath.Join(home, map[string]string{"VIDEOS": "Movies"}[x[0]])} {
			if fi, err := os.Stat(c); c != "" && filepath.Clean(c) != home && err == nil && fi.IsDir() {
				out = append(out, xdgDir{x[1], x[2], filepath.Clean(c)})
				break
			}
		}
	}
	xdgSeen.Store(&out)
	return
}

func (a *App) refreshSide() {
	bms := append([]string(nil), a.cfg.Bookmarks...)
	go func() {
		s := []Side{{label: T("Places"), head: true}, {label: T("Home"), sym: "home", loc: home, look: getxattr(home, xIcon)}}
		for _, d := range readXDG() {
			s = append(s, Side{label: T(d.label), sym: d.sym, loc: d.path, look: getxattr(d.path, xIcon)})
		}
		s = append(s, Side{label: T("Recent"), sym: "clock", loc: lRecent})
		s = append(s, Side{label: T("Trash"), sym: "trash", loc: lTrash})
		s = append(s, Side{label: T("Bookmarks"), head: true})
		if len(bms) == 0 {
			s = append(s, Side{label: T("Add here"), sym: "star", loc: lAddBook})
		} else {
			for _, b := range bms {
				s = append(s, Side{label: filepath.Base(b), sym: "bookmark", loc: b, bm: true, look: getxattr(b, xIcon)})
			}
		}
		s = append(s, Side{label: T("Drives"), head: true})
		for _, m := range mounts() {
			u := 0.0
			if m.total > 0 {
				u = 1 - float64(m.free)/float64(m.total)
			}
			s = append(s, Side{label: m.label, sym: map[bool]string{true: "usb", false: "drive"}[m.removable], loc: m.path, bar: m.total > 0, used: u, dev: m.dev, rem: m.removable})
		}
		for _, d := range unmounted() {
			s = append(s, Side{label: d.label, sym: "usb", dev: d.dev, rem: true})
		}
		a.post(func() {
			s = append(s, Side{label: T("Tags"), head: true})
			for _, t := range tagNames {
				s = append(s, Side{label: T(t), loc: "tag:" + t, col: 1})
			}
			a.side = s
			a.sideFocus = min(a.sideFocus, len(s)-1)
		})
	}()
}

func (a *App) mount(dev string, on bool) {
	go func() {
		where, s, err := mountDrive(dev, on)
		a.post(func() {
			if err != nil {
				if s == "" {
					s = err.Error()
				}
				a.warn(T("Drive: ") + s)
				return
			}
			a.refreshSide()
			if on {
				if where != "" {
					a.goTo(a.pane(), where, "jump")
				}
			} else {
				a.say(T("You can unplug the drive now"), "", nil)
			}
		})
	}()
}

// ---- main loop

func (a *App) tryQuit() {
	for i, t := range a.tabs {
		if tm, ok := t.stage.(*Term); ok && !tm.done && (tm.vim || a.tabs[a.tab] == t) {
			a.setTab(i)
			a.push(&Ask{title: T("Something is still open: ") + a.tabName(t), lines: []string{T("What is not saved would be lost.")}, btns: []Btn{{T("Stay"), nil, false}, {T("Quit anyway"), func() { t.stage.kill(); tm.done = true; a.tryQuit() }, true}}})
			return
		}
	}
	for _, t := range a.tasks {
		if !t.finished {
			a.push(&Ask{title: T("A task is still running"), lines: []string{t.title}, btns: []Btn{{T("Stay"), nil, false}, {T("Stop it and quit"), func() {
				for _, t := range a.tasks {
					t.cancel()
				}
				a.quit = true
			}, true}}})
			return
		}
	}
	a.quit = true
}

// space reads free space in the background: a stalled network drive must not freeze the screen.
func (a *App) space(loc string) (uint64, uint64) {
	d, ok := a.disk[loc]
	if !ok || a.now.Sub(a.diskAt) > 4*time.Second {
		a.diskAt = a.now
		if !ok {
			if len(a.disk) > 200 || a.disk == nil {
				a.disk = map[string][2]uint64{}
			}
			a.disk[loc] = d
		}
		go func() {
			t, f := diskSpace(loc)
			a.post(func() { a.disk[loc] = [2]uint64{t, f} })
		}()
	}
	return d[0], d[1]
}

func (a *App) watch() {
	type w struct {
		p   *Pane
		loc string
		st  time.Time
	}
	var l []w
	for _, p := range a.tabs[a.tab].panes {
		if p != nil && isReal(p.loc) && !p.loading && p.tr == nil {
			l = append(l, w{p, p.loc, p.stamp})
		}
	}
	go func() {
		for _, x := range l {
			fi, err := os.Stat(x.loc)
			if err == nil && fi.ModTime().Equal(x.st) {
				continue
			}
			a.post(func() {
				if x.p.loc == x.loc && x.p.stamp.Equal(x.st) && len(a.modals) == 0 && a.drag == nil {
					a.goTo(x.p, x.loc, "morph")
				}
			})
		}
	}()
}

func (a *App) loop() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	a.dirty = true
	n := 0
	frame := 16 * time.Millisecond
	slow := time.NewTimer(time.Hour)
	defer slow.Stop()
	for !a.quit {
		if a.dirty || a.again {
			if d := frame - time.Since(a.last); d > 0 && a.again {
				select {
				case ev := <-a.win.events:
					a.event(ev)
				case fn := <-a.posts:
					a.now = time.Now()
					fn()
				case <-time.After(d):
				}
			}
			if time.Since(a.last) >= frame || !a.again {
				a.frame()
				if a.slow && !a.win.hidden.Load() {
					slow.Reset(max(time.Millisecond, 33*time.Millisecond-time.Since(a.last)))
				}
			}
			a.drain()
			continue
		}
		select {
		case ev := <-a.win.events:
			a.event(ev)
		case fn := <-a.posts:
			a.now = time.Now()
			fn()
		case <-tick.C:
			a.now = time.Now()
			a.watch()
			a.watchSystem()
			if n++; n%5 == 0 {
				a.refreshSide()
			}
		case <-slow.C:
			a.now = time.Now()
		}
		a.dirty = true
		a.drain()
	}
}
func (a *App) drain() {
	for i := 0; i < 200; i++ {
		select {
		case ev := <-a.win.events:
			a.event(ev)
		case fn := <-a.posts:
			a.now = time.Now()
			fn()
		default:
			return
		}
		a.dirty = true
	}
}
func (a *App) frame() {
	a.now = time.Now()
	a.dt = math.Min(.034, a.now.Sub(a.last).Seconds())
	a.last = a.now
	a.again, a.dirty, a.slow, a.videoOn = false, false, false, false
	a.w, a.h = a.win.grid()
	a.buf = newBuf(a.w, a.h, a.th.bg)
	a.draw()
	a.win.setTitle(a.tabName(a.tabs[a.tab]) + " – verso")
	a.win.present(a.buf)
	if a.videoOn {
		a.win.showVideo(a.videoAt[0], a.videoAt[1])
	} else {
		a.win.hideVideo()
	}
}
