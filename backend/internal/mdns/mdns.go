// @file mdns.go
// @description Publishes the .local names of apps over avahi and refuses a name another device already answers.
// Used by: internal/network (as its Names), internal/server (wiring).
//
// Why a layer over sysbus: the D-Bus methods are typed and stateless about intent. This package decides which addresses
// the names point at, skips republishing when nothing changed (a republish drops the names for about a second while
// avahi probes), and tells apart "someone else answers this name" from "we answer it ourselves".
package mdns

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"yard/internal/sysbus"
)

// Publisher implements network.Names on top of the second gateway.
type Publisher struct {
	bus   sysbus.Bus
	addrs func() []netip.Addr
	ask   func(ctx context.Context, host string, from []netip.Addr) string // queryLAN; tests replace it

	mu    sync.Mutex
	last  string
	setup *setup // nil: avahi is assumed to be installed (tests, fake host)
}

// New returns a Publisher. addrs returns the box's LAN addresses (network.LANAddresses in production).
func New(bus sysbus.Bus, addrs func() []netip.Addr) *Publisher {
	return &Publisher{bus: bus, addrs: addrs, ask: queryLAN}
}

func (p *Publisher) own() []string {
	var out []string
	for _, a := range p.addrs() {
		out = append(out, a.String())
	}
	return out
}

// Check reports who answers host on the network: "" when nobody does, or when the answer is the box itself (a name
// Yard published earlier). Anything else is returned as the answering address.
func (p *Publisher) Check(ctx context.Context, host string) (string, error) {
	if p.setup != nil {
		// Without a running avahi Yard asks the network itself; the setup job starts when the first name is published.
		p.mu.Lock()
		_, running, err := p.avahiRunning(ctx)
		p.mu.Unlock()
		if err == nil && !running {
			if addr := p.ask(ctx, host, p.addrs()); addr != "" && !slices.Contains(p.own(), addr) {
				return addr, nil
			}
			return "", nil
		}
	}
	addr, found, err := p.bus.ResolveName(ctx, host)
	if err != nil {
		return "", err
	}
	if !found || slices.Contains(p.own(), addr) {
		return "", nil
	}
	return addr, nil
}

// Publish makes the box answer exactly hosts at its LAN addresses. It does nothing when the set and the addresses are
// the same as last time.
func (p *Publisher) Publish(ctx context.Context, actor string, hosts []string) error {
	hosts = slices.Clone(hosts)
	slices.Sort(hosts)
	hosts = slices.Compact(hosts)
	addrs := p.own()
	if len(hosts) > 0 && len(addrs) == 0 {
		return fmt.Errorf("the box has no LAN address to publish names at")
	}
	key := strings.Join(hosts, ",") + "@" + strings.Join(addrs, ",")
	p.mu.Lock()
	defer p.mu.Unlock()
	if key == p.last {
		// Unchanged, but avahi may have dropped them: an upgrade restarts avahi-daemon and its entry groups die with it.
		// Without this check the names stayed off the network until Yard itself restarted.
		live, err := p.bus.NamesPublished(ctx)
		if err != nil {
			return fmt.Errorf("check published names: %w", err)
		}
		if live {
			return nil
		}
	}
	if len(hosts) > 0 {
		ready, err := p.ensureAvahi(ctx, actor)
		if err != nil || !ready {
			p.last = "" // nothing is published yet
			return err
		}
	}
	if err := p.bus.PublishNames(ctx, actor, hosts, addrs); err != nil {
		p.last = "" // unknown state: try again next time
		return err
	}
	p.last = key
	return nil
}
