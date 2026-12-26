package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Term is a tab with a program inside: a shell, vim, or any other text program.
type Term struct {
	v      *VT
	pty    *os.File
	cmd    *exec.Cmd
	name   string
	sym    string
	file   string // the file being edited
	vim    bool
	stay   bool // once finished, wait for a key
	done   bool
	area   Rect
	off    int // lines of history in sight
	out    chan []byte
	btn    string
	sel    [2][2]int // selection: column and absolute line
	marked bool
}

// Whatever vim is doing, go to its commands; then back to typing where that is the rule (insertmode).
const toNormal, toInsert = "\x1c\x0e", "\x1c\x07"

// runIn runs a program in a tab of its own.
func (a *App) runIn(dir string, argv []string, stay bool) *Term {
	if dir == "" {
		dir = home
		if l := a.pane().loc; isReal(l) {
			dir = l
		}
	}
	tm := &Term{name: filepath.Base(argv[0]), sym: "terminal", stay: stay}
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=verso"}
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); k != "TERM" && k != "COLORTERM" && k != "TERM_PROGRAM" && k != "LINES" && k != "COLUMNS" && k != "NO_COLOR" {
			env = append(env, e)
		}
	}
	w, h := max(20, a.w), max(5, a.h-3-a.panelH())
	p, c, err := startPty(argv, dir, env, w, h)
	if err != nil {
		a.warn(T("It does not start: ") + why(err))
		return nil
	}
	tm.v, tm.pty, tm.cmd, tm.out = newVT(w, h), p, c, make(chan []byte, 256)
	go func() { // a program that does not read must not freeze the interface
		for b := range tm.out {
			p.Write(b)
		}
	}()
	tm.v.reply = func(s string) { tm.send(s) }
	tm.v.clip = func(s string) {
		if b, err := base64.StdEncoding.DecodeString(s); err == nil {
			a.win.setClip(string(b))
		}
	}
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				d := append([]byte(nil), buf[:n]...)
				ok := make(chan bool)
				a.post(func() { tm.v.write(d); close(ok) })
				select {
				case <-ok:
				case <-time.After(5 * time.Second):
				}
			}
			if err != nil {
				break
			}
		}
		err := c.Wait()
		a.post(func() { tm.ended(a, err) })
	}()
	a.openStage(tm)
	return tm
}

func (tm *Term) send(s string) {
	if s == "" || tm.done {
		return
	}
	select {
	case tm.out <- []byte(s):
	default:
	}
}

func (tm *Term) ended(a *App, err error) {
	if tm.done {
		return
	}
	tm.done = true
	close(tm.out)
	tm.pty.Close()
	a.eachPane(func(p *Pane) {
		if isReal(p.loc) {
			a.goTo(p, p.loc, "morph")
		}
	})
	if tm.stay {
		s := T("Finished. Press a key to close.")
		if err != nil {
			s = T("Exited with an error: ") + err.Error() + ". " + T("Press a key to close.")
		}
		tm.v.write([]byte("\r\n\x1b[0;7m " + s + " \x1b[0m\x1b[?25l"))
		return
	}
	a.closeStage(tm)
}

func (tm *Term) title() (string, string) {
	if tm.file != "" {
		return filepath.Base(tm.file), "pencil"
	}
	if tm.v.title != "" {
		return tm.v.title, tm.sym
	}
	return tm.name, tm.sym
}

func (tm *Term) close(a *App) bool {
	if tm.done {
		return true
	}
	if tm.vim { // vim itself knows whether something is unsaved
		tm.send(toNormal + ":confirm qa\r")
		return false
	}
	syscall.Kill(-tm.cmd.Process.Pid, syscall.SIGHUP)
	return false
}
func (tm *Term) kill() {
	if !tm.done {
		syscall.Kill(-tm.cmd.Process.Pid, syscall.SIGHUP)
	}
}

