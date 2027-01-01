package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

// Symbol is a drawing made with three tones of one colour: m (main), s (shade), l (light).
type Symbol struct {
	id, name string
	col      Color // natural colour, used until another one is chosen
	draw     func(c *Canvas, m, s, l Color)
}

const (
	cRed, cOrange, cYellow, cGreen = 0x1e5484f, 0x1f08c42, 0x1f2c84b, 0x15fbf77
	cTeal, cBlue, cViolet, cPink   = 0x13fb8af, 0x14a9ff0, 0x19b7bf0, 0x1ee78b4
	cBrown, cGrey, cSteel          = 0x1b07a4f, 0x19aa5ba, 0x16f8fb5
)

var symbols = []Symbol{
	{"home", "Home", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(22, 4, 26, 12)
		c.ink(m).rect(6, 15, 26, 29).ink(s).poly(16, 2, 31, 17, 1, 17)
		c.ink(l).rect(13, 19, 19, 29)
	}},
	{"desktop", "Desktop", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(s).round(2, 4, 30, 23, 2).ink(m).rect(4, 6, 28, 20).ink(l).poly(4, 6, 17, 6, 4, 17)
		c.ink(s).rect(13, 23, 19, 27).rect(8, 26, 24, 29)
	}},
	{"download", "Download", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(m).rect(13, 2, 19, 13).poly(5, 12, 27, 12, 16, 23)
		c.ink(s).rect(2, 20, 6, 30).rect(26, 20, 30, 30).rect(2, 26, 30, 30)
	}},
	{"upload", "Upload", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(m).rect(13, 11, 19, 22).poly(5, 13, 27, 13, 16, 2)
		c.ink(s).rect(2, 20, 6, 30).rect(26, 20, 30, 30).rect(2, 26, 30, 30)
	}},
	{"document", "Document", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(5, 1, 19, 1, 27, 9, 27, 31, 5, 31).ink(s).poly(19, 1, 27, 9, 19, 9)
		c.ink(l).rect(9, 13, 23, 15.5).rect(9, 18.5, 23, 21).rect(9, 24, 18, 26.5)
	}},
	{"picture", "Picture", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(1, 4, 31, 28, 2).ink(l).rect(4, 7, 28, 25)
		c.ink(s).poly(4, 25, 12, 12, 20, 25).ink(m).poly(13, 25, 21, 16, 28, 25).ink(cYellow).disc(22, 11.5, 2.8)
	}},
	{"video", "Video", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(s).round(1, 5, 31, 27, 2).ink(m).rect(7, 5, 25, 27).ink(l)
		for y := 8.0; y < 26; y += 5 {
			c.rect(2.5, y, 5.5, y+2.5).rect(26.5, y, 29.5, y+2.5)
		}
		c.poly(12.5, 10, 12.5, 22, 22, 16)
	}},
	{"music", "Music", cPink, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(10, 6, 13, 25).rect(25, 3, 28, 22).ink(m).poly(10, 6, 28, 2, 28, 9, 10, 13)
		c.oval(8.5, 25, 5.5, 4.5).oval(23.5, 22, 5.5, 4.5)
	}},
	{"trash", "Trash", cGrey, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(12, 1, 20, 4).round(3, 4, 29, 9, 1).ink(m).poly(5, 10, 27, 10, 25, 31, 7, 31)
		c.ink(s).rect(10.5, 13, 12.5, 28).rect(15, 13, 17, 28).rect(19.5, 13, 21.5, 28)
	}},
	{"clock", "Clock", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(m).disc(16, 16, 15).ink(l).disc(16, 16, 11.5).ink(s).line(2.8, 16, 8, 16, 16, 21.5, 19.5)
	}},
	{"star", "Star", cYellow, func(c *Canvas, m, s, l Color) { c.grad(l, m, 2, 20); star(c, 16, 17, 16, 6.6, 5, -90) }},
	{"heart", "Heart", cRed, func(c *Canvas, m, s, l Color) {
		c.grad(m, s, 12, 32).disc(9.3, 11, 8).disc(22.7, 11, 8).poly(2, 14.5, 30, 14.5, 16, 30.5).ink(l).disc(8, 8.5, 2.4)
	}},
	{"bookmark", "Bookmark", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(7, 1, 25, 1, 25, 31, 16, 23, 7, 31).ink(s).rect(7, 1, 25, 4)
	}},
	{"flag", "Flag", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(5, 1, 8, 31).ink(m).poly(8, 3, 29, 3, 24, 10, 29, 17, 8, 17)
	}},
	{"tag", "Tag", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(2, 3, 16, 3, 31, 17, 18, 30, 2, 16).ink(l).disc(8.5, 9.5, 2.8)
	}},
	{"pin", "Map pin", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(m).disc(16, 12, 11).poly(6.5, 17, 25.5, 17, 16, 31).ink(l).disc(16, 12, 4.5)
	}},
	{"briefcase", "Work", cBrown, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(10, 3, 22, 6).rect(10, 3, 13, 9).rect(19, 3, 22, 9).ink(m).round(1, 8, 31, 29, 2.5)
		c.ink(s).rect(1, 17, 31, 19).ink(l).rect(13, 15, 19, 21)
	}},
	{"book", "Book", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(1, 5, 15, 8, 15, 29, 1, 26).poly(31, 5, 17, 8, 17, 29, 31, 26).ink(s).rect(15, 7, 17, 30)
		c.ink(l).line(1.6, 4, 12, 12, 13.7).line(1.6, 4, 17, 12, 18.7).line(1.6, 20, 13.7, 28, 12).line(1.6, 20, 18.7, 28, 17)
	}},
	{"school", "School", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(s).poly(7, 13, 25, 13, 25, 23, 16, 27, 7, 23).ink(m).poly(16, 4, 32, 12, 16, 20, 0, 12)
		c.ink(cYellow).rect(27, 13, 29, 23).disc(28, 24, 2.5)
	}},
	{"chart", "Chart", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(2, 17, 9, 28).ink(m).rect(12, 10, 19, 28).ink(l).rect(22, 3, 29, 28).ink(s).rect(1, 28, 31, 30)
	}},
	{"calendar", "Calendar", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(l).round(2, 5, 30, 30, 2).ink(m).rect(2, 5, 30, 12).ink(s).rect(8, 2, 11, 8).rect(21, 2, 24, 8)
		for y := 15.0; y < 28; y += 6 {
			for x := 6.0; x < 26; x += 7.5 {
				c.rect(x, y, x+4, y+3)
			}
		}
	}},
	{"money", "Money", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(s).disc(16, 16, 15).grad(l, m, 4, 24).disc(16, 16, 12).ink(s)
		c.rect(14.8, 7, 17.2, 25).arc(16, 12.5, 4.6, 2.4, 90, 330).arc(16, 19.5, 4.6, 2.4, -90, 150)
	}},
	{"cart", "Shopping", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(s).line(2.6, 1, 4, 6, 4, 10, 21, 27, 21).ink(m).poly(7, 7, 31, 7, 27, 18, 10, 18).ink(s).disc(12, 27, 3).disc(25, 27, 3)
	}},
	{"mail", "Mail", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(1, 6, 31, 27, 2).ink(l).poly(2, 7, 30, 7, 16, 19).ink(s).line(1.8, 2, 8, 16, 20, 30, 8)
	}},
	{"chat", "Chat", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(1, 3, 31, 23, 5).poly(7, 22, 16, 22, 7, 31).ink(l).disc(9, 13, 2.2).disc(16, 13, 2.2).disc(23, 13, 2.2)
	}},
	{"user", "Person", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(s).disc(16, 32, 14).ink(m).disc(16, 10.5, 8.5).ink(l).oval(13, 7.5, 2.5, 2)
	}},
	{"users", "People", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(s).disc(23, 10, 5.5).disc(23, 28, 9).ink(m).disc(11.5, 11, 7).disc(11.5, 31, 11.5)
	}},
	{"camera", "Camera", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(10, 3, 22, 8).ink(m).round(1, 7, 31, 28, 3).ink(s).disc(16, 17.5, 8).ink(l).disc(16, 17.5, 5).ink(cYellow).rect(25, 10, 28, 12.5)
	}},
	{"brush", "Art", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(m).oval(16, 16.5, 15, 13.5).ink(0).disc(22, 23, 3.2)
		c.ink(cRed).disc(8.5, 13, 2.8).ink(cYellow).disc(15, 8.5, 2.8).ink(cGreen).disc(22.5, 10.5, 2.8).ink(cBlue).disc(9, 21, 2.8)
	}},
	{"pencil", "Writing", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(22, 2, 30, 10, 12, 28, 4, 20).ink(s).poly(18, 6, 22, 2, 30, 10, 26, 14).ink(l).poly(4, 20, 12, 28, 1, 31)
	}},
	{"code", "Code", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m).line(3.6, 10, 7, 2.5, 16, 10, 25).line(3.6, 22, 7, 29.5, 16, 22, 25).ink(s).line(3, 18.5, 5, 13.5, 27)
	}},
	{"terminal", "Terminal", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(s).round(1, 3, 31, 29, 2).ink(0x1141a24).rect(3, 9, 29, 27).ink(m).line(2.6, 6, 12.5, 11, 17.5, 6, 22.5).rect(14, 21, 22, 23.6)
		c.ink(l).rect(4, 5, 6, 7).rect(8, 5, 10, 7)
	}},
	{"gear", "Settings", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(m).disc(16, 16, 11)
		for i := 0.0; i < 8; i++ {
			x, y := math.Cos(i*math.Pi/4), math.Sin(i*math.Pi/4)
			c.line(6, 16+8*x, 16+8*y, 16+12.4*x, 16+12.4*y)
		}
		c.ink(s).disc(16, 16, 6.5).ink(l).disc(16, 16, 4)
	}},
	{"wrench", "Tools", cGrey, func(c *Canvas, m, s, l Color) {
		c.ink(m).line(6, 6, 26, 20, 12).disc(22, 10, 8.5).ink(0).poly(21, 11, 24, 0, 32, 0, 32, 8).ink(s).disc(6.5, 25.5, 1.8)
	}},
	{"bug", "Bug", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(s).line(2, 3, 9, 9, 14, 3, 18).line(2, 3, 18, 9, 18).line(2, 4, 28, 10, 22).line(2, 29, 9, 23, 14).line(2, 29, 18, 23, 18).line(2, 28, 28, 22, 22)
		c.disc(16, 7, 5).ink(m).oval(16, 19, 9, 11).ink(s).rect(15, 9, 17, 30)
	}},
	{"server", "Server", cSteel, func(c *Canvas, m, s, l Color) {
		for y := 2.0; y < 28; y += 10 {
			c.ink(m).round(2, y, 30, y+8, 1.5).ink(l).rect(6, y+3, 16, y+5).ink(cGreen).rect(23, y+3, 26, y+5.5)
		}
	}},
	{"drive", "Drive", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(l).poly(7, 5, 25, 5, 30, 18, 2, 18).ink(m).round(2, 17, 30, 27, 2).ink(cGreen).rect(23, 21, 26, 23.5).ink(s).rect(6, 21, 16, 23)
	}},
	{"usb", "USB stick", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(l).rect(10, 1, 22, 11).ink(s).rect(12.5, 4, 14.5, 7).rect(17.5, 4, 19.5, 7).ink(m).round(7, 10, 25, 31, 3).ink(l).rect(14.5, 15, 17.5, 25)
	}},
	{"computer", "Computer", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(s).round(4, 4, 28, 23, 2).ink(m).rect(6.5, 6.5, 25.5, 20).ink(s).poly(3, 24, 29, 24, 32, 29, 0, 29)
	}},
	{"phone", "Phone", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(s).round(7, 1, 25, 31, 3).ink(m).rect(9.5, 5, 22.5, 25).ink(l).rect(14, 27, 18, 29)
	}},
	{"globe", "Web", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m).disc(16, 16, 15).ink(l).rect(15, 1, 17, 31).rect(1, 15, 31, 17).rect(3, 8, 29, 9.7).rect(3, 22.3, 29, 24)
		c.shape(8, 1, 24, 31, func(x, y float64) bool {
			d := (x-16)*(x-16)/64 + (y-16)*(y-16)/225
			return d <= 1 && d > .62
		})
	}},
	{"cloud", "Cloud", cBlue, func(c *Canvas, m, s, l Color) {
		c.grad(l, m, 6, 24).disc(9, 19, 8).disc(18, 13.5, 9.5).disc(25, 20, 6.8).rect(9, 18, 25, 27)
	}},
	{"lock", "Private", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(s).arc(16, 11, 9, 3.4, 180, 360).rect(7, 11, 10.4, 16).rect(21.6, 11, 25, 16).ink(m).round(4, 14, 28, 30, 2.5).ink(s).disc(16, 20.5, 2.6).rect(15, 21, 17, 26)
	}},
	{"key", "Keys", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(m).ring(9, 16, 8, 4).rect(16, 14.2, 31, 17.8).rect(23, 17, 26, 23).rect(28, 17, 31, 22)
	}},
	{"shield", "Security", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(16, 1, 29, 5, 28, 18, 16, 31, 4, 18, 3, 5).ink(s).poly(16, 1, 29, 5, 28, 18, 16, 31).ink(l).line(3, 10, 15, 15, 20, 23, 10)
	}},
	{"archive", "Archive", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(2, 8, 30, 30, 1.5).ink(s).round(1, 2, 31, 10, 1.5)
		for i := 0.0; i < 5; i++ {
			c.ink([]Color{l, s}[int(i)%2]).rect(13.5, 10+i*2.4, 16, 12.4+i*2.4).ink([]Color{s, l}[int(i)%2]).rect(16, 10+i*2.4, 18.5, 12.4+i*2.4)
		}
		c.ink(l).round(13, 22, 19, 27, 1)
	}},
	{"disc", "Disc", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(0x1262b3a).disc(16, 16, 15).ink(0x13b4256).ring(16, 16, 12.5, 1).ring(16, 16, 9.8, 1).ink(l).poly(16, 16, 26, 4, 30, 9)
		c.ink(m).disc(16, 16, 6.5).ink(l).disc(16, 16, 1.8)
	}},
	{"headphones", "Headphones", cPink, func(c *Canvas, m, s, l Color) {
		c.ink(s).arc(16, 17, 14, 3.4, 180, 360).ink(m).round(1, 16, 9, 29, 3).round(23, 16, 31, 29, 3)
	}},
	{"film", "Cinema", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(m).rect(2, 13, 30, 29).ink(s).poly(2, 8, 29, 2, 30, 7, 3, 13).ink(l).poly(7, 7, 11, 6, 13, 10.6, 9, 11.6).poly(16, 5, 20, 4, 22, 8.7, 18, 9.6).poly(25, 3, 28.6, 2.2, 29.6, 6.8, 27, 7.6)
	}},
	{"game", "Games", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(1, 8, 31, 25, 7).disc(6, 24, 4.6).disc(26, 24, 4.6).ink(l).rect(6, 14.8, 13, 17.4).rect(8.2, 12.6, 10.8, 19.6)
		c.ink(cYellow).disc(21, 18, 2).ink(cRed).disc(25, 14, 2)
	}},
	{"database", "Database", cTeal, func(c *Canvas, m, s, l Color) {
		for y := 25.0; y > 5; y -= 8 {
			c.ink(s).oval(16, y+1, 13, 5).ink(m).rect(3, y-6, 29, y+1).oval(16, y, 13, 4.4)
		}
		c.ink(l).oval(16, 5, 13, 4)
	}},
	{"sheet", "Spreadsheet", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(m).round(1, 3, 31, 29, 1.5).ink(l)
		for y := 11.0; y < 27; y += 5.7 {
			c.rect(4, y, 10, y+3.7).rect(12.5, y, 19.5, y+3.7).rect(22, y, 28, y+3.7)
		}
	}},
	{"slides", "Presentation", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(1, 2, 31, 5).ink(m).rect(3, 5, 29, 22).ink(l).rect(8, 14, 12, 20).rect(14, 11, 18, 20).rect(20, 8, 24, 20).ink(s).line(2.4, 16, 22, 8, 31).line(2.4, 16, 22, 24, 31)
	}},
	{"font", "Fonts", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(m).line(4, 2.5, 27, 10, 5, 17.5, 27).rect(6, 18, 14, 21).ink(s).ring(24, 21.5, 6.5, 3.2).rect(27.5, 15, 30.5, 28)
	}},
	{"flask", "Science", cGreen, func(c *Canvas, m, s, l Color) {
		c.ink(l).rect(12, 2, 20, 12).poly(12, 11, 20, 11, 30, 30, 2, 30).ink(m).poly(8.5, 18, 23.5, 18, 29, 29, 3, 29).ink(s).rect(10, 1, 22, 3.6).ink(l).disc(13, 24, 1.8).disc(19, 21, 1.4)
	}},
	{"rocket", "Rocket", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(cOrange).poly(12, 24, 20, 24, 16, 32).ink(s).poly(10, 15, 2, 26, 10, 25).poly(22, 15, 30, 26, 22, 25).ink(l).oval(16, 14, 7, 13).ink(m).poly(16, 0, 22, 8, 10, 8).ink(cBlue).disc(16, 13, 3)
	}},
	{"plane", "Travel", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(31, 1, 1, 14, 12, 19).ink(s).poly(31, 1, 12, 19, 13, 30, 18, 22).ink(l).poly(31, 1, 18, 22, 26, 27)
	}},
	{"car", "Car", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(8, 7, 23, 7, 28, 16, 4, 16).round(1, 14, 31, 25, 2.5).ink(l).poly(9.5, 9, 15, 9, 15, 15, 7, 15).poly(17, 9, 22, 9, 25, 15, 17, 15).ink(0x1262b3a).disc(8.5, 25, 4).disc(23.5, 25, 4).ink(l).disc(8.5, 25, 1.5).disc(23.5, 25, 1.5)
	}},
	{"sun", "Sun", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(s)
		for i := 0.0; i < 8; i++ {
			x, y := math.Cos(i*math.Pi/4), math.Sin(i*math.Pi/4)
			c.line(2.8, 16+11*x, 16+11*y, 16+14.4*x, 16+14.4*y)
		}
		c.grad(l, m, 8, 24).disc(16, 16, 8.5)
	}},
	{"moon", "Moon", cViolet, func(c *Canvas, m, s, l Color) {
		c.grad(l, m, 4, 28).shape(1, 1, 31, 31, func(x, y float64) bool {
			return math.Hypot(x-15, y-16) < 14 && math.Hypot(x-21, y-12) > 11
		})
		c.ink(cYellow)
		star(c, 24, 11, 4.4, 1.6, 4, -90)
	}},
	{"snow", "Snow", cBlue, func(c *Canvas, m, s, l Color) {
		c.ink(m)
		for i := 0.0; i < 6; i++ {
			at := func(r, d float64) (float64, float64) {
				g := i*math.Pi/3 + math.Pi/2
				return 16 + r*math.Cos(g) - d*math.Sin(g), 16 + r*math.Sin(g) + d*math.Cos(g)
			}
			x, y := at(14, 0)
			bx, by := at(8, 0)
			px, py := at(12, 4)
			qx, qy := at(12, -4)
			c.line(2.4, 16, 16, x, y).line(2, px, py, bx, by, qx, qy)
		}
	}},
	{"bolt", "Lightning", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(19, 0, 5, 18, 14, 18, 11, 32, 27, 12, 17.5, 12).ink(l).poly(19, 0, 5, 18, 9, 18, 18, 5)
	}},
	{"flame", "Fire", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(cRed).disc(16, 20.5, 10.5).poly(6, 18, 17, 0, 26, 17).ink(m).disc(16, 23, 7.5).poly(9, 21, 15, 9, 23, 21).ink(cYellow).disc(16, 26, 4.5).poly(12, 25, 17, 17, 20, 25)
	}},
	{"drop", "Water", cBlue, func(c *Canvas, m, s, l Color) {
		c.grad(m, s, 14, 32).disc(16, 20.5, 10.5).poly(6.6, 16, 16, 0, 25.4, 16).ink(l).oval(12, 21, 2, 4)
	}},
	{"leaf", "Nature", cGreen, func(c *Canvas, m, s, l Color) {
		c.grad(l, m, 2, 18).shape(2, 2, 30, 30, func(x, y float64) bool {
			return math.Hypot(x-7, y-7) < 23 && math.Hypot(x-25, y-25) < 23
		})
		c.ink(s).line(2.4, 2, 30, 24, 8).line(1.8, 12, 20, 12, 12).line(1.8, 12, 20, 20, 20)
	}},
	{"flower", "Flower", cPink, func(c *Canvas, m, s, l Color) {
		c.ink(cGreen).rect(15, 18, 17, 32).oval(11, 27, 4, 2.2).ink(m)
		for i := 0.0; i < 5; i++ {
			c.disc(16+7*math.Cos(i*1.2566-1.57), 12+7*math.Sin(i*1.2566-1.57), 5)
		}
		c.ink(cYellow).disc(16, 12, 3.6)
	}},
	{"cup", "Coffee", cBrown, func(c *Canvas, m, s, l Color) {
		c.ink(l).line(2, 10, 1, 12, 5, 10, 8).line(2, 17, 1, 19, 5, 17, 8).ink(m).ring(24.5, 17, 6.5, 3).round(3, 11, 24, 27, 4).rect(3, 11, 24, 17).ink(s).rect(5, 12.5, 22, 15).rect(1, 28, 28, 30.5)
	}},
	{"pizza", "Food", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(cYellow).poly(2, 8, 30, 8, 16, 32).ink(m).round(1, 3, 31, 9.5, 3).ink(cRed).disc(12, 14, 3).disc(20.5, 15, 3).disc(16, 22.5, 2.6)
	}},
	{"apple", "Apple", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(cBrown).line(2.4, 16, 9, 18, 2).ink(cGreen).oval(23, 5, 5, 2.6).ink(m).disc(11, 17, 8.8).disc(21, 17, 8.8).disc(12.5, 23, 8).disc(19.5, 23, 8).ink(l).oval(8, 14, 1.8, 3)
	}},
	{"cat", "Cat", cOrange, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(3, 2, 13, 9, 3, 18).poly(29, 2, 19, 9, 29, 18).oval(16, 18.5, 14, 11.5).ink(0x1262b3a).oval(10.5, 17, 1.8, 2.8).oval(21.5, 17, 1.8, 2.8)
		c.ink(cPink).poly(14, 21, 18, 21, 16, 23.5).ink(s).line(1.2, 0, 20, 7, 21).line(1.2, 25, 21, 32, 20)
	}},
	{"paw", "Animals", cBrown, func(c *Canvas, m, s, l Color) {
		c.ink(m).oval(16, 22.5, 8.5, 7.5).oval(5, 14, 3.4, 4.4).oval(12, 7, 3.6, 5).oval(20, 7, 3.6, 5).oval(27, 14, 3.4, 4.4)
	}},
	{"ghost", "Ghost", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(m).disc(16, 14, 12.5).rect(3.5, 14, 28.5, 28).disc(7.7, 28, 4).disc(16, 28, 4).disc(24.3, 28, 4).ink(0x1ffffff).oval(11, 13, 3.4, 4).oval(21, 13, 3.4, 4).ink(0x1262b3a).disc(12.2, 14, 1.8).disc(22.2, 14, 1.8)
	}},
	{"invader", "Invader", cGreen, func(c *Canvas, m, s, l Color) {
		bits(c, m, "..#.....#..", "...#...#...", "..#######..", ".##.###.##.", "###########", "#.#######.#", "#.#.....#.#", "...##.##...")
	}},
	{"mushroom", "Mushroom", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(0x1f3dfc0).round(9, 16, 23, 31, 3).ink(m).oval(16, 14, 15, 12.5).ink(0).rect(0, 20, 9, 32).rect(23, 20, 32, 32).ink(0x1f3dfc0).rect(9, 19.5, 23, 28)
		c.ink(0x1ffffff).disc(16, 8.5, 4.4).disc(5.5, 14.5, 2.8).disc(26.5, 14.5, 2.8).ink(0x1262b3a).rect(12.5, 20, 14.3, 25).rect(17.7, 20, 19.5, 25)
	}},
	{"sword", "Sword", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(l).line(4.4, 28, 4, 11, 21).ink(m).line(1.6, 29, 5, 13, 21).ink(cYellow).line(3.4, 6, 16, 16, 26).ink(cBrown).line(3.4, 9, 23, 4, 28)
	}},
	{"potion", "Potion", cPink, func(c *Canvas, m, s, l Color) {
		c.ink(cBrown).rect(12, 0, 20, 4).ink(0x1cfe3f0).rect(12.5, 4, 19.5, 12).disc(16, 20.5, 11).ink(m).shape(6, 18, 26, 31, func(x, y float64) bool { return math.Hypot(x-16, y-20.5) < 9.4 && y > 18.5 })
		c.ink(l).disc(13, 23, 1.7).disc(19, 25.5, 1.3).ink(0x1ffffff).oval(10, 16, 1.5, 2.4)
	}},
	{"diamond", "Diamond", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(7, 4, 25, 4, 32, 12, 16, 30, 0, 12).ink(l).poly(7, 4, 16, 4, 11, 12, 0, 12).poly(21, 12, 25, 4, 32, 12).ink(s).poly(11, 12, 21, 12, 16, 30)
	}},
	{"crown", "Crown", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(1, 7, 9, 15, 16, 4, 23, 15, 31, 7, 28, 24, 4, 24).ink(s).rect(4, 25, 28, 29).ink(cRed).disc(16, 19, 2.6).ink(cBlue).disc(9, 20, 1.8).disc(23, 20, 1.8)
	}},
	{"trophy", "Trophy", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(s).ring(7, 9, 6, 2.6).ring(25, 9, 6, 2.6).ink(m).round(7, 2, 25, 19, 7).rect(7, 2, 25, 10).ink(l).rect(10, 4, 12.5, 13).ink(s).rect(14, 18, 18, 25).rect(9, 25, 23, 30)
	}},
	{"gift", "Gift", cRed, func(c *Canvas, m, s, l Color) {
		c.ink(cYellow).ring(11.5, 6, 5, 2.4).ring(20.5, 6, 5, 2.4).ink(m).rect(1, 10, 31, 16).ink(s).rect(3, 17, 29, 31).ink(cYellow).rect(13.5, 10, 18.5, 31)
	}},
	{"robot", "Robot", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(s).rect(15, 2, 17, 8).rect(1, 15, 4, 22).rect(28, 15, 31, 22).ink(cRed).disc(16, 3, 2.6).ink(m).round(4, 7, 28, 28, 3).ink(0x1262b3a).round(7, 12, 25, 19, 2)
		c.ink(cTeal).rect(10, 14, 13, 17).rect(19, 14, 22, 17).ink(l).rect(10, 22.5, 22, 25)
	}},
	{"skull", "Skull", cGrey, func(c *Canvas, m, s, l Color) {
		c.ink(l).disc(16, 13.5, 13).rect(9, 22, 23, 30).ink(0x1262b3a).disc(10.5, 14.5, 4).disc(21.5, 14.5, 4).poly(16, 18, 18.5, 22.5, 13.5, 22.5).rect(12.5, 26, 14, 30).rect(18, 26, 19.5, 30)
	}},
	{"puzzle", "Add-ons", cViolet, func(c *Canvas, m, s, l Color) {
		c.ink(m).rect(3, 9, 23, 29).disc(13, 7, 4.6).disc(25, 19, 4.6).ink(0).disc(4, 19, 4).disc(13, 28, 4)
	}},
	{"check", "Done", cGreen, func(c *Canvas, m, s, l Color) { c.ink(m).disc(16, 16, 15).ink(l).line(4, 8.5, 16.5, 14, 22, 24, 11) }},
	{"warning", "Important", cYellow, func(c *Canvas, m, s, l Color) {
		c.ink(m).poly(16, 1, 32, 30, 0, 30).ink(0x1262b3a).rect(14.5, 11, 17.5, 21).rect(14.5, 23.5, 17.5, 26.5)
	}},
	{"question", "Unknown", cGrey, func(c *Canvas, m, s, l Color) {
		c.ink(m).arc(16, 10.5, 8.5, 4, 180, 415).line(4, 20.5, 14.5, 16, 18.5, 16, 21).disc(16, 28, 2.6)
	}},
	{"cross", "Cross", cRed, func(c *Canvas, m, s, l Color) { c.ink(m).line(5, 5, 5, 27, 27).line(5, 27, 5, 5, 27) }},
	{"search", "Search", cSteel, func(c *Canvas, m, s, l Color) {
		c.ink(s).line(5, 20, 20, 28.5, 28.5).ink(m).ring(12.5, 12.5, 11.5, 3.6).ink(l).arc(12.5, 12.5, 6, 1.6, 180, 270)
	}},
	{"link", "Link", cTeal, func(c *Canvas, m, s, l Color) {
		c.ink(m).ring(10, 16, 9, 3.6).ink(s).ring(22, 16, 9, 3.6)
	}},
}

