// @file history.go
// @description A destination's stored size over time: each time Yard reads a repository's size (after a run on a local or USB destination, after an integrity check) the figure is also handed to a History, which the server backs with metrics.db; the history endpoint reads it back.
// Used by: run.go, check.go and the API.
package backups

import (
	"context"
	"fmt"
	"time"
)

// History keeps a destination's stored bytes over time.
type History interface {
	// Record stores a size at a time.
	Record(ctx context.Context, destID string, at time.Time, bytes uint64) error
	// Points reads the sizes over a named range ("30d", "1y"): unix seconds and bytes.
	Points(ctx context.Context, destID, rng string, now time.Time) ([][2]float64, error)
}

// recordSize notes a measured size; a failure only costs a point on the chart, so it is logged, not returned.
func (s *Service) recordSize(destID string, u Usage) {
	if s.o.History == nil {
		return
	}
	if err := s.o.History.Record(context.Background(), destID, u.At, uint64(max(u.Bytes, 0))); err != nil {
		s.o.App.Logger().Warn("record destination size", "destination", destID, "error", err)
	}
}

// SizeHistory reads a destination's stored size over a range ("30d" or "1y"); no history kept means no points.
func (s *Service) SizeHistory(ctx context.Context, destID, rng string) ([][2]float64, error) {
	if _, err := s.o.App.FindRecordById(ColDestinations, destID); err != nil {
		return nil, ErrNotFound
	}
	if s.o.History == nil {
		return [][2]float64{}, nil
	}
	pts, err := s.o.History.Points(ctx, destID, rng, s.o.Now())
	if err != nil {
		return nil, fmt.Errorf("read the size history of %s: %w", destID, err)
	}
	if pts == nil {
		pts = [][2]float64{}
	}
	return pts, nil
}
