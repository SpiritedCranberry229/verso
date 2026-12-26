package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

func lockThread() {}

func childAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

const errNoAttr = unix.ENOATTR

// clone copies at once on APFS.
func clone(out, in *os.File) bool {
	tmp := out.Name() + "c"
	if unix.Clonefile(in.Name(), tmp, unix.CLONE_NOFOLLOW) != nil {
		return false
	}
	if os.Rename(tmp, out.Name()) != nil {
		os.Remove(tmp)
		return false
	}
	return true
}

// fileTimes: last opened, created.
func fileTimes(path string) (seen, born time.Time) {
	var st syscall.Stat_t
	if syscall.Stat(path, &st) == nil {
		seen = time.Unix(st.Atimespec.Sec, st.Atimespec.Nsec)
		if st.Birthtimespec.Sec > 0 {
			born = time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec)
		}
	}
	return
}

func flagHidden(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Flags&0x8000 != 0
}

// systemFolders never to be touched, right under /.
var systemFolders = strings.Fields("Applications Library System Users Volumes bin cores dev etc home opt private sbin tmp usr var")

// ---- drives

func mounts() (out []Mount) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return
	}
	l := make([]unix.Statfs_t, n+4)
	if n, err = unix.Getfsstat(l, unix.MNT_NOWAIT); err != nil {
		return
	}
	for _, s := range l[:n] {
		p := unix.ByteSliceToString(s.Mntonname[:])
		if p != "/" && (s.Flags&unix.MNT_DONTBROWSE != 0 || !strings.HasPrefix(p, "/Volumes/")) {
			continue
		}
		m := Mount{dev: unix.ByteSliceToString(s.Mntfromname[:]), path: p, fs: unix.ByteSliceToString(s.Fstypename[:]), mounted: true, label: filepath.Base(p), removable: p != "/"}
		if p == "/" {
			m.label = T("System")
		}
		m.total, m.free = s.Blocks*uint64(s.Bsize), s.Bavail*uint64(s.Bsize)
		out = append(out, m)
	}
	return
}

func unmounted() []Mount { return nil } // macOS mounts everything by itself

func mountDrive(dev string, on bool) (where, msg string, err error) {
	out, err := exec.Command("diskutil", map[bool]string{true: "mount", false: "eject"}[on], dev).CombinedOutput()
	return "", strings.TrimSpace(string(out)), err
}

// ---- programs

const systemOpen = "open"
const audioPlayer = "mpv"
const getMPV = "brew install mpv ffmpeg librsvg"
const canBeDefault = false // the Finder keeps this place

// isProgram: a folder that is really an application.
func isProgram(p string) bool {
	return strings.EqualFold(filepath.Ext(p), ".app") && exists(filepath.Join(p, "Contents", "Info.plist"))
}

func appOf(p string) deskApp {
	return deskApp{id: p, name: strings.TrimSuffix(filepath.Base(p), ".app")}
}

