package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
	op          string          // copy, move, trash, delete, extract, compress, undo
	src, dst    string          // where the files come from and go, if it is known
	air         [flights]flight // the sheets in the animation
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
		return contains(systemFolders, filepath.Base(p))
	}
	return false
}

func treeSize(ctx context.Context, p string) (size, n int64) {
	filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if q == "/System/Volumes" && p != q { // on macOS, the same files once more
			return filepath.SkipDir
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
	if !clone(out, in) {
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

func devOf(p string) uint64 {
	var st syscall.Stat_t
	if syscall.Lstat(p, &st) != nil {
		return 0
	}
	return uint64(st.Dev)
}

var errNoTrash = errors.New("no trash")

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
