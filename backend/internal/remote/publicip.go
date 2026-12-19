// @file publicip.go
// @description The home's public IPv4 address as Tailscale sees it (`tailscale netcheck --format=json`, field GlobalV4), for the public names Yard keeps up to date.
// Used by: internal/network (through Options.TailscaleIPv4), wired in internal/server.
//
// netcheck makes Tailscale's own STUN probes, so no third party outside the tailnet's own infrastructure is asked. It is
// read-only and needs no allowlist change (the `tailscale` entry has no argument check). It answers only while
// Tailscale is connected; otherwise the caller falls back to its own lookup.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	"yard/internal/hostexec"
)

// PublicIPv4 returns the address Tailscale's netcheck reports for this box, or false when Tailscale is not running, the
// check fails or the answer is not an IPv4 address.
func (s *Service) PublicIPv4(ctx context.Context) (netip.Addr, bool) {
	api, err := s.opts.API.Status(ctx)
	if errors.Is(err, ErrNoDaemon) || err != nil || api.BackendState != StateRunning {
		return netip.Addr{}, false
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := s.opts.Exec.Run(cctx, hostexec.Cmd{Name: "tailscale", Actor: "system", Args: []string{"netcheck", "--format=json"}})
	if err != nil {
		return netip.Addr{}, false
	}
	return parseNetcheck(res.Stdout)
}

// parseNetcheck reads GlobalV4 ("203.0.113.7:41641") from netcheck's JSON.
func parseNetcheck(out []byte) (netip.Addr, bool) {
	var doc struct {
		GlobalV4 string `json:"GlobalV4"`
	}
	if err := json.Unmarshal(out, &doc); err != nil || doc.GlobalV4 == "" {
		return netip.Addr{}, false
	}
	if ap, err := netip.ParseAddrPort(doc.GlobalV4); err == nil && ap.Addr().Unmap().Is4() {
		return ap.Addr().Unmap(), true
	}
	if a, err := netip.ParseAddr(doc.GlobalV4); err == nil && a.Unmap().Is4() {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}
