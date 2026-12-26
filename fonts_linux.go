package main

import (
	"os/exec"
	"strconv"
	"strings"
)

// ask looks in the background for a system font able to draw r.
func (r *Raster) ask(c rune) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked[c] {
		return
	}
	r.asked[c] = true
	go func() {
		pat := ":charset=" + strconv.FormatInt(int64(c), 16)
		if c >= 0x1f000 {
			pat = "emoji" + pat
		}
		out, err := exec.Command("fc-match", "-s", "-f", "%{file}\t%{index}\n", pat).Output()
		if err != nil {
			return
		}
		found := false
		for i, l := range strings.Split(string(out), "\n") {
			name, idx, _ := strings.Cut(l, "\t")
			n, err := strconv.Atoi(idx)
			if err != nil || found || i > 40 {
				break
			}
			key := name + "\t" + strconv.Itoa(n&0xffff)
			r.mu.Lock()
			f, known := r.files[key]
			r.mu.Unlock()
			if !known {
				f = loadFace(name, n&0xffff)
			}
			ok := f != nil && f.draws(c)
			r.mu.Lock()
			if _, again := r.files[key]; !again && (ok || f == nil) {
				if r.files[key] = f; ok {
					r.extra = append(r.extra, f)
				}
			} else if !again {
				f.fh.Close()
			}
			found = ok
			r.mu.Unlock()
		}
		if !found {
			return
		}
		if r.loaded != nil {
			r.loaded()
		}
	}()
}

// sysGlyph: the desktop's fonts are read by ask, nothing to do here.
func (r *Raster) sysGlyph(*glyph, glyphKey, int) bool { return false }
