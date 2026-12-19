// @file backups.go
// @description The alerts for backups: "backup_failed" (the latest run of a job to a destination failed) and "backup_missed" (a scheduled run never started). Both are on by default and resolve by themselves when a run succeeds.
// Used by: internal/server (wires the backups service as the BackupSource); alerts.go (Evaluate).
//
// The missed rule's duration is a grace period after the scheduled moment, so a run that is only a little late (a disk
// that spins up, a busy night) does not alert. A failed read of the source evaluates nothing, so it never resolves an alert by mistake.
package alerts

import (
	"context"
	"time"
)

// BackupIssue is one failed or missed backup. Key is stable per job, destination and kind; Slot is the scheduled
// moment of a missed run.
type BackupIssue struct {
	Key, Title, Detail string
	Missed             bool
	Slot               time.Time
}

// BackupSource lists the open backup problems. internal/backups implements it through the server wiring.
type BackupSource interface {
	BackupIssues(ctx context.Context) ([]BackupIssue, error)
}

// backupCandidates turns issues into candidates for the rules that are on; a missed run counts once the rule's
// grace period after its scheduled moment has passed.
func backupCandidates(failed, missed Rule, issues []BackupIssue, now time.Time) []candidate {
	var out []candidate
	for _, is := range issues {
		c := candidate{key: is.Key, title: is.Title, detail: is.Detail, link: "/backups"}
		if is.Missed {
			if !missed.Enabled || now.Sub(is.Slot) < missed.forDuration() {
				continue
			}
			c.rule, c.level = RuleBackupMissed, LevelWatch
		} else {
			if !failed.Enabled {
				continue
			}
			c.rule, c.level = RuleBackupFailed, LevelFailed
		}
		out = append(out, c)
	}
	return out
}
