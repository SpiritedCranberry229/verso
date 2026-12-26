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

var viewNames = []string{"icone", "compatta", "elenco", "colonne", "galleria", "mappa"}
var viewGlyph = []string{"▦", "▤", "≡", "▥", "▣", "◫"}

type Visit struct {
	N    float64
	Last int64
}
type Config struct {
	Advanced, Hidden, Transparent, NoSide, Info bool
	Welcomed                                    bool
	Theme                                       string
	Anim                                        int // 0 spente, 1 veloci, 2 normali, 3 lente
	Zoom                                        int
	BaseView, AdvView                           View
	Sort                                        string
	Desc                                        bool
	Bookmarks                                   []string
	Tabs                                        []string
	Visits                                      map[string]Visit
	Recent                                      []string
	Tagged                                      map[string][]string
	CmdHist                                     []string
	Text, WinW, WinH                            int  // finestra: dimensione del testo e misure
	NoCraft                                     bool // non preferire le app ArtCraft
}

func cfgPath() string {
	d := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".config")
	}
	return filepath.Join(d, "verso", "config.json")
}
func loadConfig() Config {
	c := Config{Theme: "inchiostro", Anim: 2, Zoom: 1, AdvView: VList, Sort: "nome", Info: true}
	b, err := os.ReadFile(cfgPath())
	if err == nil && json.Unmarshal(b, &c) != nil {
		os.Rename(cfgPath(), cfgPath()+".rotto")
	}
	if c.Visits == nil {
		c.Visits = map[string]Visit{}
	}
	if c.Tagged == nil {
		c.Tagged = map[string][]string{}
	}
	c.Zoom, c.Anim = max(0, min(3, c.Zoom)), max(0, min(3, c.Anim))
	c.BaseView, c.AdvView = max(0, min(VMap, c.BaseView)), max(0, min(VMap, c.AdvView))
	return c
}
func (a *App) save() {
	a.cfg.Tabs = nil
	for _, t := range a.tabs {
		if l := t.pane().loc; strings.HasPrefix(l, "/") {
			a.cfg.Tabs = append(a.cfg.Tabs, l)
		}
	}
	b, _ := json.MarshalIndent(a.cfg, "", " ")
	os.MkdirAll(filepath.Dir(cfgPath()), 0o700)
	tmp := cfgPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, cfgPath())
	}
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
	path   string // cartella protagonista
	oldV   View
	empty  bool
	here   map[string]bool // elementi ancora presenti, calcolato una volta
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
}

func (t *Tab) pane() *Pane { return t.panes[t.active] }

