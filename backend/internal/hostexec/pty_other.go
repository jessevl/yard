//go:build !linux

// @file pty_other.go
// @description Non-Linux stub: the host shell needs a Linux host, so development machines build but cannot start one.
// Used by: nsenter_start.go.
package hostexec

import (
	"errors"
	"os"
	"syscall"
)

func openPTY() (master, slave *os.File, err error) {
	return nil, nil, errors.New("the host shell needs a Linux host")
}

func setSize(*os.File, Size) error { return errors.New("the host shell needs a Linux host") }

func sessionAttr() *syscall.SysProcAttr { return nil }
