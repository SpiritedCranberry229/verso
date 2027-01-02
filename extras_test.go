package main

import (
	"os"
	"path/filepath"
	"strings"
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
	if s := themeBy(themeSystem); s.id != themeSystem || s.bg != themeBy("cathode-neon").bg || s.accent != themeBy("cathode-neon").accent {
		t.Errorf("got %v", s.id)
	}
	if !setThemeFile("cathode-radar") || loadConfig().Theme != "cathode-radar" || setThemeFile("nope") || !setThemeFile("system") || loadConfig().Theme != "system" {
		t.Error("--set-theme")
	}
	os.WriteFile(filepath.Join(d, "regia", "tema.conf"), []byte("colori=#3d2c6b boh\n"), 0o644)
	if systemTheme() != nil {
		t.Error("a broken file must be ignored")
	}
}

func TestRegia3(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("LC_ALL", "it_IT.UTF-8")
	defer setLang("en")
	os.MkdirAll(filepath.Join(d, "regia"), 0o755)
	os.WriteFile(filepath.Join(d, "regia", "tema.conf"), []byte("colori=#3d2c6b #a08ade #170e2f #0b0518 #ff58d0 #39e9ff\n"), 0o644)
	os.WriteFile(filepath.Join(d, "regia", "theme.conf"), []byte("id=sunset\nname=Sunset boulevard\ncolours=#6b3a63 #e4a7b5 #2a1433 #180a22 #ffa05c #ff5d8f\n"), 0o644)
	if s := themeBy(themeSystem); s.bg != themeBy("cathode-sunset").bg || s.bg == themes[0].bg {
		t.Error("theme.conf must win over the old file")
	}
	if setLang(""); lang != "it" {
		t.Error("without a choice, the session's language")
	}
	os.WriteFile(filepath.Join(d, "regia", "language"), []byte("en\n"), 0o644)
	if setLang(""); lang != "en" {
		t.Error("Regia's language must win")
	}
	if setLang("it"); lang != "it" {
		t.Error("verso's own choice must win over Regia's")
	}
	for old, now := range oldIDs {
		if strings.HasPrefix(old, "catode-") && themeBy(newID(old)).id != now {
			t.Errorf("%s is lost", old)
		}
	}
}
