package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Record describes what an operation really did, so there is always a way back.
type Record struct {
	label   string
	moved   []pair
	created []string
	trashed []TrashRec
	modes   []modeRec
}
type pair struct{ from, to string }
type modeRec struct {
	path string
	mode os.FileMode
}
type TrashRec struct {
	orig, file, info string
	when             time.Time
}

func (r *Record) empty() bool {
	return len(r.moved)+len(r.created)+len(r.trashed)+len(r.modes) == 0
}

type Task struct {
	title       string
	total, done atomic.Int64
	nTotal, n   atomic.Int64
	mu          sync.Mutex
	cur         string
	errs        []string
	ctx         context.Context
	cancel      context.CancelFunc
	start, end  time.Time
	finished    bool
	rec         *Record
	op          string // copy, move, trash, delete, extract, compress, undo
}

func newTask(op, title string) *Task {
	t := &Task{op: op, title: title, start: time.Now()}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	return t
}
func (t *Task) at(s string) { t.mu.Lock(); t.cur = s; t.mu.Unlock() }
func (t *Task) fail(name string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	t.mu.Lock()
	t.errs = append(t.errs, filepath.Base(name)+": "+why(err))
	t.mu.Unlock()
}
func (t *Task) frac() float64 {
	if t.finished {
		return 1
	}
	if tot := t.total.Load(); tot > 0 {
		return clamp01(float64(t.done.Load()) / float64(tot))
	}
	if tot := t.nTotal.Load(); tot > 0 {
		return clamp01(float64(t.n.Load()) / float64(tot))
	}
	return 0
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func splitExt(name string) (string, string) {
	low := strings.ToLower(name)
	for _, x := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst"} {
		if strings.HasSuffix(low, x) && len(name) > len(x) {
			return name[:len(name)-len(x)], name[len(name)-len(x):]
		}
	}
	x := filepath.Ext(name)
	if x == name || x == "." {
		return name, ""
	}
	return name[:len(name)-len(x)], x
}

func uniquePath(p string) string {
	if !exists(p) {
		return p
	}
	dir, name := filepath.Split(p)
	stem, x := splitExt(name)
	if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
		stem, x = name, ""
	}
	for i := 2; ; i++ {
		q := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, x))
		if !exists(q) {
			return q
		}
	}
}

func inside(child, parent string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

// realInside compares real paths: a symbolic link must not fool the copy.
func realInside(dst, src string) bool {
	fi, err := os.Lstat(src)
	if err != nil || !fi.IsDir() {
		return false
	}
	d, e1 := filepath.EvalSymlinks(dst)
	s, e2 := filepath.EvalSymlinks(src)
	return e1 == nil && e2 == nil && inside(d, s)
}

// folders never to be touched by mistake
func protected(p string) bool {
	p = filepath.Clean(p)
	if p == "/" || p == home || p == filepath.Dir(home) {
		return true
	}
	if filepath.Dir(p) == "/" {
		switch filepath.Base(p) {
		case "bin", "boot", "dev", "etc", "home", "lib", "lib64", "proc", "root", "run", "sbin", "sys", "usr", "var", "opt", "tmp", "mnt", "media", "srv":
			return true
		}
	}
	return false
}

func treeSize(ctx context.Context, p string) (size, n int64) {
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		n++
		if d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil {
				size += fi.Size()
			}
		}
		return nil
	})
	return
}

const ficlone = 0x40049409

func ioctl(fd, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

func (t *Task) copyFile(src, dst string, fi os.FileInfo) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(filepath.Dir(dst), fmt.Sprintf(".verso-%d-%d.part", os.Getpid(), time.Now().UnixNano()))
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	base := t.done.Load()
	// instant copy on btrfs/xfs
	if ioctl(out.Fd(), ficlone, in.Fd()) != nil {
		buf := make([]byte, 1<<20)
		for {
			if t.ctx.Err() != nil {
				out.Close()
				return t.ctx.Err()
			}
			n, e := in.Read(buf)
			if n > 0 {
				if _, err = out.Write(buf[:n]); err != nil {
					out.Close()
					return err
				}
				t.done.Add(int64(n))
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				out.Close()
				return e
			}
		}
	}
	t.done.Store(base + fi.Size())
	if err = out.Close(); err != nil {
		return err
	}
	for _, x := range []string{xTags, xNote, xIcon} {
		if v := getxattr(src, x); v != "" {
			setX(tmp, x, v)
		}
	}
	os.Chmod(tmp, fi.Mode().Perm())
	os.Chtimes(tmp, time.Now(), fi.ModTime())
	if exists(dst) {
		return os.ErrExist
	}
	return os.Rename(tmp, dst)
}

