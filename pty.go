package main

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

func setPtySize(fd uintptr, w, h int) {
	v := [4]uint16{uint16(h), uint16(w)}
	ioctl(fd, syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&v)))
}

// startPty runs a command with a terminal of its own.
func startPty(argv []string, dir string, env []string, w, h int) (*os.File, *exec.Cmd, error) {
	m, s, err := openPty(w, h)
	if err != nil {
		return nil, nil, err
	}
	defer s.Close()
	c := exec.Command(argv[0], argv[1:]...)
	c.Dir, c.Env = dir, env
	c.Stdin, c.Stdout, c.Stderr = s, s, s
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, c, nil
}
