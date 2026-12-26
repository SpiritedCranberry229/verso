package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/cmplx"
	"os/exec"
	"sync"
	"syscall"
)

const pcmRate = 22050

// Tap decodes the song being played on the side, so the visualizer sees the
// very sound that is heard without touching the player's output.
type Tap struct {
	mu   sync.Mutex
	path string
	base int // sample number of buf[0]
	buf  []int16
	pos  int
	end  bool
	stop context.CancelFunc
	more *sync.Cond
}

func newTap() *Tap { t := &Tap{}; t.more = sync.NewCond(&t.mu); return t }

func (t *Tap) close() {
	t.mu.Lock()
	if t.stop != nil {
		t.stop()
	}
	t.stop, t.path = nil, ""
	t.more.Broadcast()
	t.mu.Unlock()
}

// at copies the samples around a moment of the song into out.
func (t *Tap) at(path string, sec float64, out []float64) bool {
	p := int(sec * pcmRate)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.path != path || p < t.base || p > t.base+len(t.buf)+3*pcmRate && !t.end {
		if t.stop != nil {
			t.stop()
			t.more.Broadcast()
		}
		ctx, stop := context.WithCancel(context.Background())
		t.path, t.base, t.buf, t.pos, t.end, t.stop = path, max(0, p-pcmRate/2), nil, p, false, stop
		go t.read(ctx, path, t.base)
		return false
	}
	t.pos = p
	t.more.Broadcast()
	i := p - t.base - len(out)/2
	if i < 0 {
		i = 0
	}
	if i+len(out) > len(t.buf) {
		return false
	}
	for k := range out {
		out[k] = float64(t.buf[i+k]) / 32768
	}
	return true
}

func (t *Tap) read(ctx context.Context, path string, from int) {
	c := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,crypto", "-ss", fmt.Sprintf("%.3f", float64(from)/pcmRate),
		"-i", "file:"+path, "-vn", "-ac", "1", "-ar", fmt.Sprint(pcmRate), "-f", "s16le", "-")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	r, err := c.StdoutPipe()
	if err != nil || c.Start() != nil {
		return
	}
	defer c.Wait()
	defer r.Close()
	b := make([]byte, 16384)
	for {
		n, err := io.ReadFull(r, b)
		t.mu.Lock()
		if ctx.Err() != nil {
			t.mu.Unlock()
			return
		}
		for i := 0; i+1 < n; i += 2 {
			t.buf = append(t.buf, int16(binary.LittleEndian.Uint16(b[i:])))
		}
		if err != nil {
			t.end = true
			t.mu.Unlock()
			return
		}
		if old := t.pos - 4*pcmRate - t.base; old > 4*pcmRate {
			t.buf = append([]int16(nil), t.buf[old:]...)
			t.base += old
		}
		for ctx.Err() == nil && t.base+len(t.buf) > t.pos+8*pcmRate {
			t.more.Wait()
		}
		t.mu.Unlock()
	}
}

// waveform gives the outline of a whole song, n peaks from 0 to 1.
func waveform(path string, dur float64, n int) []float64 {
	if dur <= 0 || dur > 2400 {
		return nil
	}
	const rate = 4000
	out := run(40e9, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,crypto", "-i", "file:"+path, "-vn", "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "s8", "-")
	if len(out) < n {
		return nil
	}
	p := make([]float64, n)
	top := .01
	for i := range p {
		s, k := 0.0, 0
		for _, b := range out[i*len(out)/n : (i+1)*len(out)/n] {
			v := float64(int8(b)) / 128
			s += v * v
			k++
		}
		p[i] = math.Sqrt(s / float64(max(1, k)))
		top = math.Max(top, p[i])
	}
	for i := range p {
		p[i] /= top
	}
	return p
}

func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		b := n >> 1
		for ; j&b != 0; b >>= 1 {
			j ^= b
		}
		if j ^= b; i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for l := 2; l <= n; l <<= 1 {
		w := cmplx.Rect(1, -2*math.Pi/float64(l))
		for i := 0; i < n; i += l {
			k := complex(1, 0)
			for j := i; j < i+l/2; j++ {
				u, v := a[j], a[j+l/2]*k
				a[j], a[j+l/2] = u+v, u-v
				k *= w
			}
		}
	}
}

// bands measures n bands from low to high notes, each from 0 to 1.
func bands(s []float64, n int) []float64 {
	N := len(s)
	c := make([]complex128, N)
	for i, x := range s {
		c[i] = complex(x*(.5-.5*math.Cos(2*math.Pi*float64(i)/float64(N))), 0)
	}
	fft(c)
	out := make([]float64, n)
	const lo, hi = 45.0, 10500.0
	hz := float64(pcmRate) / float64(N)
	for i := range out {
		f0 := lo * math.Pow(hi/lo, float64(i)/float64(n)) / hz
		f1 := lo * math.Pow(hi/lo, float64(i+1)/float64(n)) / hz
		m := 0.0
		if f1-f0 < 1.5 { // between two lines of the spectrum: interpolate
			f := (f0 + f1) / 2
			k := int(f)
			m = cmplx.Abs(c[k])*(1-f+float64(k)) + cmplx.Abs(c[k+1])*(f-float64(k))
		} else {
			for k := int(f0); k <= int(f1) && k < N/2; k++ {
				m = math.Max(m, cmplx.Abs(c[k]))
			}
		}
		db := 20*math.Log10(m/float64(N)*4+1e-9) + 3.2*math.Log2(f0*hz/lo+1)/2 // high notes carry less energy
		out[i] = clamp01((db + 58) / 56)
	}
	return out
}
