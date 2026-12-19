// @file publicip.go
// @description The home's public IPv4 address: from Tailscale's own check when it runs, else one HTTPS lookup at a URL the admin can see and change, else a fixed address typed in. Endpoints GET and PUT /api/yard/network/public-ip.
// Used by: publicdns.go (the A records), publicstatus.go (checks), api.go.
//
// One lookup, at a service the person can read in the settings (default ifconfig.co, EU-run, a plain-text answer). It
// happens only when a public name needs the address (or the person asks), at most every ten minutes, and the answer
// must be a public IPv4 address, so a captive portal's or an error page's text is never written into DNS.
package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/auth"
)

// DefaultIPLookupURL answers with the caller's address as plain text.
const DefaultIPLookupURL = "https://ifconfig.co/ip"

// ipCacheTTL is how long a learned address is trusted before it is learned again.
const ipCacheTTL = 10 * time.Minute

// Sources of the public address.
const (
	IPSourceTailscale = "tailscale"
	IPSourceLookup    = "lookup"
	IPSourceManual    = "manual"
)

// PublicIPInfo is the public address and where it comes from (GET /api/yard/network/public-ip).
type PublicIPInfo struct {
	// Address is the public IPv4 address, "" while it is not known (nothing needed it yet, or every source failed).
	Address string `json:"address"`
	// Source is "tailscale", "lookup" or "manual"; "" while Address is.
	Source string `json:"source"`
	// LookupURL is the URL the lookup uses (the default when none is set); DefaultLookupURL is that default.
	LookupURL        string `json:"lookupUrl"`
	DefaultLookupURL string `json:"defaultLookupUrl"`
	// Manual is the fixed address the admin typed, "" when Yard learns it.
	Manual string `json:"manual"`
	// CheckedAt is when the address was learned (RFC 3339), "" when never.
	CheckedAt string `json:"checkedAt"`
	// Error is why the last attempt failed, "" otherwise.
	Error string `json:"error"`
}

// publicIPState is what the service learned; not stored, relearned after a restart.
type publicIPState struct {
	mu     sync.Mutex
	addr   netip.Addr
	source string
	at     time.Time
	err    string
	url    string // the lookup URL the answer was learned with
}

// isPublicIPv4 reports whether a is an IPv4 address the internet can reach: not private, loopback, link-local, CGNAT
// (the tailnet's), multicast or unspecified.
func isPublicIPv4(a netip.Addr) bool {
	a = a.Unmap()
	return a.Is4() && !a.IsUnspecified() && !a.IsMulticast() && IsPublic(a.String())
}

// publicIPSettings reads the two settings.
func (s *Service) publicIPSettings() (lookupURL, manual string) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return DefaultIPLookupURL, ""
	}
	lookupURL = strings.TrimSpace(rec.GetString("publicIPURL"))
	if lookupURL == "" {
		lookupURL = DefaultIPLookupURL
	}
	return lookupURL, strings.TrimSpace(rec.GetString("publicIPManual"))
}

// PublicIP reports the public address. It learns it (at most every ten minutes, always when force) only when learn is
// true; otherwise it returns what is known, so reading the setting never makes a request by itself.
func (s *Service) PublicIP(ctx context.Context, learn, force bool) PublicIPInfo {
	lookupURL, manual := s.publicIPSettings()
	info := PublicIPInfo{LookupURL: lookupURL, DefaultLookupURL: DefaultIPLookupURL, Manual: manual}
	if manual != "" {
		if a, err := netip.ParseAddr(manual); err == nil && isPublicIPv4(a) {
			info.Address, info.Source, info.CheckedAt = a.String(), IPSourceManual, s.opts.Now().UTC().Format(time.RFC3339)
			return info
		}
		info.Error = "the fixed address is not a public IPv4 address"
	}
	st := &s.pubIP
	now := s.opts.Now()
	st.mu.Lock()
	fresh := st.addr.IsValid() && st.url == lookupURL && now.Sub(st.at) < ipCacheTTL
	st.mu.Unlock()
	if learn && (force || !fresh) {
		// No lock while Tailscale and the lookup answer: readers of the cached value must not wait for the network.
		addr, source, err := s.learnIP(ctx, lookupURL)
		st.mu.Lock()
		switch {
		case err == nil:
			st.addr, st.source, st.at, st.err, st.url = addr, source, now, "", lookupURL
		default:
			// Keep the address learned before (a short outage must not stop the records), and say why.
			st.err = err.Error()
			if st.url != lookupURL {
				st.addr, st.source = netip.Addr{}, ""
			}
		}
		st.mu.Unlock()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.addr.IsValid() {
		info.Address, info.Source, info.CheckedAt = st.addr.String(), st.source, st.at.UTC().Format(time.RFC3339)
	}
	if info.Error == "" {
		info.Error = st.err
	}
	return info
}

// learnIP asks Tailscale, then the lookup URL.
func (s *Service) learnIP(ctx context.Context, lookupURL string) (netip.Addr, string, error) {
	if s.opts.TailscaleIPv4 != nil {
		if a, ok := s.opts.TailscaleIPv4(ctx); ok && isPublicIPv4(a) {
			return a.Unmap(), IPSourceTailscale, nil
		}
	}
	a, err := s.lookupIP(ctx, lookupURL)
	if err != nil {
		return netip.Addr{}, "", err
	}
	return a, IPSourceLookup, nil
}

// lookupIP makes the one HTTPS request.
func (s *Service) lookupIP(ctx context.Context, lookupURL string) (netip.Addr, error) {
	client := s.opts.HTTP
	if client == nil {
		client = publicOnlyClient()
	}
	// Redirects may only stay on HTTPS: a lookup service must not bounce the box to a plain HTTP address.
	c := *client
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 3 {
			return errors.New("the lookup was redirected somewhere it may not go")
		}
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, lookupURL, nil)
	if err != nil {
		return netip.Addr{}, err
	}
	req.Header.Set("Accept", "text/plain")
	req.Header.Set("User-Agent", "yard")
	res, err := c.Do(req)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("ask %s for the public address: %w", req.URL.Host, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return netip.Addr{}, fmt.Errorf("%s answered %d", req.URL.Host, res.StatusCode)
	}
	body, _ := io.ReadAll(io.LimitReader(res.Body, 128))
	a, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	if err != nil || !isPublicIPv4(a) {
		return netip.Addr{}, fmt.Errorf("%s did not answer with a public IPv4 address", req.URL.Host)
	}
	return a.Unmap(), nil
}