type Hot struct {
	r     Rect
	tip   string
	click func(Event)
	right func(Event)
	wheel func(int)
	drop  string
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
	ext   bool // arriva da un'altra applicazione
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
	term      *Term
	buf       *Buf
	paint     Painter
	th        *Theme
	cfg       Config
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
	input     *Field // ricerca o percorso in modifica
	toasts    []*Toast
	tasks     []*Task
	undo      []*Record
	redo      []*Record
	clip      []string
	cut       bool
	pv        map[string]*Preview
	pvSem     chan bool
	pix       map[string]*Pix
	sizes     map[string]int64
	sizing    map[string]bool
	flash     map[string]time.Time
	side      []Side
	sideFocus int // -1 = no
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
	pending   string // primo tasto di una sequenza (g…)
	chooser   string
	cdFile    string
	tabAt     time.Time
	tabDir    int
	compared  map[string]Color
	disk      map[string][2]uint64
	diskAt    time.Time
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

// ms trasforma una durata nominale secondo la velocità scelta.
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

// spring avvicina dolcemente un valore al suo obiettivo.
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
	if len(a.tabs) == 1 {
		a.tryQuit()
		return
	}
	for _, p := range a.tabs[i].panes {
		if p != nil && p.cancel != nil {
			p.cancel()
		}
	}
	a.tabs = append(a.tabs[:i], a.tabs[i+1:]...)
	if a.tab >= i && a.tab > 0 {
		a.tab--
	}
	a.tabAt, a.tabDir = a.now, -1
}
func (a *App) setTab(i int) {
	if i < 0 || i >= len(a.tabs) || i == a.tab {
		return
	}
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

// ---- elenchi e luoghi

const (
	lTrash  = "cestino:"
	lRecent = "recenti:"
)

func isReal(loc string) bool { return strings.HasPrefix(loc, "/") }

func (a *App) locName(loc string) string {
	switch {
	case loc == lTrash:
		return "Cestino"
	case loc == lRecent:
		return "Recenti"
	case strings.HasPrefix(loc, "tag:"):
		return "Etichetta " + loc[4:]
	case strings.HasPrefix(loc, "cerca:"):
		_, q, _ := strings.Cut(loc[6:], "\x00")
		return "Cerca: " + q
	case strings.HasPrefix(loc, "doppi:"):
		return "Doppioni in " + filepath.Base(loc[6:])
	case strings.HasPrefix(loc, "arc:"):
		f, in := arcSplit(loc)
		if in != "" {
			return filepath.Base(in)
		}
		return filepath.Base(f)
	case loc == home:
		return "Home"
	case loc == "/":
		return "Sistema"
	}
	return filepath.Base(loc)
}

func listLoc(loc string) ([]*Entry, error) {
	if strings.HasPrefix(loc, "arc:") {
		return arcList(loc)
	}
	if loc == lTrash {
		return trashList(), nil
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
	if strings.HasPrefix(loc, "cerca:") {
		r, _, _ := strings.Cut(loc[6:], "\x00")
		return r
	}
	if strings.HasPrefix(loc, "doppi:") {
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
}

// goTo naviga; how: enter, leave, jump, morph (ricarica), hist (non tocca la cronologia)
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
	live := strings.HasPrefix(loc, "cerca:") || strings.HasPrefix(loc, "doppi:")
	if live && how == "morph" {
		// i risultati non si ricalcolano: si tolgono solo i file spariti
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
			if how == "morph" && errors.Is(r.err, os.ErrNotExist) { // la cartella è stata eliminata altrove
				up := parentLoc(loc)
				for isReal(up) && up != "/" && !exists(up) {
					up = filepath.Dir(up)
				}
				a.goTo(p, up, "leave")
				return
			}
			a.warn("Non posso aprire " + a.locName(loc) + ": " + why(r.err))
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
		p.cancel = cancel
		a.arrive(p, loc, how, r, ctx)
	}
	select {
	case r := <-ch:
		done(r)
	case <-time.After(70 * time.Millisecond):
		p.loading = true
		go func() { r := <-ch; a.post(func() { done(r) }) }()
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
				tr.origin, tr.path = o.r, o.e.path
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
	if q, ok := strings.CutPrefix(loc, "cerca:"); ok {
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
	if root, ok := strings.CutPrefix(loc, "doppi:"); ok {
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
						a.say(fmt.Sprintf("I doppioni occupano %s di troppo", human(waste)), "", nil)
					}
				}
			})
		}()
	}
}

// background riempie con calma: numero di elementi, stato git, dimensioni.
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

// measure calcola le dimensioni reali delle cartelle in vista.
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
				if p.view == VMap || a.cfg.Sort == "dimensione" {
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

// rebuild applica filtro, ordine e cartelle espanse.
func (p *Pane) rebuild(a *App) {
	q := parseQuery(p.query)
	keepOrder := strings.HasPrefix(p.loc, "doppi:") || p.loc == lRecent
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
		if !keepOrder || a.cfg.Sort != "nome" {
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
	for k := range p.sel { // mai agire su file che non si vedono
		if !vis[k] {
			delete(p.sel, k)
		}
	}
	if p.cur < 0 && len(p.items) > 0 {
		p.cur = max(0, min(n, len(p.items)-1))
	}
	p.follow = true
}

// morph: ogni elemento scivola dalla vecchia posizione alla nuova.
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
		a.cfg.Sort, a.cfg.Desc = by, by == "dimensione" || by == "data"
	}
	if by == "dimensione" && a.cfg.Advanced && isReal(a.pane().loc) {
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
		a.say("Modalità base: clic, doppio clic, pulsanti. Tab gira il file.", "", nil)
	} else {
		a.say("Modalità avanzata: tasti rapidi attivi, premi ? per vederli", "", nil)
	}
	a.save()
}

