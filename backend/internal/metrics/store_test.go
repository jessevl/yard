// @file store_test.go
// @description Tests for metrics.db: rollup maths, watermarks, retention, the range-to-resolution choice, project sums and the growth slope.
package metrics

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// base is a moment on an hour boundary.
var base = time.Unix(1_792_000_800, 0)

func values(t *testing.T, s *Store, res, scope, series string) map[int64]float64 {
	t.Helper()
	rows, err := s.db.Query("SELECT ts, value FROM "+tables[res]+" WHERE scope = ? AND series = ? ORDER BY ts", scope, series)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var ts int64
		var v float64
		if err := rows.Scan(&ts, &v); err != nil {
			t.Fatal(err)
		}
		out[ts] = v
	}
	return out
}

func TestRollupMaths(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	b := base.Unix()
	if b%3600 != 0 {
		t.Fatal("base must be on an hour")
	}
	var raw []Point
	// The first hour: in each 5-minute bucket k, samples k, k+1, k+5 (average k+2).
	for k := int64(0); k < 12; k++ {
		for i, d := range []float64{0, 1, 5} {
			raw = append(raw, Point{HostScope, "cpu", b + k*300 + int64(i)*100, float64(k) + d})
		}
	}
	// One sample of the next bucket, which is still filling when the first rollup runs.
	raw = append(raw, Point{HostScope, "cpu", b + 3600, 99})
	if err := s.Write(ctx, ResRaw, raw); err != nil {
		t.Fatal(err)
	}

	// At 3 600 + 40 s the first hour is finished and the bucket from 3 600 is not (the newest 30 s are left alone).
	if err := s.Rollup(ctx, base.Add(time.Hour+40*time.Second)); err != nil {
		t.Fatal(err)
	}
	five := values(t, s, Res5m, HostScope, "cpu")
	if len(five) != 12 {
		t.Fatalf("5-minute buckets: %v", five)
	}
	for k := int64(0); k < 12; k++ {
		if got := five[b+k*300]; got != float64(k)+2 {
			t.Errorf("bucket %d: %v, want %v", k, got, float64(k)+2)
		}
	}
	// The hour is complete in points_5m, so it rolls up too: the mean of 2…13 is 7.5.
	hour := values(t, s, Res1h, HostScope, "cpu")
	if len(hour) != 1 || hour[b] != 7.5 {
		t.Errorf("hourly: %v, want {%d: 7.5}", hour, b)
	}

	// Rolling again changes nothing, and a later run picks up the rest.
	if err := s.Rollup(ctx, base.Add(time.Hour+40*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := values(t, s, Res5m, HostScope, "cpu"); len(got) != 12 {
		t.Errorf("second run: %d buckets", len(got))
	}
	if err := s.Rollup(ctx, base.Add(time.Hour+6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := values(t, s, Res5m, HostScope, "cpu")[b+3600]; got != 99 {
		t.Errorf("late bucket: %v", got)
	}
}

func TestRetention(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	now := base
	write := func(res string, ages ...time.Duration) {
		var pts []Point
		for _, a := range ages {
			pts = append(pts, Point{HostScope, "cpu", now.Add(-a).Unix(), 1})
		}
		if err := s.Write(ctx, res, pts); err != nil {
			t.Fatal(err)
		}
	}
	write(ResRaw, 49*time.Hour, 47*time.Hour)
	write(Res5m, 31*24*time.Hour, 29*24*time.Hour)
	write(Res1h, 366*24*time.Hour, 364*24*time.Hour)
	if err := s.SeeContainers(ctx, []ContainerMeta{{ID: "aaaaaaaaaaaa", Project: "old"}}, now.Add(-400*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SeeContainers(ctx, []ContainerMeta{{ID: "bbbbbbbbbbbb", Project: "new"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, now); err != nil {
		t.Fatal(err)
	}
	for res, kept := range map[string]time.Duration{ResRaw: 47 * time.Hour, Res5m: 29 * 24 * time.Hour, Res1h: 364 * 24 * time.Hour} {
		got := values(t, s, res, HostScope, "cpu")
		if len(got) != 1 || got[now.Add(-kept).Unix()] != 1 {
			t.Errorf("%s after pruning: %v", res, got)
		}
	}
	if ids, _ := s.ProjectScopes(ctx, "old"); len(ids) != 0 {
		t.Errorf("a container unseen for a year is still known: %v", ids)
	}
	if ids, _ := s.ProjectScopes(ctx, "new"); len(ids) != 1 {
		t.Errorf("a current container was pruned")
	}
}

func TestRangeResolution(t *testing.T) {
	keep := map[string]time.Duration{ResRaw: keepRaw, Res5m: keep5m, Res1h: keep1h}
	want := map[string]struct {
		res  string
		step int64
	}{"1h": {ResRaw, 10}, "24h": {ResRaw, 300}, "7d": {Res5m, 1800}, "30d": {Res5m, 7200}, "1y": {Res1h, 86400}}
	for name, w := range want {
		r, ok := RangeFor(name)
		if !ok || r.Res != w.res || r.Step != w.step {
			t.Errorf("%s: %+v, want %s every %d s", name, r, w.res, w.step)
		}
		if r.Span > keep[r.Res] {
			t.Errorf("%s reads %s, which keeps only %v", name, r.Res, keep[r.Res])
		}
		if n := r.Span.Seconds() / float64(r.Step); n > 400 {
			t.Errorf("%s gives %v points", name, n)
		}
	}
	for _, bad := range []string{"", "2h", "1d", "1Y"} {
		if _, ok := RangeFor(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestQuerySumsProjectContainers(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	now := base
	var pts []Point
	for i := int64(0); i < 6; i++ {
		ts := now.Add(-time.Hour).Unix() + i*600
		pts = append(pts, Point{"aaaaaaaaaaaa", "cpu", ts, 2}, Point{"bbbbbbbbbbbb", "cpu", ts, 3}, Point{"cccccccccccc", "cpu", ts, 50})
	}
	if err := s.Write(ctx, ResRaw, pts); err != nil {
		t.Fatal(err)
	}
	r, _ := RangeFor("24h")
	got, err := s.Query(ctx, []string{"aaaaaaaaaaaa", "bbbbbbbbbbbb"}, []string{"cpu", "mem"}, r, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["cpu"]) != 6 || len(got["mem"]) != 0 {
		t.Fatalf("series: %v", got)
	}
	for _, p := range got["cpu"] {
		if p[1] != 5 || int64(p[0])%300 != 0 {
			t.Errorf("point %v, want 5 on a 5-minute boundary", p)
		}
	}
}

func TestGrowth(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	now := base
	var pts []Point
	// 10 GB a day for ten days, with a dip that a first-to-last difference would overstate.
	for h := int64(0); h < 240; h++ {
		v := 1e12 + float64(h)*10e9/24
		if h == 239 {
			v -= 50e9
		}
		pts = append(pts, Point{HostScope, "storage_used", now.Add(-240*time.Hour).Unix() + h*3600, v})
	}
	if err := s.Write(ctx, Res5m, pts); err != nil {
		t.Fatal(err)
	}
	slope, span, err := s.Growth(ctx, "storage_used", now)
	if err != nil {
		t.Fatal(err)
	}
	if perDay := slope * 86400; math.Abs(perDay-10e9) > 0.5e9 {
		t.Errorf("growth %v a day, want about 10 GB", perDay)
	}
	if span < 9*24*time.Hour {
		t.Errorf("span %v", span)
	}
	g, days, months := estimate(slope, span, 900e9)
	if g == nil || days == nil || months == nil || *months != 3 {
		t.Errorf("estimate: %v %v %v", g, days, months)
	}
	if _, d, m := estimate(-1, span, 900e9); d != nil || m != nil {
		t.Error("shrinking storage has a full date")
	}
	if g, _, _ := estimate(1, time.Hour, 900e9); g != nil {
		t.Error("an hour of history gives an estimate")
	}
}

// Days counts distinct local dates with an hourly point, within [from, to), for one series only.
func TestDaysCountsDistinctLocalDates(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	loc := time.FixedZone("UTC+10", 10*3600)
	at := func(day, hour int) int64 { return time.Date(2026, 3, day, hour, 0, 0, 0, loc).Unix() }
	var pts []Point
	// Two points on March 3 and one on March 5 (local); the 23:00 and 01:00 pair straddles UTC midnight but not local.
	for _, ts := range []int64{at(3, 1), at(3, 23), at(5, 12), at(1, 12)} {
		pts = append(pts, Point{HostScope, "cpu", ts, 5})
	}
	pts = append(pts, Point{HostScope, "mem_used", at(9, 12), 1}, Point{"abc123", "cpu", at(10, 12), 1})
	if err := s.Write(ctx, Res1h, pts); err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 3, 2, 0, 0, 0, 0, loc), time.Date(2026, 4, 1, 0, 0, 0, 0, loc)
	if n, err := s.Days(ctx, HostScope, "cpu", from, to, loc); err != nil || n != 2 {
		t.Errorf("days = %d, %v (want 2: March 3 and 5; March 1 is before the range)", n, err)
	}
	if n, _ := s.Days(ctx, HostScope, "cpu", from, time.Date(2026, 3, 4, 0, 0, 0, 0, loc), loc); n != 1 {
		t.Errorf("days to March 4 = %d, want 1", n)
	}
	if n, _ := s.Days(ctx, HostScope, "cpu", time.Date(2025, 1, 1, 0, 0, 0, 0, loc), time.Date(2026, 1, 1, 0, 0, 0, 0, loc), loc); n != 0 {
		t.Errorf("an empty year = %d", n)
	}
}
