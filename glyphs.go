package main

import (
	"fmt"
	"strings"
)

// Signs for the buttons, drawn smooth in one colour. A button whose label
// starts with "@name" shows one of them.
var signs = map[string]func(c *Canvas){
	"play": func(c *Canvas) { c.poly(8, 4, 28, 16, 8, 28) },
	"pause": func(c *Canvas) {
		c.round(7, 5, 13.5, 27, 1.5).round(18.5, 5, 25, 27, 1.5)
	},
	"stop": func(c *Canvas) { c.round(7, 7, 25, 25, 2) },
	"next": func(c *Canvas) { c.poly(5, 6, 22, 16, 5, 26).round(22.5, 6, 26.5, 26, 1) },
	"prev": func(c *Canvas) { c.poly(27, 6, 10, 16, 27, 26).round(5.5, 6, 9.5, 26, 1) },
	"shuffle": func(c *Canvas) {
		c.line(2.8, 3, 9, 9, 9, 20, 23, 25, 23).line(2.8, 3, 23, 9, 23, 12.5, 18.5).line(2.8, 17, 13, 20, 9, 25, 9)
		c.poly(23.5, 4, 30, 9, 23.5, 14).poly(23.5, 18, 30, 23, 23.5, 28)
	},
	"repeat": func(c *Canvas) {
		c.line(2.8, 6, 16, 6, 9, 23, 9).line(2.8, 26, 16, 26, 23, 9, 23).poly(21, 3.5, 28, 9, 21, 14.5).poly(11, 17.5, 4, 23, 11, 28.5)
	},
	"repeat1": func(c *Canvas) {
		c.line(2.8, 6, 18, 6, 9, 21, 9).line(2.8, 26, 14, 26, 23, 9, 23).poly(20, 3.5, 27, 9, 20, 14.5).poly(11, 17.5, 4, 23, 11, 28.5)
		c.rect(15, 12, 17.5, 20.5).poly(12.5, 14.5, 15.5, 12, 15.5, 15)
	},
	"full": func(c *Canvas) {
		for _, s := range [][2]float64{{1, 1}, {-1, 1}, {1, -1}, {-1, -1}} {
			x, y := 16-s[0]*12, 16-s[1]*12
			c.line(3, x, y+s[1]*8, x, y, x+s[0]*8, y)
		}
	},
	"volume": func(c *Canvas) {
		c.poly(3, 11.5, 9, 11.5, 16, 5, 16, 27, 9, 20.5, 3, 20.5).arc(16, 16, 7, 2.6, -50, 50).arc(16, 16, 12, 2.6, -50, 50)
	},
	"mute": func(c *Canvas) {
		c.poly(3, 11.5, 9, 11.5, 16, 5, 16, 27, 9, 20.5, 3, 20.5).line(2.8, 20, 12, 28, 20).line(2.8, 28, 12, 20, 20)
	},
	"list": func(c *Canvas) {
		for y := 8.0; y < 26; y += 8 {
			c.disc(6, y, 2.2).line(2.8, 12, y, 28, y)
		}
	},
	"eq": func(c *Canvas) {
		for i, y := range []float64{20, 10, 17} {
			x := 7 + 9*float64(i)
			c.line(2.4, x, 4, x, 28).round(x-3.8, y-2.6, x+3.8, y+2.6, 1.2)
		}
	},
	"bars": func(c *Canvas) {
		for i, h := range []float64{10, 20, 14, 24, 8} {
			x := 3.5 + 5.4*float64(i)
			c.rect(x, 28-h, x+3.6, 28)
		}
	},
	"camera": func(c *Canvas) {
		c.line(2.8, 4, 10, 10, 10, 12.5, 6, 19.5, 6, 22, 10, 28, 10, 28, 26, 4, 26, 4, 10).ring(16, 17.5, 5.4, 2.6)
	},
	"trash": func(c *Canvas) {
		c.line(2.6, 4, 8, 28, 8).line(2.6, 12, 8, 12.5, 4.5, 19.5, 4.5, 20, 8).line(2.6, 7, 8, 8.5, 28, 23.5, 28, 25, 8).line(2.4, 13, 13, 13.4, 23).line(2.4, 19, 13, 18.6, 23)
	},
	"copy": func(c *Canvas) {
		c.line(2.6, 11, 10, 27, 10, 27, 28, 11, 28, 11, 10).line(2.6, 8, 22, 5, 22, 5, 4, 21, 4, 21, 7)
	},
	"cut": func(c *Canvas) {
		c.line(2.6, 9.5, 3.5, 21, 21).line(2.6, 22.5, 3.5, 11, 21).ring(8.5, 24, 5, 2.6).ring(23.5, 24, 5, 2.6)
	},
	"paste": func(c *Canvas) {
		c.line(2.6, 6, 7, 26, 7, 26, 28, 6, 28, 6, 7).round(11, 3.5, 21, 10, 1.5).line(2.2, 11, 16, 21, 16).line(2.2, 11, 21.5, 21, 21.5)
	},
	"rename": func(c *Canvas) {
		c.line(2.6, 5, 27, 6.5, 20.5, 21.5, 5.5, 26.5, 10.5, 11.5, 25.5, 5, 27).line(2.2, 18.5, 9, 23.5, 14)
	},
	"flip": func(c *Canvas) { // a sheet turning
		c.line(2.6, 14, 6, 5, 6, 5, 26, 14, 26).line(2.6, 18, 6, 27, 3, 27, 29, 18, 26, 18, 6)
	},
	"plus": func(c *Canvas) { c.line(3.2, 16, 5, 16, 27).line(3.2, 5, 16, 27, 16) },
	"undo": func(c *Canvas) {
		c.arc(17, 18, 9, 2.8, -160, 90).line(2.8, 17, 27, 9, 27).poly(3.5, 16.5, 14, 17, 8, 7.5)
	},
	"rotate": func(c *Canvas) {
		c.arc(16, 17, 10, 2.8, -90, 200).poly(16.5, 1.5, 16.5, 12.5, 8.5, 7)
	},
	"left":  func(c *Canvas) { c.line(3.2, 20, 6, 10, 16, 20, 26) },
	"right": func(c *Canvas) { c.line(3.2, 12, 6, 22, 16, 12, 26) },
	"up":    func(c *Canvas) { c.line(3.2, 16, 27, 16, 7).line(3.2, 7, 15, 16, 6, 25, 15) },
	"reload": func(c *Canvas) {
		c.arc(16, 16, 10, 2.8, -20, 270).poly(16, 1, 16, 11.5, 24, 6)
	},
}

// sign draws one of them in two cells.
func (a *App) sign(x, y int, id string, col Color) {
	fn := signs[id]
	if fn == nil {
		return
	}
	cw, ch := a.cell()
	a.lay(x, y, a.cachePix(fmt.Sprintf("g:%s:%x", id, uint32(col)), func() *Pic {
		p := newPic(cw*2, ch)
		s := min(cw*2, ch) * 5 / 6
		p.over(iconPic(s, s, 0, func(c *Canvas) { c.ink(col); fn(c) }), (p.w-s)/2, (p.h-s)/2)
		return p
	}))
}

// signed splits a label into its drawing and its text.
func signed(label string) (id, text string) {
	if s, ok := strings.CutPrefix(label, "@"); ok {
		id, text, _ = strings.Cut(s, " ")
		return
	}
	return "", label
}
