package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// openPty opens a pseudo-terminal pair straight from the kernel.
func openPty(w, h int) (master, slave *os.File, err error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	var n, zero uint32
	if err = ioctl(uintptr(fd), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&zero))); err == nil {
		err = ioctl(uintptr(fd), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n)))
	}
	if err == nil {
		slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		syscall.Close(fd)
		return nil, nil, err
	}
	setPtySize(uintptr(fd), w, h)
	return os.NewFile(uintptr(fd), "/dev/ptmx"), slave, nil // non-blocking: reads end when it is closed
}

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
