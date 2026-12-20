// @file fake.go
// @description Compass on the example box (YARD_HOST=fake): an image that downloads in about twenty seconds, a pretend container that `docker compose up` starts and `down` stops, an admin token made by "exec", and an API whose models download and load over about two minutes the first time (seconds after that), so Settings, Compass can be seen off, loading and ready. It keeps the app networks made and the ones Compass joined, and lists each token's fingerprint as the proposed GET /v1/tokens does.
// Used by: internal/server (wiring on the example box).
package compass

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

// FakeBox is the example box's Compass: engine, exec, runner and API in one.
type FakeBox struct {
	mu         sync.Mutex
	now        func() time.Time
	running    bool
	started    time.Time
	downloaded bool
	tokens     map[string]fakeToken
	// networks are the app networks made; joined those Compass's container is on.
	networks map[string]bool
	joined   map[string]bool
	// origin is when the example's Compass has been counting since (days before Yard started); cardReady says it
	// runs on the card; realBase and realAdmin point at a real Compass (fake_metrics.go).
	origin              time.Time
	cardReady           bool
	realBase, realAdmin string
	// images are the images this box has fetched.
	images map[string]bool
}

// FakePullTime is how long the example box takes to download Compass's image; unpacking takes a quarter more. Tests
// that start Compass there shorten it.
var FakePullTime = 16 * time.Second

type fakeToken struct {
	app   string
	admin bool
	used  time.Time
}

// NewFakeBox returns the example box's Compass.
func NewFakeBox(now func() time.Time) *FakeBox {
	if now == nil {
		now = time.Now
	}
	return &FakeBox{now: now, tokens: map[string]fakeToken{}, networks: map[string]bool{}, joined: map[string]bool{}, images: map[string]bool{},
		origin: now().Add(-76 * time.Hour).Truncate(time.Hour)}
}

// Runner answers `docker compose` for Compass's project.
func (f *FakeBox) Runner() hostexec.Runner { return fakeRunner{f} }

type fakeRunner struct{ f *FakeBox }

func (r fakeRunner) Run(_ context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	f := r.f
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case len(c.Args) == 6 && c.Args[0] == "network" && c.Args[1] == "connect":
		if !f.networks[c.Args[4]] {
			return hostexec.Result{ExitCode: 1, Stderr: []byte("network " + c.Args[4] + " not found\n")}, nil
		}
		f.joined[c.Args[4]] = true
	case len(c.Args) == 4 && c.Args[0] == "network" && c.Args[1] == "disconnect":
		delete(f.joined, c.Args[2])
	case slices.Contains(c.Args, "up"):
		onCard := f.cardReady
		if i := slices.Index(c.Args, "-f"); i >= 0 && i+1 < len(c.Args) {
			if b, err := os.ReadFile(c.Args[i+1]); err == nil {
				onCard = strings.Contains(string(b), "driver: nvidia")
			}
		}
		if !f.running || onCard != f.cardReady {
			f.cardReady = onCard
			// A new container: only its own network.
			f.running, f.started, f.joined = true, f.now(), map[string]bool{}
		}
	case slices.Contains(c.Args, "down"):
		f.running, f.joined = false, map[string]bool{}
		if f.loadingAt(f.now()) == nil {
			f.downloaded = true
		}
	}
	return hostexec.Result{}, nil
}

// GPU is a card that is usable once CardReady was called (tests; the example box has its own, fakehost.Graphics).
func (f *FakeBox) GPU(context.Context) GPU {
	f.mu.Lock()
	defer f.mu.Unlock()
	return GPU{Present: true, Name: "NVIDIA RTX A2000 12GB", Usable: f.cardReady}
}

// Usage grows with the downloads.
func (f *FakeBox) Usage(string) (int64, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running && !f.downloaded {
		return 0, 0
	}
	total := int64(4_800_000_000)
	if l := f.loadingAt(f.now()); l != nil {
		var done float64
		for _, x := range l {
			if x.Stage == "download" {
				done += 1 - x.Progress
			}
		}
		return total - int64(done*float64(total)/3), 0
	}
	return total, 38_000_000
}

// Info implements Engine.
func (f *FakeBox) Info(context.Context) (docker.Info, error) {
	return docker.Info{}, nil
}