// copyTree copies everything; returns false if something failed.
func (t *Task) copyTree(src, dst string) bool {
	if t.ctx.Err() != nil {
		return false
	}
	fi, err := os.Lstat(src)
	if err != nil {
		t.fail(src, err)
		return false
	}
	t.at(filepath.Base(src))
	t.n.Add(1)
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		l, err := os.Readlink(src)
		if err == nil {
			err = os.Symlink(l, dst)
		}
		t.fail(src, err)
		return err == nil
	case fi.IsDir():
		if err := os.Mkdir(dst, 0o700); err != nil {
			t.fail(src, err)
			return false
		}
		des, err := os.ReadDir(src)
		t.fail(src, err)
		ok := err == nil
		for _, d := range des {
			ok = t.copyTree(filepath.Join(src, d.Name()), filepath.Join(dst, d.Name())) && ok
		}
		for _, x := range []string{xTags, xNote, xIcon} {
			if v := getxattr(src, x); v != "" {
				setX(dst, x, v)
			}
		}
		os.Chmod(dst, fi.Mode().Perm())
		os.Chtimes(dst, time.Now(), fi.ModTime())
		return ok
	case fi.Mode().IsRegular():
		err := t.copyFile(src, dst, fi)
		t.fail(src, err)
		return err == nil
	}
	t.fail(src, errors.New(T("special file, not copied")))
	return false
}

// moveOne moves, across drives too. The original goes only once the copy is complete.
func (t *Task) moveOne(src, dst string) bool {
	if exists(dst) {
		t.fail(src, os.ErrExist)
		return false
	}
	t.at(filepath.Base(src))
	err := os.Rename(src, dst)
	if err == nil {
		t.n.Add(1)
		return true
	}
	if !errors.Is(err, syscall.EXDEV) {
		t.fail(src, err)
		return false
	}
	if !t.copyTree(src, dst) {
		os.RemoveAll(dst) // the destination was new: remove the partial copy
		return false
	}
	if err := os.RemoveAll(src); err != nil {
		t.fail(src, err)
	}
	return true
}

type Policy int

const (
	KeepBoth Policy = iota
	Replace
	Skip
	Merge
)

func conflicts(srcs []string, dir string) (out []string) {
	for _, s := range srcs {
		if filepath.Dir(s) != dir && exists(filepath.Join(dir, filepath.Base(s))) {
			out = append(out, s)
		}
	}
	return
}

func isRealDir(p string) bool { fi, err := os.Lstat(p); return err == nil && fi.IsDir() }

