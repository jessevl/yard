//go:build linux

// @file watch_linux.go
// @description Listens for kernel uevents on a netlink socket and pokes the service when a block device comes, goes or changes. Yard shares the host's network namespace, so it sees the host's uevents. The 30 s inventory poll is the fallback when the socket cannot be opened.
// Used by: Service.Run.
package disks

import (
	"context"
	"syscall"
)

const (
	netlinkKObjectUevent = 15
	// Group 1 carries the kernel's own events (udev's rebroadcast is group 2 and needs udev in the container).
	ueventGroupKernel = 1
)

func (s *Service) watchUevents(ctx context.Context) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, netlinkKObjectUevent)
	if err != nil {
		s.app.Logger().Warn("Disk events unavailable; polling every 30 s instead", "error", err)
		return
	}
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: ueventGroupKernel}); err != nil {
		_ = syscall.Close(fd)
		s.app.Logger().Warn("Disk events unavailable; polling every 30 s instead", "error", err)
		return
	}
	go func() {
		<-ctx.Done()
		_ = syscall.Close(fd) // unblocks Recvfrom
	}()
	buf := make([]byte, 16*1024)
	for {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		if blockEvent(buf[:n]) {
			s.Poke()
		}
	}
}
