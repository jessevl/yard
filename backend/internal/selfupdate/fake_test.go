// @file fake_test.go
// @description A fake Docker engine for the self-update tests: containers and images in memory, every call recorded in order, and switches to make a call fail.
package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
)

const (
	oldRef   = "ghcr.io/jessevl/yard:0.1.0"
	newRef   = "ghcr.io/jessevl/yard:0.2.0"
	oldImgID = "sha256:aaaa"
	newImgID = "sha256:bbbb"
	oldCtrID = "1111111111111111111111111111111111111111111111111111111111111111"
)

type fakeCtr struct {
	id, name string
	running  bool
	body     map[string]any // the create body: Config fields plus HostConfig
	imgID    string         // the image the container was made from, when its reference has moved since
}

// fakeEngine implements docker.Raw (and, through the embedded interface, docker.Engine).
type fakeEngine struct {
	docker.Engine
	mu     sync.Mutex
	ctrs   []*fakeCtr
	images map[string]string // reference or ID -> raw image inspect
	auths  []string          // registry user of each pull
	ops    []string
	next   int
	// fail makes the call named by key return an error: "create", "start:<image>", "stop", "rename".
	fail map[string]bool
	// onStart runs after a container starts (the service tests use it to play the helper).
	onStart func(c *fakeCtr)
}

func imageJSON(id, version string, env, cmd []string) string {
	b, _ := json.Marshal(map[string]any{"Id": id, "Config": map[string]any{
		"Env": env, "Cmd": cmd, "Entrypoint": []string{"yard"},
		"Labels": map[string]string{"org.opencontainers.image.version": version, "org.opencontainers.image.title": "Yard"},
	}})
	return string(b)
}

// newFakeEngine has the running old Yard (flags as install.sh sets them) and both images on the box.
func newFakeEngine() *fakeEngine {
	f := &fakeEngine{fail: map[string]bool{}, images: map[string]string{}}
	f.images[oldRef] = imageJSON(oldImgID, "0.1.0", []string{"PATH=/bin", "YARD_DATA=/srv/yard"}, []string{"serve"})
	f.images[oldImgID] = f.images[oldRef]
	f.images[newRef] = imageJSON(newImgID, "0.2.0", []string{"PATH=/bin", "YARD_DATA=/srv/yard"}, []string{"serve"})
	f.ctrs = []*fakeCtr{{id: oldCtrID, name: "yard", running: true, body: map[string]any{
		"Image": oldRef, "Hostname": "box", "Env": []any{"PATH=/bin", "YARD_DATA=/srv/yard", "TZ=Europe/Amsterdam"},
		"Cmd": []any{"serve"}, "Entrypoint": []any{"yard"},
		"Labels": map[string]any{
			"org.opencontainers.image.version": "0.1.0", "org.opencontainers.image.title": "Yard",
			"yard.run.schema": "1", "yard.run.image": oldRef,
		},
		"HostConfig": map[string]any{
			"Privileged": true, "PidMode": "host", "NetworkMode": "host",
			"RestartPolicy": map[string]any{"Name": "unless-stopped"},
			"Binds":         []any{"/:/host:rslave", "/srv/yard:/srv/yard:rslave", "/var/run/docker.sock:/var/run/docker.sock"},
		},
	}}}
	return f
}

func (f *fakeEngine) log(format string, args ...any) {
	f.ops = append(f.ops, fmt.Sprintf(format, args...))
}

func (f *fakeEngine) find(ref string) *fakeCtr {
	for _, c := range f.ctrs {
		if c.id == ref || c.name == ref {
			return c
		}
	}
	return nil
}

func (f *fakeEngine) opsText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.ops, "\n")
}

// named returns the container with that name, or nil.
func (f *fakeEngine) named(name string) *fakeCtr {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.find(name)
}

func notFound() error { return &docker.APIError{Status: 404, Message: "no such object"} }

func (f *fakeEngine) InspectRaw(_ context.Context, id string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil {
		return nil, notFound()
	}
	img, _ := c.body["Image"].(string)
	imgID := c.imgID
	if imgID == "" {
		var im struct {
			ID string `json:"Id"`
		}
		_ = json.Unmarshal([]byte(f.images[img]), &im)
		imgID = im.ID
	}
	cfg := map[string]any{}
	for k, v := range c.body {
		if k != "HostConfig" {
			cfg[k] = v
		}
	}
	return json.Marshal(map[string]any{
		"Id": c.id, "Name": "/" + c.name, "Image": imgID, "Config": cfg, "HostConfig": c.body["HostConfig"],
		"State": map[string]any{"Running": c.running},
	})
}

func (f *fakeEngine) InspectImageRaw(_ context.Context, ref string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.images[ref]; ok {
		var m map[string]any
		_ = json.Unmarshal([]byte(s), &m)
		var tags []string
		for name, other := range f.images {
			if strings.Contains(name, ":") && !strings.HasPrefix(name, "sha256:") && other == s {
				tags = append(tags, name)
			}
		}
		m["RepoTags"] = tags
		b, _ := json.Marshal(m)
		return b, nil
	}
	return nil, notFound()
}

