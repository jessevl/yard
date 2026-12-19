// @file localapi.go
// @description Client for tailscaled's local API on its unix socket: the status Yard shows, with the sign-in URL and the connected devices.
// Used by: Service in this package.
//
// The socket lives on the host at /run/tailscale/tailscaled.sock and reaches Yard as /host/run/tailscale/tailscaled.sock.
// It is read-only here: every change goes through the `tailscale` binary via hostexec, so it is allowlisted and
// audited. The local API answers only to its own Host header, and to root on the socket.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// DefaultSocket is tailscaled's socket as Yard sees it.
const DefaultSocket = "/host/run/tailscale/tailscaled.sock"

// ErrNoDaemon: tailscaled is not running (or not installed): its socket does not answer.
var ErrNoDaemon = errors.New("tailscaled is not running")

// Backend states tailscaled reports.
const (
	StateNeedsLogin = "NeedsLogin"
	StateRunning    = "Running"
	StateStopped    = "Stopped"
	StateStarting   = "Starting"
	StateNoState    = "NoState"
)

// Peer is one device on the tailnet, in the subset of tailscaled's JSON Yard uses.
type Peer struct {
	HostName     string    `json:"HostName"`
	DNSName      string    `json:"DNSName"`
	OS           string    `json:"OS"`
	TailscaleIPs []string  `json:"TailscaleIPs"`
	Online       bool      `json:"Online"`
	LastSeen     time.Time `json:"LastSeen"`
	ExitNode     bool      `json:"ExitNode"`
	// PrimaryRoutes are the subnet routes the tailnet's admin approved for this node; AllowedIPs list them too (home
	// domain).
	PrimaryRoutes []string `json:"PrimaryRoutes"`
	AllowedIPs    []string `json:"AllowedIPs"`
}

// Prefs is GET /localapi/v0/prefs, reduced to what Yard reads: the routes this node advertises.
type Prefs struct {
	AdvertiseRoutes []string `json:"AdvertiseRoutes"`
}

// APIStatus is GET /localapi/v0/status, reduced to what Yard reads.
type APIStatus struct {
	Version      string `json:"Version"`
	BackendState string `json:"BackendState"`
	// AuthURL is where the person signs in while the state is NeedsLogin.
	AuthURL        string `json:"AuthURL"`
	Self           *Peer  `json:"Self"`
	CurrentTailnet *struct {
		Name            string `json:"Name"`
		MagicDNSSuffix  string `json:"MagicDNSSuffix"`
		MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
	} `json:"CurrentTailnet"`
	// CertDomains are the names tailscaled may get certificates for; empty while HTTPS is off for the tailnet.
	CertDomains []string         `json:"CertDomains"`
	Peer        map[string]*Peer `json:"Peer"`
}

// LocalAPI is what Service reads from tailscaled.
type LocalAPI interface {
	Status(ctx context.Context) (APIStatus, error)
	Prefs(ctx context.Context) (Prefs, error)
}

// SocketAPI talks to tailscaled over HTTP, on a unix socket in production.
type SocketAPI struct {
	client *http.Client
	base   string
}

// NewSocketAPI returns a client for the unix socket at path.
func NewSocketAPI(path string) *SocketAPI {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	// "local-tailscaled.sock" is the host name tailscaled's local API expects; the dialer ignores it.
	return &SocketAPI{client: &http.Client{Transport: tr, Timeout: 10 * time.Second}, base: "http://local-tailscaled.sock"}
}

