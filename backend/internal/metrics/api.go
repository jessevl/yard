// @file api.go
// @description The metrics endpoints: the host summary for the Overview header, current and historical host and container metrics, and storage usage with its time-until-full estimate. Contract: docs/api/metrics.md.
package metrics

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
)

// Routes registers the metrics endpoints.
func (c *Collector) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/host/summary", c.summary)
	rt.GET("/api/yard/metrics/host/current", c.hostCurrent)
	rt.GET("/api/yard/metrics/host", c.hostHistory)
	rt.GET("/api/yard/metrics/containers/{id}", c.containerHistory)
	rt.GET("/api/yard/metrics/projects/{project}", c.projectHistory)
	rt.GET("/api/yard/storage/summary", c.storageSummary)
}

// Summary is the Overview's header line.
type Summary struct {
	Hostname   string  `json:"hostname"`
	OS         string  `json:"os"`
	Kernel     string  `json:"kernel"`
	Docker     string  `json:"docker"` // engine version; "" when the engine does not answer
	CPU        CPUInfo `json:"cpu"`
	MemTotal   uint64  `json:"memTotal"`
	Uptime     int64   `json:"uptime"` // seconds
	Interface  string  `json:"interface"`
	Speed      int     `json:"speed"`      // Mb/s; 0 when unknown
	ExampleBox bool    `json:"exampleBox"` // YARD_HOST=fake
}

// summary answers with what it can: a host part that fails is left empty rather than failing the header.
func (c *Collector) summary(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), 5*time.Second)
	defer cancel()
	s := Summary{ExampleBox: c.opts.Fake}
	if c.opts.Bus != nil {
		if info, err := c.opts.Bus.SystemInfo(ctx); err == nil {
			s.Hostname, s.OS, s.Kernel = info.Hostname, info.OSPrettyName, info.Kernel
			if !info.BootTime.IsZero() {
				s.Uptime = int64(c.opts.Now().Sub(info.BootTime).Seconds())
			}
		} else {
			c.app.Logger().Warn("Could not read the host's name and OS", "error", err)
		}
	}
	if c.opts.Docker != nil {
		if v, err := c.opts.Docker.Version(ctx); err == nil {
			s.Docker = v.Version
		}
	}
	if cpu, err := c.opts.Source.CPU(ctx); err == nil {
		s.CPU = cpu
	}
	if h := c.Latest(); !h.Time.IsZero() {
		s.MemTotal, s.Uptime, s.Interface, s.Speed = h.Mem.Total, h.Uptime, h.Net.Name, h.Net.Speed
	}
	return e.JSON(http.StatusOK, s)
}

func (c *Collector) hostCurrent(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	h := c.Latest()
	if h.Time.IsZero() {
		return e.Error(http.StatusServiceUnavailable, "Yard has not read the host yet. Try again in a few seconds.", nil)
	}
	return e.JSON(http.StatusOK, h)
}

// History is a range of series, each a list of [unix seconds, value] pairs, oldest first.
type History struct {
	Range
	From   int64                   `json:"from"`
	To     int64                   `json:"to"`
	Series map[string][][2]float64 `json:"series"`
}

var (
	defaultHostSeries      = []string{"cpu", "mem_used", "net_rx", "net_tx"}
	defaultContainerSeries = []string{"cpu", "mem", "net_rx", "net_tx"}
	seriesName             = regexp.MustCompile(`^[a-z0-9_]+(\.[A-Za-z0-9_.:@-]+)?$`)
	containerID            = regexp.MustCompile(`^[0-9a-f]{12,64}$`)
)

const maxSeries = 40

// parseQuery reads range (default 24h) and series (default def) from the query string.
func parseQuery(e *core.RequestEvent, def []string) (Range, []string, error) {
	q := e.Request.URL.Query()
	name := q.Get("range")
	if name == "" {
		name = "24h"
	}
	r, ok := RangeFor(name)
	if !ok {
		return Range{}, nil, e.BadRequestError("range must be one of 1h, 24h, 7d, 30d or 1y.", nil)
	}
	series := def
	if s := q.Get("series"); s != "" {
		series = nil
		seen := map[string]bool{}
		for _, name := range strings.Split(s, ",") {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			if !seriesName.MatchString(name) || len(name) > 80 {
				return Range{}, nil, e.BadRequestError(fmt.Sprintf("%q is not a series name.", name), nil)
			}
			seen[name] = true
			series = append(series, name)
		}
		if len(series) > maxSeries {
			return Range{}, nil, e.BadRequestError(fmt.Sprintf("Ask for at most %d series at once.", maxSeries), nil)
		}
	}
	return r, series, nil
}

