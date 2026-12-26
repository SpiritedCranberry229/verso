package main

import (
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

type Term struct {
	old    syscall.Termios
	events chan Event
	paused atomic.Bool
	ack    chan bool
	resume chan bool
	raw    bool
	win    *Window // se c'è, si disegna in una finestra e non nel terminale
}

type Event struct {
	kind  string // key, mouse, paste, resize, quit
	key   string // "a", "ctrl+c", "alt+left"...
	text  string
	x, y  int
	btn   string // left, middle, right, up, down, back, fwd, none
	act   string // press, release, drag, move
	ctrl  bool
	shift bool
	alt   bool
	files []string // file trascinati da un'altra applicazione
	from  uint32
}

func ioctl(fd, req, arg uintptr) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if e != 0 {
		return e
	}
	return nil
}

func openTerm() (*Term, error) {
	t := &Term{events: make(chan Event, 256), ack: make(chan bool), resume: make(chan bool)}
	if err := ioctl(0, syscall.TCGETS, uintptr(unsafe.Pointer(&t.old))); err != nil {
		return nil, err
	}
	t.enter()
	go t.reader()
	ch := make(chan os.Signal, 8)
	signal.Notify(ch, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	go func() {
		for s := range ch {
			if s == syscall.SIGWINCH {
				t.events <- Event{kind: "resize"}
			} else if s != syscall.SIGINT {
				t.events <- Event{kind: "quit"}
			}
		}
	}()
	return t, nil
}

func (t *Term) enter() {
	n := t.old
	n.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	n.Oflag &^= syscall.OPOST
	n.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	n.Cflag = n.Cflag&^(syscall.CSIZE|syscall.PARENB) | syscall.CS8
	n.Cc[syscall.VMIN], n.Cc[syscall.VTIME] = 0, 1
	ioctl(0, syscall.TCSETS, uintptr(unsafe.Pointer(&n)))
	t.raw = true
	// schermo alternativo, cursore nascosto, mouse con movimento, incolla protetto, titolo salvato
	os.Stdout.WriteString("\x1b[22;0t\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1002h\x1b[?1003h\x1b[?1006h\x1b[?2004h")
}
func (t *Term) leave() {
	if t.win != nil {
		t.win.close()
	}
	if !t.raw {
		return
	}
	t.raw = false
	os.Stdout.WriteString("\x1b[?2026l\x1b[?2004l\x1b[?1006l\x1b[?1003l\x1b[?1002l\x1b[?1000l\x1b[0m\x1b[?25h\x1b[?1049l\x1b[23;0t")
	ioctl(0, syscall.TCSETS, uintptr(unsafe.Pointer(&t.old)))
}

// suspend cede il terminale a un altro programma (editor, shell...)
func (t *Term) suspend(fn func()) {
	t.paused.Store(true)
	<-t.ack
	t.leave()
	fn()
	t.enter()
	t.paused.Store(false)
	t.resume <- true
}

func (t *Term) size() (int, int) {
	if t.win != nil {
		return t.win.grid()
	}
	var ws struct{ r, c, x, y uint16 }
	ioctl(1, syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if ws.c == 0 {
		return 80, 24
	}
	return int(ws.c), int(ws.r)
}

// inputReady: un ESC senza seguito immediato è il tasto Esc, non l'inizio di una sequenza.
func inputReady(d time.Duration) bool {
	var s syscall.FdSet
	s.Bits[0] = 1
	tv := syscall.NsecToTimeval(int64(d))
	n, _ := syscall.Select(1, &s, nil, nil, &tv)
	return n > 0
}

func (t *Term) reader() {
	buf := make([]byte, 65536)
	var acc []byte
	for {
		if t.paused.Load() {
			t.ack <- true
			<-t.resume
			acc = nil
		}
		n, err := syscall.Read(0, buf)
		if err != nil && err != syscall.EINTR && err != syscall.EAGAIN {
			t.events <- Event{kind: "quit"}
			return
		}
		if n <= 0 {
			if len(acc) > 0 { // un ESC rimasto solo è davvero Esc
				if !strings.HasPrefix(string(acc), "\x1b[200~") {
					if acc[0] == 0x1b {
						t.events <- Event{kind: "key", key: "esc"}
					}
					acc = nil
				}
			}
			continue
		}
		acc = append(acc, buf[:n]...)
		for len(acc) > 0 {
			ev, used := parseInput(acc)
			if used == 0 {
				break
			}
			acc = acc[used:]
			if ev.kind != "" {
				t.events <- ev
			}
		}
		if len(acc) == 1 && acc[0] == 0x1b && !inputReady(25*time.Millisecond) {
			t.events <- Event{kind: "key", key: "esc"}
			acc = nil
		}
	}
}

var csiKeys = map[string]string{"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "Z": "shift+tab",
	"P": "f1", "Q": "f2", "R": "f3", "S": "f4", "E": "center",
	"1~": "home", "7~": "home", "4~": "end", "8~": "end", "2~": "insert", "3~": "delete", "5~": "pgup", "6~": "pgdown",
	"11~": "f1", "12~": "f2", "13~": "f3", "14~": "f4", "15~": "f5", "17~": "f6", "18~": "f7", "19~": "f8", "20~": "f9",
	"21~": "f10", "23~": "f11", "24~": "f12"}

func modPrefix(m int) string {
	m--
	s := ""
	if m&4 != 0 {
		s += "ctrl+"
	}
	if m&2 != 0 {
		s += "alt+"
	}
	if m&1 != 0 {
		s += "shift+"
	}
	return s
}

// parseInput restituisce l'evento e i byte consumati (0 = servono altri dati).
func parseInput(b []byte) (Event, int) {
	key := func(k string, n int) (Event, int) { return Event{kind: "key", key: k}, n }
	c := b[0]
	if c == 0x1b {
		if len(b) == 1 {
			return Event{}, 0
		}
		switch b[1] {
		case '[':
			return parseCSI(b)
		case 'O':
			if len(b) < 3 {
				return Event{}, 0
			}
			if k, ok := csiKeys[string(b[2])]; ok {
				return key(k, 3)
			}
			return Event{}, 3
		case ']', 'P', '_', '^': // risposte del terminale: ignora
			s := string(b)
			for _, end := range []string{"\x07", "\x1b\\"} {
				if i := strings.Index(s[2:], end); i >= 0 {
					return Event{}, i + 2 + len(end)
				}
			}
			if len(b) > 4096 {
				return Event{}, len(b)
			}
			return Event{}, 0
		case 0x1b:
			return key("esc", 1)
		}
		ev, n := parseInput(b[1:])
		if n == 0 {
			return Event{}, 0
		}
		if ev.kind == "key" {
			ev.key, ev.text = "alt+"+ev.key, ""
		}
		return ev, n + 1
	}
	switch {
	case c == 13 || c == 10:
		return key("enter", 1)
	case c == 9:
		return key("tab", 1)
	case c == 127 || c == 8:
		return key("backspace", 1)
	case c == 0:
		return key("ctrl+space", 1)
	case c < 27:
		return key("ctrl+"+string(rune('a'+c-1)), 1)
	case c < 32:
		return key("ctrl+"+string(rune(c+64)), 1)
	}
	if !utf8.FullRune(b) && len(b) < 4 {
		return Event{}, 0
	}
	r, n := utf8.DecodeRune(b)
	s := string(r)
	if s == " " {
		return Event{kind: "key", key: "space", text: " "}, n
	}
	return Event{kind: "key", key: s, text: s}, n
}

func parseCSI(b []byte) (Event, int) {
	i := 2
	for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
		i++
	}
	if i >= len(b) {
		if len(b) > 64 {
			return Event{}, len(b)
		}
		return Event{}, 0
	}
	body, fin, n := string(b[2:i]), string(b[i]), i+1
	if body == "200" && fin == "~" {
		s := string(b[n:])
		if j := strings.Index(s, "\x1b[201~"); j >= 0 {
			return Event{kind: "paste", text: s[:j]}, n + j + 6
		}
		return Event{}, 0
	}
	if strings.HasPrefix(body, "<") {
		p := strings.Split(body[1:], ";")
		if len(p) != 3 {
			return Event{}, n
		}
		cb, _ := strconv.Atoi(p[0])
		x, _ := strconv.Atoi(p[1])
		y, _ := strconv.Atoi(p[2])
		ev := Event{kind: "mouse", x: x - 1, y: y - 1, shift: cb&4 != 0, alt: cb&8 != 0, ctrl: cb&16 != 0, act: "press"}
		names := []string{"left", "middle", "right", "none"}
		switch {
		case cb&128 != 0:
			ev.btn = []string{"back", "fwd", "none", "none"}[cb&3]
		case cb&64 != 0:
			ev.btn = []string{"up", "down", "wleft", "wright"}[cb&3]
		default:
			ev.btn = names[cb&3]
		}
		if cb&32 != 0 {
			ev.act = "drag"
			if ev.btn == "none" {
				ev.act = "move"
			}
		} else if fin == "m" {
			ev.act = "release"
		}
		return ev, n
	}
	mod := 1
	id := fin
	p := strings.Split(body, ";")
	if fin == "~" {
		id = p[0] + "~"
	}
	if len(p) > 1 {
		mod, _ = strconv.Atoi(strings.Split(p[1], ":")[0])
	}
	if k, ok := csiKeys[id]; ok {
		return Event{kind: "key", key: modPrefix(mod) + k}, n
	}
	return Event{}, n
}
