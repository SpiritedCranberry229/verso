package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// fuzzy: score > 0 if all the letters of q appear in s in order.
func fuzzy(q, s string) int {
	if q == "" {
		return 1
	}
	lq, ls := []rune(strings.ToLower(q)), []rune(strings.ToLower(s))
	if i := strings.Index(string(ls), string(lq)); i >= 0 {
		sc := 1000 - min(i, 200) - min(len(ls), 200)
		if i == 0 {
			sc += 300
		}
		return sc
	}
	k, sc, run := 0, 100, 0
	for i, r := range ls {
		if k < len(lq) && r == lq[k] {
			k++
			run++
			sc += run * 3
			if i == 0 || !unicode.IsLetter(ls[i-1]) {
				sc += 12
			}
		} else {
			run = 0
			sc--
		}
	}
	if k < len(lq) {
		return 0
	}
	return max(1, sc)
}

// Query: "invoice ext:pdf type:image size:>10M date:<7d tag:Red text:hello"
type Query struct {
	raw, words, text, tag string
	exts                  []string
	kind                  Kind
	hasKind               bool
	minS, maxS            int64
	newer, older          time.Time
	glob                  string
}

func parseSize(s string) int64 {
	s = strings.ToUpper(strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(s), "B"), "I"))
	m := int64(1)
	for i, u := range "KMGT" {
		if strings.HasSuffix(s, string(u)) {
			s = s[:len(s)-1]
			for j := 0; j <= i; j++ {
				m *= 1000
			}
		}
	}
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return int64(f * float64(m))
}
func parseAge(s string) time.Duration {
	if s == "" {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimRight(s, "hgdswmay"))
	h := map[byte]int{'h': 1, 'g': 24, 'd': 24, 's': 24 * 7, 'w': 24 * 7, 'y': 24 * 365, 'm': 24 * 30, 'a': 24 * 365}[s[len(s)-1]]
	if h == 0 {
		h = 24
	}
	return time.Duration(n*h) * time.Hour
}

func parseQuery(s string) *Query {
	q := &Query{raw: s, maxS: -1}
	for _, k := range []string{"text:", "testo:"} {
		if i := strings.Index(s, k); i == 0 || i > 0 && s[i-1] == ' ' {
			q.text, s = strings.Trim(s[i+len(k):], `" `), s[:i]
		}
	}
	var words []string
	for _, w := range strings.Fields(s) {
		k, v, ok := strings.Cut(w, ":")
		switch {
		case ok && (k == "ext" || k == "est"):
			for _, x := range strings.Split(v, ",") {
				q.exts = append(q.exts, strings.ToLower(strings.TrimPrefix(x, ".")))
			}
		case ok && (k == "type" || k == "tipo"):
			for i, n := range kindNames {
				if v != "" && (strings.HasPrefix(strings.ToLower(n), strings.ToLower(v)) || strings.HasPrefix(strings.ToLower(T(n)), strings.ToLower(v))) {
					q.kind, q.hasKind = Kind(i), true
				}
			}
		case ok && k == "tag":
			q.tag = tagID(v)
		case ok && (k == "size" || k == "dim"):
			if strings.HasPrefix(v, "<") {
				q.maxS = parseSize(v[1:])
			} else {
				q.minS = parseSize(strings.TrimPrefix(v, ">"))
			}
		case ok && (k == "date" || k == "data"):
			if strings.HasPrefix(v, ">") {
				q.older = time.Now().Add(-parseAge(v[1:]))
			} else {
				q.newer = time.Now().Add(-parseAge(strings.TrimPrefix(v, "<")))
			}
		case strings.ContainsAny(w, "*?"):
			q.glob = strings.ToLower(w)
		default:
			words = append(words, w)
		}
	}
	q.words = strings.Join(words, " ")
	return q
}

func (q *Query) score(e *Entry) int {
	if len(q.exts) > 0 {
		ok := false
		for _, x := range q.exts {
			ok = ok || !e.isDir && e.ext() == x
		}
		if !ok {
			return 0
		}
	}
	if q.hasKind && e.kind != q.kind || q.minS > 0 && (e.isDir || e.size < q.minS) || q.maxS >= 0 && (e.isDir || e.size > q.maxS) ||
		!q.newer.IsZero() && e.mtime.Before(q.newer) || !q.older.IsZero() && e.mtime.After(q.older) {
		return 0
	}
	if q.glob != "" {
		if ok, _ := filepath.Match(q.glob, strings.ToLower(e.name)); !ok {
			return 0
		}
	}
	if q.tag != "" {
		ok := false
		for _, t := range e.tags {
			ok = ok || strings.EqualFold(t, q.tag)
		}
		if !ok {
			return 0
		}
	}
	sc := 1
	for _, w := range strings.Fields(q.words) {
		s := fuzzy(w, e.name)
		if s == 0 {
			return 0
		}
		sc += s
	}
	return sc
}

const maxResults = 3000