func (tm *Term) draw(a *App, r Rect) {
	b, t := a.buf, a.th
	v := tm.v
	if tm.vim { // what someone who does not know vim needs, always at hand
		bar := Rect{r.x, r.y, r.w, 1}
		r.y, r.h = r.y+1, r.h-1
		b.fill(bar, t.panel)
		x := a.button(1, bar.y, T("Save"), ":w", false, func(Event) { tm.send(toNormal + ":w\r" + toInsert) })
		x = a.button(x, bar.y, T("Save and close"), ":wq", false, func(Event) { tm.send(toNormal + ":wq\r" + toInsert) })
		x = a.button(x, bar.y, T("Close without saving"), ":q!", false, func(Event) { tm.send(toNormal + ":q!\r" + toInsert) })
		x = a.button(x, bar.y, "@undo", T("Undo")+" (u)", false, func(Event) { tm.send(toNormal + "u" + toInsert) })
		s := T("i writes, Esc goes back to commands")
		if a.cfg.EasyVim {
			s = T("Just type; Ctrl+S saves")
		}
		if x+strW(s)+3 < r.w {
			b.right(r.x+r.w-2, bar.y, s, t.dim, 0, 0)
		}
	}
	if r.w != v.w || r.h != v.h {
		v.resize(r.w, r.h)
		if !tm.done {
			if rc, err := tm.pty.SyscallConn(); err == nil {
				rc.Control(func(fd uintptr) { setPtySize(fd, v.w, v.h) })
			}
		}
	}
	tm.area = r
	tm.off = max(0, min(tm.off, len(v.hist)))
	if v.alt {
		tm.off = 0
	}
	for y := 0; y < v.h; y++ {
		var row []Cell
		if l := len(v.hist) - tm.off + y; l < len(v.hist) {
			row = v.hist[l]
		} else {
			l -= len(v.hist)
			row = v.c[l*v.w : (l+1)*v.w]
		}
		for x := 0; x < v.w; x++ {
			c := Cell{r: ' ', w: 1}
			if x < len(row) {
				c = row[x]
			}
			if c.w == 0 {
				continue
			}
			fg, bg := t.real(c.fg, true), t.real(c.bg, false)
			if tm.marked && tm.inSel(x, len(v.hist)-tm.off+y) {
				bg, fg = mix(t.bg, t.accent, .4), t.fg
			}
			b.put(r.x+x, r.y+y, c.r, c.x, fg, bg, c.at, int(c.w))
		}
	}
	if !v.hidden && tm.off == 0 && !tm.done && b.clip.has(r.x+v.x, r.y+v.y) {
		p := &b.c[(r.y+v.y)*b.w+r.x+v.x]
		switch v.shape {
		case 3, 4:
			p.at |= Under
			p.fg = t.accent
		case 5, 6:
			if p.r == ' ' {
				p.r, p.fg = '▏', t.accent
			} else {
				p.bg = mix(p.bg, t.accent, .45)
			}
		default:
			p.fg, p.bg = onColor(t.accent), t.accent
		}
	}
	if tm.off > 0 {
		b.right(r.x+r.w-1, r.y, fmt.Sprintf(" ↑ %d ", tm.off), onColor(t.accent), t.accent, 0)
	}
}

func (tm *Term) inSel(x, y int) bool {
	p, q := tm.sel[0], tm.sel[1]
	if p[1] > q[1] || p[1] == q[1] && p[0] > q[0] {
		p, q = q, p
	}
	return (y > p[1] || y == p[1] && x >= p[0]) && (y < q[1] || y == q[1] && x <= q[0])
}
func (tm *Term) selected() string {
	var l []string
	v := tm.v
	y0, y1 := min(tm.sel[0][1], tm.sel[1][1]), max(tm.sel[0][1], tm.sel[1][1])
	for y := y0; y <= y1; y++ {
		var row []Cell
		if y < len(v.hist) {
			row = v.hist[y]
		} else if k := y - len(v.hist); k < v.h {
			row = v.c[k*v.w : (k+1)*v.w]
		}
		var s strings.Builder
		for x, c := range row {
			if tm.inSel(x, y) && c.w > 0 {
				s.WriteRune(c.r)
				s.WriteString(c.x)
			}
		}
		l = append(l, strings.TrimRight(s.String(), " "))
	}
	return strings.Join(l, "\n")
}