// ---- navigazione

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
		a.warn(a.locName(loc) + " non esiste più")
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
	case e.isDir:
		if e.arc {
			a.goTo(p, e.path, "enter")
		} else {
			a.goTo(p, e.path, "enter")
		}
	case e.arc:
		a.showCard(p, e, false)
	case browsable(e.name) && e.kind != KExec:
		a.goTo(p, "arc:"+e.path+"!", "enter")
	default:
		a.openFile(e)
	}
}

func graphical() bool { return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" }

func editorCmd() []string {
	for _, v := range []string{os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if f := strings.Fields(v); len(f) > 0 {
			return f
		}
	}
	for _, e := range []string{"nano", "micro", "nvim", "vim", "vi"} {
		if _, err := exec.LookPath(e); err == nil {
			return []string{e}
		}
	}
	return nil
}
func (a *App) edit(paths ...string) {
	ed := editorCmd()
	if ed == nil {
		a.warn("Nessun editor trovato: imposta la variabile EDITOR")
		return
	}
	a.foreground(append(append([]string{}, ed...), paths...), "")
	a.reload()
}

// foreground lascia il terminale a un altro programma e poi torna.
func (a *App) foreground(argv []string, note string) {
	dir := home
	if isReal(a.pane().loc) {
		dir = a.pane().loc
	}
	if a.term.win != nil {
		a.inTerminal(dir, argv, false)
		return
	}
	var err error
	a.term.suspend(func() {
		if note != "" {
			fmt.Println(note)
		}
		c := exec.Command(argv[0], argv[1:]...)
		c.Dir, c.Stdin, c.Stdout, c.Stderr = dir, os.Stdin, os.Stdout, os.Stderr
		err = c.Run()
	})
	a.paint.prev = nil
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		a.warn("Non parte: " + err.Error())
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
	textual := e.kind == KText || e.kind == KCode || e.kind == KConfig
	if e.kind == KBroken {
		a.warn("Il collegamento punta a " + e.target + ", che non esiste")
		return
	}
	if e.kind == KExec && e.mode&0o111 != 0 {
		lines, run := []string{"È un programma. Partirà in questo terminale", "e alla fine tornerai qui."}, func() { a.foreground([]string{e.path}, ""); a.reload() }
		if a.term.win != nil {
			lines, run = []string{"È un programma. Partirà in una finestra", "di terminale."}, func() { a.inTerminal(filepath.Dir(e.path), []string{e.path}, true) }
		}
		a.push(&Ask{title: "Eseguire " + e.name + "?", lines: lines,
			btns: []Btn{{"Esegui", run, false}, {"Mostra i dettagli", func() { a.showCard(a.pane(), e, true) }, false}, {"Annulla", nil, false}}})
		return
	}
	if textual && (a.cfg.Advanced || !graphical()) {
		a.edit(e.path)
		return
	}
	if graphical() {
		if c := a.craftFor(e); c != nil {
			if err := a.detach(c.argv...); err == nil {
				a.say("Apro "+e.name+" con "+c.name, "", nil)
				return
			}
		}
		if _, err := exec.LookPath("xdg-open"); err == nil {
			if err := a.detach("xdg-open", e.path); err == nil {
				a.say("Apro "+e.name, "", nil)
				return
			}
		}
	}
	a.showCard(a.pane(), e, false)
}

func (a *App) reload() {
	t := a.tabs[a.tab]
	for _, p := range t.panes {
		if p != nil && p.loc != "" {
			a.goTo(p, p.loc, "morph")
		}
	}
}

// ---- messaggi e operazioni

func (a *App) say(s, act string, fn func()) {
	life := 3.2
	if act == "Annulla" { // il pulsante vale solo per l'ultima operazione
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
			if rec != nil && !rec.empty() && t.op != "annulla" {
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
					a.say("Interrotto. Quanto già fatto resta", "Annulla", a.doUndo)
				} else {
					a.say("Interrotto", "", nil)
				}
			case len(t.errs) > 0:
				m := t.errs[0]
				if len(t.errs) > 1 {
					m += fmt.Sprintf(" (e altri %d problemi)", len(t.errs)-1)
				}
				a.warn(m)
			case okMsg != "":
				if rec != nil && !rec.empty() && t.op != "annulla" {
					a.say(okMsg, "Annulla", a.doUndo)
				} else {
					a.say(okMsg, "", nil)
				}
			}
		})
	}()
}
func (a *App) staleUndo() {
	for _, t := range a.toasts {
		if t.act == "Annulla" {
			t.act, t.fn = "", nil
			t.life = min(t.life, a.now.Sub(t.start).Seconds()+.3)
		}
	}
}
func (a *App) doUndo() {
	a.staleUndo()
	if len(a.undo) == 0 {
		a.say("Niente da annullare", "", nil)
		return
	}
	r := a.undo[len(a.undo)-1]
	a.undo = a.undo[:len(a.undo)-1]
	t := newTask("annulla", "Annullo: "+r.label)
	a.run(t, "Annullato: "+r.label, func() *Record { return t.invert(r) }, func(n *Record) {
		if n != nil && !n.empty() {
			a.redo = append(a.redo, n)
		}
	})
}
func (a *App) doRedo() {
	if len(a.redo) == 0 {
		a.say("Niente da ripetere", "", nil)
		return
	}
	r := a.redo[len(a.redo)-1]
	a.redo = a.redo[:len(a.redo)-1]
	t := newTask("annulla", "Ripeto: "+r.label)
	a.run(t, "Ripetuto: "+r.label, func() *Record { return t.invert(r) }, func(n *Record) {
		if n != nil && !n.empty() {
			a.undo = append(a.undo, n)
		}
	})
}

