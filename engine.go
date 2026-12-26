package main

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// AudioState is what an engine reports, a few times a second.
type AudioState struct {
	i        int
	pos, dur float64
	playing  bool // false: paused or stopped
	stopped  bool
}

const (
	repOff = iota
	repAll
	repOne
)

// Engine plays a list of files. Audacious when there is one, mpv otherwise.
type Engine interface {
	name() string
	play(list []string, i int)
	add(list []string)
	jump(i int)
	pause(on bool)
	next()
	prev()
	seek(s float64)
	volume(v int)
	order(shuffle bool, repeat int)
	eq(on bool, pre float64, bands []float64)
	quit()
}

// ---- Audacious, without its window, driven through D-Bus

type audacious struct {
	conn *dbus.Conn
	dest string
	jobs chan func()
	list int
	i    int
}

const audPath, audIface = "/org/atheme/audacious", "org.atheme.audacious."

func (e *audacious) name() string { return "Audacious" }
func (e *audacious) call(m string, args ...any) *dbus.Call {
	return e.conn.Object(e.dest, audPath).Call(audIface+m, 0, args...)
}
func get[V any](e *audacious, m string, args ...any) (v V, err error) {
	err = e.call(m, args...).Store(&v)
	return
}
func (e *audacious) do(fn func()) {
	select {
	case e.jobs <- fn:
	default:
	}
}

// startAudacious runs an instance of its own, apart from the one the user may have open.
func startAudacious(on func(AudioState), fail func()) (*audacious, error) {
	bin, err := exec.LookPath("audacious")
	if err != nil {
		return nil, err
	}
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		s := filepath.Join(runtimeDir(), "bus")
		if _, err := os.Stat(s); err != nil {
			return nil, errors.New("no session bus")
		}
		addr = "unix:path=" + s
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return nil, err
	}
	e := &audacious{conn: conn, jobs: make(chan func(), 64)}
	n := 0
	for n = 9; n > 1; n-- {
		var owned bool
		e.dest = fmt.Sprintf("org.atheme.audacious-%d", n)
		if conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, e.dest).Store(&owned) == nil && !owned {
			break
		}
	}
	cmd := exec.Command(bin, "-H", fmt.Sprintf("-%d", n))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGTERM}
	res := make(chan error)
	dead := make(chan bool)
	go func() {
		lockThread()
		err := cmd.Start()
		res <- err
		if err == nil {
			cmd.Wait()
		}
		close(dead)
	}()
	if err := <-res; err != nil {
		conn.Close()
		return nil, err
	}
	go func() {
		defer conn.Close()
		ready := false
		for i := 0; i < 100 && !ready; i++ {
			select {
			case <-dead:
				fail()
				return
			case <-time.After(60 * time.Millisecond):
				_, err := get[string](e, "Version")
				ready = err == nil
			}
		}
		if !ready {
			cmd.Process.Kill()
			fail()
			return
		}
		e.call("ConfigSet", "audacious", "resume_playback_on_startup", "FALSE")
		e.call("Stop")
		e.call("Clear")
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		stuck, last, outputs := 0, uint32(0), []string{"pulse_audio", "alsa"}
		for {
			select {
			case <-dead:
				fail()
				return
			case fn, ok := <-e.jobs:
				if !ok {
					e.call("Quit")
					select {
					case <-dead:
					case <-time.After(2 * time.Second):
						cmd.Process.Kill()
					}
					return
				}
				fn()
			case <-tick.C:
				if e.list == 0 {
					continue
				}
				st, _ := get[string](e, "Status")
				t, _ := get[uint32](e, "Time")
				p, _ := get[uint32](e, "Position")
				d, _ := get[int32](e, "SongFrames", p)
				e.i = int(p)
				if st == "playing" && t == last { // no sound comes out: try another output
					if stuck++; stuck == 12 {
						if len(outputs) == 0 {
							e.call("Quit")
							fail()
							return
						}
						e.call("Stop")
						e.call("PluginEnable", outputs[0], true)
						e.call("Play")
						outputs, stuck = outputs[1:], 0
					}
				} else {
					stuck = 0
				}
				last = t
				on(AudioState{i: int(p), pos: float64(t) / 1000, dur: float64(d) / 1000, playing: st == "playing", stopped: st == "stopped"})
			}
		}
	}()
	return e, nil
}

func uris(l []string) []string { return strings.Fields(fileURIs(l)) }

