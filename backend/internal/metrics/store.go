// @file store.go
// @description metrics.db: the time series in their own SQLite file, one table per resolution, with rollups, retention and range queries.
//
// Kept apart from PocketBase's data.db so a write every 10 s never contends with the main database. The schema is
// narrow (scope, series, ts, value) rather than one column per metric, so per-core, per-disk and per-interface series
// and new metrics need no migration, and one rollup statement covers them all. WITHOUT ROWID keys the rows by
// (scope, series, ts), which is exactly how every query reads them.
package metrics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Resolutions and how long each is kept.
const (
	ResRaw  = "raw" // every sample: host 10 s, containers 30 s
	Res5m   = "5m"
	Res1h   = "1h"
	keepRaw = 48 * time.Hour
	keep5m  = 30 * 24 * time.Hour
	keep1h  = 365 * 24 * time.Hour
)

var tables = map[string]string{ResRaw: "points_raw", Res5m: "points_5m", Res1h: "points_1h"}

// HostScope is the scope of the host's series; a container's scope is its 12-character short ID.
const HostScope = "host"

const schema = `
CREATE TABLE IF NOT EXISTS points_raw (scope TEXT NOT NULL, series TEXT NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL, PRIMARY KEY (scope, series, ts)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS points_5m  (scope TEXT NOT NULL, series TEXT NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL, PRIMARY KEY (scope, series, ts)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS points_1h  (scope TEXT NOT NULL, series TEXT NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL, PRIMARY KEY (scope, series, ts)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS containers (id TEXT PRIMARY KEY, name TEXT NOT NULL, project TEXT NOT NULL, service TEXT NOT NULL, last_seen INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS containers_project ON containers (project);
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL);
`

// Point is one value of one series at one time (unix seconds).
type Point struct {
	Scope  string
	Series string
	TS     int64
	Value  float64
}

// Store is metrics.db.
type Store struct {
	db *sql.DB
}

