// @file yearly.go
// @description The box's year (GET /api/yard/year): how many days it was up, how often it restarted, what was updated, how many backups ran and how many apps it holds, counted from records Yard already keeps. Read-only; nothing here touches the host.
// Used by: api.go.
//
// Every source is a record that already exists, so the count is exact for the years Yard has watched and never
// invented: audit entries (restarts), app_versions (app updates), jobs (host updates), backup_runs and apps. The days
// up come from the hourly metrics table, which is kept for a year, so an older year reads only what is left of it.
package yearly

import (
	"context"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// FirstYear is the earliest year the endpoint answers for.
const FirstYear = 2020

// Source names, kept here so the counts and their tests agree.
const (
	// PowerAction is the audit action internal/power writes when the host restarts or shuts down; restarts have the target "restart".
	PowerAction = "host.power"
	// HostInstallKind is the job kind of installing host updates (internal/hostupdates KindInstall).
	HostInstallKind = "host.updates.install"
	// The host scope and its CPU series: any point of it proves the box was up.
	hostScope  = "host"
	hostSeries = "cpu"
)

// DaysSource counts the local dates with a host reading; *metrics.Store is one.
type DaysSource interface {
	Days(ctx context.Context, scope, series string, from, to time.Time, loc *time.Location) (int, error)
}

// BoxYear is the response.
type BoxYear struct {
	Year     int `json:"year"`
	DaysUp   int `json:"daysUp"`
	Restarts int `json:"restarts"`
	Updates  struct {
		Apps int `json:"apps"`
		Host int `json:"host"`
	} `json:"updates"`
	Backups struct {
		OK     int `json:"ok"`
		Failed int `json:"failed"`
	} `json:"backups"`
	Apps struct {
		Total int `json:"total"`
		Added int `json:"added"`
	} `json:"apps"`
}

// Bounds are the first instant of the year and of the next one, in loc.
func Bounds(year int, loc *time.Location) (from, to time.Time) {
	return time.Date(year, 1, 1, 0, 0, 0, 0, loc), time.Date(year+1, 1, 1, 0, 0, 0, 0, loc)
}

// inYear is the SQL test "field is in [from, to)". Dates are stored as text in one fixed UTC format, so text order is time order.
func inYear(field string, from, to time.Time) dbx.Expression {
	return dbx.NewExp(fmt.Sprintf("[[%s]] >= {:from} AND [[%s]] < {:to}", field, field), dbx.Params{
		"from": dateText(from), "to": dateText(to),
	})
}

func count(app core.App, collection string, where ...dbx.Expression) (int, error) {
	var n int
	q := app.DB().Select("COUNT(*)").From(collection)
	for _, w := range where {
		q = q.AndWhere(w)
	}
	if err := q.Row(&n); err != nil {
		return 0, fmt.Errorf("count %s: %w", collection, err)
	}
	return n, nil
}

// Compute counts one year. days may be nil (no metrics store), which leaves daysUp at 0.
func Compute(ctx context.Context, app core.App, days DaysSource, year int, loc *time.Location) (BoxYear, error) {
	from, to := Bounds(year, loc)
	out := BoxYear{Year: year}
	var err error
	if days != nil {
		if out.DaysUp, err = days.Days(ctx, hostScope, hostSeries, from, to, loc); err != nil {
			return out, fmt.Errorf("days up: %w", err)
		}
	}
	if out.Restarts, err = count(app, "audit", dbx.HashExp{"action": PowerAction, "target": "restart"}, inYear("created", from, to)); err != nil {
		return out, err
	}
	if out.Updates.Apps, err = count(app, "app_versions", dbx.HashExp{"kind": "update", "result": "updated"}, inYear("created", from, to)); err != nil {
		return out, err
	}
	if out.Updates.Host, err = count(app, "jobs", dbx.HashExp{"kind": HostInstallKind, "status": "succeeded"}, inYear("created", from, to)); err != nil {
		return out, err
	}
	if out.Backups.OK, err = count(app, "backup_runs", dbx.In("status", "succeeded", "warning"), inYear("finishedAt", from, to)); err != nil {
		return out, err
	}
	if out.Backups.Failed, err = count(app, "backup_runs", dbx.HashExp{"status": "failed"}, inYear("finishedAt", from, to)); err != nil {
		return out, err
	}
	if out.Apps.Total, err = count(app, "apps"); err != nil {
		return out, err
	}
	if out.Apps.Added, err = count(app, "apps", inYear("created", from, to)); err != nil {
		return out, err
	}
	return out, nil
}

func dateText(t time.Time) string {
	d, _ := types.ParseDateTime(t.UTC())
	return d.String()
}
