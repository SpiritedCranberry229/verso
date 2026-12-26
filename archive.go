package main

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type arcItem struct {
	name  string
	mode  os.FileMode
	size  int64
	mtime time.Time
	link  string
}

func arcFormat(name string) string {
	n := strings.ToLower(name)
	for _, f := range [][2]string{{".tar.gz", "gz"}, {".tgz", "gz"}, {".tar.bz2", "bz2"}, {".tbz2", "bz2"}, {".tbz", "bz2"}, {".tar.xz", "xz"},
		{".txz", "xz"}, {".tar.zst", "zst"}, {".tzst", "zst"}, {".tar", "tar"}, {".zip", "zip"}, {".jar", "zip"}, {".apk", "zip"},
		{".cbz", "zip"}, {".whl", "zip"}, {".7z", "7z"}, {".rar", "7z"}, {".iso", "7z"}, {".deb", "7z"}, {".rpm", "7z"}} {
		if strings.HasSuffix(n, f[0]) {
			return f[1]
		}
	}
	return ""
}
func browsable(name string) bool { f := arcFormat(name); return f != "" && f != "7z" }

// walkArchive visits every entry of zip and tar files (compressed ones too).
func walkArchive(file string, fn func(arcItem, io.Reader) error) error {
	f := arcFormat(file)
	if f == "zip" {
		z, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, m := range z.File {
			it := arcItem{name: m.Name, mode: m.Mode(), size: int64(m.UncompressedSize64), mtime: m.Modified}
			r, err := m.Open()
			if err != nil {
				if err := fn(it, strings.NewReader("")); err != nil {
					return err
				}
				continue
			}
			if it.mode&os.ModeSymlink != 0 {
				b, _ := io.ReadAll(io.LimitReader(r, 4096))
				it.link = string(b)
			}
			err = fn(it, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	var r io.Reader = in
	switch f {
	case "gz":
		if r, err = gzip.NewReader(in); err != nil {
			return err
		}
	case "bz2":
		r = bzip2.NewReader(in)
	case "xz", "zst":
		tool := map[string]string{"xz": "xz", "zst": "zstd"}[f]
		c := exec.Command(tool, "-dc")
		c.Stdin = in
		p, err := c.StdoutPipe()
		if err != nil {
			return err
		}
		if err := c.Start(); err != nil {
			return fmt.Errorf(T("the program %s is needed"), tool)
		}
		defer func() { p.Close(); c.Wait() }()
		r = p
	case "tar":
	default:
		return errors.New(T("unsupported format"))
	}
	t := tar.NewReader(r)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		it := arcItem{name: h.Name, mode: h.FileInfo().Mode(), size: h.Size, mtime: h.ModTime}
		if h.Typeflag == tar.TypeSymlink {
			it.link = h.Linkname
		}
		if h.Typeflag == tar.TypeLink {
			continue
		}
		if err := fn(it, t); err != nil {
			return err
		}
	}
}

func cleanArc(n string) string {
	return strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(n, `\`, "/")), "/")
}

// arcList lists a folder inside an archive. The path is "arc:/file.zip!inner".
func arcSplit(loc string) (file, inner string) {
	s := strings.TrimPrefix(loc, "arc:")
	i := strings.LastIndex(s, "!")
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}
func arcList(loc string) ([]*Entry, error) {
	file, inner := arcSplit(loc)
	m := map[string]*Entry{}
	var out []*Entry
	err := walkArchive(file, func(it arcItem, _ io.Reader) error {
		n := cleanArc(it.name)
		if inner != "" {
			if !strings.HasPrefix(n, inner+"/") {
				return nil
			}
			n = n[len(inner)+1:]
		}
		if n == "" {
			return nil
		}
		first, rest, deep := strings.Cut(n, "/")
		e := m[first]
		if e == nil {
			e = &Entry{name: first, path: "arc:" + file + "!" + path.Join(inner, first), arc: true, nItems: -1, mtime: it.mtime, mode: 0o755}
			m[first] = e
			out = append(out, e)
		}
		if deep && rest != "" || it.mode.IsDir() {
			e.isDir, e.kind, e.mode = true, KDir, e.mode|os.ModeDir
		}
		if !deep && !it.mode.IsDir() {
			e.size, e.mtime, e.mode, e.target = it.size, it.mtime, it.mode, it.link
			e.kind = kindOf(e)
		}
		return nil
	})
	return out, err
}

const maxExtract = 200 << 30

// extract unpacks into dir; only restricts it to some inner paths. os.Root keeps files from escaping the folder.
func (t *Task) extract(file, dir string, only []string, strip string) error {
	if arcFormat(file) == "7z" {
		for _, c := range [][]string{{"7z", "x", "-y", "-o" + dir, "--", file}, {"7zz", "x", "-y", "-o" + dir, "--", file}, {"bsdtar", "-xf", file, "-C", dir}} {
			if _, err := exec.LookPath(c[0]); err == nil {
				return exec.CommandContext(t.ctx, c[0], c[1:]...).Run()
			}
		}
		return errors.New(T("this format needs 7z or bsdtar"))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var written int64
	return walkArchive(file, func(it arcItem, r io.Reader) error {
		if t.ctx.Err() != nil {
			return t.ctx.Err()
		}
		n := cleanArc(it.name)
		if only != nil {
			ok := false
			for _, o := range only {
				ok = ok || n == o || strings.HasPrefix(n, o+"/")
			}
			if !ok {
				return nil
			}
		}
		if strip != "" {
			n = strings.TrimPrefix(n, strip+"/")
		}
		if n == "" {
			return nil
		}
		t.at(path.Base(n))
		t.n.Add(1)
		if it.mode.IsDir() {
			t.fail(n, root.MkdirAll(n, 0o755))
			return nil
		}
		if d := path.Dir(n); d != "." {
			if err := root.MkdirAll(d, 0o755); err != nil {
				t.fail(n, err)
				return nil
			}
		}
		if it.mode&os.ModeSymlink != 0 {
			tgt := path.Join(path.Dir("/"+n), it.link)
			if path.IsAbs(it.link) || strings.Contains(it.link, "..") && strings.HasPrefix(path.Join(path.Dir(n), it.link), "..") || tgt == "/" {
				t.fail(n, errors.New(T("link pointing outside, skipped")))
				return nil
			}
			t.fail(n, root.Symlink(it.link, n))
			return nil
		}
		if !it.mode.IsRegular() {
			return nil
		}
		w, err := root.OpenFile(n, os.O_CREATE|os.O_WRONLY|os.O_EXCL, it.mode.Perm()|0o600)
		if err != nil {
			t.fail(n, err)
			return nil
		}
		buf := make([]byte, 1<<18)
		for {
			k, e := r.Read(buf)
			if k > 0 {
				if _, err := w.Write(buf[:k]); err != nil {
					w.Close()
					return err
				}
				written += int64(k)
				t.done.Add(int64(k))
				if written > maxExtract {
					w.Close()
					return errors.New(T("suspicious archive: far too large once unpacked"))
				}
			}
			if t.ctx.Err() != nil {
				w.Close()
				return t.ctx.Err()
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				t.fail(n, e)
				break
			}
		}
		w.Close()
		root.Chtimes(n, time.Now(), it.mtime)
		return nil
	})
}

// extractHere unpacks next to the archive: a single top entry stays as it is, otherwise a folder is created.
func (t *Task) extractHere(file, dir string) *Record {
	rec := &Record{label: t.title}
	tmp, err := os.MkdirTemp(dir, ".verso-extract-")
	if err != nil {
		t.fail(file, err)
		return rec
	}
	defer os.RemoveAll(tmp)
	if err := t.extract(file, tmp, nil, ""); err != nil {
		t.fail(file, err)
		return rec
	}
	des, _ := os.ReadDir(tmp)
	stem, _ := splitExt(filepath.Base(file))
	var from, to string
	if len(des) == 1 {
		from, to = filepath.Join(tmp, des[0].Name()), uniquePath(filepath.Join(dir, des[0].Name()))
	} else {
		from, to = tmp, uniquePath(filepath.Join(dir, stem))
		os.Chmod(tmp, 0o755)
	}
	if err := os.Rename(from, to); err != nil {
		t.fail(file, err)
		return rec
	}
	rec.created = []string{to}
	return rec
}

func (t *Task) extractSome(file, dir string, only []string, strip string) *Record {
	rec := &Record{label: t.title}
	tmp, err := os.MkdirTemp(dir, ".verso-extract-")
	if err != nil {
		t.fail(file, err)
		return rec
	}
	defer os.RemoveAll(tmp)
	if err := t.extract(file, tmp, only, strip); err != nil {
		t.fail(file, err)
		return rec
	}
	des, _ := os.ReadDir(tmp)
	for _, d := range des {
		to := uniquePath(filepath.Join(dir, d.Name()))
		if err := os.Rename(filepath.Join(tmp, d.Name()), to); err != nil {
			t.fail(d.Name(), err)
			continue
		}
		rec.created = append(rec.created, to)
	}
	return rec
}

func (t *Task) compress(srcs []string, dst string) *Record {
	rec := &Record{label: t.title}
	for _, s := range srcs {
		sz, n := treeSize(t.ctx, s)
		t.total.Add(sz)
		t.nTotal.Add(n)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		t.fail(dst, err)
		return rec
	}
	var add func(p, name string, fi os.FileInfo) error
	var closeAll func() error
	body := func(w io.Writer, p string, limit int64) error {
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		buf := make([]byte, 1<<18)
		for limit != 0 {
			if t.ctx.Err() != nil {
				return t.ctx.Err()
			}
			b := buf
			if limit > 0 && int64(len(b)) > limit {
				b = b[:limit]
			}
			n, e := in.Read(b)
			if n > 0 {
				if _, err := w.Write(b[:n]); err != nil {
					return err
				}
				limit -= int64(n)
				t.done.Add(int64(n))
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				return e
			}
		}
		return nil
	}
	if arcFormat(dst) == "zip" {
		z := zip.NewWriter(out)
		closeAll = z.Close
		add = func(p, name string, fi os.FileInfo) error {
			h, err := zip.FileInfoHeader(fi)
			if err != nil {
				return err
			}
			h.Name, h.Method = name, zip.Deflate
			if fi.IsDir() {
				h.Name += "/"
				h.Method = zip.Store
			}
			w, err := z.CreateHeader(h)
			if err != nil || fi.IsDir() {
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				l, _ := os.Readlink(p)
				_, err = w.Write([]byte(l))
				return err
			}
			return body(w, p, -1)
		}
	} else {
		g := gzip.NewWriter(out)
		tw := tar.NewWriter(g)
		closeAll = func() error { return errors.Join(tw.Close(), g.Close()) }
		add = func(p, name string, fi os.FileInfo) error {
			l := ""
			if fi.Mode()&os.ModeSymlink != 0 {
				l, _ = os.Readlink(p)
			}
			h, err := tar.FileInfoHeader(fi, l)
			if err != nil {
				return err
			}
			h.Name = name
			if fi.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil || !fi.Mode().IsRegular() {
				return err
			}
			return body(tw, p, fi.Size())
		}
	}
	fatal := error(nil)
	for _, s := range srcs {
		base := filepath.Dir(s)
		err := filepath.WalkDir(s, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				t.fail(p, err)
				return nil
			}
			fi, err := d.Info()
			if err != nil || p == dst || fi.Mode()&(os.ModeSocket|os.ModeNamedPipe|os.ModeDevice) != 0 {
				return nil
			}
			if fi.Mode().IsRegular() {
				f, err := os.Open(p)
				if err != nil {
					t.fail(p, err)
					return nil
				}
				f.Close()
			}
			rel, _ := filepath.Rel(base, p)
			t.at(d.Name())
			t.n.Add(1)
			if err := add(p, filepath.ToSlash(rel), fi); err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			fatal = err
			break
		}
	}
	err = errors.Join(fatal, closeAll(), out.Close())
	if err != nil {
		os.Remove(dst)
		t.fail(dst, err)
		return rec
	}
	rec.created = []string{dst}
	return rec
}