// Inspect implements Engine.
func (f *FakeBox) Inspect(_ context.Context, id string) (docker.ContainerDetails, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var d docker.ContainerDetails
	if id != ContainerName || !f.running {
		return d, docker.ErrNotFound
	}
	d.State.Running = true
	d.NetworkSettings.Networks = map[string]docker.EndpointSettings{OwnNetwork: {IPAddress: "172.30.0.2"}}
	for n := range f.joined {
		d.NetworkSettings.Networks[n] = docker.EndpointSettings{IPAddress: "172.31.0.2"}
	}
	return d, nil
}

// CreateNetwork implements Engine.
func (f *FakeBox) CreateNetwork(_ context.Context, name string, _ map[string]string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks[name] = true
	return "net-" + name, nil
}

// RemoveNetwork implements Engine. A network Compass is still on is refused, as Docker does.
func (f *FakeBox) RemoveNetwork(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.networks[name] {
		return docker.ErrNotFound
	}
	if f.joined[name] {
		return fmt.Errorf("network %s has active endpoints", name)
	}
	delete(f.networks, name)
	return nil
}

// Networks implements Engine.
func (f *FakeBox) Networks(context.Context) ([]docker.Network, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []docker.Network{}
	for n := range f.networks {
		out = append(out, docker.Network{Name: n})
	}
	slices.SortFunc(out, func(a, b docker.Network) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Joined lists the app networks Compass is on (tests).
func (f *FakeBox) Joined() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for n := range f.joined {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// HasNetwork reports whether the network exists (tests).
func (f *FakeBox) HasNetwork(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.networks[name]
}

// RemoveImage implements Engine.
func (f *FakeBox) RemoveImage(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.images, ref)
	f.downloaded = false
	return nil
}

// InspectImageRaw implements Images.
func (f *FakeBox) InspectImageRaw(_ context.Context, ref string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.images[ref] {
		return nil, docker.ErrNotFound
	}
	return []byte("{}"), nil
}

// PullLayers implements Images: the layers download side by side and are unpacked one after the other, as the engine
// does it. The card's image is the larger one.
func (f *FakeBox) PullLayers(ctx context.Context, name, tag string, _ *docker.RegistryAuth, progress func(docker.LayerProgress)) error {
	sizes := []int64{130_000_000, 62_000_000, 41_000_000, 9_000_000}
	if strings.HasSuffix(tag, "-cuda") {
		sizes = []int64{1_240_000_000, 520_000_000, 190_000_000, 41_000_000}
	}
	id := func(i int) string { return strings.Repeat(string(rune('a'+i)), 12) }
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(FakePullTime / 64):
			return nil
		}
	}
	for step := range 65 {
		for i, n := range sizes {
			progress(docker.LayerProgress{ID: id(i), Status: "Downloading", Current: min(n, n*int64(step)*int64(i+2)/128), Total: n})
		}
		if err := wait(); err != nil {
			return err
		}
	}
	for i := range sizes {
		for range 4 {
			progress(docker.LayerProgress{ID: id(i), Status: "Extracting"})
			if err := wait(); err != nil {
				return err
			}
		}
		progress(docker.LayerProgress{ID: id(i), Status: "Pull complete"})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.images[name+":"+tag] = true
	return nil
}

func newFakeToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Exec makes the admin token, as `compass token add yard --admin` does.
func (f *FakeBox) Exec(_ context.Context, _ string, o docker.ExecOptions) (docker.ExecResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return docker.ExecResult{ExitCode: 1}, nil
	}
	tok := newFakeToken()
	f.tokens[tok] = fakeToken{app: AdminName, admin: true}
	if o.Stdout != nil {
		_, _ = fmt.Fprintln(o.Stdout, tok)
	}
	return docker.ExecResult{}, nil
}

// EnvValues implements docker.Executor; Compass needs none.
func (f *FakeBox) EnvValues(context.Context, string, ...string) (map[string]string, error) {
	return map[string]string{}, nil
}

