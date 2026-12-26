package main

import (
	"errors"
	"fmt"
	"mime"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

type Entry struct {
	name, path    string
	mode          os.FileMode
	size          int64
	mtime         time.Time
	isDir, isLink bool
	target        string
	uid, gid      uint32
	dev, ino      uint64
	nlink         uint64
	kind          Kind
	nItems        int // -1 = unknown
	depth         int
	tags          []string
	look          string // icon chosen by hand
	note          string // extra line: matching content, original path…
	line          int
	trash         *TrashRec
	arc           bool
	group         int
	git           string
}

func (e *Entry) ext() string {
	if e.isDir {
		return ""
	}
	x := strings.TrimPrefix(filepath.Ext(strings.TrimPrefix(e.name, ".")), ".")
	return strings.ToLower(x)
}
func (e *Entry) hidden() bool { return strings.HasPrefix(e.name, ".") }

var extKind = map[string]Kind{}

func init() {
	for k, l := range map[Kind]string{
		KText:    "txt md markdown rst log org tex nfo srt vtt readme license adoc diff patch",
		KCode:    "go rs c h cc cpp hpp cs java kt swift py rb pl php js mjs ts tsx jsx lua sh bash zsh fish html htm css scss vue svelte sql r jl hs ml ex exs erl clj scala dart zig nim v asm s vim el ps1 bat cmake make gradle nix",
		KConfig:  "json yaml yml toml ini conf cfg xml env properties lock desktop service plist editorconfig gitignore",
		KImage:   "png jpg jpeg gif bmp webp svg ico tif tiff heic avif raw cr2 nef xcf psd kra jxl",
		KAudio:   "mp3 flac ogg opus wav m4a aac wma mid midi aiff",
		KVideo:   "mp4 mkv webm avi mov m4v wmv flv mpg mpeg ogv 3gp",
		KArchive: "zip tar gz tgz bz2 tbz tbz2 xz txz zst tzst 7z rar jar apk deb rpm cbz cbr lz4 whl",
		KPDF:     "pdf ps djvu epub",
		KDoc:     "doc docx odt rtf pages",
		KSheet:   "xls xlsx ods csv tsv numbers",
		KSlides:  "ppt pptx odp key",
		KFont:    "ttf otf woff woff2",
		KExec:    "appimage exe msi run",
		KDisk:    "iso img qcow2 vdi vmdk dmg",
		KDB:      "db sqlite sqlite3 mdb parquet",
	} {
		for _, x := range strings.Fields(l) {
			extKind[x] = k
		}
	}
}

func kindOf(e *Entry) Kind {
	if e.isDir {
		return KDir
	}
	if e.mode&(os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeCharDevice) != 0 {
		return KSpecial
	}
	if k, ok := extKind[e.ext()]; ok {
		return k
	}
	switch strings.ToLower(e.name) {
	case "makefile", "dockerfile", "cmakelists.txt", "justfile", "pkgbuild":
		return KCode
	case "readme", "license", "copying", "authors", "changelog", "todo":
		return KText
	}
	if e.mode&0o111 != 0 {
		return KExec
	}
	return KOther
}

func getxattr(path, name string) string {
	b := make([]byte, 4096)
	n, err := syscall.Getxattr(path, name, b)
	if err != nil || n <= 0 {
		return ""
	}
	return string(b[:n])
}

const xTags, xNote = "user.xdg.tags", "user.xdg.comment" // the same attributes Dolphin uses

func readTags(path string) []string {
	s := getxattr(path, xTags)
	if s == "" {
		return nil
	}
	l := strings.Split(s, ",")
	for i := range l {
		l[i] = tagID(l[i])
	}
	return l
}
func setX(path, name, val string) error {
	if val == "" {
		err := syscall.Removexattr(path, name)
		if err == syscall.ENODATA {
			return nil
		}
		return err
	}
	return syscall.Setxattr(path, name, []byte(val), 0)
}

func newEntry(path string) (*Entry, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return entryFrom(path, fi), nil
}
func entryFrom(path string, fi os.FileInfo) *Entry {
	e := &Entry{name: fi.Name(), path: path, mode: fi.Mode(), size: fi.Size(), mtime: fi.ModTime(), isDir: fi.IsDir(), nItems: -1}
	if path == "/" {
		e.name = "/"
	}
	fill := func(fi os.FileInfo) {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			e.uid, e.gid, e.dev, e.ino, e.nlink = st.Uid, st.Gid, uint64(st.Dev), st.Ino, uint64(st.Nlink)
		}
	}
	fill(fi)
	if fi.Mode()&os.ModeSymlink != 0 {
		e.isLink = true
		e.target, _ = os.Readlink(path)
		t, err := os.Stat(path)
		if err != nil {
			e.kind = KBroken
			return e
		}
		e.isDir, e.size, e.mtime = t.IsDir(), t.Size(), t.ModTime()
		e.mode = t.Mode() | os.ModeSymlink
	}
	e.kind = kindOf(e)
	e.tags = readTags(path)
	e.look = getxattr(path, xIcon)
	return e
}

