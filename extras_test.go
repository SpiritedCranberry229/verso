package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtrasReadWell(t *testing.T) {
	seen := map[string]bool{}
	for _, x := range allThemes() {
		if seen[x.id] {
			t.Errorf("%s twice", x.id)
		}
		seen[x.id] = true
	}
	for _, x := range extras {
		for n, k := range map[string]struct {
			c, on Color
			least float64
		}{"fg": {x.fg, x.hover, 4.5}, "dim": {x.dim, x.bg, 4.5}, "accent": {x.accent, x.panel, 3.9}, "folder": {x.fold, x.panel, 2.9}, "ink": {x.ink, x.paper, 6},
			"red": {x.red, x.bg, 4.4}, "green": {x.green, x.bg, 4.4}, "yellow": {x.yellow, x.bg, 4.4}, "violet": {x.violet, x.bg, 4.4}, "orange": {x.orange, x.bg, 4.4}} {
			if c := contrastOf(k.c, k.on); c < k.least {
				t.Errorf("%s: %s has contrast %.1f, wanted %.1f", x.id, n, c, k.least)
			}
		}
	}
}

func TestSystemTheme(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	if systemTheme() != nil || themeBy(themeSystem).id != "ink" {
		t.Error("a desktop without Regia must fall back to ink")
	}
	os.MkdirAll(filepath.Join(d, "regia"), 0o755)
	os.WriteFile(filepath.Join(d, "regia", "tema.conf"), []byte("id=neon\nnome=Vicolo al neon\ncolori=#3d2c6b #a08ade #170e2f #0b0518 #ff58d0 #39e9ff\n"), 0o644)
	if s := themeBy(themeSystem); s.id != themeSystem || s.bg != themeBy("catode-neon").bg || s.accent != themeBy("catode-neon").accent {
		t.Errorf("got %v", s.id)
	}
	if !setThemeFile("catode-radar") || loadConfig().Theme != "catode-radar" || setThemeFile("nope") || !setThemeFile("system") || loadConfig().Theme != "system" {
		t.Error("--set-theme")
	}
	os.WriteFile(filepath.Join(d, "regia", "tema.conf"), []byte("colori=#3d2c6b boh\n"), 0o644)
	if systemTheme() != nil {
		t.Error("a broken file must be ignored")
	}
}