func star(c *Canvas, x, y, r, q float64, n int, a float64) {
	var p []float64
	for i := 0; i < n*2; i++ {
		k := []float64{r, q}[i%2]
		g := (a + float64(i)*180/float64(n)) * math.Pi / 180
		p = append(p, x+k*math.Cos(g), y+k*math.Sin(g))
	}
	c.poly(p...)
}

// bits draws a hand-made sprite.
func bits(c *Canvas, m Color, rows ...string) {
	k := 30 / float64(max(len(rows), len(rows[0])))
	x0, y0 := 16-k*float64(len(rows[0]))/2, 16-k*float64(len(rows))/2
	c.ink(m)
	for y, l := range rows {
		for x, r := range l {
			if r == '#' {
				c.rect(x0+k*float64(x), y0+k*float64(y), x0+k*float64(x+1), y0+k*float64(y+1))
			}
		}
	}
}

var symbolByID = map[string]*Symbol{}

func init() {
	for i := range symbols {
		symbolByID[symbols[i].id] = &symbols[i]
	}
}

// tones derives shade and light from a colour.
func tones(m Color) (s, l Color) {
	l = mix(m, hex(0xffffff), .72)
	if lum(m) > .82 {
		l = shade(m, .86)
	}
	return shade(m, .66), l
}
func (y *Symbol) paint(c *Canvas, col Color) {
	if col == 0 {
		col = y.col
	}
	s, l := tones(col)
	y.draw(c, col, s, l)
}