func (f *fakeEngine) CreateRaw(_ context.Context, name string, body []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("create %s", name)
	if f.fail["create"] {
		return "", fmt.Errorf("create refused")
	}
	if f.find(name) != nil {
		return "", &docker.APIError{Status: 409, Message: "name in use"}
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return "", err
	}
	f.next++
	c := &fakeCtr{id: fmt.Sprintf("%064d", f.next), name: name, body: m}
	f.ctrs = append(f.ctrs, c)
	return c.id, nil
}

func (f *fakeEngine) CreateContainer(_ context.Context, spec docker.CreateSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("createspec %s image=%s cmd=%s binds=%s net=%s autoremove=%v", spec.Name, spec.Image, strings.Join(spec.Cmd, " "), strings.Join(spec.HostConfig.Binds, ","), spec.HostConfig.NetworkMode, spec.HostConfig.AutoRemove)
	f.next++
	c := &fakeCtr{id: fmt.Sprintf("%064d", f.next), name: spec.Name, body: map[string]any{"Image": spec.Image, "Cmd": spec.Cmd}}
	f.ctrs = append(f.ctrs, c)
	return c.id, nil
}

func (f *fakeEngine) RenameContainer(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil {
		return notFound()
	}
	f.log("rename %s -> %s", c.name, name)
	if f.fail["rename"] {
		return fmt.Errorf("rename refused")
	}
	if f.find(name) != nil {
		return &docker.APIError{Status: 409, Message: "name in use"}
	}
	c.name = name
	return nil
}

func (f *fakeEngine) StartContainer(_ context.Context, id string) error {
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		return notFound()
	}
	img, _ := c.body["Image"].(string)
	f.log("start %s (%s)", c.name, img)
	if f.fail["start:"+img] {
		f.mu.Unlock()
		return fmt.Errorf("start refused")
	}
	c.running = true
	cb := f.onStart
	f.mu.Unlock()
	if cb != nil {
		cb(c)
	}
	return nil
}

func (f *fakeEngine) StopContainer(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.find(id)
	if c == nil {
		return notFound()
	}
	f.log("stop %s", c.name)
	if f.fail["stop"] {
		return fmt.Errorf("stop refused")
	}
	c.running = false
	return nil
}

func (f *fakeEngine) RemoveContainer(_ context.Context, id string, _ docker.RemoveOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.ctrs {
		if c.id == id || c.name == id {
			f.log("remove %s", c.name)
			f.ctrs = append(f.ctrs[:i], f.ctrs[i+1:]...)
			return nil
		}
	}
	return notFound()
}

func (f *fakeEngine) Containers(context.Context) ([]docker.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.Container
	for _, c := range f.ctrs {
		labels := map[string]string{}
		if l, ok := c.body["Labels"].(map[string]any); ok {
			for k, v := range l {
				labels[k], _ = v.(string)
			}
		}
		state := "exited"
		if c.running {
			state = "running"
		}
		out = append(out, docker.Container{ID: c.id, Names: []string{"/" + c.name}, State: state, Labels: labels})
	}
	return out, nil
}

func (f *fakeEngine) PullImage(_ context.Context, name, tag string, auth *docker.RegistryAuth, progress func(string)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if auth != nil {
		f.auths = append(f.auths, auth.ServerAddress+":"+auth.Username+":"+auth.Password)
	}
	f.log("pull %s:%s", name, tag)
	if f.fail["pull"] {
		return fmt.Errorf("pull refused")
	}
	if progress != nil {
		progress("layer: Pull complete")
	}
	return nil
}

func (f *fakeEngine) TagImage(_ context.Context, ref, repo, tag string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("tag %s %s:%s", ref, repo, tag)
	if f.fail["tag"] {
		return fmt.Errorf("tag refused")
	}
	s, ok := f.images[ref]
	if !ok {
		return notFound()
	}
	f.images[repo+":"+tag] = s
	return nil
}

// RemoveImage drops one name; like the engine, it refuses the last name of an image a container still uses.
func (f *fakeEngine) RemoveImage(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log("rmi %s", ref)
	s, ok := f.images[ref]
	if !ok {
		return notFound()
	}
	names := 0
	for name, other := range f.images {
		if other == s && name != ref && !strings.HasPrefix(name, "sha256:") {
			names++
		}
	}
	if names == 0 {
		for _, c := range f.ctrs {
			if id := f.ctrImage(c); id != "" && f.images[id] == s {
				return &docker.APIError{Status: 409, Message: "image is being used by a container"}
			}
		}
	}
	delete(f.images, ref)
	return nil
}

func (f *fakeEngine) ctrImage(c *fakeCtr) string {
	if c.imgID != "" {
		return c.imgID
	}
	img, _ := c.body["Image"].(string)
	var im struct {
		ID string `json:"Id"`
	}
	_ = json.Unmarshal([]byte(f.images[img]), &im)
	return im.ID
}

var _ docker.Raw = (*fakeEngine)(nil)

func (f *fakeEngine) CreateNetwork(_ context.Context, name string, _ map[string]string) (string, error) {
	return "net-" + name, nil
}
