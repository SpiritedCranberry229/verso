package main

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const thumbSize = 512

// decode reads a picture, turns it upright and shrinks it to at most m pixels a side.
func decode(r io.ReadSeeker, m int) *image.RGBA {
	c, _, err := image.DecodeConfig(r)
	if err != nil || c.Width*c.Height > 150e6 {
		return nil
	}
	r.Seek(0, 0)
	o := orientation(r)
	r.Seek(0, 0)
	im, _, err := image.Decode(r)
	if err != nil {
		return nil
	}
	return upright(shrink(im, m), o)
}

func shrink(im image.Image, m int) *image.RGBA {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil
	}
	if w <= m && h <= m {
		if rg, ok := im.(*image.RGBA); ok && b.Min == (image.Point{}) {
			return rg
		}
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		xdraw.Draw(out, out.Rect, im, b.Min, xdraw.Src)
		return out
	}
	f := float64(m) / float64(max(w, h))
	out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*f+.5)), max(1, int(float64(h)*f+.5))))
	xdraw.CatmullRom.Scale(out, out.Rect, im, b, xdraw.Src, nil)
	return out
}

// orientation reads the EXIF tag of a JPEG: cameras store pictures lying down.
func orientation(r io.Reader) int {
	b, _ := io.ReadAll(io.LimitReader(r, 128<<10))
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for i := 2; i+4 < len(b) && b[i] == 0xff; {
		n := int(b[i+2])<<8 | int(b[i+3])
		if b[i+1] == 0xe1 && i+10 < len(b) && string(b[i+4:i+8]) == "Exif" {
			t := b[i+10 : min(len(b), i+2+n)]
			if len(t) < 14 {
				return 1
			}
			var o binary.ByteOrder = binary.BigEndian
			if t[0] == 'I' {
				o = binary.LittleEndian
			}
			d := int(o.Uint32(t[4:]))
			if d < 0 || d+2 > len(t) {
				return 1
			}
			for k, p := 0, d+2; k < int(o.Uint16(t[d:])) && p+12 <= len(t); k, p = k+1, p+12 {
				if o.Uint16(t[p:]) == 0x112 {
					if v := int(o.Uint16(t[p+8:])); v >= 1 && v <= 8 {
						return v
					}
				}
			}
			return 1
		}
		if b[i+1] == 0xda || n < 2 {
			break
		}
		i += 2 + n
	}
	return 1
}

func upright(im *image.RGBA, o int) *image.RGBA {
	if im == nil || o <= 1 {
		return im
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	W, H := w, h
	if o >= 5 {
		W, H = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			X, Y := x, y
			switch o {
			case 2:
				X = w - 1 - x
			case 3:
				X, Y = w-1-x, h-1-y
			case 4:
				Y = h - 1 - y
			case 5:
				X, Y = y, x
			case 6:
				X, Y = h-1-y, x
			case 7:
				X, Y = h-1-y, w-1-x
			case 8:
				X, Y = y, w-1-x
			}
			copy(out.Pix[Y*out.Stride+X*4:][:4], im.Pix[y*im.Stride+x*4:][:4])
		}
	}
	return out
}

func decodeFile(p string, m int) *image.RGBA {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	return decode(f, m)
}

func cacheDir() string {
	c := os.Getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(c) {
		c = filepath.Join(home, ".cache")
	}
	return filepath.Join(c, "thumbnails")
}

// thumb: the desktop's thumbnails when large enough, then the file itself. New ones
// are left for the desktop too, following the freedesktop rules.
func thumb(e *Entry) *image.RGBA {
	uri := (&url.URL{Scheme: "file", Path: e.path}).String()
	name := fmt.Sprintf("%x.png", md5.Sum([]byte(uri)))
	dir := cacheDir()
	for _, d := range []string{"x-large", "xx-large"} {
		p := filepath.Join(dir, d, name)
		if fi, err := os.Stat(p); err == nil && !fi.ModTime().Before(e.mtime) {
			if im := decodeFile(p, thumbSize); im != nil {
				return im
			}
		}
	}
	im := fullImage(e, thumbSize)
	if im != nil && max(im.Rect.Dx(), im.Rect.Dy()) >= thumbSize-1 && !inside(e.path, dir) {
		saveThumb(filepath.Join(dir, "x-large"), name, uri, e.mtime, im)
	}
	return im
}