// drawFolder: open 0 = closed, 1 = wide open with the sheets coming out.
func drawFolder(c *Canvas, open float64, col, paper Color, full bool, sym *Symbol) {
	back := shade(col, .66)
	c.grad(shade(col, .74), back, 4, 26).poly(2, 5.5, 3, 4.5, 11.5, 4.5, 14.5, 8, 28.5, 8, 29.5, 9, 29.5, 28, 2, 28)
	c.ink(shade(col, .52)).rect(4, 11, 28, 13)
	if full && open > .02 {
		for i := 0; i < 3; i++ {
			f := float64(i)
			x, y := 5+2.4*f, 11.5-(9.5-2.2*f)*open
			c.ink(shade(paper, .84+.08*f)).rect(x, y, x+17, 27).ink(shade(paper, .66+.05*f)).rect(x+17, y, x+17.1, 27)
			for l := y + 3; l < 20; l += 3 {
				c.rect(x+2.5, l, x+13.5-2.5*math.Mod(l, 2), l+.1)
			}
		}
	}
	drawFlap(c, open, col, sym)
}

// drawFlap is the front of the folder alone.
func drawFlap(c *Canvas, open float64, col Color, sym *Symbol) {
	top := 11.5 + 9*open
	sh := 4.2 * open
	lite := mix(col, hex(0xffffff), .32)
	if lum(col) > .82 {
		lite = hex(0xffffff)
	}
	flap := []float64{1.5 + sh, top, 30.4 + 1.6*open, top, 30.4 - .4*open, 28.6, 1.5, 28.6}
	c.grad(mix(col, hex(0xffffff), .10), shade(col, .86), top, 29).poly(flap...)
	c.ink(lite).rect(1.5+sh, top, 30.4+1.6*open, top+.1)
	c.ink(shade(col, .7)).rect(1.5, 28.4, 30, 28.6)
	if sym != nil && open < .8 {
		c.at(16+sh*.5, (top+28.6)/2, .40*(1-.45*open), func() {
			m := shade(col, .5)
			if lum(col) < .28 {
				m = mix(col, hex(0xffffff), .55)
			}
			sym.draw(c, m, shade(m, .8), mix(col, hex(0xffffff), .45))
		})
	}
}