// publicOnlyClient is the lookup's HTTP client: its dialer refuses any address that is not public, checked on the
// address actually dialed, so a name that resolves to a private or loopback address, a redirect and a DNS change between
// the check and the connection all end the same way (SSRF).
func publicOnlyClient() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		a, err := netip.ParseAddr(host)
		if err != nil || !dialable(a) {
			return fmt.Errorf("%s is not a public address", host)
		}
		return nil
	}}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second}}
}

// dialable reports whether a is a public unicast address: not loopback, private (RFC 1918, unique-local), link-local,
// CGNAT (100.64.0.0/10), multicast or unspecified.
func dialable(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	switch {
	case !a.IsValid(), a.IsUnspecified(), a.IsLoopback(), a.IsPrivate(), a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(), a.IsMulticast(), a.IsInterfaceLocalMulticast():
		return false
	case netip.MustParsePrefix("100.64.0.0/10").Contains(a):
		return false
	}
	return IsPublic(a.String())
}

// validLookupURL accepts an https URL with a host name or a public address, never a private or local one.
func validLookupURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return invalid("the lookup address must be an https:// URL")
	}
	host := u.Hostname()
	if a, err := netip.ParseAddr(host); err == nil {
		if !IsPublic(a.String()) {
			return invalid("the lookup address must not be on your own network")
		}
	} else if IsLocalName(host) || !strings.Contains(host, ".") {
		return invalid("the lookup address must be a public name")
	}
	return nil
}

// SetPublicIP saves the lookup URL ("" = the default) and the fixed address ("" = learn it), forgets what was learned and
// brings the DNS records up to date.
func (s *Service) SetPublicIP(ctx context.Context, actor, lookupURL, manual string) (PublicIPInfo, error) {
	lookupURL, manual = strings.TrimSpace(lookupURL), strings.TrimSpace(manual)
	if lookupURL == DefaultIPLookupURL {
		lookupURL = ""
	}
	if lookupURL != "" {
		if err := validLookupURL(lookupURL); err != nil {
			return PublicIPInfo{}, err
		}
	}
	if manual != "" {
		if a, err := netip.ParseAddr(manual); err != nil || !isPublicIPv4(a) {
			return PublicIPInfo{}, invalid("%q is not a public IPv4 address", manual)
		}
	}
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return PublicIPInfo{}, fmt.Errorf("settings: %w", err)
	}
	rec.Set("publicIPURL", lookupURL)
	rec.Set("publicIPManual", manual)
	if err := s.app.Save(rec); err != nil {
		return PublicIPInfo{}, fmt.Errorf("save settings: %w", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "network.publicIP", Target: lookupURL,
		Detail: map[string]any{"manual": manual != ""}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", "network.publicIP", "error", err)
	}
	s.pubIP.mu.Lock()
	s.pubIP.addr, s.pubIP.source, s.pubIP.err = netip.Addr{}, "", ""
	s.pubIP.mu.Unlock()
	s.syncPublic(ctx, actor, true)
	return s.PublicIP(ctx, s.hasPublicNames(), false), nil
}

func (s *Service) publicIPGetHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	refresh := e.Request.URL.Query().Get("refresh") == "1"
	return e.JSON(http.StatusOK, map[string]any{"publicIp": s.PublicIP(e.Request.Context(), refresh, refresh)})
}

func (s *Service) publicIPPutHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b struct {
		LookupURL string `json:"lookupUrl"`
		Manual    string `json:"manual"`
	}
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"lookupUrl\", \"manual\"}.", nil)
	}
	out, err := s.SetPublicIP(e.Request.Context(), audit.UserActor(e.Auth), b.LookupURL, b.Manual)
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"publicIp": out})
}
