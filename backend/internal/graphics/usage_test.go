// @file usage_test.go
// @description The card's readings: the CSV line with and without values, a closed card that is left alone, and a silent nvidia-smi that stops counting as news.
package graphics

import (
	"context"
	"testing"
	"testing/fstest"
	"time"
)

func TestParseUsage(t *testing.T) {
	u := parseUsage("3, 5060, 6138, 45, 7.64, 70.00\n")
	if u == nil || *u.Use != 3 || *u.MemUsed != 5060<<20 || *u.MemTotal != 6138<<20 || *u.Temp != 45 || *u.Power != 7.64 || *u.PowerLimit != 70 {
		t.Fatalf("%+v", u)
	}
	if u = parseUsage("0, 1, 8192, 40, [N/A], [N/A]"); u == nil || u.Power != nil || u.PowerLimit != nil || *u.Temp != 40 {
		t.Fatalf("a card without a power reading: %+v", u)
	}
	for _, s := range []string{"", "No devices were found", "1, 2"} {
		if parseUsage(s) != nil {
			t.Errorf("%q is a reading", s)
		}
	}
}

func TestAClosedCardIsNotOpenedToReadIt(t *testing.T) {
	proc := func(memory string) fstest.MapFS {
		return fstest.MapFS{"driver/nvidia/gpus/0000:01:00.0/power": {Data: []byte("Runtime D3 status:          ?\nVideo Memory:               " + memory + "\n\nGPU Hardware Support:\n Video Memory Off:          ?\n")}}
	}
	if !cardOpen(proc("Active"), "0000:01:00.0") || cardOpen(proc("?"), "0000:01:00.0") || cardOpen(fstest.MapFS{}, "0000:01:00.0") || cardOpen(nil, "0000:01:00.0") {
		t.Fatal("open and closed")
	}
}

func TestUsageFollowsTheCard(t *testing.T) {
	h := newHarness(t, "missing")
	if h.svc.readUsage(context.Background()) != nil {
		t.Fatal("a card without a driver has a reading")
	}
	h = newHarness(t, "ready")
	u := h.svc.readUsage(context.Background())
	if u == nil || *u.Power <= 0 {
		t.Fatalf("%+v", u)
	}
	h.svc.usage, h.svc.usageAt = u, h.svc.o.Now()
	if h.svc.Usage() == nil {
		t.Fatal("no fresh reading")
	}
	h.svc.usageAt = h.svc.o.Now().Add(-time.Minute)
	if h.svc.Usage() != nil {
		t.Fatal("a minute old and still news")
	}
}