// Status implements LocalAPI.
func (a *SocketAPI) Status(ctx context.Context) (APIStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+"/localapi/v0/status?peers=true", nil)
	if err != nil {
		return APIStatus{}, err
	}
	req.Host = "local-tailscaled.sock"
	res, err := a.client.Do(req)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, net.ErrClosed) || isConnRefused(err) {
			return APIStatus{}, ErrNoDaemon
		}
		return APIStatus{}, fmt.Errorf("tailscaled status: %w: %v", ErrNoDaemon, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode != http.StatusOK {
		return APIStatus{}, fmt.Errorf("tailscaled status: %d %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var st APIStatus
	if err := json.Unmarshal(body, &st); err != nil {
		return APIStatus{}, fmt.Errorf("tailscaled status: %w", err)
	}
	return st, nil
}

// Prefs implements LocalAPI.
func (a *SocketAPI) Prefs(ctx context.Context) (Prefs, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+"/localapi/v0/prefs", nil)
	if err != nil {
		return Prefs{}, err
	}
	req.Host = "local-tailscaled.sock"
	res, err := a.client.Do(req)
	if err != nil {
		return Prefs{}, fmt.Errorf("tailscaled prefs: %w: %v", ErrNoDaemon, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return Prefs{}, fmt.Errorf("tailscaled prefs: %d %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var p Prefs
	if err := json.Unmarshal(body, &p); err != nil {
		return Prefs{}, fmt.Errorf("tailscaled prefs: %w", err)
	}
	return p, nil
}

func isConnRefused(err error) bool {
	return err != nil && strings.Contains(err.Error(), "connection refused")
}

// FakeAPI is a LocalAPI for tests: it answers from a sequence of statuses, the last one repeating.
type FakeAPI struct {
	mu    sync.Mutex
	seq   []APIStatus
	err   error
	calls int
	prefs Prefs
}

// SetPrefs makes Prefs return p.
func (f *FakeAPI) SetPrefs(p Prefs) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefs = p
}

// Prefs implements LocalAPI.
func (f *FakeAPI) Prefs(context.Context) (Prefs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Prefs{}, f.err
	}
	return f.prefs, nil
}

// Set makes every call return st.
func (f *FakeAPI) Set(st ...APIStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq, f.err = st, nil
}

// Fail makes every call return err (nil to stop).
func (f *FakeAPI) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// Calls reports how often Status was asked.
func (f *FakeAPI) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// Status implements LocalAPI.
func (f *FakeAPI) Status(context.Context) (APIStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return APIStatus{}, f.err
	}
	if len(f.seq) == 0 {
		return APIStatus{}, ErrNoDaemon
	}
	st := f.seq[0]
	if len(f.seq) > 1 {
		f.seq = f.seq[1:]
	}
	return st, nil
}

// NewFakeTailnet is the orchard box on the example tailnet: connected, with HTTPS on and four devices. It backs
// `YARD_HOST=fake`.
func NewFakeTailnet() *FakeAPI {
	f := &FakeAPI{}
	name := "orchard.tailnet-jelle.ts.net"
	f.Set(APIStatus{
		Version: "1.80.0", BackendState: StateRunning, CertDomains: []string{name},
		Self: &Peer{HostName: "orchard", DNSName: name + ".", OS: "linux", TailscaleIPs: []string{"100.64.0.1"}, Online: true},
		CurrentTailnet: &struct {
			Name            string `json:"Name"`
			MagicDNSSuffix  string `json:"MagicDNSSuffix"`
			MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
		}{Name: "jelle@example.com", MagicDNSSuffix: "tailnet-jelle.ts.net", MagicDNSEnabled: true},
		Peer: map[string]*Peer{
			"nodekey:a": {HostName: "jelle-macbook", DNSName: "jelle-macbook.tailnet-jelle.ts.net.", OS: "macOS", TailscaleIPs: []string{"100.64.0.2"}, Online: true},
			"nodekey:b": {HostName: "jelle-iphone", DNSName: "jelle-iphone.tailnet-jelle.ts.net.", OS: "iOS", TailscaleIPs: []string{"100.64.0.3"}, Online: true},
			"nodekey:c": {HostName: "garage-pi", DNSName: "garage-pi.tailnet-jelle.ts.net.", OS: "linux", TailscaleIPs: []string{"100.64.0.4"}, Online: false, LastSeen: time.Date(2026, 10, 24, 18, 2, 0, 0, time.UTC)},
		},
	})
	return f
}