// loadingAt is what is still on its way at t: the first start downloads, later ones only load.
func (f *FakeBox) loadingAt(t time.Time) []Loading {
	if !f.running {
		return nil
	}
	s := t.Sub(f.started).Seconds()
	clamp := func(x float64) float64 { return min(max(x, 0), 1) }
	var out []Loading
	if f.downloaded {
		if s < 6 {
			out = append(out, Loading{Name: "text", Model: "Qwen3.5-4B", Stage: "load"})
		}
		return out
	}
	if s < 20 {
		out = append(out, Loading{Name: "embed_image", Model: "siglip2-base", Stage: "download", Progress: clamp(s / 20)})
	}
	if s < 35 {
		out = append(out, Loading{Name: "voice", Model: "Pocket TTS", Stage: "download", Progress: clamp(s / 35)})
	}
	switch {
	case s < 110:
		out = append(out, Loading{Name: "text", Model: "Qwen3.5-4B", Stage: "download", Progress: clamp(s / 110)})
	case s < 118:
		out = append(out, Loading{Name: "text", Model: "Qwen3.5-4B", Stage: "verify", Progress: clamp((s - 110) / 8)})
	case s < 124:
		out = append(out, Loading{Name: "text", Model: "Qwen3.5-4B", Stage: "load"})
	}
	return out
}

func (f *FakeBox) check(token string, admin bool) error {
	t, ok := f.tokens[token]
	if !ok || (admin && !t.admin) {
		return ErrUnauthorized
	}
	return nil
}

// Health implements API.
func (f *FakeBox) Health(ctx context.Context, _ string) (Health, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return Health{}, errNotRunning
	}
	if base, _, real := f.real(); real {
		return NewHTTPClient().Health(ctx, base)
	}
	st := "ok"
	if f.loadingAt(f.now()) != nil {
		st = "loading"
	}
	return Health{Status: st, Version: Version}, nil
}

// Capabilities implements API.
func (f *FakeBox) Capabilities(ctx context.Context, _, token string) (Capabilities, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.running {
		return Capabilities{}, errNotRunning
	}
	if err := f.check(token, false); err != nil {
		return Capabilities{}, err
	}
	if base, admin, real := f.real(); real {
		return NewHTTPClient().Capabilities(ctx, base, admin)
	}
	l := f.loadingAt(f.now())
	c := Capabilities{Version: Version, Device: "cpu", Models: map[string]string{}, Loading: l}
	if f.cardReady {
		c.Device = "cuda"
	}
	waiting := map[string]bool{}
	for _, x := range l {
		waiting[x.Name] = true
	}
	for name, model := range map[string]string{"text": "Qwen3.5-4B", "embed_text": "multilingual-e5-small", "embed_image": "siglip2-base", "voice": "Pocket TTS", "faces": "YuNet-2023mar+SFace-2021dec"} {
		if !waiting[name] {
			c.Models[name] = model
		}
	}
	if !waiting["text"] {
		c.Tasks = []string{"summary", "cover", "section", "digest", "translate", "file_facts", "rewrite", "thread_gist", "mail_line", "recipe", "quick_replies"}
	}
	c.Faces = !waiting["faces"]
	return c, nil
}

// Tokens implements API.
func (f *FakeBox) Tokens(_ context.Context, _, admin string) ([]TokenInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.check(admin, true); err != nil {
		return nil, err
	}
	var out []TokenInfo
	for tok, t := range f.tokens {
		out = append(out, TokenInfo{App: t.app, Admin: t.admin, LastUsed: t.used, Fingerprint: Fingerprint(tok)[:16]})
	}
	return out, nil
}

// AddToken implements API. The example's apps "ask" a few minutes later.
func (f *FakeBox) AddToken(_ context.Context, _, admin, app string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.check(admin, true); err != nil {
		return "", err
	}
	for k, t := range f.tokens {
		if t.app == app && !t.admin {
			delete(f.tokens, k)
		}
	}
	tok := newFakeToken()
	used := time.Time{}
	if app != "harbour" {
		used = f.now().Add(-time.Duration(3+len(app)) * time.Minute)
	}
	f.tokens[tok] = fakeToken{app: app, used: used}
	return tok, nil
}

// RevokeToken implements API.
func (f *FakeBox) RevokeToken(_ context.Context, _, admin, app string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.check(admin, true); err != nil {
		return err
	}
	for k, t := range f.tokens {
		if t.app == app && !t.admin {
			delete(f.tokens, k)
		}
	}
	return nil
}