var kindSym = map[Kind]string{KText: "text", KCode: "code", KConfig: "gear", KImage: "picture", KAudio: "disc", KVideo: "video", KArchive: "archive",
	KPDF: "text", KDoc: "text", KSheet: "sheet", KSlides: "slides", KFont: "font", KExec: "terminal", KDisk: "drive", KDB: "database", KSpecial: "question", KBroken: "cross"}

func isPage(k Kind) bool {
	return k == KOther || k == KText || k == KCode || k == KConfig || k == KPDF || k == KDoc || k == KSheet || k == KSlides || k == KFont || k == KSpecial || k == KBroken
}

// drawPage: a sheet with a dog-ear, a coloured band for the extension and what the file is about.
func drawPage(c *Canvas, k Kind, col, paper Color, band bool, sym *Symbol) {
	c.grad(paper, shade(paper, .93), 2, 31).poly(5, 1, 19.5, 1, 27, 8.5, 27, 31, 5, 31)
	c.ink(shade(paper, .72)).poly(19.5, 1, 27, 8.5, 19.5, 8.5)
	low := 28.0
	if band {
		c.ink(col).rect(5, 20.6, 27, 28.4).ink(shade(col, .8)).rect(5, 28.3, 27, 28.4)
		low = 19.5
	}
	if sym != nil {
		s, _ := tones(col)
		y, z := 12.5, .40
		if !band {
			y, z = 18, .52
		}
		c.at(15.5, y, z, func() { sym.draw(c, col, s, shade(paper, .97)) })
		return
	}
	ends := []float64{16.5, 17, 23.5, 21, 24, 19, 23, 16}
	for i, y := 0, 5.5; y < low-1; i, y = i+1, y+2.9 {
		in := 0.0
		cl := shade(paper, .70)
		if k == KDoc && i == 0 || k == KPDF && i < 2 {
			cl = col
		}
		c.ink(cl).rect(8+in, y, ends[i%len(ends)], y+1.1)
	}
}