func (t *Task) transfer(srcs []string, dir string, move bool, pol Policy) *Record {
	rec := &Record{label: t.title}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.fail(dir, syscall.ENOTDIR)
		return rec
	}
	if !move {
		for _, s := range srcs {
			sz, n := treeSize(t.ctx, s)
			t.total.Add(sz)
			t.nTotal.Add(n)
		}
	} else {
		t.nTotal.Store(int64(len(srcs)))
	}
	var one func(src, dst string)
	one = func(src, dst string) {
		if t.ctx.Err() != nil {
			return
		}
		if realInside(filepath.Dir(dst), src) {
			t.fail(src, errors.New(T("a folder cannot go inside itself")))
			return
		}
		if src == dst {
			if move {
				return
			}
			dst = uniquePath(dst)
		} else if exists(dst) {
			switch pol {
			case Skip:
				return
			case KeepBoth:
				dst = uniquePath(dst)
			case Merge:
				if isRealDir(src) && isRealDir(dst) {
					des, err := os.ReadDir(src)
					t.fail(src, err)
					for _, d := range des {
						one(filepath.Join(src, d.Name()), filepath.Join(dst, d.Name()))
					}
					if move {
						os.Remove(src) // only works if it is left empty
					}
					return
				}
				fallthrough
			case Replace:
				// same file reached by two paths: do not trash it and then copy it
				if a, e1 := os.Stat(src); e1 == nil {
					if b, e2 := os.Stat(dst); e2 == nil && os.SameFile(a, b) {
						t.fail(src, errors.New(T("source and destination are the same file")))
						return
					}
				}
				if realInside(src, dst) {
					t.fail(src, errors.New(T("it would replace the folder that contains it")))
					return
				}
				tr, err := trashPut(dst)
				if err != nil {
					t.fail(dst, err)
					return
				}
				rec.trashed = append(rec.trashed, tr)
			}
		}
		if move {
			if t.moveOne(src, dst) {
				rec.moved = append(rec.moved, pair{src, dst})
			}
		} else if t.copyTree(src, dst) || exists(dst) {
			rec.created = append(rec.created, dst)
		}
	}
	for _, s := range srcs {
		one(s, filepath.Join(dir, filepath.Base(s)))
	}
	return rec
}

// invert undoes a Record and returns the one that redoes it.
func (t *Task) invert(r *Record) *Record {
	out := &Record{label: r.label}
	t.nTotal.Store(int64(len(r.created) + len(r.moved) + len(r.trashed) + len(r.modes)))
	for _, p := range r.created {
		tr, err := trashPut(p)
		t.fail(p, err)
		if err == nil {
			out.trashed = append(out.trashed, tr)
		}
		t.n.Add(1)
	}
	for i := len(r.moved) - 1; i >= 0; i-- {
		m := r.moved[i]
		os.MkdirAll(filepath.Dir(m.from), 0o755)
		if t.moveOne(m.to, m.from) {
			out.moved = append(out.moved, pair{m.to, m.from})
		}
	}
	for _, tr := range r.trashed {
		p, err := trashRestore(tr, t)
		t.fail(tr.orig, err)
		if err == nil {
			out.created = append(out.created, p)
		}
		t.n.Add(1)
	}
	for _, m := range r.modes {
		if fi, err := os.Stat(m.path); err == nil {
			out.modes = append(out.modes, modeRec{m.path, fi.Mode()})
			t.fail(m.path, os.Chmod(m.path, m.mode))
		}
	}
	return out
}

// ---- trash, following freedesktop.org (shared with Dolphin, Nautilus…)

func trashHome() string {
	d := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".local/share")
	}
	return filepath.Join(d, "Trash")
}
func devOf(p string) uint64 {
	var st syscall.Stat_t
	if syscall.Lstat(p, &st) != nil {
		return 0
	}
	return uint64(st.Dev)
}
func topDir(p string) string {
	d := devOf(p)
	for p != "/" && devOf(filepath.Dir(p)) == d {
		p = filepath.Dir(p)
	}
	return p
}

var errNoTrash = errors.New("no trash")

func trashDirFor(p string) (dir, top string, err error) {
	h := trashHome()
	if err := os.MkdirAll(filepath.Join(h, "files"), 0o700); err != nil {
		return "", "", err
	}
	os.MkdirAll(filepath.Join(h, "info"), 0o700)
	if devOf(filepath.Dir(p)) == devOf(h) {
		return h, "", nil
	}
	top = topDir(filepath.Dir(p))
	uid := strconv.Itoa(os.Getuid())
	if fi, e := os.Lstat(filepath.Join(top, ".Trash")); e == nil && fi.IsDir() && fi.Mode()&os.ModeSticky != 0 {
		dir = filepath.Join(top, ".Trash", uid)
	} else {
		dir = filepath.Join(top, ".Trash-"+uid)
	}
	if fi, e := os.Lstat(dir); e == nil && !fi.IsDir() {
		return "", "", errNoTrash
	}
	if os.MkdirAll(filepath.Join(dir, "files"), 0o700) != nil || os.MkdirAll(filepath.Join(dir, "info"), 0o700) != nil {
		return "", "", errNoTrash
	}
	return dir, top, nil
}

