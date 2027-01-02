package main

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The extra themes: the liveries of Cathode, the little computer that lives on the
// Window Maker desktop of Regia. Each has six colours (case, highlights, shadows,
// glass, phosphor, lamp); the rest of the palette is worked out from them, and
// every colour used for text is moved until it reads well on the glass.
// "system" follows the theme chosen in Regia, also while verso is open.
var extras = []*Theme{
	cathode("grey-pc", "Grey PC, green phosphor", 0xc4c4bb, 0xf2f1e9, 0x55554f, 0x06170b, 0x52ff7e, 0x3ddc62),
	cathode("beige-pc", "Beige PC, amber phosphor", 0xd3c6a4, 0xf7eed3, 0x6e6246, 0x1a0e03, 0xffb02e, 0xff7a1f),
	cathode("yellowed", "Yellowed by time", 0xcfae68, 0xf1dba3, 0x6b5226, 0x0c1a12, 0x8ff0b4, 0xe2452f),
	cathode("terminal", "Black terminal", 0x4a4c50, 0x8b8f95, 0x1c1d20, 0x04140a, 0x3df57a, 0xe2452f),
	cathode("office", "Office 1995", 0xcfcdc2, 0xfbfaf3, 0x68665c, 0x0b2f6b, 0xeef3ff, 0x49d65f),
	cathode("workstation", "Workstation", 0x3d3c45, 0x8a8894, 0x16151b, 0xc9c9c9, 0x17171b, 0xa98be0),
	cathode("dockapp", "Dockapp", 0xa6a6b6, 0xe9e9f2, 0x4a4a5a, 0x0c1014, 0x20e0c8, 0xf0c040),
	cathode("handheld", "Pocket console", 0xc6c4bd, 0xf1efe8, 0x5d5a66, 0x9db13c, 0x1d3518, 0xd0306a),
	cathode("lagoon", "Lagoon plastic", 0x2b9fb0, 0xbdf3f4, 0x125363, 0x10181c, 0xe9fbff, 0xffb45a),
	cathode("tangerine", "Tangerine plastic", 0xf0782a, 0xffd3a1, 0x8f3a0c, 0x1c0f08, 0xfff0d6, 0xfff38a),
	cathode("grape", "Grape plastic", 0x7d5bc0, 0xd9c7ff, 0x3a2568, 0x120b1f, 0xdccbff, 0x7fe3c0),
	cathode("cherry", "Cherry", 0xc23a3a, 0xffb3a3, 0x61141a, 0x190608, 0xffe2d2, 0xffd25a),
	cathode("mint", "Fifties appliance", 0x8fd0b4, 0xe8fff4, 0x3c6f5d, 0x0f1f22, 0xfdf3d0, 0xe5584b),
	cathode("wired", "Connected", 0x5a4a5e, 0xb79cb4, 0x231a2b, 0x120410, 0xff5f86, 0x7fe3c0),
	cathode("ghostly", "Ghostly white", 0xe6e9ee, 0xffffff, 0x7c8594, 0x1a2230, 0x9fd8ff, 0x7cc0ff),
	cathode("amber", "All amber", 0xf0a030, 0xffdc94, 0x8a5212, 0x31200b, 0xffdc94, 0xffe9b8),
	cathode("midnight", "Dead of night", 0x2c3a5c, 0x7f97cf, 0x111930, 0x070b16, 0x8fb8ff, 0xf2d06b),
	cathode("concrete", "Raw concrete", 0x8d918c, 0xd6dad2, 0x3f4440, 0x14171a, 0xff6a2b, 0xffd23f),
	cathode("rust", "Iron and rust", 0x9a4f2c, 0xe2a06f, 0x42211a, 0x0d1719, 0x86d9c4, 0xffb347),
	cathode("verdigris", "Oxidised copper", 0x4d8f82, 0xb9ded0, 0x1f4340, 0x14110f, 0xffb58a, 0xe8633a),
	cathode("plasma", "Plasma screen", 0x38322f, 0x8d8077, 0x161211, 0x1c0600, 0xff5e1c, 0xffb03a),
	cathode("vfd", "Vacuum fluorescent", 0x2b2e34, 0x7d8490, 0x111215, 0x02110f, 0x62f7e2, 0xff4a38),
	cathode("sodium", "Sodium street lamps", 0x56434d, 0xb89690, 0x21181f, 0x130b0e, 0xffb163, 0x6bcdf5),
	cathode("lofi-tape", "Lo-fi tape", 0xa08a9c, 0xe9d8dc, 0x4b3a52, 0x231a2a, 0xf3c9a6, 0x86c5b0),
	cathode("radar", "Radar room", 0x6a7350, 0xb9c295, 0x2c3220, 0x071206, 0xb6ff4d, 0xff8c24),
	cathode("paper", "Electronic ink", 0xd9d6cc, 0xfbfaf5, 0x76736a, 0xe9e6db, 0x1d1c1a, 0xc2402c),
	cathode("neon", "Neon alley", 0x3d2c6b, 0xa08ade, 0x170e2f, 0x0b0518, 0xff58d0, 0x39e9ff),
	cathode("mainframe", "Machine room", 0x2d57a6, 0xa3c0ee, 0x122449, 0x0a0f1c, 0xffd884, 0xff5f45),
	cathode("diskette", "Blue diskette", 0x2f6fd0, 0xe6effc, 0x15315f, 0x131a2c, 0xffcf3f, 0xe8453c),
	cathode("hd144", "High density", 0x3a3d45, 0xe9e7df, 0x17181d, 0x101116, 0x3fc1e8, 0xf2b632),
	cathode("iceberg", "Iceberg", 0x7fb4d6, 0xf4fbff, 0x234a66, 0x0c1e2c, 0xa8f0ff, 0xffa24d),
	cathode("spectre", "Spectre", 0x6a5a9c, 0xf3ecff, 0x2c2150, 0x0f0a20, 0x8fd6ff, 0xff6fa8),
	cathode("deepnet", "Deep net", 0x2f5a5c, 0xe4f6ee, 0x10292d, 0x04100f, 0x5dffc0, 0xff5470),
	cathode("reactor", "Reactor pool", 0x46535c, 0xa5bac5, 0x191f25, 0x03121f, 0x4fc3ff, 0xe8f24a),
	cathode("espresso", "Espresso", 0x5b4034, 0xcbb09a, 0x241812, 0x140d0a, 0xf2d3a8, 0xd9652f),
	cathode("sakura", "Cherry blossom", 0xd9a5b3, 0xfff0f3, 0x6f4456, 0x2a1622, 0xffc7d6, 0x8fd3b0),
	cathode("moss", "Moss garden", 0x5c7352, 0xc3d3ae, 0x26331f, 0x10180f, 0xcfe8a0, 0xe0a83c),
	cathode("dune", "Desert dusk", 0xc98d5e, 0xf7ddb8, 0x5c3530, 0x24141c, 0xffc98a, 0x7fc4c9),
	cathode("aurora", "Northern lights", 0x33465e, 0x9fb9cf, 0x131d2c, 0x060d18, 0x6ff2b8, 0xc58bff),
	cathode("sunset", "Sunset boulevard", 0x6b3a63, 0xe4a7b5, 0x2a1433, 0x180a22, 0xffa05c, 0xff5d8f),
	cathode("lavender", "Lavender field", 0x8f86b8, 0xe9e4fa, 0x403a62, 0x1b1830, 0xd6cbff, 0xf3c969),
	cathode("jade", "Jade tea room", 0x6fa58c, 0xdcf1e2, 0x2b4a40, 0x0f1d1a, 0xe6f3c8, 0xd4574a),
	cathode("bordeaux", "Velvet and wine", 0x6e2436, 0xd79aa3, 0x2b0d18, 0x18070d, 0xf4c9a4, 0xe0b04a),
	cathode("brass", "Brass and navy", 0xb08d4a, 0xf0dca4, 0x4d3a1c, 0x0d1626, 0xf6d58a, 0x6fb7ff),
	cathode("graphite", "Graphite", 0x50545a, 0xb9bec6, 0x1e2024, 0x0d0e10, 0xe8ebef, 0xff8f3a),
	cathode("arctic", "Arctic station", 0xb9c6d2, 0xf8fcff, 0x4d5d70, 0x1e2a3a, 0xbfe3ff, 0xff6b5b),
	cathode("cga", "Four colours", 0x2c2c34, 0xf4f4f4, 0x121217, 0x08080c, 0x58f8f8, 0xf858f8),
	cathode("breadbin", "Breadbin 8-bit", 0xb4a688, 0xe9dfc6, 0x574d3c, 0x3a3192, 0xa79cf2, 0xe2452f),
	cathode("orchard", "Orchard", 0xd8cfae, 0xfbf7e4, 0x6c6444, 0x12200f, 0xb8f06a, 0xff5a4a),
	cathode("nightbus", "Night bus", 0x2f5560, 0xa9ccd0, 0x12262c, 0x071318, 0xffd76a, 0xff7a59),
}