// Look is what decides an icon: what is drawn, and in which colour.
type Look struct {
	sym   string // "" = automatic
	solo  bool   // the symbol alone instead of on a folder or a sheet
	color Color  // 0 = automatic
}

func (l Look) String() string {
	c := ""
	if l.color != 0 {
		c = fmt.Sprintf("#%06x", uint32(l.color)&0xffffff)
	}
	if l == (Look{}) {
		return ""
	}
	return l.sym + ":" + map[bool]string{true: "solo", false: "on"}[l.solo] + ":" + c
}
func parseLook(s string) (l Look) {
	f := strings.SplitN(s, ":", 3)
	if len(f) != 3 {
		return
	}
	if symbolByID[f[0]] != nil {
		l.sym, l.solo = f[0], f[1] == "solo"
	}
	l.color = parseHex(f[2])
	return
}
func parseHex(s string) Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	var v uint32
	if len(s) != 6 {
		return 0
	}
	for _, r := range strings.ToLower(s) {
		i := strings.IndexRune("0123456789abcdef", r)
		if i < 0 {
			return 0
		}
		v = v<<4 | uint32(i)
	}
	return hex(v)
}

// Folders whose name says what they hold.
var folderNames = map[string]string{}

func init() {
	for id, l := range map[string]string{
		"document": "documents documenti docs", "picture": "pictures immagini images foto photos wallpapers sfondi screenshots schermate", "camera": "dcim camera",
		"video": "videos video filmati", "film": "movies film films cinema", "music": "music musica songs audio sounds suoni", "download": "downloads download scaricati",
		"desktop": "desktop scrivania", "code": "src source code codice projects progetti dev repos workspace", "game": "games giochi steam roms", "briefcase": "work lavoro office ufficio",
		"school": "school scuola university università", "book": "books libri ebooks library", "archive": "backup backups archive archivio archivi", "gear": "config settings impostazioni .config etc",
		"terminal": "bin scripts script sbin", "font": "fonts font caratteri .fonts", "money": "invoices fatture finance bank banca tasse taxes", "users": "public pubblici shared condivisi",
		"user": "personal personale", "home": "home", "globe": "www web website sito public_html", "plane": "travel viaggi vacanze holidays", "cloud": "cloud dropbox nextcloud drive onedrive mega",
		"flask": "test tests lab", "brush": "art design grafica arte", "puzzle": "plugins addons extensions", "database": "db database data dati", "lock": "private privato", "server": "srv server",
		"slides": "templates modelli presentations presentazioni", "mail": "mail email posta", "pizza": "recipes ricette", "heart": "favorites favourites preferiti", "search": "searches", "sheet": "spreadsheets fogli"} {
		for _, n := range strings.Fields(l) {
			folderNames[n] = id
		}
	}
}

