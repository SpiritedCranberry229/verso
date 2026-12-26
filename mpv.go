package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// MPV drives an mpv process through its JSON socket.
type MPV struct {
	cmd  *exec.Cmd
	dir  string
	mu   sync.Mutex
	conn net.Conn
	wait [][]byte // commands given before the socket is ready
	gone bool
}

type mpvEvent struct {
	Event  string `json:"event"`
	Name   string `json:"name"`
	Data   any    `json:"data"`
	Reason string `json:"reason"`
	Error  string `json:"file_error"`
}

var errNoMPV = errors.New("mpv")

// startMPV launches mpv; on runs in the interface goroutine for every event, and once with "gone" at the end.
func (a *App) startMPV(args []string, props []string, on func(mpvEvent)) (*MPV, error) {
	bin, err := exec.LookPath("mpv")
	if err != nil {
		return nil, errNoMPV
	}
	return a.talkMPV(props, on, func(m *MPV, base []string) error {
		m.cmd = exec.Command(bin, append(base, args...)...)
		m.cmd.SysProcAttr = childAttr()
		for _, e := range os.Environ() { // our window is X11: mpv must not open one of its own on Wayland
			if !strings.HasPrefix(e, "WAYLAND_DISPLAY=") {
				m.cmd.Env = append(m.cmd.Env, e)
			}
		}
		return m.start()
	})
}

// talkMPV starts a player with start and connects to its socket.
func (a *App) talkMPV(props []string, on func(mpvEvent), start func(m *MPV, base []string) error) (*MPV, error) {
	dir, err := os.MkdirTemp(runtimeDir(), "verso-mpv-")
	if err != nil {
		return nil, err
	}
	m := &MPV{dir: dir}
	sock := filepath.Join(dir, "s")
	if err := start(m, []string{"--idle=yes", "--no-terminal", "--input-ipc-server=" + sock, "--input-default-bindings=no", "--ytdl=no"}); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	for _, p := range props {
		m.do("observe_property", 1, p)
	}
	go func() {
		var c net.Conn
		for i := 0; i < 100 && c == nil; i++ {
			if c, err = net.Dial("unix", sock); err != nil {
				time.Sleep(50 * time.Millisecond)
			}
		}
		if c != nil {
			m.mu.Lock()
			for _, b := range m.wait {
				c.Write(b)
			}
			m.wait, m.conn = nil, c
			m.mu.Unlock()
			rd := bufio.NewReaderSize(c, 1<<16)
			for {
				l, err := rd.ReadBytes('\n')
				if err != nil {
					break
				}
				var ev mpvEvent
				if json.Unmarshal(l, &ev) == nil && ev.Event != "" {
					a.post(func() { on(ev) })
				}
			}
			c.Close()
		} else {
			if m.cmd != nil {
				m.cmd.Process.Kill()
			}
		}
	}()
	return m, nil
}

// start runs the process from a thread that stays, or Pdeathsig would fire too early.
func (m *MPV) start() error {
	res := make(chan error)
	go func() {
		lockThread()
		err := m.cmd.Start()
		res <- err
		if err == nil {
			m.cmd.Wait()
			m.ended()
		}
	}()
	return <-res
}

func (m *MPV) ended() {
	m.mu.Lock()
	m.gone = true
	m.mu.Unlock()
	os.RemoveAll(m.dir)
}

func runtimeDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" && isDir(d) {
		return d
	}
	return os.TempDir()
}

func (m *MPV) do(args ...any) {
	b, err := json.Marshal(map[string]any{"command": args})
	if err != nil {
		return
	}
	b = append(b, '\n')
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gone {
		return
	}
	if m.conn == nil {
		m.wait = append(m.wait, b)
		return
	}
	m.conn.SetWriteDeadline(time.Now().Add(time.Second))
	m.conn.Write(b)
}
func (m *MPV) set(prop string, v any) { m.do("set_property", prop, v) }

func num(v any) float64 { f, _ := v.(float64); return f }
func yes(v any) bool    { b, _ := v.(bool); return b }
func str(v any) string  { s, _ := v.(string); return s }

func stateDir() string {
	d := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".local/state")
	}
	d = filepath.Join(d, "verso")
	os.MkdirAll(d, 0o700)
	return d
}
