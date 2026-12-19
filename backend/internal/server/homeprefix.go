// @file homeprefix.go
// @description Keeps the on-link IPv6 prefixes of the box's LAN current: read at start and every minute; when they change, the client-address rules are updated and the proxy and Samba are re-applied through their normal reconcile paths.
// Used by: server.go (started with the other loops).
package server

import (
	"context"
	"net/netip"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/clientip"
	"yard/internal/network"
	"yard/internal/shares"
	"yard/internal/suite"
)

// homePrefixWatcher is the refresh loop with its parts injected, so a test drives it with fakes.
type homePrefixWatcher struct {
	read    func() []netip.Prefix     // the current on-link prefixes
	reapply func(ctx context.Context) // re-applies Caddy and Samba
	logf    func(prefixes []string)
}

// refresh recomputes the prefixes; on a change it updates clientip, logs once and re-applies. It reports the change.
func (w homePrefixWatcher) refresh(ctx context.Context) bool {
	if !clientip.SetLocalPrefixes(w.read()) {
		return false
	}
	if w.logf != nil {
		w.logf(clientip.LocalList())
	}
	if w.reapply != nil {
		w.reapply(ctx)
	}
	return true
}

// run refreshes every interval until ctx ends. Call refresh once before the first reconcile so the first config is right.
func (w homePrefixWatcher) run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.refresh(ctx)
		}
	}
}

// newHomePrefixWatcher wires the real parts. On the example box (fake host) there are none: its interfaces are not the box's.
func newHomePrefixWatcher(app core.App, fake bool, routes *network.Service, shareSvc *shares.Service, suiteSvc *suite.Service) homePrefixWatcher {
	read := func() []netip.Prefix {
		if !network.IPv6HomeSetting(app) {
			return nil // the admin does not count this network's IPv6 addresses as home
		}
		return clientip.LocalPrefixes(clientip.SystemInterfaces())
	}
	if fake {
		read = func() []netip.Prefix { return nil }
	}
	return homePrefixWatcher{
		read: read,
		logf: func(p []string) { app.Logger().Info("home IPv6 prefixes changed", "prefixes", p) },
		reapply: func(ctx context.Context) {
			// The same reconcile paths as every route and share change: no second writer.
			if err := routes.Reconcile(ctx, "system"); err != nil {
				app.Logger().Warn("network reconcile after home prefix change", "error", err)
			}
			// The suite apps learn the prefixes through the config push (homeNets), on its queue and retry.
			if suiteSvc != nil {
				suiteSvc.ConfigChanged()
			}
			if err := shareSvc.Reconcile(ctx, "system"); err != nil {
				app.Logger().Warn("shares after home prefix change", "error", err)
			}
		},
	}
}