// OpenStore opens (and creates) the database at path with PocketBase's SQLite settings: WAL, a busy timeout, the
// same pure-Go driver.
func OpenStore(path string) (*Store, error) {
	dbx, err := core.DefaultDBConnect(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	s := &Store{db: dbx.DB()}
	if _, err := s.db.Exec(schema); err != nil {
		_ = s.db.Close()
		return nil, fmt.Errorf("create metrics schema: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Write stores points in one resolution, replacing any already there for the same key.
func (s *Store) Write(ctx context.Context, res string, pts []Point) error {
	table, ok := tables[res]
	if !ok {
		return fmt.Errorf("write points: unknown resolution %q", res)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write points: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, "INSERT OR REPLACE INTO "+table+" (scope, series, ts, value) VALUES (?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("write points: %w", err)
	}
	defer stmt.Close()
	for _, p := range pts {
		if math.IsNaN(p.Value) || math.IsInf(p.Value, 0) {
			continue
		}
		if _, err := stmt.ExecContext(ctx, p.Scope, p.Series, p.TS, p.Value); err != nil {
			return fmt.Errorf("write points: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("write points: %w", err)
	}
	return nil
}

// ContainerMeta is what the store remembers about a container, so a project's history survives its containers being
// recreated under new IDs.
type ContainerMeta struct {
	ID, Name, Project, Service string
}

// SeeContainers records the containers of a round.
func (s *Store) SeeContainers(ctx context.Context, cs []ContainerMeta, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("record containers: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range cs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO containers (id, name, project, service, last_seen) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, project = excluded.project, service = excluded.service, last_seen = excluded.last_seen`,
			c.ID, c.Name, c.Project, c.Service, at.Unix()); err != nil {
			return fmt.Errorf("record containers: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("record containers: %w", err)
	}
	return nil
}

// ProjectScopes is every container that belonged to a compose project.
func (s *Store) ProjectScopes(ctx context.Context, project string) ([]string, error) {
	return s.strings(ctx, "SELECT id FROM containers WHERE project = ? ORDER BY id", project)
}

// KnownContainer reports whether the store has seen a container (by short ID).
func (s *Store) KnownContainer(ctx context.Context, id string) (bool, error) {
	ids, err := s.strings(ctx, "SELECT id FROM containers WHERE id = ?", id)
	return len(ids) > 0, err
}

func (s *Store) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query metrics: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("query metrics: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) meta(ctx context.Context, key string) (int64, error) {
	var v int64
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", key, err)
	}
	return v, nil
}

func (s *Store) setMeta(ctx context.Context, key string, v int64) error {
	if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)", key, v); err != nil {
		return fmt.Errorf("write %s: %w", key, err)
	}
	return nil
}

// Rollup averages finished 5-minute buckets of raw samples into points_5m, finished hours of those into points_1h,
// and prunes each table to its retention once an hour has been rolled. PocketBase's cron runs it every 5 minutes;
// it is idempotent, so running it late or twice is harmless.
func (s *Store) Rollup(ctx context.Context, now time.Time) error {
	// Leave the newest 30 s alone: a sample stamped just before the bucket's end may still be on its way in.
	until5m := floorTo(now.Add(-30*time.Second).Unix(), 300)
	if _, err := s.roll(ctx, ResRaw, Res5m, 300, until5m); err != nil {
		return err
	}
	done5m, err := s.meta(ctx, "rolled_"+Res5m)
	if err != nil {
		return err
	}
	hourly, err := s.roll(ctx, Res5m, Res1h, 3600, floorTo(done5m, 3600))
	if err != nil {
		return err
	}
	if hourly {
		return s.Prune(ctx, now)
	}
	return nil
}

// roll averages rows of from into buckets of step seconds in to, from the last rolled bucket up to until (a
// multiple of step). It reports whether anything new was rolled.
func (s *Store) roll(ctx context.Context, from, to string, step, until int64) (bool, error) {
	key := "rolled_" + to
	done, err := s.meta(ctx, key)
	if err != nil {
		return false, err
	}
	if until <= done {
		return false, nil
	}
	q := fmt.Sprintf(`INSERT OR REPLACE INTO %s (scope, series, ts, value)
		SELECT scope, series, (ts / %d) * %d AS b, AVG(value) FROM %s WHERE ts >= ? AND ts < ? GROUP BY scope, series, b`,
		tables[to], step, step, tables[from])
	if _, err := s.db.ExecContext(ctx, q, done, until); err != nil {
		return false, fmt.Errorf("roll %s into %s: %w", from, to, err)
	}
	return true, s.setMeta(ctx, key, until)
}

// Prune deletes what is older than each resolution keeps, and containers not seen for a year.
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	for _, p := range []struct {
		table string
		keep  time.Duration
	}{{tables[ResRaw], keepRaw}, {tables[Res5m], keep5m}, {tables[Res1h], keep1h}, {"containers", keep1h}} {
		col := "ts"
		if p.table == "containers" {
			col = "last_seen"
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM "+p.table+" WHERE "+col+" < ?", now.Add(-p.keep).Unix()); err != nil {
			return fmt.Errorf("prune %s: %w", p.table, err)
		}
	}
	return nil
}

// Range is a time range a chart asks for, and where and how finely it is read.
type Range struct {
	Name string        `json:"range"`
	Span time.Duration `json:"-"`
	Res  string        `json:"resolution"`
	Step int64         `json:"step"` // seconds per point
}

// Ranges are the ranges the screens offer (1 h, 24 h, 7 d, 30 d; 1 y for storage). Each reads the finest
// table that still holds the whole range and averages it into a few hundred points.
var Ranges = []Range{
	{Name: "1h", Span: time.Hour, Res: ResRaw, Step: 10},
	{Name: "24h", Span: 24 * time.Hour, Res: ResRaw, Step: 300},
	{Name: "7d", Span: 7 * 24 * time.Hour, Res: Res5m, Step: 1800},
	{Name: "30d", Span: 30 * 24 * time.Hour, Res: Res5m, Step: 7200},
	{Name: "1y", Span: 365 * 24 * time.Hour, Res: Res1h, Step: 86400},
}

// RangeFor looks a range up by name.
func RangeFor(name string) (Range, bool) {
	for _, r := range Ranges {
		if r.Name == name {
			return r, true
		}
	}
	return Range{}, false
}

// Query reads series over a range, averaged per step. With several scopes (a project's containers) each scope is
// averaged per step first and the scopes are then summed, so a project's CPU is the sum of its containers'.
func (s *Store) Query(ctx context.Context, scopes, series []string, r Range, now time.Time) (map[string][][2]float64, error) {
	out := make(map[string][][2]float64, len(series))
	for _, name := range series {
		out[name] = [][2]float64{}
	}
	if len(scopes) == 0 || len(series) == 0 {
		return out, nil
	}
	q := fmt.Sprintf(`SELECT series, b, SUM(v) FROM (
		SELECT scope, series, (ts / %d) * %d AS b, AVG(value) AS v FROM %s
		WHERE scope IN (%s) AND series IN (%s) AND ts >= ? AND ts <= ?
		GROUP BY scope, series, b)
		GROUP BY series, b ORDER BY series, b`, r.Step, r.Step, tables[r.Res], marks(len(scopes)), marks(len(series)))
	args := make([]any, 0, len(scopes)+len(series)+2)
	for _, v := range scopes {
		args = append(args, v)
	}
	for _, v := range series {
		args = append(args, v)
	}
	args = append(args, now.Add(-r.Span).Unix(), now.Unix())
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query metrics: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var ts int64
		var v float64
		if err := rows.Scan(&name, &ts, &v); err != nil {
			return nil, fmt.Errorf("query metrics: %w", err)
		}
		out[name] = append(out[name], [2]float64{float64(ts), v})
	}
	return out, rows.Err()
}

// Growth is the slope (per second) of a host series over the last 30 days, by least squares over hourly averages,
// and how long the slope has data for. A single deleted folder moves the slope far less than it would move the
// difference between the first and last points.
func (s *Store) Growth(ctx context.Context, series string, now time.Time) (slope float64, span time.Duration, err error) {
	r := Range{Span: keep5m, Res: Res5m, Step: 3600}
	pts, err := s.Query(ctx, []string{HostScope}, []string{series}, r, now)
	if err != nil {
		return 0, 0, err
	}
	p := pts[series]
	if len(p) < 2 {
		return 0, 0, nil
	}
	var sx, sy, sxx, sxy float64
	t0 := p[0][0]
	for _, v := range p {
		x := v[0] - t0
		sx, sy, sxx, sxy = sx+x, sy+v[1], sxx+x*x, sxy+x*v[1]
	}
	n := float64(len(p))
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, 0, nil
	}
	return (n*sxy - sx*sy) / den, time.Duration(p[len(p)-1][0]-t0) * time.Second, nil
}

// empty reports whether the store has no rolled-up host history (a new install, or a new fake box). Raw samples
// do not count: the first live ones may already be in when the backfill asks.
func (s *Store) empty(ctx context.Context) (bool, error) {
	var n int
	for _, t := range []string{tables[Res5m], tables[Res1h]} {
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM (SELECT 1 FROM "+t+" WHERE scope = ? LIMIT 1)", HostScope).Scan(&n); err != nil {
			return false, fmt.Errorf("count metrics: %w", err)
		}
		if n > 0 {
			return false, nil
		}
	}
	return true, nil
}

