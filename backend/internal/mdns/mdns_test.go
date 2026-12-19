// @file mdns_test.go
// @description Tests for the name publisher against the fake bus: it refuses names others answer, publishes once per change, and uses the box's LAN addresses.
package mdns

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"yard/internal/sysbus"
)

func lan(addrs ...string) func() []netip.Addr {
	return func() []netip.Addr {
		var out []netip.Addr
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}
		return out
	}
}

func publishCalls(f *sysbus.Fake) int {
	n := 0
	for _, c := range f.Calls() {
		if c.Method == "PublishNames" {
			n++
		}
	}
	return n
}

func TestCheckRefusesNamesOthersAnswer(t *testing.T) {
	bus := sysbus.NewFake(sysbus.Options{})
	p := New(bus, lan("192.168.1.5"))
	ctx := context.Background()
	bus.SetLANName("tv.local", "192.168.1.50")
	if by, err := p.Check(ctx, "tv.local"); err != nil || by != "192.168.1.50" {
		t.Errorf("taken: %q %v", by, err)
	}
	if by, err := p.Check(ctx, "free.local"); err != nil || by != "" {
		t.Errorf("free: %q %v", by, err)
	}
	// A name this box published itself is not "taken".
	if err := p.Publish(ctx, "system", []string{"photos.local"}); err != nil {
		t.Fatal(err)
	}
	if by, err := p.Check(ctx, "photos.local"); err != nil || by != "" {
		t.Errorf("own name: %q %v", by, err)
	}
	if _, err := p.Check(ctx, "Bad Name"); !errors.Is(err, sysbus.ErrInvalidName) {
		t.Errorf("err = %v", err)
	}
}

func TestPublishSendsSortedUniqueNamesAtLANAddresses(t *testing.T) {
	bus := sysbus.NewFake(sysbus.Options{})
	p := New(bus, lan("192.168.1.5", "10.0.0.7"))
	if err := p.Publish(context.Background(), "job:deploy", []string{"b.local", "a.local", "b.local"}); err != nil {
		t.Fatal(err)
	}
	calls := bus.Calls()
	got := calls[len(calls)-1]
	if got.Method != "PublishNames" || got.Actor != "job:deploy" || !reflect.DeepEqual(got.Args, []string{"a.local", "b.local", "@192.168.1.5,10.0.0.7"}) {
		t.Fatalf("call %+v", got)
	}
}

func TestPublishSkipsUnchangedSetsAndFollowsAddressChanges(t *testing.T) {
	bus := sysbus.NewFake(sysbus.Options{})
	addrs := []string{"192.168.1.5"}
	p := New(bus, func() []netip.Addr {
		var out []netip.Addr
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}
		return out
	})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := p.Publish(ctx, "system", []string{"a.local"}); err != nil {
			t.Fatal(err)
		}
	}
	if n := publishCalls(bus); n != 1 {
		t.Fatalf("%d publishes for an unchanged set", n)
	}
	addrs = []string{"192.168.1.9"} // DHCP gave the box a new address
	p.Publish(ctx, "system", []string{"a.local"})
	p.Publish(ctx, "system", []string{"a.local", "b.local"})
	if n := publishCalls(bus); n != 3 {
		t.Fatalf("%d publishes after two changes", n)
	}
	if _, a := bus.PublishedNames(); !reflect.DeepEqual(a, []string{"192.168.1.9"}) {
		t.Errorf("addresses %v", a)
	}
}

func TestPublishFailureIsRetriedAndNoAddressIsAnError(t *testing.T) {
	bus := sysbus.NewFake(sysbus.Options{})
	p := New(bus, lan("192.168.1.5"))
	ctx := context.Background()
	bus.SetLANName("tv.local", "192.168.1.50")
	if err := p.Publish(ctx, "system", []string{"tv.local"}); !errors.Is(err, sysbus.ErrNameTaken) {
		t.Fatalf("err = %v", err)
	}
	bus.SetLANName("tv.local", "")
	if err := p.Publish(ctx, "system", []string{"tv.local"}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	none := New(bus, lan())
	if err := none.Publish(ctx, "system", []string{"a.local"}); err == nil || !strings.Contains(err.Error(), "LAN address") {
		t.Errorf("err = %v", err)
	}
	if err := none.Publish(ctx, "system", nil); err != nil {
		t.Errorf("withdrawing needs no address: %v", err)
	}
}

func TestPublishRepublishesAfterAvahiRestarted(t *testing.T) {
	bus := sysbus.NewFake(sysbus.Options{})
	p := New(bus, lan("192.168.1.5"))
	ctx := context.Background()
	if err := p.Publish(ctx, "system", []string{"photos.local"}); err != nil {
		t.Fatal(err)
	}
	// An upgrade restarts avahi-daemon; the same set at the next tick must go out again.
	bus.RestartAvahi()
	if err := p.Publish(ctx, "system", []string{"photos.local"}); err != nil {
		t.Fatal(err)
	}
	if n := publishCalls(bus); n != 2 {
		t.Fatalf("PublishNames calls = %d, want 2", n)
	}
	if names, _ := bus.PublishedNames(); !reflect.DeepEqual(names, []string{"photos.local"}) {
		t.Fatalf("published %v", names)
	}
	// Once back, unchanged ticks skip again.
	if err := p.Publish(ctx, "system", []string{"photos.local"}); err != nil {
		t.Fatal(err)
	}
	if n := publishCalls(bus); n != 2 {
		t.Fatalf("PublishNames calls = %d after an unchanged tick, want 2", n)
	}
}