func deskApps() []deskApp {
	deskMu.Lock()
	defer deskMu.Unlock()
	if deskSeen != nil {
		return deskSeen
	}
	out := []deskApp{}
	for _, d := range appDirs() {
		l, _ := filepath.Glob(filepath.Join(d, "*.app"))
		for _, p := range l {
			if filepath.Base(p) != "verso.app" {
				out = append(out, appOf(p))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	deskSeen = out
	return out
}

func (d deskApp) argv(path string) []string { return []string{"open", "-a", d.id, path} }

// appsFor: the applications that say they can open the file.
func appsFor(e *Entry) (exact, near []deskApp) {
	pooled(func() {
		ws := send(class("NSWorkspace"), "sharedWorkspace")
		each(send(ws, "URLsForApplicationsToOpenURL:", urlOf(e.path)), func(u objc.ID) {
			if p := goString(send(u, "path")); filepath.Base(p) != "verso.app" {
				exact = append(exact, appOf(p))
			}
		})
	})
	return
}

func urlOf(p string) objc.ID { return send(class("NSURL"), "fileURLWithPath:", ns(p)) }

func makeDefault() error { return errors.ErrUnsupported }

func craftArgv(app, file string) []string {
	for _, c := range craftExts {
		if c.app == app {
			for _, d := range appDirs() {
				if p := filepath.Join(d, c.name+".app"); exists(p) {
					return []string{"open", "-a", p, file}
				}
			}
		}
	}
	return nil
}

func canPDF() bool { return true }

// partners: the programs verso works with, their commands, what they are for.
func partners() [][3]string {
	return [][3]string{{"mpv", "mpv", T("Videos") + ", " + strings.ToLower(T("Music"))}, {"vim", "vim nvim vi", T("Text and code")},
		{"FFmpeg", "ffmpeg", T("Video previews, visualizer, covers")}, {"librsvg", "rsvg-convert", T("SVG drawings")}}
}
func howToGet(cmd string) string {
	return T("missing: ") + "brew install " + map[string]string{"rsvg-convert": "librsvg"}[cmd] + map[bool]string{true: strings.Fields(cmd)[0]}[cmd != "rsvg-convert"]
}

// ---- keyboard

var shellArgs = []string{"-l"}

// keyText names the keys as this keyboard does.
func keyText(s string) string {
	if !strings.Contains(s, "Ctrl") {
		return s
	}
	const keep = "\x00"
	s = strings.NewReplacer("Ctrl+Space", keep, "Ctrl+Spazio", keep+"\x01").Replace(s)
	s = strings.NewReplacer("Ctrl", "Cmd").Replace(s)
	return strings.NewReplacer(keep+"\x01", "Ctrl+Spazio", keep, "Ctrl+Space").Replace(s)
}

// osKey turns the Command shortcuts of a Mac into ours. False = the event ends here.
func (a *App) osKey(ev Event) (Event, bool) {
	k, ok := strings.CutPrefix(ev.key, "cmd+")
	if ev.kind != "key" || !ok {
		return ev, true
	}
	to := func(s string) (Event, bool) { ev.key = s; return ev, true }
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		return to("alt+" + k)
	}
	field := len(a.modals) > 0 || a.cmd != nil || a.input != nil
	if tm, ok := a.stage().(*Term); ok && !field {
		switch k {
		case "c":
			if tm.marked {
				a.win.setClip(tm.selected())
				return ev, false
			}
		case "v":
			a.win.paste(0)
			return ev, false
		case "t":
			a.addTab(a.tabLoc())
			return ev, false
		case "w":
			a.closeTab(a.tab)
			return ev, false
		case ",":
			a.push(&Settings{})
			return ev, false
		case "+", "=", "-", "0":
			return to("ctrl+" + k)
		}
		if tm.vim && a.cfg.EasyVim {
			return to("ctrl+" + k)
		}
		return ev, false
	}
	switch k {
	case "left":
		return to(map[bool]string{true: "home", false: "alt+left"}[field])
	case "right":
		return to(map[bool]string{true: "end", false: "alt+right"}[field])
	case "backspace":
		return to(map[bool]string{true: "ctrl+u", false: "delete"}[field])
	case "up":
		return to("alt+up")
	case "down", "o":
		return to("enter")
	case "[":
		return to("alt+left")
	case "]":
		return to("alt+right")
	case "shift+z":
		return to("ctrl+y")
	case "shift+n":
		return to("ctrl+n")
	case "shift+.", ":", ">":
		a.toggleHidden()
		return ev, false
	}
	return to("ctrl+" + strings.TrimPrefix(k, "shift+"))
}

// ---- terminal

func openPty(w, h int) (master, slave *os.File, err error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte
	if err = ioctl(uintptr(fd), unix.TIOCPTYGRANT, 0); err == nil {
		if err = ioctl(uintptr(fd), unix.TIOCPTYUNLK, 0); err == nil {
			err = ioctl(uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name)))
		}
	}
	if err == nil {
		slave, err = os.OpenFile(unix.ByteSliceToString(name[:]), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		syscall.Close(fd)
		return nil, nil, err
	}
	setPtySize(slave.Fd(), w, h)
	syscall.SetNonblock(fd, true)
	return os.NewFile(uintptr(fd), "/dev/ptmx"), slave, nil // non-blocking: reads end when it is closed
}

// ---- trash

const xTrash = "verso.trash" // where a file came from, written on the file itself

func trashPut(p string) (tr TrashRec, err error) {
	if protected(p) {
		return tr, errors.New(T("protected system folder"))
	}
	if _, err := os.Lstat(p); err != nil {
		return tr, err
	}
	for _, d := range trashDirs() {
		if inside(d, p) || inside(p, d) {
			return tr, errors.New(T("it is already in the trash, or contains it"))
		}
	}
	now := time.Now()
	file := ""
	pooled(func() {
		out, bad := new(objc.ID), new(objc.ID)
		if ask[bool](send(class("NSFileManager"), "defaultManager"), "trashItemAtURL:resultingItemURL:error:", urlOf(p), unsafe.Pointer(out), unsafe.Pointer(bad)) {
			file = goString(send(*out, "path"))
		} else {
			err = errNoTrash
			if s := goString(send(*bad, "localizedFailureReason")); s != "" && exists(p) {
				err = errors.New(s)
			}
			if send(*bad, "code") == 513 {
				err = os.ErrPermission
			}
		}
	})
	if err != nil {
		return tr, err
	}
	unix.Lsetxattr(file, xTrash, []byte(now.Format(time.RFC3339)+" "+p), 0)
	return TrashRec{p, file, "", now}, nil
}

func trashDirs() (out []string) {
	out = []string{filepath.Join(home, ".Trash")}
	for _, m := range mounts() {
		if m.path != "/" {
			out = append(out, filepath.Join(m.path, ".Trashes", strconv.Itoa(os.Getuid())))
		}
	}
	return
}

func trashList() (out []*Entry) {
	for _, d := range trashDirs() {
		l, _ := os.ReadDir(d)
		for _, x := range l {
			if x.Name() == ".DS_Store" {
				continue
			}
			e, err := newEntry(filepath.Join(d, x.Name()))
			if err != nil {
				continue
			}
			// what the Finder threw away does not say where it was: it goes to the desktop
			tr := TrashRec{orig: filepath.Join(home, "Desktop", x.Name()), file: e.path, when: e.mtime}
			b := make([]byte, 4096)
			if n, err := unix.Lgetxattr(e.path, xTrash, b); err == nil && n > 0 {
				w, p, _ := strings.Cut(string(b[:n]), " ")
				if t, err := time.Parse(time.RFC3339, w); err == nil && filepath.IsAbs(p) {
					tr.orig, tr.when = filepath.Clean(p), t
				}
			}
			e.trash, e.name, e.mtime = &tr, filepath.Base(tr.orig), tr.when
			e.note = tilde(filepath.Dir(tr.orig))
			e.kind = kindOf(e)
			out = append(out, e)
		}
	}
	return
}

// trashClosed: macOS shows the trash only to programs the person trusts with every file.
func trashClosed() error {
	if _, err := os.ReadDir(filepath.Join(home, ".Trash")); errors.Is(err, os.ErrPermission) {
		return errors.New(T("macOS keeps the trash closed: allow verso in System Settings, Privacy & Security, Full Disk Access"))
	}
	return nil
}
