package main

import (
	"os"
	"strings"
)

// The interface is written in English; other languages are catalogues from the
// English text to the translated one. A missing entry simply stays in English.
var lang string // "en" or "it", what is really in use

func T(s string) string {
	if lang == "it" {
		if x, ok := italian[s]; ok {
			return keyText(x)
		}
	}
	return keyText(s)
}

// systemLang reads the language of the desktop session.
func systemLang() string {
	if l := regiaLang(); l != "" {
		return l
	}
	if l := desktopLang(); l != "" {
		return l
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if l := os.Getenv("LANGUAGE"); l != "" && v != "C" && v != "POSIX" {
				v = l
			}
			if strings.HasPrefix(v, "it") {
				return "it"
			}
			return "en"
		}
	}
	return "en"
}

func setLang(s string) {
	if s != "en" && s != "it" {
		s = systemLang()
	}
	lang = s
}

// Up to 1.1 verso spoke only Italian, identifiers in the configuration included.
var oldIDs = map[string]string{
	"nome": "name", "dimensione": "size", "data": "date", "tipo": "type",
	"inchiostro": "ink", "carta": "paper", "brezza": "breeze", "fosforo": "phosphor",
	// The extras of 2.2, when Regia's themes had Italian names.
	"catode-pc-grigio":  "cathode-grey-pc",
	"catode-pc-beige":   "cathode-beige-pc",
	"catode-ingiallito": "cathode-yellowed",
	"catode-terminale":  "cathode-terminal",
	"catode-ufficio":    "cathode-office",
	"catode-stazione":   "cathode-workstation",
	"catode-dockapp":    "cathode-dockapp",
	"catode-tascabile":  "cathode-handheld",
	"catode-laguna":     "cathode-lagoon",
	"catode-mandarino":  "cathode-tangerine",
	"catode-viola":      "cathode-grape",
	"catode-ciliegia":   "cathode-cherry",
	"catode-menta":      "cathode-mint",
	"catode-wired":      "cathode-wired",
	"catode-fantasma":   "cathode-ghostly",
	"catode-ambra":      "cathode-amber",
	"catode-notte":      "cathode-midnight",
	"catode-cemento":    "cathode-concrete",
	"catode-ruggine":    "cathode-rust",
	"catode-ossido":     "cathode-verdigris",
	"catode-plasma":     "cathode-plasma",
	"catode-vfd":        "cathode-vfd",
	"catode-sodio":      "cathode-sodium",
	"catode-nastro":     "cathode-lofi-tape",
	"catode-radar":      "cathode-radar",
	"catode-carta":      "cathode-paper",
	"catode-neon":       "cathode-neon",
	"catode-mainframe":  "cathode-mainframe",
	"catode-reattore":   "cathode-reactor",
}

func newID(s string) string {
	if n, ok := oldIDs[s]; ok {
		return n
	}
	return s
}

func newLoc(s string) string {
	for _, p := range [][2]string{{"cestino:", "trash:"}, {"recenti:", "recent:"}, {"cerca:", "search:"}, {"doppi:", "dupes:"}} {
		if r, ok := strings.CutPrefix(s, p[0]); ok {
			return p[1] + r
		}
	}
	return s
}

// Tags are stored on files under the name of the language in use, and
// recognised in both, so changing language never loses one.
func tagID(s string) string {
	for _, t := range tagNames {
		if strings.EqualFold(s, t) || strings.EqualFold(s, italian[t]) {
			return t
		}
	}
	return s
}