func saveThumb(dir, name, uri string, t time.Time, im *image.RGBA) {
	var b bytes.Buffer
	if os.MkdirAll(dir, 0o700) != nil || (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, im) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".verso-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	w := bufio.NewWriter(f)
	const head = 8 + 25 // signature and IHDR
	w.Write(b.Bytes()[:head])
	for _, kv := range [][2]string{{"Thumb::URI", uri}, {"Thumb::MTime", fmt.Sprint(t.Unix())}, {"Software", "verso"}} {
		d := append([]byte("tEXt"+kv[0]+"\x00"), kv[1]...)
		binary.Write(w, binary.BigEndian, uint32(len(d)-4))
		w.Write(d)
		binary.Write(w, binary.BigEndian, crc32.ChecksumIEEE(d))
	}
	w.Write(b.Bytes()[head:])
	if w.Flush() == nil && f.Close() == nil {
		os.Rename(f.Name(), filepath.Join(dir, name))
	}
}

// fullImage makes the picture of a file with at most m pixels a side.
func fullImage(e *Entry, m int) *image.RGBA {
	switch e.kind {
	case KImage:
		if x := e.ext(); x == "svg" || x == "svgz" {
			if out := run(8*time.Second, "rsvg-convert", "-w", fmt.Sprint(m), "-h", fmt.Sprint(m), "--keep-aspect-ratio", e.path); out != nil {
				return decode(bytes.NewReader(out), m)
			}
			return nil
		}
		if im := decodeFile(e.path, m); im != nil {
			return im
		}
		if im := nativeImage(e.path, m); im != nil {
			return im
		}
		return grab(e.path, "0", m)
	case KVideo:
		if im := grab(e.path, "3", m); im != nil {
			return im
		}
		return grab(e.path, "0", m)
	case KAudio:
		return grab(e.path, "0", m) // embedded cover
	case KPDF:
		if e.ext() == "pdf" {
			if im := nativePage(e.path, 1, m); im != nil {
				return im
			}
			// twice the size, then a good reduction: small text stays readable
			if out := run(10*time.Second, "pdftoppm", "-png", "-f", "1", "-l", "1", "-singlefile", "-scale-to", fmt.Sprint(min(3000, m*2)), e.path); out != nil {
				return decode(bytes.NewReader(out), m)
			}
		}
	}
	return nil
}

func grab(p, at string, m int) *image.RGBA {
	args := []string{"-v", "error", "-nostdin", "-protocol_whitelist", "file,crypto"}
	if at != "0" { // even a jump to 0 loses the cover of an mp3
		args = append(args, "-ss", at)
	}
	out := run(8*time.Second, "ffmpeg", append(args, "-i", "file:"+p, "-map", "0:v:0", "-frames:v", "1",
		"-vf", fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease:flags=lanczos", m, m), "-f", "image2pipe", "-c:v", "png", "-")...)
	if len(out) == 0 {
		return nil
	}
	return decode(bytes.NewReader(out), m)
}

type bigPic struct {
	path  string
	stamp time.Time
	im    *image.RGBA
}

// sharp: for previews larger than a thumbnail, the picture itself; the thumbnail serves meanwhile.
func (a *App) sharp(e *Entry, th *image.RGBA, r Rect) *image.RGBA {
	cw, ch := a.cell()
	if m := max(r.w*cw, r.h*ch); m <= thumbSize*11/10 || e.arc || e.kind != KImage && e.kind != KPDF || max(th.Rect.Dx(), th.Rect.Dy()) < thumbSize-1 {
		return th
	}
	for _, b := range a.big {
		if b.path == e.path && b.stamp.Equal(e.mtime) {
			if b.im != nil {
				return b.im
			}
			return th
		}
	}
	a.big = append(a.big, bigPic{e.path, e.mtime, nil})
	if len(a.big) > 6 {
		a.big = a.big[1:]
	}
	c := *e
	go func() {
		a.pvSem <- true
		im := fullImage(&c, 2400)
		<-a.pvSem
		a.post(func() {
			for i := range a.big {
				if b := &a.big[i]; b.path == c.path && b.stamp.Equal(c.mtime) {
					b.im = im
				}
			}
		})
	}()
	return th
}
