package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// App ArtCraft (getartcraft.com): se quella adatta è installata, ha la precedenza
// sul programma predefinito. Tutte si registrano come ai.storyteller.<nome>, che
// arrivino da pacchetto, AppImage, Flatpak o dal loro launcher.
var craftExts = []struct{ app, name, exts string }{
	{"pdfcraft", "PdfCraft", "pdf"},
	{"wordcraft", "WordCraft", "docx docm dotx dotm doc dot odt rtf"},
	{"gridcraft", "GridCraft", "xlsx xlsm xlsb ods csv tsv"},
	{"deckcraft", "DeckCraft", "deckcraft pptx potx ppsx ppt"},
	{"lightcraft", "LightCraft", "heic heif dng arw cr2 cr3 nef raf orf rw2 pef"},
	{"photocraft", "PhotoCraft", "pcraft psd psb png jpg jpeg jpe tif tiff webp gif bmp tga ico pnm pbm pgm ppm exr hdr avif qoi pdn ora kra"},
	{"vectorcraft", "VectorCraft", "vectorcraft drawcraft vctemplate svg svgz ai ait eps emf wmf afdesign afpub fh fh7 fh8 fh9 fh10 fh11 plt hgl hpg hpgl"},
	{"figcraft", "FigCraft", "figcraft fig sketch jam"},
	{"designcraft", "DesignCraft", "designcraft idml"},
	{"cadcraft", "CADCraft", "dxf dwg dws dwt"},
	{"filmcraft", "FilmCraft", "fcproj mp4 m4v mov mkv webm avi mxf mpg mpeg ts m2ts 3gp"},
	{"soundcraft", "SoundCraft", "scraft wav aif aiff flac mp3 mid midi"},
	{"fontcraft", "FontCraft", "ttf otf ttc otc woff woff2"},
	{"anicraft", "AniCraft", "anicraft fla xfl lottie"},
	{"loopcraft", "LoopCraft", "loopproj"},
	{"materialcraft", "MaterialCraft", "mcraft"},
	{"stencilcraft", "StencilCraft", "stencilcraft"},
	{"texturecraft", "TextureCraft", "tcraft glb gltf fbx dae usd usdc usda usdz abc obj ply stl"},
}

type craftApp struct {
	name string
	argv []string
}

// craftFor dà il comando dell'app ArtCraft per questo file, o nil.
func (a *App) craftFor(e *Entry) *craftApp {
	x := e.ext()
	if a.cfg.NoCraft || x == "" || e.isDir {
		return nil
	}
	for _, c := range craftExts {
		if contains(strings.Fields(c.exts), x) {
			if argv := craftArgv(c.app, e.path); argv != nil {
				return &craftApp{c.name, argv}
			}
		}
	}
	return nil
}

func dataDirs() []string {
	d := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(d) {
		d = filepath.Join(home, ".local/share")
	}
	dirs := []string{d, filepath.Join(home, ".local/share/flatpak/exports/share")}
	for _, d := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	return append(dirs, "/usr/local/share", "/usr/share", "/var/lib/flatpak/exports/share")
}

func craftArgv(app, file string) []string {
	for _, d := range dataDirs() {
		b, err := os.ReadFile(filepath.Join(d, "applications", "ai.storyteller."+app+".desktop"))
		if err != nil {
			continue
		}
		main := false
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "[") {
				main = strings.TrimSpace(l) == "[Desktop Entry]"
			}
			if v, ok := strings.CutPrefix(l, "Exec="); ok && main {
				argv := desktopArgv(strings.TrimSpace(v), file)
				if len(argv) > 0 {
					if _, err := exec.LookPath(argv[0]); err == nil { // una voce di menu può restare dopo la disinstallazione
						for i := 1; i < len(argv); i++ {
							if argv[i] == file && argv[i-1] == "@@u" { // Flatpak qui vuole un indirizzo, non un percorso
								argv[i] = strings.TrimSpace(fileURIs([]string{file}))
							}
						}
						return argv
					}
				}
			}
		}
	}
	for _, p := range []string{app, filepath.Join(home, ".local/bin", app)} {
		if q, err := exec.LookPath(p); err == nil {
			return []string{q, file}
		}
	}
	return nil
}

// terminalFor costruisce il comando che esegue argv in una finestra di terminale, aspettandone la fine.
func terminalFor(argv []string) []string {
	list := [][]string{{"xdg-terminal-exec"}, {"konsole", "-e"}, {"ptyxis", "--standalone", "--"}, {"kgx", "-e"}, {"gnome-terminal", "--wait", "--"},
		{"xfce4-terminal", "--disable-server", "-x"}, {"mate-terminal", "--disable-factory", "-x"}, {"kitty"}, {"ghostty", "-e"}, {"alacritty", "-e"}, {"foot"},
		{"wezterm", "start", "--always-new-process", "--"}, {"tilix", "-e"}, {"lxterminal", "-e"}, {"terminator", "-x"}, {"urxvt", "-e"}, {"st", "-e"}, {"x-terminal-emulator", "-e"}, {"xterm", "-e"}}
	if t := strings.Fields(os.Getenv("TERMINAL")); len(t) > 0 {
		mine := append(t, "-e")
		for _, l := range list {
			if len(t) == 1 && filepath.Base(t[0]) == l[0] {
				mine = append([]string{t[0]}, l[1:]...)
			}
		}
		list = append([][]string{mine}, list...)
	}
	for _, l := range list {
		if p, err := exec.LookPath(l[0]); err == nil {
			return append(append([]string{p}, l[1:]...), argv...)
		}
	}
	return nil
}
