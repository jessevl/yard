// @file tailscale.go
// @description Tailscale on the host: install from its apt repository on request, sign in through `tailscale up` and the auth URL, status and devices from the local API, and the *.ts.net certificate for the proxy.
// Used by: internal/server (wiring), internal/network (TailnetSource).
//
// Everything that changes the host goes through the gateways: `apt-get` and `tailscale` through hostexec (both on the
// allowlist with their reason), the apt repository files through hostfs, and the service start through sysbus. The
// local API socket is only read.
//
// Certificates. A tailnet issues one certificate per machine name (<machine>.<tailnet>.ts.net), not wildcards, so the
// proxy serves Yard itself on that name. Routes with the Tailnet way in are reachable from tailnet addresses on
// their regular names for devices that resolve them (the access rule in the Caddy config); per-app *.ts.net names would
// need one node per app and are not offered.
package remote

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/network"
	"yard/internal/sysbus"
)

// Unit is tailscaled's systemd unit.
const Unit = "tailscaled.service"

// Files are the host files Service reads and writes (hostfs.FS in production).
type Files interface {
	ReadFile(hostPath string) ([]byte, error)
	WriteFile(actor, hostPath string, data []byte, mode fs.FileMode, owner *hostfs.Owner) error
}

// Starter runs a long job (jobs.Runner in production).
type Starter interface {
	Start(actor, kind, resource string, fn jobs.Func) (*jobs.Job, error)
}

// Options are Service's collaborators. Exec, Bus, Files, API, Jobs and CertDir are required.
type Options struct {
	Exec  hostexec.Runner
	Bus   sysbus.Bus
	Files Files
	API   LocalAPI
	Jobs  Starter
	// CertDir is where `tailscale cert` writes, as a host path that is the same inside Yard, and
	// CertDirInProxy is the same directory as the proxy container sees it.
	CertDir        string
	CertDirInProxy string
	// Fetch downloads the repository key; nil uses an HTTPS client with a timeout.
	Fetch func(ctx context.Context, url string) ([]byte, error)
	// OnCertChange is called after a certificate was issued or renewed, so the proxy config is rebuilt.
	OnCertChange func(actor string)
	// PollEvery is how often login waits for the auth URL (default 500 ms).
	PollEvery time.Duration
	// LoginWait is how long login looks for the URL (default 10 s).
	LoginWait time.Duration
	Now       func() time.Time
}

// Service manages Tailscale.
type Service struct {
	opts Options
	mu   sync.Mutex // one install, login or cert run at a time
}

// New returns a Service.
func New(opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.PollEvery == 0 {
		opts.PollEvery = 500 * time.Millisecond
	}
	if opts.LoginWait == 0 {
		opts.LoginWait = 10 * time.Second
	}
	if opts.Fetch == nil {
		opts.Fetch = fetchHTTPS
	}
	return &Service{opts: opts}
}

func fetchHTTPS(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}

// Errors the handlers map to statuses.
var (
	// ErrNotInstalled: Tailscale is not installed on the host.
	ErrNotInstalled = errors.New("Tailscale is not installed")
	// ErrNotConnected: the box is not signed in to a tailnet.
	ErrNotConnected = errors.New("this box is not connected to a tailnet")
	// ErrUnsupported: the host's distribution has no Tailscale package repository Yard knows.
	ErrUnsupported = errors.New("this distribution is not supported")
)

// Device is one machine on the tailnet.
type Device struct {
	Name     string    `json:"name"`
	DNSName  string    `json:"dnsName"`
	OS       string    `json:"os"`
	IPs      []string  `json:"ips"`
	Online   bool      `json:"online"`
	LastSeen time.Time `json:"lastSeen"`
	Self     bool      `json:"self"`
}