const themeSystem = "system"

// allThemes are verso's own and the extras, in the order they are shown.
func allThemes() []*Theme { return append(append([]*Theme{}, themes...), extras...) }

func regiaFile(name string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(cfgPath())), "regia", name)
}

// regiaPath is the theme of the desktop; up to Regia 2 the file had an Italian name.
func regiaPath() string {
	p := regiaFile("theme.conf")
	if _, err := os.Stat(p); err != nil {
		return regiaFile("tema.conf")
	}
	return p
}

// regiaLang is the language chosen in Regia for the whole desktop, or "".
func regiaLang() string {
	b, _ := os.ReadFile(regiaFile("language"))
	if s := strings.TrimSpace(string(b)); s == "en" || s == "it" {
		return s
	}
	return ""
}

// systemTheme reads the colours that Regia gives to the whole desktop; nil if there are none.
func systemTheme() *Theme {
	b, err := os.ReadFile(regiaPath())
	if err != nil || len(b) > 1<<16 {
		return nil
	}
	var c []uint32
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok && (strings.TrimSpace(k) == "colours" || strings.TrimSpace(k) == "colori") {
			c = nil
			for _, s := range strings.Fields(v) {
				c = append(c, uint32(parseHex(s))&0xffffff)
			}
		}
	}
	if len(c) != 6 {
		return nil
	}
	t := cathode("", "Like the system", c...)
	t.id = themeSystem
	return t
}

