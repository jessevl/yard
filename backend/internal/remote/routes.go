// @file routes.go
// @description Subnet route for the home domain: advertise the box's LAN address to the tailnet as a /32 and report whether the tailnet's admin approved it.
// Used by: internal/network (home domain, through network.RouteAdvertiser), wired in internal/server.
//
// Why a /32 of the box itself: the home domain's names point at the box's LAN address, and a phone away from home can
// only reach that address if the box offers it to the tailnet. The route is one address, never the whole subnet, so
// approving it exposes nothing else on the home network. `tailscale set --advertise-routes` replaces the whole list, so
// the routes already advertised (an exit node's, a subnet the owner set up) are read first and kept.
package remote

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"yard/internal/hostexec"
	"yard/internal/network"
)

// RouteState reports whether cidr is advertised by this node and approved in the admin console.
func (s *Service) RouteState(ctx context.Context, cidr netip.Prefix) (network.RouteState, error) {
	api, err := s.opts.API.Status(ctx)
	if errors.Is(err, ErrNoDaemon) || (err == nil && api.BackendState != StateRunning) {
		return network.RouteState{}, nil
	}
	if err != nil {
		return network.RouteState{}, err
	}
	out := network.RouteState{Running: true}
	want := cidr.String()
	prefs, err := s.opts.API.Prefs(ctx)
	if err != nil {
		return out, err
	}
	out.Advertised = slices.Contains(prefs.AdvertiseRoutes, want)
	if api.Self != nil {
		out.Approved = slices.Contains(api.Self.PrimaryRoutes, want) || slices.Contains(api.Self.AllowedIPs, want)
	}
	return out, nil
}

// AdvertiseRoute adds cidr to the routes this node advertises, keeping the others.
func (s *Service) AdvertiseRoute(ctx context.Context, actor string, cidr netip.Prefix) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefs, err := s.opts.API.Prefs(ctx)
	if err != nil {
		return err
	}
	want := cidr.String()
	if slices.Contains(prefs.AdvertiseRoutes, want) {
		return nil
	}
	routes := append(slices.Clone(prefs.AdvertiseRoutes), want)
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "tailscale", Actor: actor,
		Args: []string{"set", "--advertise-routes=" + strings.Join(routes, ",")}}); err != nil {
		return fmt.Errorf("advertise %s to the tailnet: %w", want, err)
	}
	return nil
}

// WithdrawRoute removes cidr from the routes this node advertises, keeping the others.
func (s *Service) WithdrawRoute(ctx context.Context, actor string, cidr netip.Prefix) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefs, err := s.opts.API.Prefs(ctx)
	if err != nil {
		return err
	}
	drop := cidr.String()
	if !slices.Contains(prefs.AdvertiseRoutes, drop) {
		return nil
	}
	routes := slices.DeleteFunc(slices.Clone(prefs.AdvertiseRoutes), func(r string) bool { return r == drop })
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "tailscale", Actor: actor,
		Args: []string{"set", "--advertise-routes=" + strings.Join(routes, ",")}}); err != nil {
		return fmt.Errorf("withdraw %s from the tailnet: %w", drop, err)
	}
	return nil
}
