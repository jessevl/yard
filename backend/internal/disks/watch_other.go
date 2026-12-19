//go:build !linux

// @file watch_other.go
// @description Uevents exist only on Linux; elsewhere (development on Windows or macOS) the inventory poll is the only change detection.
package disks

import "context"

func (s *Service) watchUevents(context.Context) {}
