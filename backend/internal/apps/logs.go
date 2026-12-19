// @file logs.go
// @description An app's logs: the recent lines of one service or all of them merged by time, and a live tail over server-sent events.
package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

const (
	defaultTail = 200
	maxTail     = 5000
	// refollowEvery is the wait before following a container again once its stream ended (it stopped or restarted).
	refollowEvery = 2 * time.Second
	// heartbeatEvery keeps proxies from closing a quiet stream.
	heartbeatEvery = 15 * time.Second
)

// LogLine is one line of an app's output, with the container it came from.
type LogLine struct {
	Time      time.Time     `json:"time"`
	Stream    docker.Stream `json:"stream"`
	Text      string        `json:"text"`
	Container string        `json:"container"`
	Service   string        `json:"service"`
}

// logTargets resolves the slug and the optional service to containers, or returns the error to send as is.
func (s *Service) logTargets(e *core.RequestEvent) ([]docker.Container, error) {
	g, err := s.find(e.Request.Context(), e.Request.PathValue("slug"))
	if errors.Is(err, ErrNoApp) {
		return nil, e.NotFoundError("There is no such app.", nil)
	}
	if err != nil {
		return nil, engineError(e, err)
	}
	service := e.Request.URL.Query().Get("service")
	if service == "" {
		return g.containers, nil
	}
	var out []docker.Container
	for _, c := range g.containers {
		if c.Labels[docker.LabelService] == service || c.Name() == service {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, e.NotFoundError("The app has no such service.", nil)
	}
	return out, nil
}

// parseSince accepts RFC 3339 or unix seconds.
func parseSince(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, true
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 0 {
		return time.Unix(n, 0).UTC(), true
	}
	return time.Time{}, false
}

func (s *Service) logsHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	q := e.Request.URL.Query()
	tail := defaultTail
	if v := q.Get("tail"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxTail {
			return e.BadRequestError(fmt.Sprintf("tail must be a number from 1 to %d.", maxTail), nil)
		}
		tail = n
	}
	since, ok := parseSince(q.Get("since"))
	if !ok {
		return e.BadRequestError("since must be an RFC 3339 time or unix seconds.", nil)
	}
	targets, err := s.logTargets(e)
	if err != nil {
		return err
	}
	lines, err := s.recentLogs(e.Request.Context(), targets, tail, since)
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, lines)
}

// recentLogs reads the last tail lines of each container and merges them by time, keeping the newest tail overall.
// A container removed in between is skipped.
func (s *Service) recentLogs(ctx context.Context, cs []docker.Container, tail int, since time.Time) ([]LogLine, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	all := []LogLine{}
	for _, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got []LogLine
			err := s.engine.Logs(ctx, c.ID, docker.LogOptions{Tail: tail, Since: since, Timestamps: true}, func(l docker.LogLine) error {
				got = append(got, lineOf(c, l))
				return nil
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && !errors.Is(err, docker.ErrNotFound) && firstErr == nil {
				firstErr = fmt.Errorf("logs of %s: %w", c.Name(), err)
			}
			all = append(all, got...)
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	slices.SortStableFunc(all, func(a, b LogLine) int { return a.Time.Compare(b.Time) })
	if len(all) > tail {
		all = all[len(all)-tail:]
	}
	return all, nil
}

func lineOf(c docker.Container, l docker.LogLine) LogLine {
	return LogLine{Time: l.Time, Stream: l.Stream, Text: l.Text, Container: c.Name(), Service: c.Labels[docker.LabelService]}
}

// streamHandler follows the app's containers as server-sent events: one "log" event per line, until the client goes.
// A container whose stream ends (it stopped or restarted) is followed again from its last line, so a crash loop
// stays in view.
func (s *Service) streamHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	since, ok := parseSince(e.Request.URL.Query().Get("since"))
	if !ok {
		return e.BadRequestError("since must be an RFC 3339 time or unix seconds.", nil)
	}
	if since.IsZero() {
		since = time.Now()
	}
	targets, err := s.logTargets(e)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(e.Request.Context())
	defer cancel()

	w := e.Response
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, ": following\n\n"); err != nil || e.Flush() != nil {
		return nil
	}

	lines := make(chan LogLine, 256)
	var wg sync.WaitGroup
	for _, c := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.follow(ctx, c, since, lines)
		}()
	}
	// Cancel before waiting: the followers only stop once ctx ends.
	defer func() { cancel(); wg.Wait() }()
	beat := time.NewTicker(heartbeatEvery)
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case l := <-lines:
			data, err := json.Marshal(l)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: log\ndata: %s\n\n", data); err != nil {
				return nil
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return nil
			}
		}
		if err := e.Flush(); err != nil {
			return nil // the client went away
		}
	}
}

// follow streams one container's new lines into out until ctx ends.
func (s *Service) follow(ctx context.Context, c docker.Container, since time.Time, out chan<- LogLine) {
	for {
		_ = s.engine.Logs(ctx, c.ID, docker.LogOptions{Since: since, Timestamps: true, Follow: true}, func(l docker.LogLine) error {
			if !l.Time.IsZero() {
				since = l.Time.Add(time.Nanosecond)
			}
			select {
			case out <- lineOf(c, l):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(refollowEvery):
		}
	}
}
