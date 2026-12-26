package main

import "testing"

// A picture with holes must let the one below show, instead of cutting a square out of it.
func TestPictureOverPicture(t *testing.T) {
	r := newRaster(20)
	r.w, r.h = r.cw*2, r.ch
	r.stride = r.w * 4
	r.pix = make([]byte, r.stride*r.h)
	at := func(x int) [3]byte { d := r.pix[(r.h/2)*r.stride+x*4:]; return [3]byte{d[2], d[1], d[0]} }
	b := newBuf(2, 1, hex(0x101010))
	low, top := newPic(r.cw*2, r.ch), newPic(r.cw*2, r.ch)
	low.rect(0, 0, low.w, low.h, 0xff0000ff)
	top.rect(0, 0, r.cw/2, top.h, 0x00ff00ff)
	draw := func() {
		for x := 0; x < 2; x++ {
			r.cell(x*r.cw, 0, b.c[x])
		}
	}
	b.pic(0, 0, r.cw, r.ch, low)
	b.pic(0, 0, r.cw, r.ch, top)
	draw()
	under := at(r.cw - 1)
	if at(1) == under || at(r.cw+2) != under {
		t.Fatalf("the picture below is lost: %v %v %v", at(1), under, at(r.cw+2))
	}
	b = newBuf(2, 1, hex(0x101010))
	b.pic(0, 0, r.cw, r.ch, low)
	b.within(b.clip, .1, func() { b.fill(b.clip, hex(0x202040)) })
	draw()
	if at(1)[0] < 150 && at(1)[2] < 150 {
		t.Fatalf("a faint background hides the picture: %v", at(1))
	}
}
