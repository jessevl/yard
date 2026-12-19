// @file backfill.go
// @description Fills an empty metrics.db with a year of the example box's history, so the charts and the storage estimate of YARD_HOST=fake look like a box that has been running.
//
// History is sparser than live sampling (a point a minute for 48 h, every 30 minutes for 30 days, every 6 hours for a
// year): the charts average into steps at least that wide anyway, and the backfill stays a few seconds of work.
package metrics

import (
	"context"
	"fmt"
	"hash/fnv"
	"time"
)

// backfill writes the fake source's history before now, if the store has none. Containers get the values of their
// latest round with some noise.
func (c *Collector) backfill(ctx context.Context) error {
	f, ok := c.opts.Source.(*FakeSource)
	if !ok {
		return nil
	}
	empty, err := c.store.empty(ctx)
	if err != nil || !empty {
		return err
	}
	now := c.opts.Now()
	conts := c.ContainersLatest()
	for _, b := range []struct {
		res     string
		span    time.Duration
		spacing int64
	}{{ResRaw, keepRaw, 60}, {Res5m, keep5m, 1800}, {Res1h, keep1h, 6 * 3600}} {
		var pts []Point
		end := now.Add(-time.Minute).Unix()
		for ts := floorTo(now.Add(-b.span).Unix(), b.spacing) + b.spacing; ts < end; ts += b.spacing {
			t := time.Unix(ts, 0)
			var apps float64
			for _, ct := range conts {
				seed := idSeed(ct.ID)
				cpu := ct.CPU * (1 + 0.2*noise(t, seed))
				mem := float64(ct.Mem) * (1 + 0.03*slow(t, seed))
				apps += mem
				scope := shortID(ct.ID)
				pts = append(pts, Point{scope, "cpu", ts, cpu}, Point{scope, "mem", ts, mem},
					Point{scope, "net_rx", ts, ct.NetRx * (1 + 0.5*noise(t, seed+1))},
					Point{scope, "net_tx", ts, ct.NetTx * (1 + 0.5*noise(t, seed+2))})
			}
			h := f.at(t)
			h.Mem = h.Mem.withApps(uint64(apps))
			pts = append(pts, hostPoints(h, f.filesystemsAt(t))...)
			if len(pts) >= 5000 {
				if err := c.store.Write(ctx, b.res, pts); err != nil {
					return fmt.Errorf("backfill: %w", err)
				}
				pts = pts[:0]
			}
		}
		if err := c.store.Write(ctx, b.res, pts); err != nil {
			return fmt.Errorf("backfill: %w", err)
		}
	}
	return nil
}

func idSeed(id string) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return float64(h.Sum32() % 1000)
}
