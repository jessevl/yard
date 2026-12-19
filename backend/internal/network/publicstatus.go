// @file publicstatus.go
// @description What the UI shows for a public name: four stations (Name, Certificate, Router, Reachable) on every public route, and the check that opens https://<name>/ from the box (POST /api/yard/network/public/check).
// Used by: routes.go (View.PublicStatus), api.go.
//
// The stations are read from what Yard already knows (the record sync, the certificate files, the last check); listing
// routes never makes a network request. The check is the only request, and it is the person's click.
//
// Hairpin: the check runs on the box, so its request goes out to the home's public address and has to come back in through
// the router. Many routers do not allow that ("NAT loopback" or "hairpin"), so a "no" from inside is not proof that the
// forwarding is wrong. The UI offers a check from a phone on mobile data as well.
package network

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
)

// Station is one of the four lights of a public name.
type Station struct {
	// State: name "ok", "pending", "manual" or "error"; certificate "issued", "pending" or "error"; router "ok" or "unknown";
	// reachable "yes", "no" or "unknown".
	State  string `json:"state"`
	Detail string `json:"detail"`
	// Method (certificate only): "dns-01" or "http-01".
	Method string `json:"method,omitempty"`
}

// PublicStatus is a public route's four stations.
type PublicStatus struct {
	Name        Station `json:"name"`
	Certificate Station `json:"certificate"`
	Router      Station `json:"router"`
	Reachable   Station `json:"reachable"`
	// CheckedAt is when the reachability was last checked (RFC 3339), "" when never.
	CheckedAt string `json:"checkedAt"`
}

// PublicCheck is the answer of POST /api/yard/network/public/check.
type PublicCheck struct {
	Host string `json:"host"`
	// DNS: "ok" (the public name gives the home's address), "wrong" (another address) or "missing" (no answer).
	DNS string `json:"dns"`
	// Cert: "ok" (a valid certificate is held and the site answered with it), "pending" or "error".
	Cert string `json:"cert"`
	// Reachable: "yes" (something answered over TLS at the name), "no" or "unknown" (the name does not lead here, so the
	// request would say nothing).
	Reachable string `json:"reachable"`
	Detail    string `json:"detail"`
	CheckedAt string `json:"checkedAt"`
}