func readDir(dir string) ([]*Entry, error) {
	des, err := os.ReadDir(dir)
	if err != nil && len(des) == 0 {
		return nil, err
	}
	out := make([]*Entry, len(des))
	var wg sync.WaitGroup
	n := 1
	if len(des) > 400 {
		n = 8
	}
	for w := 0; w < n; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := w; i < len(des); i += n {
				if fi, err := des[i].Info(); err == nil {
					out[i] = entryFrom(filepath.Join(dir, des[i].Name()), fi)
				}
			}
		}(w)
	}
	wg.Wait()
	res := out[:0]
	for _, e := range out {
		if e != nil {
			res = append(res, e)
		}
	}
	return res, nil
}

func countDir(p string) int {
	f, err := os.Open(p)
	if err != nil {
		return -2
	}
	defer f.Close()
	n := 0
	for {
		l, err := f.Readdirnames(4096)
		n += len(l)
		if err != nil || len(l) == 0 {
			return n
		}
	}
}

// natLess: natural order, "photo2" before "photo10", ignoring case
func natLess(a, b string) bool {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(x) && j < len(y) {
		if unicode.IsDigit(x[i]) && unicode.IsDigit(y[j]) {
			si, sj := i, j
			for i < len(x) && unicode.IsDigit(x[i]) {
				i++
			}
			for j < len(y) && unicode.IsDigit(y[j]) {
				j++
			}
			p, q := strings.TrimLeft(string(x[si:i]), "0"), strings.TrimLeft(string(y[sj:j]), "0")
			if len(p) != len(q) {
				return len(p) < len(q)
			}
			if p != q {
				return p < q
			}
			continue
		}
		if x[i] != y[j] {
			return x[i] < y[j]
		}
		i++
		j++
	}
	if len(x)-i != len(y)-j {
		return len(x)-i < len(y)-j
	}
	return a < b
}

func sortEntries(l []*Entry, by string, desc bool, sizes map[string]int64) {
	sz := func(e *Entry) int64 {
		if e.isDir {
			if s, ok := sizes[e.path]; ok {
				return s
			}
			return int64(e.nItems)
		}
		return e.size
	}
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i], l[j]
		if a.isDir != b.isDir {
			return a.isDir
		}
		c := 0
		switch by {
		case "size":
			c = cmp(sz(a), sz(b))
		case "date":
			c = cmp(a.mtime.UnixNano(), b.mtime.UnixNano())
		case "type":
			c = cmp(int64(a.kind), int64(b.kind))
			if c == 0 {
				c = strings.Compare(a.ext(), b.ext())
			}
		}
		if desc {
			c = -c
		}
		if c != 0 {
			return c < 0
		}
		if desc && by == "name" {
			return natLess(b.name, a.name)
		}
		return natLess(a.name, b.name)
	})
}
func cmp(a, b int64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func human(n int64) string {
	if n < 0 {
		return "–"
	}
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " B"
	}
	f := float64(n)
	for _, u := range []string{"kB", "MB", "GB", "TB", "PB"} {
		f /= 1000
		if f < 999.5 {
			p := 1
			if f >= 100 {
				p = 0
			}
			n := strconv.FormatFloat(f, 'f', p, 64)
			if lang == "it" {
				n = strings.Replace(n, ".", ",", 1)
			}
			return n + " " + u
		}
	}
	return T("very large")
}
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

var months = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

func when(t time.Time) string {
	if t.IsZero() {
		return "–"
	}
	n := time.Now()
	day := func(x time.Time) int {
		y, m, d := x.Date()
		return int(time.Date(y, m, d, 12, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	switch day(n) - day(t) {
	case 0:
		return T("today ") + t.Format("15:04")
	case 1:
		return T("yesterday ") + t.Format("15:04")
	}
	return fmt.Sprintf("%d %s %d", t.Day(), T(months[t.Month()-1]), t.Year())
}
func fullTime(t time.Time) string {
	if t.IsZero() {
		return "–"
	}
	return fmt.Sprintf("%d %s %d, %s", t.Day(), T(months[t.Month()-1]), t.Year(), t.Format("15:04:05"))
}
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return thousands(int64(n)) + " " + many
}

var home, _ = os.UserHomeDir()

func tilde(p string) string {
	if home != "" && home != "/" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + p[len(home):]
	}
	return p
}
func untilde(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return home + p[1:]
	}
	return p
}