func (tm *Term) key(a *App, ev Event) {
	if tm.done {
		a.closeStage(tm)
		return
	}
	switch ev.key {
	case "shift+pgup":
		tm.off += tm.v.h / 2
		return
	case "shift+pgdown":
		tm.off -= tm.v.h / 2
		return
	}
	tm.off, tm.marked = 0, false
	if ev.kind == "paste" {
		s := strings.ReplaceAll(strings.ReplaceAll(ev.text, "\r\n", "\r"), "\n", "\r")
		if tm.v.bracket {
			s = "\x1b[200~" + strings.ReplaceAll(s, "\x1b", "") + "\x1b[201~"
		}
		tm.send(s)
		return
	}
	tm.send(vtKey(ev, tm.v.appCur))
}

func (tm *Term) mouse(a *App, ev Event) bool {
	x, y := max(0, min(tm.v.w-1, ev.x-tm.area.x)), max(0, min(tm.v.h-1, ev.y-tm.area.y))
	if tm.v.mouse > 0 && !ev.shift && !tm.done {
		c := map[string]int{"left": 0, "middle": 1, "right": 2, "up": 64, "down": 65}
		n, ok := c[ev.btn]
		end := byte('M')
		switch ev.act {
		case "release":
			end = 'm'
		case "drag":
			if n += 32; tm.v.mouse < 1002 {
				return true
			}
		case "move":
			if n, ok = 35, true; tm.v.mouse < 1003 {
				return true
			}
		}
		if !ok {
			return false
		}
		if ev.ctrl {
			n += 16
		}
		if tm.v.sgr {
			tm.send(fmt.Sprintf("\x1b[<%d;%d;%d%c", n, x+1, y+1, end))
		} else if x < 220 && y < 220 {
			if end == 'm' {
				n = 3
			}
			tm.send("\x1b[M" + string([]byte{byte(32 + n), byte(33 + x), byte(33 + y)}))
		}
		return true
	}
	line := len(tm.v.hist) - tm.off + y
	switch {
	case ev.act == "press" && (ev.btn == "up" || ev.btn == "down"):
		if tm.v.alt { // programs without mouse still scroll
			tm.send(strings.Repeat(vtKey(Event{key: ev.btn}, tm.v.appCur), 3))
		} else {
			tm.off += map[string]int{"up": 3, "down": -3}[ev.btn]
		}
	case ev.act == "press" && ev.btn == "left":
		tm.marked = false
		tm.sel[0], tm.sel[1] = [2]int{x, line}, [2]int{x, line}
	case ev.act == "drag" && ev.btn == "left":
		tm.sel[1], tm.marked = [2]int{x, line}, true
	case ev.act == "release" && tm.marked:
		a.win.setClip(tm.selected())
		a.say(T("Copied"), "", nil)
	case ev.act == "press" && ev.btn == "middle":
		a.win.paste(0)
	}
	return true
}

// ---- shell and editor

func (a *App) shell() {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	a.runIn("", append([]string{sh}, shellArgs...), false)
}

func isVim(prog string) bool { return contains([]string{"vim", "nvim", "vi"}, filepath.Base(prog)) }

func editors() (out []string) {
	for _, e := range []string{"vim", "nvim", "vi", "nano", "micro", "emacs", "hx"} {
		if _, err := exec.LookPath(e); err == nil {
			out = append(out, e)
		}
	}
	return
}

func (a *App) edit(paths ...string) {
	ed := strings.Fields(a.cfg.Editor)
	if len(ed) == 0 {
		if l := editors(); len(l) > 0 {
			ed = l[:1]
		} else {
			a.warn(T("No text editor found: install vim"))
			return
		}
	}
	if isVim(ed[0]) && !a.cfg.PlainVim {
		bg := "dark"
		if a.th.light {
			bg = "light"
		}
		// before the user's vimrc, which therefore has the last word
		ed = append(ed, "--cmd", "set mouse=a number ruler showcmd hidden wildmenu incsearch hlsearch background="+bg+" | syntax on | filetype plugin indent on")
		if a.cfg.EasyVim {
			ed = append(ed, "--cmd", "source $VIMRUNTIME/mswin.vim | set insertmode")
		}
	}
	argv := append(append([]string{}, ed...), "--")
	if filepath.Base(ed[0]) == "micro" {
		argv = argv[:len(argv)-1]
	}
	if tm := a.runIn("", append(argv, paths...), false); tm != nil {
		tm.file, tm.vim, tm.sym = paths[0], isVim(ed[0]), "pencil"
	}
}
