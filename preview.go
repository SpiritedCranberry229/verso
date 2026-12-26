package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Span struct {
	s string
	c int // 0 text, 1 keyword, 2 string, 3 comment, 4 number, 5 title, 6 dim, 7 folder
	b bool
	e *Entry // draws the small icon of this item in the first two columns
}

type Preview struct {
	ready bool
	lines [][]Span
	img   *image.RGBA
	info  []([2]string)
	err   string
	stamp time.Time
	used  time.Time
	code  bool
}

const maxPreview = 256 << 10

func isText(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	bad, n := 0, 0
	for len(b) > 0 {
		r, k := utf8.DecodeRune(b)
		if r == utf8.RuneError && len(b) > 4 || r < 9 {
			bad++
		}
		n++
		b = b[k:]
	}
	return bad*20 < n
}

func readHead(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

func makePreview(e *Entry) *Preview {
	pv := &Preview{ready: true, stamp: e.mtime}
	fail := func(err error) *Preview { pv.err = T("No preview: ") + why(err); return pv }
	if e.arc {
		if e.isDir {
			return previewDir(pv, e)
		}
		file, inner := arcSplit(e.path)
		var b []byte
		stop := errors.New("found")
		err := walkArchive(file, func(it arcItem, r io.Reader) error {
			if cleanArc(it.name) == inner {
				b, _ = io.ReadAll(io.LimitReader(r, 8<<20))
				return stop
			}
			return nil
		})
		if err != stop {
			return fail(os.ErrNotExist)
		}
		if e.kind == KImage {
			pv.img = decode(bytes.NewReader(b), thumbSize)
		}
		if pv.img == nil {
			bodyPreview(pv, e, b)
		}
		return pv
	}
	if e.isDir {
		return previewDir(pv, e)
	}
	if !e.mode.IsRegular() && !e.isLink || e.kind == KSpecial {
		pv.err = T("Special file: nothing to show.")
		return pv
	}
	if e.kind == KBroken {
		pv.err = T("The link points to ") + e.target + T(", which does not exist.")
		return pv
	}
	if e.size == 0 {
		pv.err = T("Empty file.")
		return pv
	}
	if browsable(e.name) {
		l, err := arcList("arc:" + e.path + "!")
		if err != nil {
			return fail(err)
		}
		sortEntries(l, "name", false, nil)
		listLines(pv, l)
		return pv
	}
	switch e.kind {
	case KImage, KVideo, KPDF, KAudio, KDoc, KSheet, KSlides:
		pv.img = thumb(e)
		if e.kind == KVideo || e.kind == KAudio {
			pv.info = probe(e.path)
		}
		if e.kind == KPDF && pv.img == nil {
			if out := run(4*time.Second, "pdftotext", "-l", "3", "-layout", e.path, "-"); out != nil {
				bodyPreview(pv, e, out)
				return pv
			}
		}
	}
	if pv.img != nil {
		return pv
	}
	if e.kind == KVideo || e.kind == KAudio {
		return pv
	}
	b, err := readHead(e.path, maxPreview)
	if err != nil {
		return fail(err)
	}
	bodyPreview(pv, e, b)
	return pv
}

func bodyPreview(pv *Preview, e *Entry, b []byte) {
	if isText(b) {
		pv.code = e.kind == KCode || e.kind == KConfig
		pv.lines = highlight(string(b), e)
		return
	}
	for o := 0; o < len(b) && o < 4096; o += 16 { // hex dump
		var h, a strings.Builder
		for i := o; i < o+16; i++ {
			if i < len(b) {
				fmt.Fprintf(&h, "%02x ", b[i])
				if b[i] >= 32 && b[i] < 127 {
					a.WriteByte(b[i])
				} else {
					a.WriteString("·")
				}
			} else {
				h.WriteString("   ")
			}
			if i == o+7 {
				h.WriteString(" ")
			}
		}
		pv.lines = append(pv.lines, []Span{{s: fmt.Sprintf("%06x  ", o), c: 6}, {s: h.String() + " "}, {s: a.String(), c: 2}})
	}
}

func previewDir(pv *Preview, e *Entry) *Preview {
	l, err := listLoc(e.path)
	if err != nil {
		pv.err = T("Cannot open this folder: ") + why(err)
		return pv
	}
	sortEntries(l, "name", false, nil)
	listLines(pv, l)
	return pv
}
func listLines(pv *Preview, l []*Entry) {
	if len(l) == 0 {
		pv.err = T("Empty folder.")
	}
	for i, x := range l {
		if i > 500 {
			break
		}
		if x.hidden() {
			continue
		}
		s := Span{s: "  " + x.name, e: x}
		if x.isDir {
			s.c = 7
		}
		pv.lines = append(pv.lines, []Span{s})
	}
}

func run(d time.Duration, name string, args ...string) []byte {
	if _, err := exec.LookPath(name); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return nil
	}
	return out
}

func probe(p string) (info [][2]string) {
	out := run(4*time.Second, "ffprobe", "-v", "error", "-protocol_whitelist", "file,crypto", "-show_entries",
		"format=duration,bit_rate:format_tags=title,artist,album,date:stream=codec_name,width,height", "-of", "default=nw=1", "file:"+p)
	names := map[string]string{"duration": T("Length"), "TAG:title": T("Title"), "TAG:artist": T("Artist"), "TAG:album": "Album", "TAG:date": T("Year"), "codec_name": "Codec", "width": T("Width"), "height": T("Height")}
	seen := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(l, "=")
		n := names[k]
		if n == "" || v == "" || v == "N/A" || seen[n] {
			continue
		}
		seen[n] = true
		if k == "duration" {
			if d, err := time.ParseDuration(v + "s"); err == nil {
				v = fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
			}
		}
		info = append(info, [2]string{n, v})
	}
	return
}