// search walks the tree and delivers results in batches.
func search(ctx context.Context, root string, q *Query, hidden bool, out func([]*Entry), prog func(int)) {
	var batch []*Entry
	last := time.Now()
	n, found := 0, 0
	flush := func() {
		if len(batch) > 0 {
			out(batch)
			batch = nil
		}
		prog(n)
		last = time.Now()
	}
	strict := strings.ToLower(q.words)
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || found >= maxResults {
			return filepath.SkipAll
		}
		if err != nil || p == root {
			return nil
		}
		n++
		if d.IsDir() && (!hidden && strings.HasPrefix(d.Name(), ".") || p == "/proc" || p == "/sys" || p == "/dev" || p == "/System/Volumes" || d.Name() == "node_modules" && !hidden) {
			return filepath.SkipDir
		}
		if time.Since(last) > 120*time.Millisecond {
			flush()
		}
		if !hidden && strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		// in a recursive search every word must appear whole: less noise
		for _, w := range strings.Fields(strict) {
			if !strings.Contains(strings.ToLower(d.Name()), w) {
				return nil
			}
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := entryFrom(p, fi)
		if q.score(e) == 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(p))
		e.note = rel
		if q.text != "" {
			if e.isDir || !e.mode.IsRegular() || e.size > 32<<20 {
				return nil
			}
			ln, tx := grepFile(p, strings.ToLower(q.text))
			if ln == 0 {
				return nil
			}
			e.line, e.note = ln, fmt.Sprintf(T("%d: %s"), ln, tx)
		}
		batch = append(batch, e)
		found++
		return nil
	})
	flush()
}

func grepFile(p, low string) (int, string) {
	f, err := os.Open(p)
	if err != nil {
		return 0, ""
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	if h, _ := r.Peek(1024); bytes.IndexByte(h, 0) >= 0 {
		return 0, ""
	}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 4<<20)
	for n := 1; s.Scan(); n++ {
		if strings.Contains(strings.ToLower(s.Text()), low) {
			return n, fit(strings.TrimSpace(s.Text()), 200)
		}
	}
	return 0, ""
}

func fileHash(ctx context.Context, p string, n int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<18)
	for n != 0 {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		k, e := f.Read(buf)
		h.Write(buf[:k])
		if n > 0 {
			n = max(0, n-int64(k))
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// duplicates: same size, then same start, then same full checksum.
func duplicates(ctx context.Context, root string, hidden bool, prog func(string)) []*Entry {
	bySize := map[int64][]*Entry{}
	seen := map[[2]uint64]bool{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if !hidden && strings.HasPrefix(d.Name(), ".") && p != root {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil && fi.Size() > 0 {
				x := entryFrom(p, fi)
				if k := [2]uint64{x.dev, x.ino}; !seen[k] { // hard links waste no space
					seen[k] = true
					bySize[x.size] = append(bySize[x.size], x)
				}
			}
		}
		return nil
	})
	var out [][]*Entry
	for _, l := range bySize {
		if len(l) < 2 {
			continue
		}
		groups := [][]*Entry{l}
		for _, lim := range []int64{64 << 10, -1} {
			var next [][]*Entry
			for _, g := range groups {
				m := map[string][]*Entry{}
				for _, e := range g {
					prog(e.name)
					if h, err := fileHash(ctx, e.path, lim); err == nil {
						m[h] = append(m[h], e)
					}
				}
				for _, x := range m {
					if len(x) > 1 {
						next = append(next, x)
					}
				}
			}
			groups = next
		}
		out = append(out, groups...)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i][0].size*int64(len(out[i])-1) > out[j][0].size*int64(len(out[j])-1)
	})
	var res []*Entry
	for i, g := range out {
		sort.Slice(g, func(a, b int) bool { return g[a].path < g[b].path })
		for _, e := range g {
			rel, _ := filepath.Rel(root, filepath.Dir(e.path))
			e.group, e.note = i+1, fmt.Sprintf(T("group %d, in %s"), i+1, rel)
			res = append(res, e)
		}
	}
	return res
}

// ---- git

type Git struct {
	branch string
	st     map[string]string // path → state
	dirty  int
}

func gitStatus(dir string) *Git {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	g := func(a ...string) (string, error) {
		// fsmonitor off: an untrusted repository must not run anything
		c := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-C", dir}, a...)...)
		c.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
		o, err := c.Output()
		return string(o), err
	}
	root, err := g("rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	root = strings.TrimSuffix(root, "\n")
	out, err := g("status", "--porcelain=v1", "-z", "-b", "--ignore-submodules=all", "--", ".")
	if err != nil {
		return nil
	}
	r := &Git{st: map[string]string{}}
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		l := parts[i]
		if b, ok := strings.CutPrefix(l, "## "); ok {
			b = strings.TrimPrefix(b, "No commits yet on ")
			r.branch, _, _ = strings.Cut(b, "...")
			continue
		}
		if len(l) < 4 {
			continue
		}
		c := strings.TrimSpace(l[:2])
		if c == "??" {
			c = "?"
		}
		c = c[:1]
		if l[0] == 'R' || l[0] == 'C' {
			i++
		}
		r.dirty++
		p := filepath.Join(root, l[3:])
		for q := p; inside(q, dir) && q != dir; q = filepath.Dir(q) {
			if q == p {
				r.st[q] = c
			} else if r.st[q] == "" {
				r.st[q] = "•"
			}
		}
	}
	return r
}