func folderSym(path string) string {
	switch path {
	case home:
		return "home"
	case "/":
		return "computer"
	}
	for _, d := range xdgDirs() {
		if d.path == path {
			return d.sym
		}
	}
	return folderNames[strings.ToLower(filepath.Base(path))]
}

// ---- looks chosen by hand

const xIcon = "user.verso.icon"

func (a *App) lookOf(e *Entry) Look {
	if a.cfg.Looks != nil {
		if s, ok := a.cfg.Looks[e.path]; ok {
			return parseLook(s)
		}
	}
	return parseLook(e.look)
}

func (a *App) setLook(l []*Entry, k Look) {
	for _, e := range l {
		if e.arc || e.trash != nil {
			continue
		}
		delete(a.cfg.Looks, e.path)
		e.look = k.String()
		if setX(e.path, xIcon, e.look) != nil && e.look != "" { // no extended attributes on this drive
			if a.cfg.Looks == nil {
				a.cfg.Looks = map[string]string{}
			}
			a.cfg.Looks[e.path] = e.look
		}
	}
	a.save()
}

var palettes = []string{"theme", "vivid", "pastel", "mono"}

// kindCol: the colour of a kind of file with the palette in use.
func (a *App) kindCol(k Kind) Color {
	t := a.th
	c := t.kind(k)
	if k == KDir {
		if x := parseHex(a.cfg.FolderColor); x != 0 {
			return x
		}
	}
	vivid := map[Kind]Color{KDir: cYellow, KCode: cBlue, KConfig: cSteel, KImage: cGreen, KAudio: cPink, KVideo: cViolet, KArchive: cOrange, KPDF: cRed, KDoc: 0x13b7de0,
		KSheet: 0x12fa866, KSlides: cOrange, KFont: cSteel, KExec: cGreen, KDB: cTeal, KDisk: cTeal, KBroken: cRed}
	switch a.cfg.Palette {
	case "vivid":
		if v := vivid[k]; v != 0 {
			c = v
		}
	case "pastel":
		if v := vivid[k]; v != 0 {
			c = v
		}
		c = mix(c, hex(0xffffff), .42)
	case "mono":
		c = t.accent
		if k != KDir {
			c = mix(t.accent, t.dim, .45)
		}
	}
	return c
}