// ---- highlighter: few rules, many languages

var keywords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`if else elif fi then for while do done in of return func function def class struct enum interface type
 var let const static public private protected new delete import from package use mod fn pub impl trait match case switch default break continue
 try catch except finally raise throw throws async await yield with as is not and or lambda pass self this super nil null None true false True False
 go defer select chan map range end begin local export extends implements void int float double char bool string select insert update where order
 by group having join create table echo esac until unsafe mut ref move extern template typename namespace using virtual override unsigned long`) {
		keywords[w] = true
	}
}

func highlight(src string, e *Entry) [][]Span {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\t", "    ")
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	if len(lines) > 5000 {
		lines = lines[:5000]
	}
	out := make([][]Span, 0, len(lines))
	x := e.ext()
	if x == "md" || x == "markdown" {
		fence := false
		for _, l := range lines {
			t := strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(t, "```"):
				fence = !fence
				out = append(out, []Span{{s: l, c: 6}})
			case fence:
				out = append(out, []Span{{s: l, c: 2}})
			case strings.HasPrefix(t, "#"):
				out = append(out, []Span{{s: strings.TrimSpace(strings.TrimLeft(t, "#")), c: 5, b: true}})
			case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
				i := len(l) - len(strings.TrimLeft(l, " "))
				out = append(out, []Span{{s: l[:i] + "• ", c: 1}, {s: t[2:]}})
			case strings.HasPrefix(t, ">"):
				out = append(out, []Span{{s: "▎" + strings.TrimSpace(t[1:]), c: 3}})
			default:
				out = append(out, []Span{{s: l}})
			}
		}
		return out
	}
	if e.kind != KCode && e.kind != KConfig {
		for _, l := range lines {
			out = append(out, []Span{{s: l}})
		}
		return out
	}
	lineC, open, closeC := []string{"#"}, "", ""
	switch x {
	case "go", "rs", "c", "h", "cc", "cpp", "hpp", "cs", "java", "kt", "swift", "js", "mjs", "ts", "tsx", "jsx", "php", "scala", "dart", "zig", "gradle", "scss":
		lineC, open, closeC = []string{"//"}, "/*", "*/"
	case "css":
		lineC, open, closeC = nil, "/*", "*/"
	case "html", "htm", "xml", "vue", "svelte":
		lineC, open, closeC = nil, "<!--", "-->"
	case "lua", "sql", "hs":
		lineC = []string{"--"}
	case "ini", "conf", "desktop", "service":
		lineC = []string{"#", ";"}
	case "json":
		lineC = nil
	case "clj", "el", "asm", "s":
		lineC = []string{";"}
	}
	block := false
	for _, l := range lines {
		var sp []Span
		add := func(s string, c int) {
			if n := len(sp); n > 0 && sp[n-1].c == c {
				sp[n-1].s += s
			} else if s != "" {
				sp = append(sp, Span{s: s, c: c})
			}
		}
		for i := 0; i < len(l); {
			rest := l[i:]
			if block {
				if j := strings.Index(rest, closeC); j >= 0 {
					add(rest[:j+len(closeC)], 3)
					i += j + len(closeC)
					block = false
				} else {
					add(rest, 3)
					i = len(l)
				}
				continue
			}
			if open != "" && strings.HasPrefix(rest, open) {
				block = true
				add(open, 3)
				i += len(open)
				continue
			}
			cm := false
			for _, c := range lineC {
				cm = cm || strings.HasPrefix(rest, c) && (c != "#" || i == 0 || l[i-1] == ' ')
			}
			if cm {
				add(rest, 3)
				break
			}
			c := l[i]
			if c == '"' || c == '\'' || c == '`' {
				j := i + 1
				for j < len(l) && l[j] != c {
					if l[j] == '\\' {
						j++
					}
					j++
				}
				if c == '\'' && j >= len(l) { // an apostrophe, not a string
					add("'", 0)
					i++
					continue
				}
				j = min(j+1, len(l))
				add(l[i:j], 2)
				i = j
				continue
			}
			r, n := utf8.DecodeRuneInString(rest)
			if unicode.IsLetter(r) || r == '_' || unicode.IsDigit(r) {
				j := i
				for j < len(l) {
					q, k := utf8.DecodeRuneInString(l[j:])
					if !unicode.IsLetter(q) && !unicode.IsDigit(q) && q != '_' {
						break
					}
					j += k
				}
				w := l[i:j]
				switch {
				case unicode.IsDigit(r):
					add(w, 4)
				case keywords[w]:
					add(w, 1)
				case j < len(l) && (l[j] == '(' || (e.kind == KConfig && (l[j] == '=' || l[j] == ':'))):
					add(w, 5)
				default:
					add(w, 0)
				}
				i = j
				continue
			}
			add(l[i:i+n], 0)
			i += n
		}
		out = append(out, sp)
	}
	return out
}

func (t *Theme) span(c int) Color {
	switch c {
	case 1:
		return t.violet
	case 2:
		return t.green
	case 3, 6:
		return t.dim
	case 4:
		return t.orange
	case 5:
		return t.accent
	case 7:
		return t.fold
	}
	return t.fg
}
