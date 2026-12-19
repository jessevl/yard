// @file usage.go
// @description What the NVIDIA card does now: how busy it is, its memory, temperature and the watts it draws. Watch asks the driver's nvidia-smi every ten seconds and keeps the last answer for the host's samples, so Resources has its history and Hardware its current draw, also while Compass is off. It only asks while the driver holds the card open: opening a closed card starts it, which takes seconds and up to four times the power at rest.
// Used by: internal/server (the metrics collector's card).
package graphics

import (
	"context"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"yard/internal/hostexec"
	"yard/internal/metrics"
)

const (
	usageEvery = 10 * time.Second
	// usageFresh is how old an answer may be before the card counts as silent.
	usageFresh = 3 * usageEvery
)

// Watch keeps Usage up to date until ctx ends. It has a loop of its own: a driver in trouble can hold nvidia-smi for
// good, and the server's other readings must go on.
func (s *Service) Watch(ctx context.Context) {
	t := time.NewTicker(usageEvery)
	defer t.Stop()
	for {
		u := s.readUsage(ctx)
		s.mu.Lock()
		s.usage, s.usageAt = u, s.o.Now()
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Usage is the card's last reading, nil without a running card or a recent answer.
func (s *Service) Usage() *metrics.GraphicsUse {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usage == nil || s.o.Now().Sub(s.usageAt) > usageFresh {
		return nil
	}
	u := *s.usage
	return &u
}

func (s *Service) readUsage(ctx context.Context) *metrics.GraphicsUse {
	card, ok := findCard(s.o.Sys)
	if !ok || !cardOpen(s.o.Proc, card.Slot) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, usageEvery/2)
	defer cancel()
	res, err := s.o.Exec.Run(ctx, hostexec.Cmd{Name: "nvidia-smi", Args: hostexec.CardReading(card.Slot), Actor: "system"})
	if err != nil {
		return nil
	}
	return parseUsage(string(res.Stdout))
}

// cardOpen reports whether the running driver has the card at slot started. The driver answers "?" for a closed one.
func cardOpen(proc fs.FS, slot string) bool {
	if proc == nil {
		return false
	}
	b, err := fs.ReadFile(proc, path.Join("driver/nvidia/gpus", slot, "power"))
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(b)) {
		if v, found := strings.CutPrefix(line, "Video Memory:"); found {
			return strings.TrimSpace(v) != "?"
		}
	}
	return false
}

// parseUsage reads one CSV line of hostexec.CardReading. What a card does not report ("[N/A]") stays nil.
func parseUsage(line string) *metrics.GraphicsUse {
	f := strings.Split(strings.TrimSpace(line), ",")
	if len(f) != 6 {
		return nil
	}
	num := func(i int, scale float64) *float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
		if err != nil {
			return nil
		}
		v *= scale
		return &v
	}
	return &metrics.GraphicsUse{Use: num(0, 1), MemUsed: num(1, 1<<20), MemTotal: num(2, 1<<20), Temp: num(3, 1), Power: num(4, 1), PowerLimit: num(5, 1)}
}
