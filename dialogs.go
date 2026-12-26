package main

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Modal interface {
	draw(*App)
	key(*App, Event)
}

func (a *App) push(m Modal) { a.modals = append(a.modals, m); a.input = nil }
func (a *App) drop(m Modal) {
	for i, x := range a.modals {
		if x == m {
			a.modals = append(a.modals[:i:i], a.modals[i+1:]...)
			return
		}
	}
}

// ---- campo di testo

type Field struct {
	id   string
	s    []rune
	c    int
	all  bool // testo tutto selezionato: il primo tasto lo sostituisce
	keep int  // quando all, seleziona solo i primi keep caratteri (nome senza estensione)
}

func newField(id, s string) *Field { r := []rune(s); return &Field{id: id, s: r, c: len(r)} }
func (f *Field) str() string       { return string(f.s) }
func (f *Field) set(s string)      { f.s = []rune(s); f.c = len(f.s); f.all = false }
func (f *Field) insert(s string) {
	var r []rune
	for _, x := range s {
		if x >= 32 && x != 127 {
			r = append(r, x)
		}
	}
	if f.all {
		f.s, f.c, f.all = append([]rune{}, f.s[f.keep:]...), 0, false
	}
	f.s = append(f.s[:f.c], append(r, f.s[f.c:]...)...)
	f.c += len(r)
}
func (f *Field) wordLeft() int {
	i := f.c
	for i > 0 && strings.ContainsRune(" /._-", f.s[i-1]) {
		i--
	}
	for i > 0 && !strings.ContainsRune(" /._-", f.s[i-1]) {
		i--
	}
	return i
}
func (f *Field) key(ev Event) bool {
	if ev.kind == "paste" {
		f.insert(strings.Split(ev.text, "\n")[0])
		return true
	}
	if f.all && (ev.key == "backspace" || ev.key == "delete") {
		f.insert("")
		return true
	}
	if ev.text == "" {
		f.all = false
	}
	switch ev.key {
	case "left", "ctrl+b":
		f.c = max(0, f.c-1)
	case "right":
		f.c = min(len(f.s), f.c+1)
	case "home", "ctrl+a":
		f.c = 0
	case "end", "ctrl+e":
		f.c = len(f.s)
	case "ctrl+left", "alt+left":
		f.c = f.wordLeft()
	case "ctrl+right", "alt+right":
		for f.c < len(f.s) && f.s[f.c] == ' ' {
			f.c++
		}
		for f.c < len(f.s) && f.s[f.c] != ' ' {
			f.c++
		}
	case "backspace":
		if f.c > 0 {
			f.s = append(f.s[:f.c-1], f.s[f.c:]...)
			f.c--
		}
	case "delete":
		if f.c < len(f.s) {
			f.s = append(f.s[:f.c], f.s[f.c+1:]...)
		}
	case "ctrl+u":
		f.s, f.c = append([]rune{}, f.s[f.c:]...), 0
	case "ctrl+k":
		f.s = f.s[:f.c]
	case "ctrl+w", "alt+backspace":
		i := f.wordLeft()
		f.s = append(f.s[:i], f.s[f.c:]...)
		f.c = i
	default:
		if ev.text == "" {
			return false
		}
		f.insert(ev.text)
	}
	return true
}
func (f *Field) draw(a *App, r Rect, fg, bg Color) {
	b := a.buf
	b.fill(r, bg)
	off := 0
	for strW(string(f.s[off:f.c])) > r.w-1 {
		off++
	}
	x := r.x
	for i := off; i <= len(f.s) && x < r.x+r.w; i++ {
		ch, w := rune(' '), 1
		if i < len(f.s) {
			ch = f.s[i]
			if w = runeW(ch); w == 0 {
				continue
			}
		}
		cf, cb := fg, bg
		if f.all && i < f.keep {
			cf, cb = onColor(a.th.accent), a.th.accent
		} else if i == f.c {
			cf, cb = bg, fg
		} else if i == len(f.s) {
			break
		}
		b.put(x, r.y, ch, "", cf, cb, 0, w)
		x += w
	}
}

// ---- cornice comune: il foglio si apre dal centro come una busta

