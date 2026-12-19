// @file events_test.go
// @description Tests that a Docker container event makes the container loop read at once instead of waiting for its next tick (changes show within 2 s).
package metrics

import (
	"context"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"

	"yard/internal/docker"
)

// oneEvent is an engine whose event stream delivers a single start event and then waits.
type oneEvent struct{ docker.Engine }

func (oneEvent) Events(ctx context.Context, f docker.EventFilter, fn func(docker.Event) error) error {
	if err := fn(docker.Event{Type: "container", Action: "start"}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestContainerEventPokesTheLoop(t *testing.T) {
	h := newHarness(t, time.Now)
	h.c.opts.Docker = oneEvent{h.c.opts.Docker}
	h.c.wg.Add(1)
	go func() { defer h.c.wg.Done(); h.c.watchEvents() }()
	select {
	case <-h.c.poke:
	case <-time.After(2 * time.Second):
		t.Fatal("a start event did not poke the container loop")
	}
}

func TestPokeReadsLiveWithoutWaitingForTheTick(t *testing.T) {
	h := newHarness(t, time.Now)
	admin, err := h.srv.App.FindFirstRecordByData("users", "linuxName", "jelle")
	if err != nil {
		t.Fatal(err)
	}
	sub := subscriptions.NewDefaultClient()
	sub.Subscribe(TopicApps)
	sub.Set(apis.RealtimeClientAuthKey, admin)
	h.srv.App.SubscriptionsBroker().Register(sub)

	// The tick is an hour away, so only the poke can make the live reading.
	h.c.opts.LiveEvery = time.Hour
	live := make(chan struct{}, 1)
	go h.c.tickLoop("container metrics", time.Hour, TopicApps, time.Now(), h.c.poke,
		func(context.Context) error { return nil },
		func(context.Context) error { live <- struct{}{}; return nil })
	h.c.poke <- struct{}{}
	select {
	case <-live:
	case <-time.After(2 * time.Second):
		t.Fatal("poke did not trigger a live reading")
	}
}