// watchSystem notices a theme chosen in Regia, or by "verso --set-theme", while verso is open.
func (a *App) watchSystem() {
	stamp := func(p string) time.Time {
		if fi, err := os.Stat(p); err == nil {
			return fi.ModTime()
		}
		return time.Time{}
	}
	if s := stamp(cfgPath()); !s.Equal(a.cfgSeen) {
		first := a.cfgSeen.IsZero()
		a.cfgSeen = s
		if t := loadConfig().Theme; t != a.cfgTheme {
			a.cfgTheme = t
			if !first && t != a.cfg.Theme {
				a.cfg.Theme = t
				a.applyTheme()
			}
		}
	}
	if l := regiaLang(); l != a.langSeen {
		a.langSeen = l
		if was := lang; a.cfg.Lang == "" {
			if setLang(""); lang != was {
				a.pv = map[string]*Preview{}
				a.refreshSide()
			}
		}
	}
	if s := stamp(regiaPath()); !s.Equal(a.sysSeen) {
		first := a.sysSeen.IsZero()
		a.sysSeen = s
		if !first && a.cfg.Theme == themeSystem {
			a.applyTheme()
		}
	}
}

// setThemeFile is "verso --set-theme NAME": for the other programs of the desktop.
func setThemeFile(id string) bool {
	id = newID(id)
	if id != themeSystem && themeBy(id).id != id {
		return false
	}
	c := loadConfig()
	c.Theme = id
	return writeConfig(c)
}

func hasRegia() bool { _, err := exec.LookPath("regia"); return err == nil }

// themeEverywhere gives this extra theme to the rest of the desktop too.
func (a *App) themeEverywhere() {
	id, ok := strings.CutPrefix(a.cfg.Theme, "cathode-")
	if !ok {
		return
	}
	a.say(T("The desktop is changing colours…"), "", nil)
	go func() {
		err := exec.Command("regia", "--theme", id).Run()
		a.post(func() {
			if err != nil {
				a.warn(T("Regia could not change the theme"))
			} else {
				a.say(T("Done: the same colours everywhere"), "", nil)
			}
		})
	}()
}

// ---- from six colours to a palette, in Oklab

func toLin(v float64) float64 {
	if v /= 255; v <= .04045 {
		return v / 12.92
	}
	return math.Pow((v+.055)/1.055, 2.4)
}
func toGam(v float64) float64 {
	if v = math.Max(0, v); v <= .0031308 {
		return 255 * 12.92 * v
	}
	return 255 * (1.055*math.Pow(v, 1/2.4) - .055)
}
func oklab(c Color) (l, a, b float64) {
	r, g, bl := c.f()
	r, g, bl = toLin(r), toLin(g), toLin(bl)
	x := math.Cbrt(.4122214708*r + .5363325363*g + .0514459929*bl)
	y := math.Cbrt(.2119034982*r + .6806995451*g + .1073969566*bl)
	z := math.Cbrt(.0883024619*r + .2817188376*g + .6299787005*bl)
	return .2104542553*x + .793617785*y - .0040720468*z, 1.9779984951*x - 2.428592205*y + .4505937099*z, .0259040371*x + .7827717662*y - .808675766*z
}