func (a *App) dots() int {
	if a.cfg.Dots == 0 {
		return stdDots
	}
	return a.cfg.Dots
}

func (a *App) cell() (int, int) {
	if a.win == nil {
		return 9, 18
	}
	return a.win.ras.cw, a.win.ras.ch
}

// lay draws a picture made of cols×rows cells.
func (a *App) lay(x, y int, p *Pic) {
	cw, ch := a.cell()
	a.buf.pic(x, y, cw, ch, p)
}

func (a *App) folderPic(cols, rows int, open float64, col Color, full bool, sym string) *Pic {
	cw, ch := a.cell()
	o := math.Round(open*24) / 24
	k := fmt.Sprintf("d:%s:%d:%d:%v:%v:%x:%s:%d", a.th.id, cols, rows, o, full, uint32(col), sym, a.dots())
	return a.cachePix(k, func() *Pic {
		return iconPic(cols*cw, rows*ch, a.dots(), func(c *Canvas) { drawFolder(c, o, col, a.th.paper, full, symbolByID[sym]); c.edge(.62) })
	})
}

// art is the big pixel-art icon of an item, or its thumbnail.
func (a *App) art(p *Pane, e *Entry, w, h int, open float64) *Pic {
	lk := a.lookOf(e)
	if lk.sym == "" && e.trash == nil && !a.cfg.NoThumbs && !e.arc && thumbable(e) && e.size < int64(a.thumbMax())<<20 {
		if pv := a.preview(e); pv.ready && pv.img != nil {
			return a.imgPix(e.path, pv.img, w, h)
		}
	}
	return a.icon(e, lk, w, h, open)
}

