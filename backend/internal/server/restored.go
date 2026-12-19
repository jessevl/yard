// @file restored.go
// @description The host step after a settings backup was restored: the restored database names people, disks and shares, so this brings the box in line once Yard is up. People get their Linux users back (accounts), known disks are matched by UUID, written to Yard's fstab block and mounted when present (disks), and the Samba config is generated from the restored shares (shares). The backup's own /etc files are only read, never copied over the box's.
// Used by: Setup in server.go (when Yard really serves).
package server

import (
	"context"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/accounts"
	"yard/internal/audit"
	"yard/internal/disks"
)

// restoredSource is what the step needs of backups.
type restoredSource interface {
	RestoredHostPending() bool
	RestoredHostFile(abs string) ([]byte, error)
	FinishRestoredHost() error
}

type restoredPeople interface {
	RestorePeople(ctx context.Context, actor string, shadow []byte) ([]accounts.RestoredPerson, error)
}

type restoredDisks interface {
	RestoreRecords(ctx context.Context, actor string) (disks.RestoredDisks, error)
}

type restoredShares interface {
	Reconcile(ctx context.Context, actor string) error
}

// restoredHost bundles the pieces of the step.
type restoredHost struct {
	App    core.App
	Source restoredSource
	People restoredPeople
	Disks  restoredDisks
	Shares restoredShares
}

// restoreActor is who the audit log names for the step.
const restoreActor = "system:restore"

// run applies the restored settings to the host once. It does nothing unless a restore was just swapped in. Each
// part is tried even when an earlier one failed, the outcome goes into the audit log, and the staged files (which hold
// password hashes) are removed at the end either way: a person whose account could not be made is flagged by the next
// scan ("the Linux account is gone"), and running the step again would not know better.
func (r restoredHost) run(ctx context.Context) error {
	if !r.Source.RestoredHostPending() {
		return nil
	}
	detail := map[string]any{}
	problems := 0
	note := func(part string, err error) {
		if err != nil {
			problems++
			detail[part+"Error"] = err.Error()
			r.App.Logger().Warn("settings restore: "+part, "error", err)
		}
	}
	shadow, err := r.Source.RestoredHostFile("/etc/shadow")
	if err != nil {
		shadow = nil // no hashes: every person needs a new password
		detail["shadow"] = "not in the backup"
	}
	people, err := r.People.RestorePeople(ctx, restoreActor, shadow)
	note("people", err)
	detail["people"] = people
	d, err := r.Disks.RestoreRecords(ctx, restoreActor)
	note("disks", err)
	detail["disks"] = d
	note("shares", r.Shares.Reconcile(ctx, restoreActor))
	detail["problems"] = problems
	if err := audit.Log(r.App, audit.Entry{Actor: restoreActor, Action: "settings.restore", Target: "host", Detail: detail}); err != nil {
		return fmt.Errorf("audit the restore: %w", err)
	}
	return r.Source.FinishRestoredHost()
}

// start runs the step shortly after Yard starts, so the services it uses have read the host once.
func (r restoredHost) start(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		if err := r.run(ctx); err != nil {
			r.App.Logger().Error("settings restore: host step", "error", err)
		}
	}()
}
