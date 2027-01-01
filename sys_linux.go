package main

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func lockThread() { runtime.LockOSThread() }

// childAttr: a program of ours, in a session of its own, that must not outlive us.
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGTERM}
}

const errNoAttr = syscall.ENODATA

const ficlone = 0x40049409

// clone copies at once on btrfs and xfs.
func clone(out, in *os.File) bool { return ioctl(out.Fd(), ficlone, in.Fd()) == nil }

// fileTimes: last opened, created.
func fileTimes(path string) (seen, born time.Time) {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_ATIME|unix.STATX_BTIME, &st) == nil {
		if st.Mask&unix.STATX_ATIME != 0 {
			seen = time.Unix(st.Atime.Sec, int64(st.Atime.Nsec))
		}
		if st.Mask&unix.STATX_BTIME != 0 && st.Btime.Sec > 0 {
			born = time.Unix(st.Btime.Sec, int64(st.Btime.Nsec))
		}
	}
	return
}

// systemFolders never to be touched, right under /.
var systemFolders = strings.Fields("bin boot dev etc home lib lib64 proc root run sbin sys usr var opt tmp mnt media srv")

func unescMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// mountPoints: the drives worth showing, from the kernel's list alone. It never touches them.
func mountPoints() (out []Mount) { return mountsIf(func(string) bool { return true }, false) }

func mounts() []Mount {
	return mountsIf(func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }, true)
}

func mountsIf(good func(string) bool, space bool) []Mount {
	b, _ := os.ReadFile("/proc/self/mounts")
	seen := map[string]bool{}
	var out []Mount
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		dev, p, fs := unescMount(f[0]), unescMount(f[1]), f[2]
		remote := strings.HasPrefix(fs, "nfs") || fs == "cifs" || fs == "smb3" || fs == "fuse.sshfs" || fs == "fuse.rclone"
		if p != "/" && !remote && (!strings.HasPrefix(dev, "/dev/") || strings.HasPrefix(fs, "squashfs") || seen[dev] ||
			strings.HasPrefix(p, "/boot") || strings.HasPrefix(p, "/snap") || strings.HasPrefix(p, "/etc") || strings.HasPrefix(p, "/var/lib")) {
			continue
		}
		if !remote && !good(p) {
			continue
		}
		seen[dev] = true
		m := Mount{dev: dev, path: p, fs: fs, mounted: true, label: filepath.Base(p),
			removable: strings.HasPrefix(p, "/run/media/") || strings.HasPrefix(p, "/media/") || strings.HasPrefix(p, "/mnt/")}
		if p == "/" {
			m.label = T("System")
		}
		if !remote && space {
			m.total, m.free = diskSpace(p)
		}
		out = append(out, m)
	}
	return out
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
					lb = T("Drive ") + d.Size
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

