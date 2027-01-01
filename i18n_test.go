package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every text shown must have its Italian version, with the same placeholders.
func TestCatalogue(t *testing.T) {
	want := map[string]bool{}
	files, _ := filepath.Glob("*.go")
	fs := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		p, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(p, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := c.Fun.(*ast.Ident); ok && (id.Name == "T" || id.Name == "tr" || id.Name == "head") {
				for _, x := range c.Args {
					ast.Inspect(x, func(n ast.Node) bool {
						if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
							s, _ := strconv.Unquote(l.Value)
							want[s] = true
						}
						return true
					})
				}
			}
			return true
		})
	}
	for _, l := range [][]string{kindNames, tagNames, visTitles, months} {
		for _, s := range l {
			want[s] = true
		}
	}
	for _, s := range symbols {
		want[s.name] = true
	}
	for _, c := range setCats {
		want[c.name] = true
	}
	for _, f := range families {
		want[f.name], want[f.builtin] = true, true
	}
	for _, p := range eqPresets {
		want[p.name] = true
	}
	for _, x := range allThemes() {
		want[x.name] = true
	}
	same := regexp.MustCompile(`^(|Nord|Gruvbox|Catppuccin Mocha|Dracula|Tokyo Night|Dockapp|Breeze \(Plasma\)|Mar|Apr|Nov|PDF|Audio|Video|Database|[a-z]?|vim|mpv|Audacious|\W*|inside|desktop|.*\.\w+|name|size|date|type)$`)
	for _, c := range commands {
		want[c.desc] = true
		if strings.ContainsAny(c.arg, "abcdefghijklmnopqrstuvwxyz") {
			want[c.arg] = true
		}
	}
	verbs := regexp.MustCompile(`%[-+.0-9]*[a-z%]`)
	for s := range want {
		it, ok := italian[s]
		if !ok && !same.MatchString(s) {
			t.Errorf("missing: %q", s)
		}
		if ok && strings.Join(verbs.FindAllString(s, -1), " ") != strings.Join(verbs.FindAllString(it, -1), " ") {
			t.Errorf("placeholders differ: %q %q", s, it)
		}
	}
	for s := range italian {
		if !want[s] {
			t.Logf("unused: %q", s)
		}
	}
}