func nameOf(l []string) string {
	if len(l) == 1 {
		return filepath.Base(l[0])
	}
	return plural(len(l), "elemento", "elementi")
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
		a.warn("Qui dentro non si può scrivere")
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
		t := newTask("estrai", "Estraggo da "+filepath.Base(file))
		a.run(t, "Estratto in "+a.locName(dir), func() *Record { return t.extractSome(file, dir, only, strip) }, a.flashRec)
	}
	if len(real) == 0 {
		return
	}
	verb, done, op := "Copio ", "Copiato: ", "copia"
	if move {
		verb, done, op = "Sposto ", "Spostato: ", "sposta"
	}
	start := func(pol Policy) {
		t := newTask(op, verb+nameOf(real)+" in "+a.locName(dir))
		a.run(t, done+nameOf(real)+" in "+a.locName(dir), func() *Record { return t.transfer(real, dir, move, pol) }, a.flashRec)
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
	lines := []string{"In " + a.locName(dir) + " c'è già:"}
	for i, s := range c {
		if i == 5 {
			lines = append(lines, fmt.Sprintf("e altri %d", len(c)-5))
			break
		}
		lines = append(lines, "  "+filepath.Base(s))
	}
	lines = append(lines, "", "Ciò che viene sostituito finisce nel cestino.")
	b := []Btn{{"Tieni entrambi", func() { start(KeepBoth) }, false}, {"Sostituisci", func() { start(Replace) }, true}, {"Salta", func() { start(Skip) }, false}}
	if dirs {
		b = append(b[:1], append([]Btn{{"Unisci", func() { start(Merge) }, false}}, b[1:]...)...)
	}
	a.push(&Ask{title: plural(len(c), "nome già presente", "nomi già presenti"), lines: lines, btns: append(b, Btn{"Annulla", nil, false})})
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
		a.warn("Dagli archivi si può solo copiare")
		return
	}
	if l[0].trash != nil {
		a.warn("Prima ripristina i file dal cestino")
		return
	}
	a.clip, a.cut = paths(l), cut
	if cut {
		a.say("Tagliato: "+nameOf(a.clip)+". Vai dove vuoi e incolla", "", nil)
	} else {
		a.say("Copiato: "+nameOf(a.clip), "", nil)
	}
	for _, p := range a.clip {
		a.flash[p] = a.now
	}
}
func (a *App) doPaste() {
	if len(a.clip) == 0 {
		a.say("Appunti vuoti: prima copia qualcosa", "", nil)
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
		a.warn("Gli archivi si possono solo leggere")
		return
	}
	t := newTask("cestina", "Cestino "+nameOf(l))
	t.nTotal.Store(int64(len(l)))
	a.run(t, "Nel cestino: "+nameOf(l), func() *Record {
		rec := &Record{label: "cestina " + nameOf(l)}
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
	a.push(&Ask{title: "Eliminare per sempre " + nameOf(paths(l)) + "?", lines: []string{"Non passa dal cestino e non si può annullare."},
		btns: []Btn{{"Annulla", nil, false}, {"Elimina per sempre", func() {
			t := newTask("elimina", "Elimino "+nameOf(paths(l)))
			t.nTotal.Store(int64(len(l)))
			a.run(t, "Eliminato: "+nameOf(paths(l)), func() *Record {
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
	t := newTask("annulla", "Ripristino")
	a.run(t, "Ripristinato: "+plural(len(l), "elemento", "elementi"), func() *Record {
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
	l := trashList()
	if len(l) == 0 {
		a.say("Il cestino è già vuoto", "", nil)
		return
	}
	a.doDelete(l)
}

func badName(n string) string {
	switch {
	case strings.TrimSpace(n) == "":
		return "Scrivi un nome"
	case strings.ContainsAny(n, "/\x00"):
		return "Il nome non può contenere /"
	case n == "." || n == "..":
		return "Questo nome è riservato"
	case len(n) > 255:
		return "Nome troppo lungo"
	}
	return ""
}
func (a *App) create(name string, dir bool) {
	p := a.pane()
	if !isReal(p.loc) {
		a.warn("Qui dentro non si può creare nulla")
		return
	}
	full := filepath.Join(p.loc, name)
	if badName(filepath.Base(name)) != "" || !inside(full, p.loc) || full == p.loc {
		a.warn("Nome non valido")
		return
	}
	if exists(full) {
		a.warn(name + " esiste già")
		return
	}
	top := full // la prima cartella nuova: annullare toglie tutto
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
		a.warn("Non creato: " + why(err))
		return
	}
	a.pushRec(&Record{label: "crea " + name, created: []string{top}})
	p.want = top
	a.reload()
	a.say("Creato: "+name, "Annulla", a.doUndo)
}
func (a *App) pushRec(r *Record) { a.undo, a.redo = append(a.undo, r), nil }

// rename rinomina più file insieme passando da nomi provvisori, così a→b e b→a funziona.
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
			a.warn(filepath.Base(p.to) + " esiste già")
			return
		}
		dst[p.to] = true
	}
	if len(l) == 0 {
		return
	}
	rec := &Record{label: "rinomina " + nameOf([]string{l[0].to})}
	if len(l) > 1 {
		rec.label = "rinomina " + plural(len(l), "elemento", "elementi")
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
			a.warn("Non rinominato: " + why(err))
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
		a.say("Rinominato in "+filepath.Base(rec.moved[0].to), "Annulla", a.doUndo)
	} else {
		a.say(fmt.Sprintf("Rinominati %d elementi", len(rec.moved)), "Annulla", a.doUndo)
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
		a.warn("Permessi non cambiati: " + why(err))
		return
	}
	a.pushRec(&Record{label: "permessi di " + e.name, modes: []modeRec{{e.path, fi.Mode()}}})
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
		if err := setX(e.path, xTags, strings.Join(n, ",")); err != nil {
			a.warn("Etichetta non salvata: " + why(err))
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
			a.say("Tolto dai preferiti", "", nil)
			a.refreshSide()
			return
		}
	}
	a.cfg.Bookmarks = append(a.cfg.Bookmarks, path)
	a.say("Aggiunto ai preferiti: "+filepath.Base(path), "", nil)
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
			a.warn("Non posso aprirla: " + why(err))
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

// ---- anteprime condivise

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

func (a *App) cachePix(k string, fn func() *Pix) *Pix {
	if p, ok := a.pix[k]; ok {
		return p
	}
	if len(a.pix) > 3000 {
		a.pix = map[string]*Pix{}
	}
	p := fn()
	a.pix[k] = p
	return p
}
func (a *App) imgPix(path string, im *image.RGBA, w, h int, cover bool) *Pix {
	return a.cachePix(fmt.Sprintf("i:%s:%d:%d:%v", path, w, h, cover), func() *Pix { return imagePix(im, w, h, cover) })
}

// ---- barra laterale

type Side struct {
	label, glyph, loc string
	head              bool
	col               Color
	used              float64
	bar               bool
	dev               string
	rem               bool
	bm                bool
}

func xdgDirs() (out [][3]string) {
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
	for _, x := range [][4]string{{"DESKTOP", "Scrivania", "Desktop", "▭ "}, {"DOCUMENTS", "Documenti", "Documents", "▐▙"}, {"DOWNLOAD", "Scaricati", "Downloads", "↓ "},
		{"PICTURES", "Immagini", "Pictures", "◢◣"}, {"MUSIC", "Musica", "Music", "♪ "}, {"VIDEOS", "Video", "Videos", "▐▶"}} {
		for _, c := range []string{conf[x[0]], filepath.Join(home, x[1]), filepath.Join(home, x[2])} {
			if fi, err := os.Stat(c); c != "" && filepath.Clean(c) != home && err == nil && fi.IsDir() {
				out = append(out, [3]string{x[1], x[3], filepath.Clean(c)})
				break
			}
		}
	}
	return
}

func (a *App) refreshSide() {
	bms := append([]string(nil), a.cfg.Bookmarks...)
	go func() {
		s := []Side{{label: "Luoghi", head: true}, {label: "Home", glyph: "⌂ ", loc: home}}
		for _, d := range xdgDirs() {
			s = append(s, Side{label: d[0], glyph: d[1], loc: d[2]})
		}
		s = append(s, Side{label: "Recenti", glyph: "◷ ", loc: lRecent})
		s = append(s, Side{label: "Cestino", glyph: "▟▙", loc: lTrash})
		if len(bms) > 0 {
			s = append(s, Side{label: "Preferiti", head: true})
			for _, b := range bms {
				s = append(s, Side{label: filepath.Base(b), glyph: "★ ", loc: b, bm: true})
			}
		}
		s = append(s, Side{label: "Dischi", head: true})
		for _, m := range mounts() {
			u := 0.0
			if m.total > 0 {
				u = 1 - float64(m.free)/float64(m.total)
			}
			s = append(s, Side{label: m.label, glyph: "◍ ", loc: m.path, bar: m.total > 0, used: u, dev: m.dev, rem: m.removable})
		}
		for _, d := range unmounted() {
			s = append(s, Side{label: d.label, glyph: "◌ ", dev: d.dev, rem: true})
		}
		a.post(func() {
			s = append(s, Side{label: "Etichette", head: true})
			for _, t := range tagNames {
				s = append(s, Side{label: t, glyph: "● ", loc: "tag:" + t, col: 1})
			}
			a.side = s
			a.sideFocus = min(a.sideFocus, len(s)-1)
		})
	}()
}

func unmounted() (out []Mount) {
	b := run(2*time.Second, "lsblk", "-J", "-o", "PATH,LABEL,SIZE,MOUNTPOINT,FSTYPE,RM,HOTPLUG")
	var v struct{ Blockdevices []blk }
	if json.Unmarshal(b, &v) != nil {
		return
	}
	var walk func(l []blk)
	walk = func(l []blk) {
		for _, d := range l {
			fs, _ := d.Fstype.(string)
			mp, _ := d.Mountpoint.(string)
			lb, _ := d.Label.(string)
			hot := fmt.Sprint(d.Hotplug) == "true" || fmt.Sprint(d.Hotplug) == "1"
			if fs != "" && mp == "" && hot {
				if lb == "" {
					lb = "Disco " + d.Size
				}
				out = append(out, Mount{dev: d.Path, label: lb})
			}
			walk(d.Children)
		}
	}
	walk(v.Blockdevices)
	return
}

type blk struct {
	Path, Size                         string
	Label, Mountpoint, Fstype, Hotplug any
	Children                           []blk
}

func (a *App) mount(dev string, on bool) {
	verb := "mount"
	if !on {
		verb = "unmount"
	}
	go func() {
		out, err := exec.Command("udisksctl", verb, "--no-user-interaction", "-b", dev).CombinedOutput()
		a.post(func() {
			s := strings.TrimSpace(string(out))
			if err != nil {
				if s == "" {
					s = err.Error()
				}
				a.warn("Disco: " + s)
				return
			}
			a.refreshSide()
			if on {
				if _, p, ok := strings.Cut(s, " at "); ok {
					a.goTo(a.pane(), strings.TrimSuffix(strings.TrimSpace(p), "."), "jump")
				}
			} else {
				a.say("Puoi scollegare il disco", "", nil)
			}
		})
	}()
}

// ---- ciclo principale

func (a *App) tryQuit() {
	for _, t := range a.tasks {
		if !t.finished {
			a.push(&Ask{title: "C'è un'operazione in corso", lines: []string{t.title}, btns: []Btn{{"Resta", nil, false}, {"Interrompi ed esci", func() {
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

// space legge lo spazio libero in sottofondo: un disco di rete fermo non deve bloccare lo schermo.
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
	for !a.quit {
		if a.dirty || a.again {
			if d := frame - time.Since(a.last); d > 0 && a.again {
				select {
				case ev := <-a.term.events:
					a.event(ev)
				case fn := <-a.posts:
					a.now = time.Now()
					fn()
				case <-time.After(d):
				}
			}
			if time.Since(a.last) >= frame || !a.again {
				a.frame()
			}
			a.drain()
			continue
		}
		select {
		case ev := <-a.term.events:
			a.event(ev)
		case fn := <-a.posts:
			a.now = time.Now()
			fn()
		case <-tick.C:
			a.now = time.Now()
			a.watch()
			if n++; n%5 == 0 {
				a.refreshSide()
			}
		}
		a.dirty = true
		a.drain()
	}
}
func (a *App) drain() {
	for i := 0; i < 200; i++ {
		select {
		case ev := <-a.term.events:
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
	a.again, a.dirty = false, false
	a.w, a.h = a.term.size()
	a.buf = newBuf(a.w, a.h, a.th.bg)
	a.draw()
	a.paint.clearBg = 0
	if a.cfg.Transparent {
		a.paint.clearBg = a.th.bg
	}
	if w := a.term.win; w != nil {
		w.setTitle(a.locName(a.pane().loc) + " – verso")
		w.present(a.buf)
		return
	}
	os.Stdout.WriteString(a.paint.paint(a.buf))
}
