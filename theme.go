package main

type Theme struct {
	id, name                                       string
	bg, panel, hover, line, fg, dim, accent, fold  Color
	paper, ink, red, green, yellow, violet, orange Color
	light                                          bool
}

func mk(id, name string, c ...uint32) *Theme {
	h := func(i int) Color { return hex(c[i]) }
	t := &Theme{id: id, name: name, bg: h(0), panel: h(1), hover: h(2), line: h(3), fg: h(4), dim: h(5), accent: h(6), fold: h(7),
		paper: h(8), ink: h(9), red: h(10), green: h(11), yellow: h(12), violet: h(13), orange: h(14)}
	t.light = lum(t.bg) > .5
	return t
}

// ordine: bg panel hover line fg dim accent cartella carta inchiostro rosso verde giallo viola arancio
var themes = []*Theme{
	mk("inchiostro", "Inchiostro", 0x171d2e, 0x1d2539, 0x2b3552, 0x3a4668, 0xe6e9f2, 0x93a0c2, 0x7cc0ff, 0xe8b65a, 0xf3efe4, 0x2a3350, 0xf0616d, 0x7fd1a0, 0xf2d06b, 0xb79cf5, 0xf29a5c),
	mk("carta", "Carta", 0xf7f8fa, 0xebeef3, 0xd9e0ec, 0xc0c9d8, 0x1f2738, 0x5f6b84, 0x1c62c4, 0xe0a63c, 0xffffff, 0x33405e, 0xc9303e, 0x23804a, 0x9a7100, 0x7547c4, 0xc05a14),
	mk("brezza", "Brezza (Plasma)", 0x1b1e20, 0x232629, 0x31363b, 0x4d5257, 0xfcfcfc, 0xa1a9b1, 0x3daee9, 0x3daee9, 0xeff0f1, 0x232629, 0xda4453, 0x27ae60, 0xfdbc4b, 0x9b59b6, 0xf67400),
	mk("nord", "Nord", 0x2e3440, 0x353c4a, 0x434c5e, 0x4c566a, 0xeceff4, 0xa3aec2, 0x88c0d0, 0x81a1c1, 0xe5e9f0, 0x2e3440, 0xd0717b, 0xa3be8c, 0xebcb8b, 0xb48ead, 0xd08770),
	mk("gruvbox", "Gruvbox", 0x282828, 0x32302f, 0x45403d, 0x5a524c, 0xebdbb2, 0xa89984, 0x83a598, 0xd79921, 0xfbf1c7, 0x3c3836, 0xfb4934, 0xb8bb26, 0xfabd2f, 0xd3869b, 0xfe8019),
	mk("catppuccin", "Catppuccin Mocha", 0x1e1e2e, 0x252536, 0x363a4f, 0x45475a, 0xcdd6f4, 0x9399b2, 0x89b4fa, 0xf9c784, 0xf5e0dc, 0x313244, 0xf38ba8, 0xa6e3a1, 0xf9e2af, 0xcba6f7, 0xfab387),
	mk("dracula", "Dracula", 0x282a36, 0x2f3241, 0x44475a, 0x565b78, 0xf8f8f2, 0x9aa5ce, 0xbd93f9, 0x8be9fd, 0xf8f8f2, 0x343746, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xff79c6, 0xffb86c),
	mk("tokyo", "Tokyo Night", 0x1a1b26, 0x20222f, 0x2f3549, 0x3b4261, 0xc0caf5, 0x8089b3, 0x7aa2f7, 0xe0af68, 0xd5daf0, 0x24283b, 0xf7768e, 0x9ece6a, 0xe0af68, 0xbb9af7, 0xff9e64),
	mk("fosforo", "Fosforo", 0x07130c, 0x0b1c12, 0x14351f, 0x1f5231, 0x8dfcae, 0x4fae6c, 0xc6ffd6, 0x46d873, 0xb9f7cb, 0x0b2a16, 0xffb454, 0x7dffa1, 0xe5ff7a, 0x79e8d0, 0xb6e86a),
}

func themeBy(id string) *Theme {
	for _, t := range themes {
		if t.id == id {
			return t
		}
	}
	return themes[0]
}

type Kind int

const (
	KOther Kind = iota
	KDir
	KText
	KCode
	KConfig
	KImage
	KAudio
	KVideo
	KArchive
	KPDF
	KDoc
	KSheet
	KSlides
	KFont
	KExec
	KDisk
	KDB
	KSpecial
	KBroken
)

var kindNames = []string{"File", "Cartella", "Testo", "Codice", "Configurazione", "Immagine", "Audio", "Video", "Archivio", "PDF",
	"Documento", "Foglio di calcolo", "Presentazione", "Carattere", "Programma", "Immagine disco", "Database", "File speciale", "Collegamento interrotto"}

// glifi di due celle: cartella con linguetta, foglio con l'orecchia, montagna per le immagini…
var kindGlyph = []string{"▐▙", "▙▄", "▐▙", "{}", "≡ ", "◢◣", "♪ ", "▐▶", "▤ ", "▐▙", "▐▙", "▦ ", "▭ ", "Aa", "›_", "◍ ", "≣ ", "◇ ", "× "}

func (t *Theme) kind(k Kind) Color {
	switch k {
	case KDir:
		return t.fold
	case KCode:
		return t.accent
	case KConfig:
		return mix(t.accent, t.dim, .5)
	case KImage:
		return t.green
	case KAudio:
		return t.violet
	case KVideo:
		return mix(t.violet, t.red, .55)
	case KArchive:
		return t.orange
	case KPDF, KBroken:
		return t.red
	case KDoc:
		return mix(t.accent, t.violet, .4)
	case KSheet:
		return mix(t.green, t.accent, .3)
	case KSlides:
		return t.yellow
	case KFont:
		return mix(t.fg, t.violet, .4)
	case KExec:
		return mix(t.green, t.yellow, .5)
	case KDB, KDisk:
		return mix(t.accent, t.green, .5)
	}
	return t.dim
}

var tagNames = []string{"Rosso", "Arancione", "Giallo", "Verde", "Blu", "Viola", "Grigio"}

func (t *Theme) tag(n string) Color {
	for i, c := range []Color{t.red, t.orange, t.yellow, t.green, t.accent, t.violet, t.dim} {
		if tagNames[i] == n {
			return c
		}
	}
	return t.fg
}
