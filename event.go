package main

type Event struct {
	kind   string // key, mouse, paste, resize, quit
	key    string // "a", "ctrl+c", "alt+left"...
	text   string
	x, y   int
	px, py int    // the same point in pixels
	btn    string // left, middle, right, up, down, back, fwd, none
	act    string // press, release, drag, move
	ctrl   bool
	cmd    bool // came with the Command key of a Mac
	shift  bool
	alt    bool
	files  []string // files dragged from another application
	from   uint32
}