// Status is what the Tailscale card in the network page shows.
type Status struct {
	Installed bool `json:"installed"`
	// State is tailscaled's: NeedsLogin, Running, Stopped, Starting; "NotRunning" when the daemon does not answer.
	State string `json:"state"`
	// AuthURL is where to sign in, while State is NeedsLogin.
	AuthURL string `json:"authURL"`
	// Tailnet is the tailnet's name ("jelle@example.com" or "example.org").
	Tailnet string `json:"tailnet"`
	// Name is this box's name on the tailnet ("orchard.tail1234.ts.net"), "" until connected.
	Name string `json:"name"`
	// HTTPS says whether the tailnet may issue certificates (HTTPS turned on in the admin console).
	HTTPS bool `json:"https"`
	// CertReady: Yard has a certificate for Name that the proxy serves.
	CertReady bool     `json:"certReady"`
	Devices   []Device `json:"devices"`
}

// Status reads Tailscale's state.
func (s *Service) Status(ctx context.Context) (Status, error) {
	unit, err := s.opts.Bus.UnitStatus(ctx, Unit)
	if err != nil {
		return Status{}, err
	}
	st := Status{Installed: unit.LoadState == "loaded", Devices: []Device{}}
	if !st.Installed {
		st.State = "NotInstalled"
		return st, nil
	}
	api, err := s.opts.API.Status(ctx)
	if errors.Is(err, ErrNoDaemon) {
		st.State = "NotRunning"
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.State, st.AuthURL = api.BackendState, api.AuthURL
	if api.CurrentTailnet != nil {
		st.Tailnet = api.CurrentTailnet.Name
	}
	if api.Self != nil {
		st.Name = trimDot(api.Self.DNSName)
		st.Devices = append(st.Devices, device(api.Self, true))
	}
	st.HTTPS = st.Name != "" && contains(api.CertDomains, st.Name)
	peers := make([]Device, 0, len(api.Peer))
	for _, p := range api.Peer {
		peers = append(peers, device(p, false))
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].Name < peers[j].Name })
	st.Devices = append(st.Devices, peers...)
	if st.Name != "" {
		_, st.CertReady = s.certFiles(st.Name)
	}
	return st, nil
}

func device(p *Peer, self bool) Device {
	return Device{Name: p.HostName, DNSName: trimDot(p.DNSName), OS: p.OS, IPs: append([]string{}, p.TailscaleIPs...), Online: p.Online || self, LastSeen: p.LastSeen, Self: self}
}

func trimDot(s string) string { return strings.TrimSuffix(s, ".") }

func contains(list []string, s string) bool {
	for _, x := range list {
		if trimDot(x) == s {
			return true
		}
	}
	return false
}

// --- install ---

var (
	osIDPattern       = regexp.MustCompile(`^(ubuntu|debian)$`)
	osCodenamePattern = regexp.MustCompile(`^[a-z][a-z0-9]{1,30}$`)
)

// osRelease reads the host's distribution id and codename from /etc/os-release.
func (s *Service) osRelease() (id, codename string, err error) {
	b, err := s.opts.Files.ReadFile("/etc/os-release")
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			id = v
		case "VERSION_CODENAME":
			codename = v
		}
	}
	if !osIDPattern.MatchString(id) || !osCodenamePattern.MatchString(codename) {
		return "", "", fmt.Errorf("%w: %q %q (Ubuntu and Debian only)", ErrUnsupported, id, codename)
	}
	return id, codename, nil
}

const (
	keyringPath = "/usr/share/keyrings/tailscale-archive-keyring.gpg"
	listPath    = "/etc/apt/sources.list.d/tailscale.list"
)

// Install starts the install job and returns it. The job adds Tailscale's apt repository, installs the package and
// starts tailscaled; running it again on a box that has Tailscale does nothing.
func (s *Service) Install(actor string) (*jobs.Job, error) {
	return s.opts.Jobs.Start(actor, "tailscale.install", "host:apt", func(ctx context.Context, j *jobs.Job) error {
		return s.install(ctx, actor, j)
	})
}

