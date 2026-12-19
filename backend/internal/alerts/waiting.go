// @file waiting.go
// @description The alert for an app that waits for a disk: one Watch alert per waiting app, resolved when the app is not waiting any more.
// Used by: internal/server (wires apps.Service as the WaitingSource); alerts.go (Evaluate).
//
// It is a rule with a switch and no numbers (migration 028 seeds its row): there is nothing to tune about a disk that
// is not there. Switched off, nothing opens and an open alert resolves. It opens at once, without a for-duration. A failed read
// of the source evaluates nothing, so it never resolves an alert by mistake.
package alerts

import (
	"context"
	"strings"
)

// RuleWaiting is the rule value of alerts for apps that wait for a disk.
const RuleWaiting = "app_waiting"

// WaitingApp is an app whose containers cannot run until the named disks are mounted.
type WaitingApp struct {
	Slug, Name string
	Disks      []string
}

// WaitingSource lists the waiting apps. internal/apps implements it through the server wiring. An error skips the rule.
type WaitingSource interface {
	WaitingApps(ctx context.Context) ([]WaitingApp, error)
}

// waitingCandidates turns waiting apps into candidates.
func waitingCandidates(apps []WaitingApp) []candidate {
	var out []candidate
	for _, a := range apps {
		disks := joinNames(a.Disks)
		out = append(out, candidate{
			rule: RuleWaiting, key: "waiting:" + a.Slug, level: LevelWatch, link: "/apps/" + a.Slug,
			title:  a.Name + " is waiting for disk " + disks,
			detail: "It could not start because that disk is not ready, and it will start again by itself when the disk is back.",
		})
	}
	return out
}

// joinNames is "a", "a and b" or "a, b and c".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Rule values of the two backup rules (backups.go).
const (
	RuleBackupFailed = "backup_failed"
	RuleBackupMissed = "backup_missed"
)