func trashPut(p string) (TrashRec, error) {
	var tr TrashRec
	if protected(p) {
		return tr, errors.New(T("protected system folder"))
	}
	if _, err := os.Lstat(p); err != nil {
		return tr, err
	}
	dir, top, err := trashDirFor(p)
	if err != nil {
		return tr, err
	}
	if inside(dir, p) || inside(p, dir) {
		return tr, errors.New(T("it is already in the trash, or contains it"))
	}
	stored := p
	if top != "" {
		stored, _ = filepath.Rel(top, p)
	}
	now := time.Now()
	stem, x := splitExt(filepath.Base(p))
	for i := 1; i < 100000; i++ {
		name := filepath.Base(p)
		if i > 1 {
			name = fmt.Sprintf("%s.%d%s", stem, i, x)
		}
		info := filepath.Join(dir, "info", name+".trashinfo")
		f, err := os.OpenFile(info, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return tr, err
		}
		file := filepath.Join(dir, "files", name)
		if exists(file) {
			f.Close()
			os.Remove(info)
			continue
		}
		_, err = fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", (&url.URL{Path: stored}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
		if e := f.Close(); err == nil {
			err = e
		}
		if err == nil {
			err = os.Rename(p, file)
		}
		if err != nil {
			os.Remove(info)
			if errors.Is(err, syscall.EXDEV) {
				err = errNoTrash
			}
			return tr, err
		}
		return TrashRec{p, file, info, now}, nil
	}
	return tr, errors.New(T("the trash is full of files with this name"))
}

func trashRestore(tr TrashRec, t *Task) (string, error) {
	if !exists(tr.file) {
		return "", os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Dir(tr.orig), 0o755); err != nil {
		return "", err
	}
	dst := uniquePath(tr.orig)
	if err := os.Rename(tr.file, dst); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return "", err
		}
		if !t.copyTree(tr.file, dst) {
			return "", errors.New(T("restore failed"))
		}
		os.RemoveAll(tr.file)
	}
	os.Remove(tr.info)
	return dst, nil
}

func trashDirs() [][2]string {
	out := [][2]string{{trashHome(), ""}}
	uid := strconv.Itoa(os.Getuid())
	for _, m := range mounts() {
		for _, d := range []string{".Trash-" + uid, ".Trash/" + uid} {
			out = append(out, [2]string{filepath.Join(m.path, d), m.path})
		}
	}
	return out
}

func trashList() (out []*Entry) {
	for _, d := range trashDirs() {
		infos, _ := os.ReadDir(filepath.Join(d[0], "info"))
		for _, i := range infos {
			name, ok := strings.CutSuffix(i.Name(), ".trashinfo")
			if !ok {
				continue
			}
			b, _ := os.ReadFile(filepath.Join(d[0], "info", i.Name()))
			tr := TrashRec{file: filepath.Join(d[0], "files", name), info: filepath.Join(d[0], "info", i.Name())}
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "Path="); ok {
					if u, err := url.PathUnescape(v); err == nil {
						v = u
					}
					if !filepath.IsAbs(v) {
						v = filepath.Join(d[1], v)
					}
					tr.orig = filepath.Clean(v)
				}
				if v, ok := strings.CutPrefix(l, "DeletionDate="); ok {
					tr.when, _ = time.ParseInLocation("2006-01-02T15:04:05", strings.TrimSpace(v), time.Local)
				}
			}
			e, err := newEntry(tr.file)
			if err != nil || tr.orig == "" {
				continue
			}
			e.trash, e.name, e.mtime = &tr, filepath.Base(tr.orig), tr.when
			e.note = tilde(filepath.Dir(tr.orig))
			e.kind = kindOf(e)
			out = append(out, e)
		}
	}
	return
}

// removeForever really deletes. If a folder is read-only it tries to unlock it.
func (t *Task) removeForever(p string) error {
	if protected(p) {
		return errors.New(T("protected system folder"))
	}
	t.at(filepath.Base(p))
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
			if d != nil && d.IsDir() {
				if i, e := d.Info(); e == nil && i.Mode().Perm()&0o700 != 0o700 {
					os.Chmod(q, 0o700)
				}
			}
			return nil
		})
	}
	return os.RemoveAll(p)
}