func (a *App) sheet(start time.Time, w, h int, title string) (Rect, bool) {
	b, t := a.buf, a.th
	w, h = min(w, a.w-2), min(h, a.h-2)
	k := easeOut(a.prog(start, a.ms(200)))
	b.tint(Rect{0, 0, b.w, b.h}, mix(t.bg, hex(0), .55), .45*k)
	hh := max(1, int(math.Round(float64(h)*k)))
	r := Rect{(a.w - w) / 2, (a.h - hh) / 2, w, hh}
	b.shadow(r)
	b.fill(r, t.panel)
	b.box(r, t.line, t.panel)
	if k < 1 {
		return r, false
	}
	b.text(r.x+3, r.y+1, fit(title, w-6), t.fg, 0, Bold)
	a.hot(r, "", func(Event) {})
	return r, true
}

// ---- domanda con pulsanti

type Btn struct {
	label  string
	fn     func()
	danger bool
}
type Ask struct {
	title string
	lines []string
	btns  []Btn
	sel   int
	start time.Time
}

func (m *Ask) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	w, bw := strW(m.title)+6, 4
	for _, l := range m.lines {
		w = max(w, strW(l)+6)
	}
	for _, x := range m.btns {
		bw += strW(x.label) + 5
	}
	w = max(w, bw+2)
	r, ok := a.sheet(m.start, w, len(m.lines)+6, m.title)
	if !ok {
		return
	}
	b, t := a.buf, a.th
	for i, l := range m.lines {
		b.text(r.x+3, r.y+2+i+1, fit(l, r.w-6), t.dim, 0, 0)
	}
	x := r.x + 3
	y := r.y + r.h - 2
	for i, q := range m.btns {
		s := "  " + q.label + "  "
		br := Rect{x, y, strW(s), 1}
		bg, fg := t.hover, t.fg
		if q.danger {
			fg = t.red
		}
		if a.over(br) {
			m.sel = i
		}
		if i == m.sel {
			bg = t.accent
			if q.danger {
				bg = t.red
			}
			fg = onColor(bg)
		}
		b.text(x, y, s, fg, bg, 0)
		a.hot(br, "", func(Event) { m.fire(a, i) })
		x += br.w + 1
	}
}
func (m *Ask) fire(a *App, i int) {
	a.drop(m)
	if fn := m.btns[i].fn; fn != nil {
		fn()
	}
}
func (m *Ask) key(a *App, ev Event) {
	switch ev.key {
	case "esc", "q":
		a.drop(m)
	case "left", "shift+tab", "h":
		m.sel = (m.sel + len(m.btns) - 1) % len(m.btns)
	case "right", "tab", "l":
		m.sel = (m.sel + 1) % len(m.btns)
	case "enter", "space":
		m.fire(a, m.sel)
	}
}

// ---- richiesta di testo

type Prompt struct {
	title string
	f     *Field
	hint  func(string) string
	ok    func(string)
	btn   string
	start time.Time
}

func (m *Prompt) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	r, ok := a.sheet(m.start, 64, 8, m.title)
	if !ok {
		return
	}
	t := a.th
	m.f.draw(a, Rect{r.x + 3, r.y + 3, r.w - 6, 1}, t.fg, t.hover)
	if m.hint != nil {
		a.buf.text(r.x+3, r.y+4, fit(m.hint(m.f.str()), r.w-6), t.orange, 0, 0)
	}
	x := a.button(r.x+3, r.y+6, m.btn, "", true, func(Event) { m.fire(a) })
	a.button(x+1, r.y+6, "Annulla", "", false, func(Event) { a.drop(m) })
}
func (m *Prompt) fire(a *App) {
	if m.hint != nil && m.hint(m.f.str()) != "" && m.btn != "Applica" {
		return
	}
	a.drop(m)
	m.ok(m.f.str())
}
func (m *Prompt) key(a *App, ev Event) {
	switch ev.key {
	case "esc":
		a.drop(m)
	case "enter":
		m.fire(a)
	default:
		m.f.key(ev)
	}
}

// ---- menu contestuale ed elenchi a scelta

type Item struct {
	label, key string
	fn         func()
	sep        bool
	danger     bool
	mark       bool
	col        Color
}
type Menu struct {
	items  []Item
	x, y   int
	title  string
	sel    int
	off    int
	hover  func(int) // anteprima dal vivo
	cancel func()
	start  time.Time
}