// publicStatus builds the stations for host from what is known; it makes no request.
func (s *Service) publicStatus(host string) *PublicStatus {
	st := &s.pub
	st.mu.Lock()
	zone, managed := st.zones[host]
	ns := st.names[host]
	check, checked := st.checks[host]
	st.mu.Unlock()
	managed = managed && zone.ok
	stored := s.loadPublicDNS()[host]
	ip := s.PublicIP(context.Background(), false, false)

	out := &PublicStatus{}
	switch {
	case !managed:
		out.Name = Station{State: "manual", Detail: "Point " + host + " at your home's public address at your DNS provider."}
		if ip.Address != "" {
			out.Name.Detail = "Point " + host + " at " + ip.Address + " at your DNS provider."
		}
	case ns.state == "error":
		out.Name = Station{State: "error", Detail: ns.err}
	case ns.state == "manual":
		out.Name = Station{State: "manual", Detail: ns.err}
	case stored.IP != "" && stored.IP == ip.Address:
		out.Name = Station{State: "ok", Detail: host + " points at " + stored.IP + "."}
	case stored.IP != "":
		out.Name = Station{State: "pending", Detail: host + " points at " + stored.IP + "; updating to the home's current address."}
	default:
		out.Name = Station{State: "pending", Detail: firstNonEmpty(ns.err, "The record is being written.")}
	}

	method := "http-01"
	if managed {
		method = "dns-01"
	}
	out.Certificate = Station{Method: method}
	if leaf, ok := s.leafOf(host); ok && leaf.NotAfter.After(s.opts.Now()) {
		out.Certificate.State, out.Certificate.Detail = "issued", "Valid until "+leaf.NotAfter.Format("2006-01-02")+"."
	} else {
		out.Certificate.State = "pending"
		out.Certificate.Detail = "The proxy is asking for the certificate."
		if method == "http-01" {
			out.Certificate.Detail = "The proxy asks for the certificate over port 80, which needs your router's forwarding."
		}
		if checked && check.Cert == "error" {
			out.Certificate.State, out.Certificate.Detail = "error", check.Detail
		}
	}

	out.Router = Station{State: "unknown", Detail: "Not known until a check from outside gets through."}
	out.Reachable = Station{State: "unknown", Detail: "Not checked yet."}
	if checked {
		out.CheckedAt = check.CheckedAt
		out.Reachable = Station{State: check.Reachable, Detail: check.Detail}
		if check.Reachable == "yes" {
			out.Router = Station{State: "ok", Detail: "The name answered from the internet side."}
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// probeClient is the client the check uses: certificates are verified, redirects are not followed, the wait is short.
func (s *Service) probeClient() *http.Client {
	if s.opts.Probe != nil {
		return s.opts.Probe
	}
	return &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// CheckPublic runs the reachability check for one public name. host must be a name that faces the internet now
// (ErrInvalid otherwise), so the box is never made to open an address a person typed.
func (s *Service) CheckPublic(ctx context.Context, host string) (PublicCheck, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	known := false
	for _, n := range s.publicNames() {
		known = known || n.Host == host
	}
	if !known {
		return PublicCheck{}, invalid("%q is not one of your public names", host)
	}
	out := PublicCheck{Host: host, CheckedAt: s.opts.Now().UTC().Format(time.RFC3339)}

	// DNS: what the internet answers for the name against the home's address.
	ip := s.PublicIP(ctx, true, false)
	lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	addrs, _ := s.opts.Resolver.LookupA(lctx, host, true)
	cancel()
	switch {
	case len(addrs) == 0:
		out.DNS = "missing"
	case ip.Address == "":
		out.DNS = "ok" // nothing to compare with: an answer is all that can be said
	default:
		out.DNS = "wrong"
		want, _ := netip.ParseAddr(ip.Address)
		for _, a := range addrs {
			if a == want {
				out.DNS = "ok"
			}
		}
	}

	// Certificate and reachability: open https://<name>/ like a visitor.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return PublicCheck{}, err
	}
	req.Header.Set("User-Agent", "yard")
	res, rerr := s.probeClient().Do(req)
	if rerr == nil {
		res.Body.Close()
	}
	reached, certBad := classifyProbe(rerr)
	_, heldCert := s.leafOf(host)
	switch {
	case rerr == nil:
		out.Cert = "ok"
	case certBad:
		out.Cert = "error"
	case reached:
		out.Cert = "pending" // the proxy answered the handshake but has no certificate yet
	case heldCert:
		out.Cert = "ok"
	default:
		out.Cert = "pending"
	}
	switch {
	case out.DNS != "ok":
		out.Reachable = "unknown"
	case reached || rerr == nil:
		out.Reachable = "yes"
	default:
		out.Reachable = "no"
	}
	out.Detail = checkDetail(out, rerr)
	s.pub.mu.Lock()
	if s.pub.checks == nil {
		s.pub.checks = map[string]PublicCheck{}
	}
	s.pub.checks[host] = out
	s.pub.mu.Unlock()
	return out, nil
}

// classifyProbe tells a request that never got to a TLS server (no route, refused, timed out) from one that did.
// reached: a TLS handshake was attempted with a server at the address. certBad: the certificate was refused.
func classifyProbe(err error) (reached, certBad bool) {
	if err == nil {
		return true, false
	}
	var (
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
		hostErr x509.HostnameError
		record  tls.RecordHeaderError
		verify  *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &hostErr), errors.As(err, &verify):
		return true, true
	case errors.As(err, &record):
		return true, false
	}
	// The proxy has no certificate for the name yet and ends the handshake with an alert.
	return strings.Contains(err.Error(), "tls:"), false
}

func checkDetail(c PublicCheck, err error) string {
	hairpin := " Some routers do not let the box open its own public address, so a \"no\" from inside is not proof: check from a phone on mobile data."
	switch {
	case c.DNS == "missing":
		return "The name has no address on the internet yet. A new record can take a few minutes to appear."
	case c.DNS == "wrong":
		return "The name points at another address than your home's. Its record may still be updating."
	case c.Reachable == "yes" && c.Cert == "ok":
		return "The name answered over HTTPS with a valid certificate."
	case c.Reachable == "yes" && c.Cert == "error":
		return "Something answered at the name, but its certificate is not valid: " + errText(err)
	case c.Reachable == "yes":
		return "Something answered at the name, but the proxy has no certificate for it yet."
	case c.Reachable == "no":
		return "Nothing answered at the name from here (" + errText(err) + ")." + hairpin
	}
	return "Not checked."
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return fmt.Sprint(ue.Unwrap())
	}
	return err.Error()
}

func (s *Service) publicCheckHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var b struct {
		Host string `json:"host"`
	}
	if err := e.BindBody(&b); err != nil {
		return e.BadRequestError("Send {\"host\"}.", nil)
	}
	out, err := s.CheckPublic(e.Request.Context(), b.Host)
	if err != nil {
		return failure(e, err)
	}
	return e.JSON(http.StatusOK, out)
}
