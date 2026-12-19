// @file issues.go
// @description What is wrong with the backups right now, for the alert rules "backup_failed" and "backup_missed": a destination whose latest run failed, and a scheduled run that never started.
// Used by: internal/server (adapts it to alerts.BackupSource).
//
// A failed run stays an issue until a later run of the same job and destination succeeds, so a copy that fails every
// night is one open alert, not one per night, and a destination that fails for every job is one alert, not one per job. A missed run is a scheduled moment that passed with no run at all
// since (Yard was off, the disk was not connected, a run took the whole night); the alerts engine applies the rule's
// grace period to Slot.
package backups

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Issue is one backup problem. Key is stable per job and destination and kind.
type Issue struct {
	Key    string
	Missed bool
	Title  string
	Detail string
	// Slot is the scheduled moment that was missed; zero for a failed run.
	Slot time.Time
}

// advice is the one thing to do about a failing destination of this kind.
func advice(kind string) string {
	switch kind {
	case KindUSB:
		return "Check that the disk is connected and has room, then run the backup again."
	case KindS3, KindSFTP:
		return "Check the address and the keys of the destination, then run the backup again."
	case KindAzure:
		return "Check the account name and the key or SAS token of the destination (a SAS token runs out), then run the backup again."
	}
	return "Open the backup, fix what the message says, then run it again."
}

// Issues lists the failed and missed backups of every enabled job. A destination that fails for several jobs is one
// issue (the cause is the destination), a missed run is one per job and destination.
func (s *Service) Issues(ctx context.Context) ([]Issue, error) {
	recs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		return nil, err
	}
	var out []Issue
	failing := map[string]*Issue{} // by destination id
	var failOrder []string
	jobsOf := map[string][]string{}
	for _, rec := range recs {
		v := s.jobView(rec)
		if !v.Enabled {
			continue
		}
		slot := v.Schedule.slotBefore(s.o.Now())
		for _, id := range v.Destinations {
			d, err := s.o.App.FindRecordById(ColDestinations, id)
			if err != nil {
				continue
			}
			where := d.GetString("name")
			last, _ := s.lastRuns(rec.Id, id)
			if last != nil && last.GetString("status") == "failed" {
				jobsOf[id] = append(jobsOf[id], v.Name)
				if failing[id] == nil {
					msg := last.GetString("error")
					if msg == "" {
						msg = "The last run did not finish. " + advice(d.GetString("kind"))
					}
					failing[id] = &Issue{Key: "backup-failed:" + id, Title: "Backups to " + where + " failed", Detail: msg}
					failOrder = append(failOrder, id)
				}
			}
			if slot.IsZero() || s.Busy(rec.Id) {
				continue
			}
			since := rec.GetDateTime("created").Time()
			if last != nil {
				if t := last.GetDateTime("startedAt").Time(); t.After(since) {
					since = t
				}
			}
			if slot.After(since) {
				out = append(out, Issue{Key: "backup-missed:" + rec.Id + ":" + id, Missed: true, Slot: slot,
					Title:  fmt.Sprintf("The backup %q to %s did not run", v.Name, where),
					Detail: "It was due on " + slot.Format("2 Jan at 15:04") + ". " + missedAdvice(d.GetString("kind"))})
			}
		}
	}
	for _, id := range failOrder {
		is := failing[id]
		is.Detail = strings.Join(jobsOf[id], ", ") + ": " + is.Detail
		out = append([]Issue{*is}, out...)
	}
	return out, nil
}

func missedAdvice(kind string) string {
	if kind == KindUSB {
		return "Connect the backup disk, and it runs by itself."
	}
	return "Yard may have been off; use Back up now to run it."
}
