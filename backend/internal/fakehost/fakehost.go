// @file fakehost.go
// @description The example box (orchard) for `YARD_HOST=fake`: a fake command runner and a fake Docker Engine that tell one consistent story.
// Used by: cmd/yard (wiring when YARD_HOST=fake), handler tests that want a believable box, e2e and visual tests.
//
// Everything the box answers is derived from the clock it is given, so two boxes built with the same clock answer
// the same thing, and screens can be built and screenshotted without a Linux server.
package fakehost

import (
	"time"

	"yard/internal/hostexec"
)

// Box is the example box.
type Box struct {
	// Exec answers the host commands Yard runs (lsblk, smartctl, mkfs, mount… through Disks). Commands without an answer fail, as in tests.
	Exec *hostexec.Fake
	// Docker is the box's engine: nine apps, two unmanaged containers, images, volumes and networks.
	Docker *Docker
	// Local answers the bundled docker CLI (`docker compose …`) the way an engine would change this box.
	Local *hostexec.Fake
	// Disks is the box's block devices and what happens to them (formatting, mounting, self-tests).
	Disks *DiskBox
	// Accounts is the box's user database, set by UseAccounts.
	Accounts *Accounts
	// Graphics is the box's NVIDIA card and what apt does for it.
	Graphics *Graphics
	now      func() time.Time
	// The fake D-Bus is sysbus.NewFake; internal/host pairs it with this box.
}

// New builds the box on the given clock (time.Now for development, a fixed clock in tests). opts carries the audit hook
// and allowlist the production runner would get, so the fake audits exactly like the real host.
func New(now func() time.Time, opts hostexec.Options) *Box {
	if now == nil {
		now = time.Now
	}
	ex := hostexec.NewFake(opts)
	db := newDiskBox(now)
	db.install(ex)
	// Samba tools: the example box accepts any share config and any reload (internal/shares).
	ex.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		return hostexec.Answer{}, c.Name == "testparm" || c.Name == "smbcontrol"
	})
	installApt(ex)
	card := newGraphics(ex)
	ex.Chain(journalHandler(now))
	d := newDocker(now)
	return &Box{Exec: ex, Disks: db, Docker: d, Graphics: card, Local: newLocal(d, hostexec.Options{Audit: opts.Audit}), now: now}
}
