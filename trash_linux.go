package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ---- trash, following freedesktop.org (shared with Dolphin, Nautilus…)

func trashHome() string {
	d := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".local/share")
	}
	return filepath.Join(d, "Trash")
}

func topDir(p string) string {
	d := devOf(p)
	for p != "/" && devOf(filepath.Dir(p)) == d {
		p = filepath.Dir(p)
	}
	return p
}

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

// trashDirs: a trash per drive, the one at home first. It only reads the list of
// mounts: asking a sleeping drive how it is would already mean waiting for it.
func trashDirs() [][][2]string {
	out := [][][2]string{{{trashHome(), ""}}}
	uid := strconv.Itoa(os.Getuid())
	for _, m := range mountPoints() {
		out = append(out, [][2]string{{filepath.Join(m.path, ".Trash-"+uid), m.path}, {filepath.Join(m.path, ".Trash/"+uid), m.path}})
	}
	return out
}

// trashRead is the trash of one drive, being read: whoever asks again in the
// meantime waits for the same reading, so a drive that never answers keeps one goroutine busy, not one for every click.
type trashRead struct {
	done chan struct{}
	l    []*Entry
}

var (
	trashMu   sync.Mutex
	trashBusy = map[string]*trashRead{}
)

func trashStart(ds [][2]string) *trashRead {
	trashMu.Lock()
	defer trashMu.Unlock()
	k := ds[0][0]
	if r := trashBusy[k]; r != nil {
		return r
	}
	r := &trashRead{done: make(chan struct{})}
	trashBusy[k] = r
	go func() {
		for _, d := range ds {
			r.l = append(r.l, trashIn(d)...)
		}
		trashMu.Lock()
		delete(trashBusy, k)
		trashMu.Unlock()
		close(r.done)
	}()
	return r
}

// trashGather reads every trash at the same time. What does not answer within
// the patience given comes back in late, still being read.
func trashGather(patience time.Duration) (out []*Entry, late []*trashRead) {
	var rs []*trashRead
	for _, ds := range trashDirs() {
		rs = append(rs, trashStart(ds))
	}
	<-rs[0].done // home is where verso lives: always wait for it
	end := time.After(patience)
	over := false
	for _, r := range rs {
		if !over {
			select {
			case <-r.done:
			case <-end:
				over = true
			}
		}
		select {
		case <-r.done:
			out = append(out, r.l...)
		default:
			late = append(late, r)
		}
	}
	return
}

const trashPatience = 400 * time.Millisecond

func trashList() []*Entry {
	l, _ := trashGather(10 * time.Second)
	return l
}

func trashIn(d [2]string) (out []*Entry) {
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
	return
}

func trashClosed() error { return nil }