func (m *Menu) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	b, t := a.buf, a.th
	a.hots = append(a.hots, Hot{r: Rect{0, 0, a.w, a.h}, click: func(Event) { m.close(a) }, right: func(Event) { m.close(a) }})
	w := strW(m.title) + 4
	for _, i := range m.items {
		w = max(w, strW(i.label)+strW(i.key)+9)
	}
	vis := min(len(m.items), a.h-4)
	h := vis + 2
	x, y := m.x, m.y
	if x < 0 {
		x, y = (a.w-w)/2, (a.h-h)/2
	}
	x, y = max(0, min(x, a.w-w-1)), max(0, min(y, a.h-h-1))
	k := easeOut(a.prog(m.start, a.ms(140)))
	r := Rect{x, y, w, max(2, int(float64(h)*k))}
	b.shadow(r)
	b.box(r, t.line, t.panel)
	if m.title != "" {
		b.text(x+2, y, " "+m.title+" ", t.dim, t.panel, 0)
	}
	if m.sel < m.off {
		m.off = m.sel
	}
	if m.sel >= m.off+vis {
		m.off = m.sel - vis + 1
	}
	a.hots = append(a.hots, Hot{r: r, wheel: func(d int) { m.move(d) }})
	for j := 0; j < vis && (k >= 1 || j < r.h-2); j++ {
		i := m.off + j
		it := m.items[i]
		ly := y + 1 + j
		if it.sep {
			for q := x + 1; q < x+w-1; q++ {
				b.set(q, ly, '─', t.line, t.panel)
			}
			continue
		}
		ir := Rect{x + 1, ly, w - 2, 1}
		if a.over(ir) && a.now.Sub(a.moveAt) < 100*time.Millisecond && m.sel != i {
			m.sel = i
			if m.hover != nil {
				m.hover(i)
			}
		}
		bg, fg := t.panel, t.fg
		if it.danger {
			fg = t.red
		}
		if it.fn == nil {
			fg = t.dim
		}
		if i == m.sel {
			bg = t.hover
			b.fill(ir, bg)
			b.set(ir.x, ly, '▌', t.accent, bg)
		}
		if it.mark {
			b.set(x+2, ly, '✓', t.accent, bg)
		}
		lx := x + 4
		if it.col != 0 {
			lx = b.text(lx, ly, "● ", it.col, bg, 0)
		}
		b.text(lx, ly, it.label, fg, bg, 0)
		b.right(x+w-2, ly, it.key, t.dim, bg, 0)
		if it.fn != nil {
			a.hot(ir, "", func(Event) { a.drop(m); it.fn() })
		}
	}
}
func (m *Menu) close(a *App) {
	a.drop(m)
	if m.cancel != nil {
		m.cancel()
	}
}
func (m *Menu) move(d int) {
	for i := m.sel + d; i >= 0 && i < len(m.items); i += d {
		if !m.items[i].sep {
			m.sel = i
			if m.hover != nil {
				m.hover(i)
			}
			return
		}
	}
}
func (m *Menu) key(a *App, ev Event) {
	switch ev.key {
	case "esc", "q", "left":
		m.close(a)
	case "down", "j", "tab":
		m.move(1)
	case "up", "k", "shift+tab":
		m.move(-1)
	case "home":
		m.sel = 0
	case "end":
		m.sel = len(m.items) - 1
	case "enter", "space", "right":
		if fn := m.items[m.sel].fn; fn != nil {
			a.drop(m)
			fn()
		}
	default:
		for d := 1; d <= len(m.items) && ev.text != ""; d++ { // lettera iniziale
			i := (m.sel + d) % len(m.items)
			if !m.items[i].sep && strings.HasPrefix(strings.ToLower(m.items[i].label), strings.ToLower(ev.text)) {
				m.sel = i
				if m.hover != nil {
					m.hover(i)
				}
				return
			}
		}
	}
}

// ---- operazioni in corso: i fogli volano da una cartella all'altra

type Tasks struct{ start time.Time }