// lch gives up saturation until the colour exists on a screen.
func lch(l, c, h float64) Color {
	for ; ; c -= .005 {
		c = math.Max(0, c)
		a, b := c*math.Cos(h), c*math.Sin(h)
		x, y, z := l+.3963377774*a+.2158037573*b, l-.1055613458*a-.0638541728*b, l-.0894841775*a-1.291485548*b
		x, y, z = x*x*x, y*y*y, z*z*z
		r, g, bl := 4.0767416621*x-3.3077115913*y+.2309699292*z, -1.2684380046*x+2.6097574011*y-.3413193965*z, -.0041960863*x-.7034186147*y+1.707614701*z
		if c == 0 || math.Max(r, math.Max(g, bl)) <= 1.001 && math.Min(r, math.Min(g, bl)) >= -.001 {
			return rgb(toGam(r), toGam(g), toGam(bl))
		}
	}
}
func lumW(c Color) float64 {
	r, g, b := c.f()
	return .2126*toLin(r) + .7152*toLin(g) + .0722*toLin(b)
}
func contrastOf(a, b Color) float64 {
	x, y := lumW(a), lumW(b)
	return (math.Max(x, y) + .05) / (math.Min(x, y) + .05)
}

// readable moves a colour away from the background until it has that contrast.
func readable(c, on Color, least float64) Color {
	l, a, b := oklab(c)
	s, h, d := math.Hypot(a, b), math.Atan2(b, a), .01
	if lumW(on) > .2 {
		d = -.01
	}
	for contrastOf(c, on) < least && l > 0 && l < 1 {
		l += d
		c = lch(l, s, h)
	}
	return c
}
func chroma(c Color) float64 { _, a, b := oklab(c); return math.Hypot(a, b) }
func apart(a, b Color) float64 {
	x0, y0, z0 := oklab(a)
	x1, y1, z1 := oklab(b)
	return math.Sqrt((x0-x1)*(x0-x1) + (y0-y1)*(y0-y1) + (z0-z1)*(z0-z1))
}

// cathode makes a theme from: case, highlights, shadows, glass, phosphor, lamp.
func cathode(id, name string, c ...uint32) *Theme {
	body, high, shadow, glass, phos, lamp := hex(c[0]), hex(c[1]), hex(c[2]), hex(c[3]), hex(c[4]), hex(c[5])
	day := lumW(glass) > .2
	t := &Theme{id: "cathode-" + id, name: name, light: day, bg: glass}
	if day {
		t.fg = readable(phos, glass, 7)
		t.accent, t.fold = lamp, body
		if chroma(t.accent) < .05 {
			t.accent = phos
		}
		t.paper, t.ink = mix(high, hex(0xffffff), .5), t.fg
		t.panel, t.hover, t.line = mix(glass, phos, .06), mix(glass, phos, .15), mix(glass, phos, .30)
	} else {
		wall := mix(body, shadow, .45)
		if lumW(wall) < lumW(glass)*1.5 {
			wall = mix(body, high, .35)
		}
		t.panel, t.hover, t.line = mix(glass, wall, .15), mix(glass, wall, .34), mix(glass, wall, .58)
		t.fg = readable(mix(high, phos, .45), t.panel, 8)
		t.accent, t.fold = phos, body
		t.paper, t.ink = mix(high, hex(0xffffff), .35), mix(glass, shadow, .4)
	}
	t.accent = readable(t.accent, t.panel, 4)
	t.fold = readable(t.fold, t.panel, 3)
	if apart(t.fold, t.accent) < .09 {
		t.fold = readable(lamp, t.panel, 3)
	}
	t.dim = readable(mix(t.fg, t.bg, .45), t.hover, 4.5)
	l := .74
	if day {
		l = .48
	}
	tint := func(deg float64) Color {
		k := mix(lch(l, .14, deg*math.Pi/180), phos, .10)
		for _, p := range []Color{lamp, body} { // the case and the lamp replace the colour they resemble
			if _, x, y := oklab(p); math.Hypot(x, y) > .08 {
				d := math.Abs(math.Mod(math.Atan2(y, x)*180/math.Pi-deg+900, 360) - 180)
				if d < 13 {
					k = p
				}
			}
		}
		return readable(k, t.panel, 4.5)
	}
	t.red, t.orange, t.yellow, t.green, t.violet = tint(25), tint(55), tint(92), tint(148), tint(312)
	return t
}
