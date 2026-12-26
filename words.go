package main

import (
	"fmt"
	"strings"
)

// Words typed by the user exist in both languages as "english|italiano":
// both are always understood, the current one is shown.
func cmdWord(s string) string {
	en, it, ok := strings.Cut(s, "|")
	if ok && lang == "it" {
		return it
	}
	return en
}
func isWord(s, typed string) bool {
	en, it, _ := strings.Cut(s, "|")
	return typed != "" && (strings.EqualFold(typed, en) || strings.EqualFold(typed, it))
}
func (c *Command) nm() string { return cmdWord(c.name) }

var animNames = []string{"off|spente", "fast|veloci", "normal|normali", "slow|lente"}

// fmt3 fills a translated pattern that may use one or two values.
func fmt3(f, x, y string) string {
	if strings.Count(f, "%s") == 1 {
		return fmt.Sprintf(f, x)
	}
	return fmt.Sprintf(f, x, y)
}

func (a *App) setLanguage(s string) {
	if s != "en" && s != "it" && s != "" {
		a.warn(T("Choose: en, it"))
		return
	}
	a.cfg.Lang = s
	setLang(s)
	a.pv = map[string]*Preview{}
	a.refreshSide()
	a.save()
}

func (a *App) bookLabel(path string) string {
	if contains(a.cfg.Bookmarks, path) {
		return T("Remove from bookmarks")
	}
	return T("Add to bookmarks")
}

// accented is this theme with another accent colour.
func (t *Theme) accented(c string) *Theme {
	x := parseHex(c)
	if x == 0 {
		return t
	}
	n := *t
	n.accent = x
	n.id = t.id + c
	return &n
}

// applyTheme rebuilds the colours after a change in the settings.
func (a *App) applyTheme() {
	a.th = themeBy(a.cfg.Theme).accented(a.cfg.Accent)
	a.pix = map[string]*Pic{}
}