func (m *Tasks) key(a *App, ev Event) {
	if ev.key == "esc" || ev.key == "q" || ev.key == "enter" {
		a.drop(m)
	}
}
func (m *Tasks) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	r, ok := a.sheet(m.start, 76, min(30, a.h-4), "Operazioni")
	if !ok {
		return
	}
	b, t := a.buf, a.th
	c := Rect{r.x + r.w - 4, r.y + 1, 3, 1}
	b.set(c.x+1, c.y, '×', t.dim, 0)
	a.hot(c, "", func(Event) { a.drop(m) })
	y := r.y + 3
	if len(a.tasks) == 0 {
		b.center(r, r.y+r.h/2, "Nessuna operazione finora", t.dim, 0, 0)
	}
	for i := len(a.tasks) - 1; i >= 0; i-- {
		k := a.tasks[i]
		if y+3 >= r.y+r.h {
			break
		}
		if !k.finished && y+8 < r.y+r.h {
			w := r.w - 6
			b.blit(r.x+3, y, folderArt(12, 6, .75, t.fold, t.paper, true))
			dst := t.fold
			if k.op == "cestina" || k.op == "elimina" {
				dst = t.red
			}
			b.blit(r.x+r.w-15, y, folderArt(12, 6, .75, dst, t.paper, false))
			for j := 0; j < 4; j++ {
				f := math.Mod(float64(a.now.UnixMilli())/1400+float64(j)*.25, 1)
				px := r.x + 13 + int(f*float64(w-26))
				py := y + 4 - int(math.Sin(f*math.Pi)*4)
				fl := math.Abs(math.Cos(f * math.Pi * 3)) // anche i fogli in volo si girano
				g := "▐▙"
				if fl < .35 {
					g = "▐"
				}
				b.text(px, py, g, shade(t.paper, .6+.4*fl), 0, 0)
			}
			y += 6
			b.text(r.x+3, y, fit(k.title, w-12), t.fg, 0, Bold)
			a.button(r.x+r.w-13, y, "Interrompi", "", false, func(Event) { k.cancel() })
			y++
			f := k.frac()
			a.bar(Rect{r.x + 3, y, w, 1}, min(.899, f), t.green, 0)
			y++
			k.mu.Lock()
			cur := k.cur
			k.mu.Unlock()
			el := time.Since(k.start).Seconds()
			s := fmt.Sprintf("%d%%", int(f*100))
			if d := k.done.Load(); d > 0 && el > .5 {
				sp := float64(d) / el
				s += ", " + human(int64(sp)) + "/s"
				if left := float64(k.total.Load()-d) / sp; left > 1 {
					s += ", ancora " + time.Duration(left*float64(time.Second)).Round(time.Second).String()
				}
			}
			b.text(r.x+3, y, s, t.dim, 0, 0)
			b.right(r.x+r.w-3, y, fitLeft(cur, 30), t.dim, 0, 0)
			y += 2
			a.again = true
			continue
		}
		g, col := "✓", t.green
		if !k.finished {
			g, col = "…", t.accent
		} else if len(k.errs) > 0 || k.ctx.Err() != nil {
			g, col = "×", t.red
		}
		b.text(r.x+3, y, g, col, 0, Bold)
		b.text(r.x+5, y, fit(k.title, r.w-20), t.fg, 0, 0)
		if k.finished {
			b.right(r.x+r.w-3, y, k.end.Format("15:04"), t.dim, 0, 0)
		}
		y++
		for j, e := range k.errs {
			if j < 2 && y < r.y+r.h-1 {
				b.text(r.x+5, y, fit(e, r.w-8), t.red, 0, 0)
				y++
			}
		}
	}
}

// ---- rinomina in blocco con anteprima dal vivo

type Batch struct {
	l     []*Entry
	f     [3]*Field // trova, sostituisci, modello
	sel   int
	regex bool
	start time.Time
	err   string
}