func (c *Collector) history(e *core.RequestEvent, scopes, def []string) error {
	r, series, err := parseQuery(e, def)
	if err != nil {
		return err
	}
	now := c.opts.Now()
	pts, err := c.store.Query(e.Request.Context(), scopes, series, r, now)
	if err != nil {
		return e.InternalServerError("Could not read metrics.", err)
	}
	return e.JSON(http.StatusOK, History{Range: r, From: now.Add(-r.Span).Unix(), To: now.Unix(), Series: pts})
}

// ServeHistory answers a history request (range and series from the query string, as the host's) for scopes kept
// in store by another package: Compass's history lives in metrics.db beside the host's.
func ServeHistory(e *core.RequestEvent, store *Store, scopes, def []string, now time.Time) error {
	r, series, err := parseQuery(e, def)
	if err != nil {
		return err
	}
	pts, err := store.Query(e.Request.Context(), scopes, series, r, now)
	if err != nil {
		return e.InternalServerError("Could not read metrics.", err)
	}
	return e.JSON(http.StatusOK, History{Range: r, From: now.Add(-r.Span).Unix(), To: now.Unix(), Series: pts})
}

func (c *Collector) hostHistory(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	return c.history(e, []string{HostScope}, defaultHostSeries)
}

func (c *Collector) containerHistory(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	id := e.Request.PathValue("id")
	if !containerID.MatchString(id) {
		return e.BadRequestError("Give the container's ID (at least 12 hex characters).", nil)
	}
	known, err := c.store.KnownContainer(e.Request.Context(), shortID(id))
	if err != nil {
		return e.InternalServerError("Could not read metrics.", err)
	}
	if !known {
		return e.NotFoundError("Yard has no metrics for that container.", nil)
	}
	return c.history(e, []string{shortID(id)}, defaultContainerSeries)
}

func (c *Collector) projectHistory(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	scopes, err := c.store.ProjectScopes(e.Request.Context(), e.Request.PathValue("project"))
	if err != nil {
		return e.InternalServerError("Could not read metrics.", err)
	}
	if len(scopes) == 0 {
		return e.NotFoundError("Yard has no metrics for that project.", nil)
	}
	return c.history(e, scopes, defaultContainerSeries)
}

// StorageSummary is the storage tile and the filesystems behind it.
type StorageSummary struct {
	Filesystems []FSUsage `json:"filesystems"`
	Total       FSTotals  `json:"total"`
	// GrowthPerDay is bytes per day over the last 30 days; null with less than a day of history.
	GrowthPerDay *float64 `json:"growthPerDay"`
	// FullInDays and FullInMonths say when the free space runs out at that rate; null when storage is not growing.
	FullInDays   *int `json:"fullInDays"`
	FullInMonths *int `json:"fullInMonths"`
}

func (c *Collector) storageSummary(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	fs := c.Filesystems()
	s := StorageSummary{Filesystems: fs, Total: totals(fs)}
	slope, span, err := c.store.Growth(e.Request.Context(), "storage_used", c.opts.Now())
	if err != nil {
		return e.InternalServerError("Could not read storage history.", err)
	}
	s.GrowthPerDay, s.FullInDays, s.FullInMonths = estimate(slope, span, s.Total.Free)
	return e.JSON(http.StatusOK, s)
}

// estimate turns a growth slope (bytes/s) into the tile's "about N months at this rate". Under a day of history
// says nothing; shrinking or flat storage has a growth but no date.
func estimate(slope float64, span time.Duration, free uint64) (perDay *float64, days, months *int) {
	if span < 24*time.Hour {
		return nil, nil, nil
	}
	g := slope * 86400
	perDay = &g
	if g <= 0 {
		return perDay, nil, nil
	}
	d := int(math.Round(float64(free) / g))
	m := int(math.Round(float64(free) / g / 30.44))
	return perDay, &d, &m
}