// deskApps reads the installed programs from their .desktop files, once.
func deskApps() []deskApp {
	deskMu.Lock()
	defer deskMu.Unlock()
	if deskSeen != nil && deskLang == lang {
		return deskSeen
	}
	seen := map[string]bool{}
	out := []deskApp{}
	for _, d := range append(dataDirs(), "/var/lib/snapd/desktop") {
		l, _ := filepath.Glob(filepath.Join(d, "applications", "*.desktop"))
		for _, f := range l {
			id := filepath.Base(f)
			if seen[id] {
				continue
			}
			seen[id] = true
			b, _ := os.ReadFile(f)
			kv, sec := map[string]string{}, ""
			for _, ln := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(ln, "[") {
					sec = strings.TrimSpace(ln)
				}
				if k, v, ok := strings.Cut(ln, "="); ok && sec == "[Desktop Entry]" {
					kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
			if kv["NoDisplay"] == "true" || kv["Hidden"] == "true" || kv["Exec"] == "" || id == "verso.desktop" {
				continue
			}
			nm := kv["Name["+lang+"]"]
			if nm == "" {
				nm = kv["Name"]
			}
			out = append(out, deskApp{id, nm, kv["Exec"], ";" + kv["MimeType"] + ";", kv["Terminal"] == "true"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	deskSeen, deskLang = out, lang
	return out
}

func dataDirs() []string {
	d := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".local/share")
	}
	dirs := []string{d, filepath.Join(home, ".local/share/flatpak/exports/share")}
	for _, d := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	return append(dirs, "/usr/local/share", "/usr/share", "/var/lib/flatpak/exports/share")
}

func craftArgv(app, file string) []string {
	for _, d := range dataDirs() {
		b, err := os.ReadFile(filepath.Join(d, "applications", "ai.storyteller."+app+".desktop"))
		if err != nil {
			continue
		}
		main := false
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "[") {
				main = strings.TrimSpace(l) == "[Desktop Entry]"
			}
			if v, ok := strings.CutPrefix(l, "Exec="); ok && main {
				argv := desktopArgv(strings.TrimSpace(v), file)
				if len(argv) > 0 {
					if _, err := exec.LookPath(argv[0]); err == nil { // a menu entry can outlive the uninstall
						for i := 1; i < len(argv); i++ {
							if argv[i] == file && argv[i-1] == "@@u" { // Flatpak wants a URL here, not a path
								argv[i] = strings.TrimSpace(fileURIs([]string{file}))
							}
						}
						return argv
					}
				}
			}
		}
	}
	for _, p := range []string{app, filepath.Join(home, ".local/bin", app)} {
		if q, err := exec.LookPath(p); err == nil {
			return []string{q, file}
		}
	}
	return nil
}

// mountDrive mounts or unmounts, and says where.
func mountDrive(dev string, on bool) (where, msg string, err error) {
	verb := "mount"
	if !on {
		verb = "unmount"
	}
	out, err := exec.Command("udisksctl", verb, "--no-user-interaction", "-b", dev).CombinedOutput()
	msg = strings.TrimSpace(string(out))
	if _, p, ok := strings.Cut(msg, " at "); ok && err == nil {
		where = strings.TrimSuffix(strings.TrimSpace(p), ".")
	}
	return
}

func (d deskApp) argv(path string) []string { return desktopArgv(d.exec, path) }

// appsFor: the programs that declare this kind of file, then those for its family.
func appsFor(e *Entry) (exact, near []deskApp) {
	mt := mimeOf(e)
	fam := strings.Split(mt, "/")[0] + "/"
	for _, d := range deskApps() {
		if strings.Contains(d.mimes, ";"+mt+";") {
			exact = append(exact, d)
		} else if strings.Contains(d.mimes, ";"+fam) {
			near = append(near, d)
		}
	}
	return
}

const systemOpen = "xdg-open"
const audioPlayer = "Audacious"

func makeDefault() error {
	return exec.Command("xdg-mime", "default", "verso.desktop", "inode/directory").Run()
}

// ---- what other systems do in their own way

// runMain runs the program; elsewhere the first thread belongs to the desktop.
func runMain(app func()) { app() }

const canBeDefault = true

var shellArgs []string // a terminal here is not a login shell

func (a *App) osKey(ev Event) (Event, bool)   { return ev, true }
func desktopLang() string                     { return "" }
func keyText(s string) string                 { return s }
func flagHidden(os.FileInfo) bool             { return false }
func isProgram(string) bool                   { return false }
func nativePages(string) int                  { return 0 }
func nativePage(string, int, int) *image.RGBA { return nil }
func nativeImage(string, int) *image.RGBA     { return nil }

func canPDF() bool {
	_, err := exec.LookPath("pdftoppm")
	return err == nil
}

// partners: the programs verso works with, their commands, what they are for.
func partners() [][3]string {
	return [][3]string{{"mpv", "mpv", T("Videos")}, {"vim", "vim nvim vi", T("Text and code")}, {"Audacious", "audacious", T("Music")}, {"FFmpeg", "ffmpeg", T("Video previews, visualizer, covers")},
		{"Poppler", "pdftoppm", "PDF"}, {"librsvg", "rsvg-convert", T("SVG drawings")}}
}

func howToGet(string) string { return T("missing: install it with your package manager") }