func (s *Service) install(ctx context.Context, actor string, j *jobs.Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, err := s.opts.Bus.UnitStatus(ctx, Unit); err == nil && u.LoadState == "loaded" {
		j.Logf("Tailscale is already installed.")
		j.Progress(100, "Already installed")
		return nil
	}
	id, codename, err := s.osRelease()
	if err != nil {
		return err
	}
	j.Progress(10, "Adding Tailscale's package repository")
	base := fmt.Sprintf("https://pkgs.tailscale.com/stable/%s", id)
	j.Logf("Downloading the repository key from %s/%s.noarmor.gpg", base, codename)
	key, err := s.opts.Fetch(ctx, fmt.Sprintf("%s/%s.noarmor.gpg", base, codename))
	if err != nil {
		return fmt.Errorf("download the Tailscale repository key: %w", err)
	}
	if len(key) < 100 {
		return fmt.Errorf("the Tailscale repository key is %d bytes; refusing it", len(key))
	}
	if err := s.opts.Files.WriteFile(actor, keyringPath, key, 0o644, nil); err != nil {
		return err
	}
	line := fmt.Sprintf("deb [signed-by=%s] %s %s main\n", keyringPath, base, codename)
	if err := s.opts.Files.WriteFile(actor, listPath, []byte(line), 0o644, nil); err != nil {
		return err
	}
	env := []string{"DEBIAN_FRONTEND=noninteractive"}
	j.Progress(30, "Reading the package list")
	// Only Tailscale's list is refreshed, so a broken repository elsewhere on the box cannot fail this install.
	if err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env, Args: []string{
		"update", "-o", "Dir::Etc::sourcelist=sources.list.d/tailscale.list", "-o", "Dir::Etc::sourceparts=-", "-o", "APT::Get::List-Cleanup=0"}}); err != nil {
		return err
	}
	j.Progress(50, "Installing Tailscale")
	if err := s.run(ctx, j, hostexec.Cmd{Name: "apt-get", Actor: actor, Env: env, Args: []string{"install", "-y", "tailscale"}}); err != nil {
		return err
	}
	j.Progress(90, "Starting tailscaled")
	if err := s.opts.Bus.StartUnit(ctx, actor, Unit); err != nil {
		return err
	}
	j.Progress(100, "Installed")
	return nil
}

// run executes a command and copies its output to the job log.
func (s *Service) run(ctx context.Context, j *jobs.Job, c hostexec.Cmd) error {
	j.Logf("$ %s", c.Line())
	res, err := s.opts.Exec.Run(ctx, c)
	if out := strings.TrimSpace(string(res.Stdout)); out != "" {
		j.Logf("%s", tail(out, 4000))
	}
	if out := strings.TrimSpace(string(res.Stderr)); out != "" {
		j.Logf("%s", tail(out, 4000))
	}
	return err
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

// --- login ---

// LoginResult says what to do next: open AuthURL, or nothing when the box is already connected.
type LoginResult struct {
	AuthURL string `json:"authURL"`
	State   string `json:"state"`
}

// Login starts the sign-in and returns the URL the person opens. It runs `tailscale up` with a short timeout, which
// asks tailscaled to log in and prints the URL, then reads the URL from the local API.
func (s *Service) Login(ctx context.Context, actor string) (LoginResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.opts.Bus.UnitStatus(ctx, Unit)
	if err != nil || u.LoadState != "loaded" {
		return LoginResult{}, ErrNotInstalled
	}
	if u.ActiveState != "active" {
		if err := s.opts.Bus.StartUnit(ctx, actor, Unit); err != nil {
			return LoginResult{}, err
		}
	}
	// `tailscale up` exits non-zero when the timeout passes before sign-in finished; that is the normal case here.
	_, err = s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "tailscale", Actor: actor, Args: []string{"up", "--timeout=3s"}})
	var exit *hostexec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return LoginResult{}, err
	}
	// The URL arrives a moment after tailscaled starts the login: look for it for about ten seconds.
	maxPolls := int(s.opts.LoginWait / s.opts.PollEvery)
	for poll := 0; ; poll++ {
		st, err := s.opts.API.Status(ctx)
		switch {
		case err == nil && st.BackendState == StateRunning:
			return LoginResult{State: st.BackendState}, nil
		case err == nil && st.AuthURL != "":
			return LoginResult{AuthURL: st.AuthURL, State: st.BackendState}, nil
		case err != nil && !errors.Is(err, ErrNoDaemon):
			return LoginResult{}, err
		}
		if poll >= maxPolls {
			return LoginResult{}, fmt.Errorf("Tailscale did not offer a sign-in link in time; try again")
		}
		select {
		case <-ctx.Done():
			return LoginResult{}, ctx.Err()
		case <-time.After(s.opts.PollEvery):
		}
	}
}