func (e *audacious) play(list []string, i int) {
	e.do(func() {
		e.call("Stop")
		e.call("Clear")
		e.call("AddList", uris(list))
		for k := 0; k < 100; k++ { // files are added in the background
			if n, _ := get[int32](e, "Length"); int(n) >= len(list) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		e.list = len(list)
		e.call("Jump", uint32(i))
		e.call("Play")
	})
}
func (e *audacious) add(list []string) {
	e.do(func() { e.call("AddList", uris(list)); e.list += len(list) })
}
func (e *audacious) jump(i int) { e.do(func() { e.call("Jump", uint32(i)); e.call("Play") }) }
func (e *audacious) pause(on bool) {
	e.do(func() {
		switch st, _ := get[string](e, "Status"); {
		case st == "playing" && on:
			e.call("Pause")
		case st == "paused" && !on:
			e.call("Pause")
		case st == "stopped" && !on:
			e.call("Play")
		}
	})
}
func (e *audacious) next()          { e.do(func() { e.call("Advance"); e.call("Play") }) }
func (e *audacious) prev()          { e.do(func() { e.call("Reverse"); e.call("Play") }) }
func (e *audacious) seek(s float64) { e.do(func() { e.call("Seek", uint32(s*1000)) }) }
func (e *audacious) volume(v int)   { e.do(func() { e.call("SetVolume", int32(v), int32(v)) }) }
func (e *audacious) order(shuffle bool, repeat int) {
	e.do(func() {
		for m, want := range map[string]bool{"Shuffle": shuffle, "Repeat": repeat != repOff, "AutoAdvance": repeat != repOne} {
			if on, err := get[bool](e, m); err == nil && on != want {
				e.call("Toggle" + m)
			}
		}
	})
}
func (e *audacious) eq(on bool, pre float64, bands []float64) {
	e.do(func() { e.call("SetEq", pre, bands); e.call("EqualizerActivate", on) })
}
func (e *audacious) quit() { close(e.jobs) }

// ---- mpv

type mpvAudio struct {
	m       *MPV
	list    []string
	st      AudioState
	shuffle bool
	repeat  int
	past    []int
	on      func(AudioState)
}

func (a *App) startMPVAudio(on func(AudioState)) (*mpvAudio, error) {
	e := &mpvAudio{on: on}
	m, err := a.startMPV([]string{"--vid=no", "--audio-display=no", "--force-window=no", "--gapless-audio=weak"}, []string{"time-pos", "duration", "pause"}, func(ev mpvEvent) {
		switch {
		case ev.Name == "time-pos":
			e.st.pos = num(ev.Data)
		case ev.Name == "duration":
			e.st.dur = num(ev.Data)
		case ev.Name == "pause":
			e.st.playing = !yes(ev.Data)
		case ev.Event == "end-file" && (ev.Reason == "eof" || ev.Reason == "error"):
			if e.repeat == repOne && ev.Reason == "eof" {
				e.jump(e.st.i)
			} else {
				e.step(1, ev.Reason == "eof")
			}
		}
		on(e.st)
	})
	e.m = m
	return e, err
}
func (e *mpvAudio) name() string { return "mpv" }
func (e *mpvAudio) play(list []string, i int) {
	e.list, e.past = append([]string(nil), list...), nil
	e.jump(i)
}
func (e *mpvAudio) add(list []string) { e.list = append(e.list, list...) }
func (e *mpvAudio) jump(i int) {
	if i < 0 || i >= len(e.list) {
		return
	}
	e.st = AudioState{i: i, playing: true}
	e.m.do("loadfile", e.list[i], "replace")
	e.m.set("pause", false)
}
func (e *mpvAudio) pause(on bool) {
	if e.st.stopped && !on {
		e.jump(e.st.i)
		return
	}
	e.m.set("pause", on)
}
func (e *mpvAudio) step(d int, auto bool) {
	i := e.st.i + d
	if d > 0 {
		e.past = append(e.past, e.st.i)
		if e.shuffle && len(e.list) > 1 {
			for i = e.st.i; i == e.st.i; {
				i = rand.Intn(len(e.list))
			}
		}
	} else if n := len(e.past); n > 0 {
		i, e.past = e.past[n-1], e.past[:n-1]
	}
	if i >= len(e.list) || i < 0 {
		if auto && e.repeat != repAll {
			e.st.playing, e.st.stopped = false, true
			return
		}
		i = (i + len(e.list)) % len(e.list)
	}
	e.jump(i)
}
func (e *mpvAudio) next()                          { e.step(1, false) }
func (e *mpvAudio) prev()                          { e.step(-1, false) }
func (e *mpvAudio) seek(s float64)                 { e.m.do("seek", s, "absolute") }
func (e *mpvAudio) volume(v int)                   { e.m.set("volume", v) }
func (e *mpvAudio) order(shuffle bool, repeat int) { e.shuffle, e.repeat = shuffle, repeat }
func (e *mpvAudio) eq(on bool, pre float64, bands []float64) {
	if !on {
		e.m.do("af", "set", "")
		return
	}
	s := fmt.Sprintf("volume=%.1fdB", pre)
	for i, g := range bands {
		s += fmt.Sprintf(",equalizer=f=%d:t=o:w=1:g=%.1f", eqFreq[i], g)
	}
	e.m.do("af", "set", "lavfi=["+s+"]")
}
func (e *mpvAudio) quit() { e.m.do("quit") }
