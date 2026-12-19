// @file people.go
// @description Wires people (internal/accounts) into the server: the Linux and Samba account of the first admin at setup, the people endpoints, the nightly outside-change check, and the example people on the fake host.
// Used by: server.go.
package server

import (
	"context"
	"errors"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/accounts"
	"yard/internal/auth"
	"yard/internal/host"
)

// examplePassword is the password of the example box's seeded people. It only exists on the fake host.
const examplePassword = "example-pass-1"

func newPeople(app core.App, h *host.Host, signin *auth.Service) *accounts.Service {
	return accounts.New(app, accounts.Options{
		Exec: h.Exec, FS: h.FS, Confirm: h.Confirm, SignIn: signin, Now: time.Now,
		HostName: func() string { return hostName(h)() + ".local" },
	})
}

// seedFakePeople gives the example box the people of the example box: the Linux users exist already
// (fakehost.Accounts.Seed), this adds their Yard records. Idempotent.
func seedFakePeople(ctx context.Context, svc *accounts.Service) error {
	for _, p := range []accounts.NewPerson{
		{LinuxName: "sam", Name: "Sam", Email: "sam@example.com", Role: auth.RoleMember},
		{LinuxName: "nina", Name: "Nina", Email: "nina@example.com", Role: auth.RoleMember},
		{LinuxName: "printer", Name: "Printer", Email: "printer@example.com", Role: auth.RoleMember, Note: "Device, drops scans into Scans"},
	} {
		p.Password, p.Adopt = examplePassword, true
		if _, err := svc.Create(ctx, "system", "", p); err != nil {
			var pr *accounts.Problem
			if errors.As(err, &pr) && pr.Status == 409 {
				continue // already a person
			}
			return err
		}
	}
	return nil
}

// checkNightly compares every person with the host once a day.
func checkNightly(ctx context.Context, svc *accounts.Service, warn func(error)) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, _, err := svc.Scan(ctx, "system"); err != nil {
				warn(err)
			}
		}
	}
}