// Logout signs the box out of its tailnet.
func (s *Service) Logout(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "tailscale", Actor: actor, Args: []string{"logout"}})
	return err
}

// --- certificates ---

// renewBefore is how long before expiry a certificate is renewed; tailnet certificates last 90 days.
const renewBefore = 30 * 24 * time.Hour

func (s *Service) certFiles(name string) (network.Cert, bool) {
	host := filepath.Join(s.opts.CertDir, name)
	cert := network.Cert{Host: name, CertFile: s.opts.CertDirInProxy + "/" + name + ".crt", KeyFile: s.opts.CertDirInProxy + "/" + name + ".key"}
	data, err := os.ReadFile(host + ".crt")
	if err != nil {
		return cert, false
	}
	if _, err := os.Stat(host + ".key"); err != nil {
		return cert, false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return cert, false
	}
	c, err := x509.ParseCertificate(block.Bytes)
	return cert, err == nil && s.opts.Now().Before(c.NotAfter)
}

func (s *Service) certExpiresSoon(name string) bool {
	data, err := os.ReadFile(filepath.Join(s.opts.CertDir, name+".crt"))
	if err != nil {
		return true
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return true
	}
	c, err := x509.ParseCertificate(block.Bytes)
	return err != nil || s.opts.Now().Add(renewBefore).After(c.NotAfter)
}

// EnsureCert gets or renews the certificate for this box's tailnet name with `tailscale cert`. It does nothing while
// the current certificate has more than 30 days left. The error names the usual cause: HTTPS not turned on.
func (s *Service) EnsureCert(ctx context.Context, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	api, err := s.opts.API.Status(ctx)
	if err != nil {
		return err
	}
	if api.BackendState != StateRunning || api.Self == nil {
		return ErrNotConnected
	}
	name := trimDot(api.Self.DNSName)
	if !contains(api.CertDomains, name) {
		return fmt.Errorf("HTTPS certificates are not turned on for your tailnet: enable HTTPS on the DNS page of the Tailscale admin console")
	}
	if !s.certExpiresSoon(name) {
		return nil
	}
	if err := os.MkdirAll(s.opts.CertDir, 0o755); err != nil {
		return fmt.Errorf("certificate directory: %w", err)
	}
	if _, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "tailscale", Actor: actor, Args: []string{
		"cert", "--cert-file", filepath.Join(s.opts.CertDir, name+".crt"), "--key-file", filepath.Join(s.opts.CertDir, name+".key"), name}}); err != nil {
		return err
	}
	if s.opts.OnCertChange != nil {
		s.opts.OnCertChange(actor)
	}
	return nil
}

// Source is the network package's TailnetSource: this box's tailnet name and the certificate for it, or nothing
// while Tailscale is not connected or has no certificate yet.
func (s *Service) Source(ctx context.Context) (string, []network.Cert) {
	api, err := s.opts.API.Status(ctx)
	if err != nil || api.BackendState != StateRunning || api.Self == nil {
		return "", nil
	}
	name := trimDot(api.Self.DNSName)
	cert, ok := s.certFiles(name)
	if !ok || !network.IsTailnetName(name) {
		return "", nil
	}
	return name, []network.Cert{cert}
}

// Maintain keeps the certificate fresh: it checks now and then every interval until ctx ends. Failures are returned
// to onErr (the usual one, HTTPS off, is not worth more than a log line).
func (s *Service) Maintain(ctx context.Context, every time.Duration, onErr func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.EnsureCert(ctx, "system"); err != nil && !errors.Is(err, ErrNotConnected) && !errors.Is(err, ErrNoDaemon) && onErr != nil {
			onErr(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