var idMu sync.Mutex
var idCache = map[string]string{}

func idName(id uint32, group bool) string {
	s := strconv.Itoa(int(id))
	k := s
	if group {
		k = "g" + s
	}
	idMu.Lock()
	defer idMu.Unlock()
	if v, ok := idCache[k]; ok {
		return v
	}
	v := s
	if group {
		if g, err := user.LookupGroupId(s); err == nil {
			v = g.Name
		}
	} else if u, err := user.LookupId(s); err == nil {
		v = u.Username
	}
	idCache[k] = v
	return v
}

func permString(m os.FileMode) string {
	t := "-"
	switch {
	case m&os.ModeSymlink != 0:
		t = "l"
	case m.IsDir():
		t = "d"
	case m&os.ModeNamedPipe != 0:
		t = "p"
	case m&os.ModeSocket != 0:
		t = "s"
	case m&os.ModeCharDevice != 0:
		t = "c"
	case m&os.ModeDevice != 0:
		t = "b"
	}
	b := []byte(m.Perm().String()[1:])
	sp := func(on os.FileMode, i int, lo, up byte) {
		if m&on != 0 {
			if b[i] == 'x' {
				b[i] = lo
			} else {
				b[i] = up
			}
		}
	}
	sp(os.ModeSetuid, 2, 's', 'S')
	sp(os.ModeSetgid, 5, 's', 'S')
	sp(os.ModeSticky, 8, 't', 'T')
	return t + string(b)
}
func octal(m os.FileMode) string {
	o := uint32(m.Perm())
	if m&os.ModeSetuid != 0 {
		o |= 0o4000
	}
	if m&os.ModeSetgid != 0 {
		o |= 0o2000
	}
	if m&os.ModeSticky != 0 {
		o |= 0o1000
	}
	return fmt.Sprintf("%04o", o)
}
func modeFromOctal(o uint32) os.FileMode {
	m := os.FileMode(o & 0o777)
	if o&0o4000 != 0 {
		m |= os.ModeSetuid
	}
	if o&0o2000 != 0 {
		m |= os.ModeSetgid
	}
	if o&0o1000 != 0 {
		m |= os.ModeSticky
	}
	return m
}

func mimeOf(e *Entry) string {
	if e.isDir {
		return "inode/directory"
	}
	if m := mime.TypeByExtension("." + e.ext()); m != "" {
		return strings.TrimSpace(strings.Split(m, ";")[0])
	}
	switch e.kind {
	case KText, KCode, KConfig:
		return "text/plain"
	}
	return "application/octet-stream"
}

// an error in plain words
func why(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errNoTrash):
		return T("this drive has no trash; use /delete-forever")
	case errors.Is(err, os.ErrPermission):
		return T("permission denied")
	case errors.Is(err, os.ErrNotExist):
		return T("no longer exists")
	case errors.Is(err, os.ErrExist):
		return T("already exists")
	case errors.Is(err, syscall.ENOSPC):
		return T("the drive is full")
	case errors.Is(err, syscall.EROFS):
		return T("read-only drive")
	case errors.Is(err, syscall.ENOTDIR):
		return T("not a folder")
	case errors.Is(err, syscall.ENOTSUP):
		return T("this drive does not support that")
	case errors.Is(err, syscall.EINVAL):
		return T("name not allowed on this drive")
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// ---- drives

type Mount struct {
	dev, path, fs string
	total, free   uint64
	removable     bool
	mounted       bool
	label         string
}

func diskSpace(p string) (total, free uint64) {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil {
		return
	}
	return s.Blocks * uint64(s.Bsize), s.Bavail * uint64(s.Bsize)
}

func unescMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

func mounts() []Mount {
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
		if fi, err := os.Stat(p); !remote && (err != nil || !fi.IsDir()) {
			continue
		}
		seen[dev] = true
		m := Mount{dev: dev, path: p, fs: fs, mounted: true, label: filepath.Base(p),
			removable: strings.HasPrefix(p, "/run/media/") || strings.HasPrefix(p, "/media/") || strings.HasPrefix(p, "/mnt/")}
		if p == "/" {
			m.label = T("System")
		}
		if !remote {
			m.total, m.free = diskSpace(p)
		}
		out = append(out, m)
	}
	return out
}