func (a *App) icon(e *Entry, lk Look, w, h int, open float64) *Pic {
	cw, ch := a.cell()
	col := lk.color
	if lk.solo && lk.sym != "" {
		return a.cachePix(fmt.Sprintf("s:%s:%x:%d:%d:%d", lk.sym, uint32(col), w, h, a.dots()), func() *Pic {
			return iconPic(w*cw, h*ch, a.dots(), func(c *Canvas) { symbolByID[lk.sym].paint(c, col); c.edge(.6) })
		})
	}
	if col == 0 {
		col = a.kindCol(e.kind)
	}
	if e.isDir {
		sym := lk.sym
		if sym == "" && !a.cfg.NoEmblems && !e.arc {
			sym = folderSym(e.path)
		}
		return a.folderPic(w, h, open, col, e.nItems != 0, sym)
	}
	band := a.hasBand(e, lk)
	return a.cachePix(fmt.Sprintf("f:%s:%d:%s:%x:%v:%d:%d:%d", a.th.id, e.kind, lk.sym, uint32(col), band, w, h, a.dots()), func() *Pic {
		return iconPic(w*cw, h*ch, a.dots(), func(c *Canvas) {
			sym := symbolByID[lk.sym]
			if sym == nil {
				sym = symbolByID[kindSym[e.kind]]
				if !isPage(e.kind) {
					sym.paint(c, col)
					c.edge(.6)
					return
				}
			}
			drawPage(c, e.kind, col, a.th.paper, band, sym)
			c.edge(.6)
		})
	})
}

func (a *App) hasBand(e *Entry, lk Look) bool {
	x := e.ext()
	return !e.isDir && !lk.solo && x != "" && len(x) <= 5 && (isPage(e.kind) || lk.sym != "")
}

func thumbable(e *Entry) bool {
	return e.kind == KImage || e.kind == KVideo || e.kind == KPDF || e.kind == KAudio
}
func (a *App) thumbMax() int {
	if a.cfg.ThumbMax == 0 {
		return 200
	}
	return a.cfg.ThumbMax
}

// mini is the small icon of rows and sidebar: smooth, at the full resolution of the screen.
func (a *App) mini(x, y int, sym string, col Color) {
	cw, ch := a.cell()
	y0 := symbolByID[sym]
	if y0 == nil {
		return
	}
	a.lay(x, y, a.cachePix(fmt.Sprintf("m:%s:%x", sym, uint32(col)), func() *Pic {
		p := newPic(cw*2, ch)
		s := min(cw*2, ch)
		s -= max(1, s/9)
		q := iconPic(s, s, 0, func(c *Canvas) { y0.paint(c, col) })
		p.over(q, (p.w-s)/2, (p.h-s)/2)
		return p
	}))
}
func (p *Pic) over(q *Pic, x, y int) {
	for j := 0; j < q.h; j++ {
		copy(p.p[((y+j)*p.w+x)*4:], q.p[j*q.w*4:(j+1)*q.w*4])
	}
}

// miniFolder: the small folder of lists, with the colour (or symbol) chosen for it.
func (a *App) miniItem(x, y int, e *Entry, open bool) { a.miniLook(x, y, e, a.lookOf(e), open) }
func (a *App) miniLook(x, y int, e *Entry, lk Look, open bool) {
	col := lk.color
	if lk.sym != "" {
		a.mini(x, y, lk.sym, col)
		return
	}
	if col == 0 {
		col = a.kindCol(e.kind)
	}
	if !e.isDir {
		s := kindSym[e.kind]
		if s == "" || s == "text" || s == "question" {
			s = "document"
		}
		a.mini(x, y, s, col)
		return
	}
	cw, ch := a.cell()
	a.lay(x, y, a.cachePix(fmt.Sprintf("mf:%x:%v", uint32(col), open), func() *Pic {
		o := 0.0
		if open {
			o = .7
		}
		return iconPic(cw*2, ch, 0, func(c *Canvas) { drawFolder(c, o, col, a.th.paper, false, nil) })
	}))
}

// appIcon: verso's folder, ajar, for the window and the desktop menu.
func appIcon(n int) *Pic {
	t := themes[0]
	return iconPic(n, n, 32, func(c *Canvas) { drawFolder(c, .55, t.fold, hex(0xf7f1e3), true, nil); c.edge(.62) })
}

// hashCol gives a stable colour to a name.
func hashCol(s string) Color {
	h := fnv.New32a()
	h.Write([]byte(s))
	return []Color{cRed, cOrange, cYellow, cGreen, cTeal, cBlue, cViolet, cPink}[h.Sum32()%8]
}

func symbolIDs(q string) (out []string) {
	type sc struct {
		id string
		n  int
	}
	var l []sc
	for i, s := range symbols {
		if n := max(fuzzy(q, s.id), fuzzy(q, T(s.name))); n > 0 && (q == "" || n > 700) {
			l = append(l, sc{s.id, n*1000 - i})
		}
	}
	if q != "" {
		sort.SliceStable(l, func(i, j int) bool { return l[i].n > l[j].n })
	}
	for _, x := range l {
		out = append(out, x.id)
	}
	return
}