func (m *Batch) result() (out []pair) {
	m.err = ""
	var re *regexp.Regexp
	find := m.f[0].str()
	if m.regex && find != "" {
		var err error
		if re, err = regexp.Compile(find); err != nil {
			m.err = "Espressione regolare non valida"
		}
	}
	seen := map[string]bool{}
	for i, e := range m.l {
		stem, ext := splitExt(e.name)
		if e.isDir {
			stem, ext = e.name, ""
		}
		if find != "" {
			if re != nil {
				stem = re.ReplaceAllString(stem, m.f[1].str())
			} else if !m.regex {
				stem = strings.ReplaceAll(stem, find, m.f[1].str())
			}
		}
		n := m.f[2].str()
		wd := len(fmt.Sprint(len(m.l)))
		n = strings.NewReplacer("{nome}", stem, "{n}", fmt.Sprintf("%0*d", wd, i+1), "{data}", e.mtime.Format("2006-01-02"),
			"{MAIUSCOLO}", strings.ToUpper(stem), "{minuscolo}", strings.ToLower(stem)).Replace(n) + ext
		if s := badName(n); s != "" && m.err == "" {
			m.err = s
		}
		to := filepath.Join(filepath.Dir(e.path), n)
		if seen[to] && m.err == "" {
			m.err = "Due file avrebbero lo stesso nome: aggiungi {n}"
		}
		seen[to] = true
		out = append(out, pair{e.path, to})
	}
	return
}
func (m *Batch) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) {})
	r, ok := a.sheet(m.start, 92, a.h-4, "Rinomina "+plural(len(m.l), "elemento", "elementi"))
	if !ok {
		return
	}
	b, t := a.buf, a.th
	y := r.y + 3
	for i, s := range []string{"Trova", "Sostituisci", "Modello"} {
		b.text(r.x+3, y, s, t.dim, 0, 0)
		bg := t.bg
		if m.sel == i {
			bg = t.hover
		}
		fr := Rect{r.x + 16, y, r.w - 20, 1}
		if m.sel == i {
			m.f[i].draw(a, fr, t.fg, bg)
		} else {
			b.fill(fr, bg)
			b.text(fr.x, y, fit(m.f[i].str(), fr.w), t.fg, bg, 0)
		}
		a.hot(fr, "", func(Event) { m.sel = i })
		y++
	}
	b.text(r.x+16, y, fit("{nome} {n} {data} {MAIUSCOLO} {minuscolo}; l'estensione resta", r.w-20), t.dim, 0, 0)
	y += 2
	res := m.result()
	w := (r.w - 10) / 2
	for i, p := range res {
		if y >= r.y+r.h-3 {
			b.text(r.x+3, y, fmt.Sprintf("e altri %d", len(res)-i), t.dim, 0, 0)
			break
		}
		o, n := filepath.Base(p.from), filepath.Base(p.to)
		b.text(r.x+3, y, fitName(o, w), t.dim, 0, 0)
		c := t.dim
		if o != n {
			c = t.green
		}
		b.text(r.x+3+w, y, "→", t.line, 0, 0)
		b.text(r.x+6+w, y, fitName(n, w-1), c, 0, 0)
		y++
	}
	y = r.y + r.h - 2
	x := a.button(r.x+3, y, "Rinomina", "Invio", true, func(Event) { m.fire(a) }) + 1
	rl := "Regex: no"
	if m.regex {
		rl = "Regex: sì"
	}
	x = a.button(x, y, rl, "Ctrl+R", false, func(Event) { m.regex = !m.regex })
	x = a.button(x, y, "Annulla", "Esc", false, func(Event) { a.drop(m) })
	b.text(x+2, y, fit(m.err, r.x+r.w-x-4), t.red, 0, 0)
}
func (m *Batch) fire(a *App) {
	res := m.result()
	if m.err != "" {
		return
	}
	a.drop(m)
	a.rename(res)
}
func (m *Batch) key(a *App, ev Event) {
	switch ev.key {
	case "esc":
		a.drop(m)
	case "enter":
		m.fire(a)
	case "tab", "down":
		m.sel = (m.sel + 1) % 3
	case "shift+tab", "up":
		m.sel = (m.sel + 2) % 3
	case "ctrl+r":
		m.regex = !m.regex
	default:
		m.f[m.sel].key(ev)
	}
}

// ---- testo a pagina: aiuto e risultati dei comandi

type Page struct {
	title string
	lines [][2]string
	off   int
	start time.Time
}

