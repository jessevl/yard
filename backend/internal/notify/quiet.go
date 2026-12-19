// @file quiet.go
// @description Quiet time per notification channel: when a message may go out, and validation of the "HH:MM" window.
package notify

import (
	"errors"
	"fmt"
	"time"
)

func (q Quiet) validate() error {
	if !q.Enabled && q.Start == "" && q.End == "" {
		return nil
	}
	if _, err := parseClock(q.Start); err != nil {
		return err
	}
	if _, err := parseClock(q.End); err != nil {
		return err
	}
	if q.Enabled && q.Start == q.End {
		return errors.New("start and end must differ")
	}
	return nil
}

// parseClock parses "HH:MM" into minutes after midnight.
func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time like 22:00", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// holdUntil reports when a message at t may go out: t itself outside quiet time, or the end of the quiet time it
// falls in. failed says whether the message is about a failed alert opening, which Urgent lets through.
func (q Quiet) holdUntil(t time.Time, failed bool) time.Time {
	if !q.Enabled || (q.Urgent && failed) {
		return t
	}
	start, err1 := parseClock(q.Start)
	end, err2 := parseClock(q.End)
	if err1 != nil || err2 != nil || start == end {
		return t
	}
	m := t.Hour()*60 + t.Minute()
	inside := (start < end && m >= start && m < end) || (start > end && (m >= start || m < end))
	if !inside {
		return t
	}
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	until := day.Add(time.Duration(end) * time.Minute)
	if m >= end {
		until = day.AddDate(0, 0, 1).Add(time.Duration(end) * time.Minute)
	}
	return until
}