// HasScope reports whether any table holds a point of scope (the example box fills an empty one at start).
func (s *Store) HasScope(ctx context.Context, scope string) (bool, error) {
	var n int
	for _, t := range []string{tables[ResRaw], tables[Res5m], tables[Res1h]} {
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM (SELECT 1 FROM "+t+" WHERE scope = ? LIMIT 1)", scope).Scan(&n); err != nil {
			return false, fmt.Errorf("count metrics: %w", err)
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func floorTo(v, step int64) int64 { return v / step * step }

// Days counts the distinct local dates in [from, to) that have at least one point of a series in the hourly table:
// the days the box was up, as far as the hourly history (kept a year) reaches. The newest hour appears once it has been rolled up.
func (s *Store) Days(ctx context.Context, scope, series string, from, to time.Time, loc *time.Location) (int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT ts FROM "+tables[Res1h]+" WHERE scope = ? AND series = ? AND ts >= ? AND ts < ?",
		scope, series, from.Unix(), to.Unix())
	if err != nil {
		return 0, fmt.Errorf("days with data: %w", err)
	}
	defer rows.Close()
	seen := map[string]struct{}{}
	for rows.Next() {
		var ts int64
		if err := rows.Scan(&ts); err != nil {
			return 0, fmt.Errorf("days with data: %w", err)
		}
		seen[time.Unix(ts, 0).In(loc).Format("2006-01-02")] = struct{}{}
	}
	return len(seen), rows.Err()
}