func (m *Page) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) { a.drop(m) })
	r, ok := a.sheet(m.start, 96, min(len(m.lines)+5, a.h-4), m.title)
	if !ok {
		return
	}
	b, t := a.buf, a.th
	vis := r.h - 4
	m.off = max(0, min(m.off, len(m.lines)-vis))
	a.hots[len(a.hots)-1].wheel = func(d int) { m.off += d * 3 }
	for i := 0; i < vis && i+m.off < len(m.lines); i++ {
		l := m.lines[i+m.off]
		y := r.y + 3 + i
		switch {
		case l[1] == "" && l[0] != "":
			b.text(r.x+3, y, fit(l[0], r.w-6), t.accent, 0, Bold)
		case l[0] == "":
			b.text(r.x+3, y, fit(l[1], r.w-6), t.fg, 0, 0)
		default:
			b.text(r.x+3, y, fit(l[0], 30), t.yellow, 0, 0)
			b.text(r.x+34, y, fit(l[1], r.w-37), t.fg, 0, 0)
		}
	}
	if len(m.lines) > vis {
		b.right(r.x+r.w-3, r.y+1, "scorri con ↑ ↓", t.dim, 0, 0)
	}
}
func (m *Page) key(a *App, ev Event) {
	switch ev.key {
	case "esc", "q", "enter", "?", "f1", "space":
		a.drop(m)
	case "down", "j":
		m.off++
	case "up", "k":
		m.off--
	case "pgdown":
		m.off += a.h - 10
	case "pgup":
		m.off -= a.h - 10
	case "home":
		m.off = 0
	case "end":
		m.off = 1 << 20
	}
}

// ---- benvenuto: si sceglie come usare verso

type Welcome struct {
	start time.Time
	sel   int
}

func (m *Welcome) pick(a *App, adv bool) {
	a.drop(m)
	a.cfg.Welcomed = true
	a.setMode(adv)
	a.save()
}
func (m *Welcome) key(a *App, ev Event) {
	switch ev.key {
	case "left", "right", "tab", "h", "l":
		m.sel = 1 - m.sel
	case "enter", "space":
		m.pick(a, m.sel == 1)
	case "esc":
		m.pick(a, false)
	}
}
func (m *Welcome) draw(a *App) {
	if m.start.IsZero() {
		m.start = a.now
	}
	b, t := a.buf, a.th
	b.tint(Rect{0, 0, a.w, a.h}, t.bg, .8)
	a.hot(Rect{0, 0, a.w, a.h}, "", func(Event) {})
	k := a.prog(m.start, a.ms(1100))
	// il foglio esce dalla cartella, si gira e diventa la scelta
	cx := a.w / 2
	top := max(1, (a.h-24)/2)
	if a.h < 26 { // finestra bassa: niente disegno
		top = (a.h-14)/2 - 10
	} else {
		b.blit(cx-10, top, folderArt(20, 9, easeOut(k*2.2), t.fold, t.paper, true))
	}
	b.center(Rect{0, 0, a.w, 1}, top+10, "verso", t.fg, 0, Bold)
	b.center(Rect{0, 0, a.w, 1}, top+11, "Ogni file ha un retro. Come vuoi cominciare?", t.dim, 0, 0)
	w, h := min(34, (a.w-4)/2), 9
	for i, s := range [][]string{{"Base", "Icone grandi, pulsanti,", "clic e doppio clic, come", "i file manager di sempre."},
		{"Avanzata", "Elenco, permessi, git, due", "pannelli, tasti alla vim e", "pannello dei dettagli."}} {
		x := cx - w - 1
		if i == 1 {
			x = cx + 1
		}
		q := clamp01((k - .35 - .15*float64(i)) / .5)
		if q <= 0 {
			continue
		}
		face := newBuf(w, h, t.panel)
		bg := t.panel
		if m.sel == i {
			bg = t.hover
		}
		face.fill(Rect{0, 0, w, h}, bg)
		c := t.line
		if m.sel == i {
			c = t.accent
		}
		face.box(Rect{0, 0, w, h}, c, bg)
		face.clip = Rect{1, 1, w - 2, h - 2}
		face.text(3, 1, s[0], t.fg, 0, Bold)
		for j, l := range s[1:] {
			face.text(3, 3+j, l, t.dim, 0, 0)
		}
		if m.sel == i {
			face.text(3, 7, "Invio per scegliere", t.accent, 0, 0)
		}
		back := newBuf(w, h, t.paper)
		b.flipDraw(back, face, float64(x)+float64(w)/2, float64(top+13)+float64(h)/2, math.Pi*easeInOut(q), 1)
		if q >= 1 {
			r := Rect{x, top + 13, w, h}
			if a.over(r) && a.now.Sub(a.moveAt) < 100*time.Millisecond {
				m.sel = i
			}
			a.hot(r, "", func(Event) { m.pick(a, i == 1) })
		}
	}
	b.center(Rect{0, 0, a.w, 1}, min(a.h-1, top+23), "Puoi cambiare quando vuoi, in alto a destra o con /base e /avanzata", t.dim, 0, 0)
}
