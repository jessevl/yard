//go:build linux

// @file pty_linux.go
// @description Pseudo-terminal allocation with the standard library only (no cgo, no dependency): open /dev/ptmx, unlock the slave, resize with TIOCSWINSZ.
// Used by: nsenter_start.go.
package hostexec

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	tiocsptlck = 0x40045431 // TIOCSPTLCK: not in package syscall
	tiocgptn   = 0x80045430 // TIOCGPTN
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// hostDevPts is the host's devpts as Yard's container sees it (the host is mounted at /host, with rslave).
const hostDevPts = "/host/dev/pts"

// ptyLocations says where to allocate a pseudo-terminal: the host's devpts when it is visible, else the container's own.
// A shell that nsenter starts in the host's mount namespace sees only the host's /dev/pts; login(1) calls ttyname() on
// its terminal and stops with "bad tty" when the slave is one of the container's private devpts instance.
func ptyLocations(hostPts string) (ptmx, dir string) {
	if fi, err := os.Stat(hostPts + "/ptmx"); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return hostPts + "/ptmx", hostPts
	}
	return "/dev/ptmx", "/dev/pts"
}

// openPTY returns the master side and an open slave side of a new pseudo-terminal.
func openPTY() (master, slave *os.File, err error) {
	ptmx, dir := ptyLocations(hostDevPts)
	master, err = os.OpenFile(ptmx, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", ptmx, err)
	}
	var unlock int32
	if err = ioctl(master.Fd(), tiocsptlck, unsafe.Pointer(&unlock)); err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("unlock pty: %w", err)
	}
	var n uint32
	if err = ioctl(master.Fd(), tiocgptn, unsafe.Pointer(&n)); err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("pty number: %w", err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("%s/%d", dir, n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("open pty slave: %w", err)
	}
	return master, slave, nil
}

type winsize struct{ Rows, Cols, X, Y uint16 }

func setSize(master *os.File, s Size) error {
	ws := winsize{Rows: s.Rows, Cols: s.Cols}
	return ioctl(master.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

func sessionAttr() *syscall.SysProcAttr {
	// A new session, but no controlling terminal yet: nsenter forks the program into the host's PID namespace, and login(1)
	// makes itself a session leader and takes the terminal as its own (TIOCSCTTY). When nsenter already held the terminal
	// login ended up in a background process group and was stopped (SIGTTOU) on its first write to it.
	return &syscall.SysProcAttr{Setsid: true}
}
