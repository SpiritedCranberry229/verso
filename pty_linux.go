package main

import (
	"fmt"
	"os"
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
