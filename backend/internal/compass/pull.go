// @file pull.go
// @description Fetching Compass's image with progress for the page. The engine pulls it and says how far each layer is; the registry's manifest gives every layer's size, so the total is right from the first second (without it the total grows as layers start). A running Compass keeps answering until the image is here. Where no image store is wired, `docker compose pull` fetches it without progress.
// Used by: lifecycle.go (start), status.go (Download).
package compass

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
	"yard/internal/jobs"
	"yard/internal/updates"
)

// Images is the part of the engine that holds and fetches images; *docker.Client satisfies it.
type Images interface {
	InspectImageRaw(ctx context.Context, ref string) ([]byte, error)
	PullLayers(ctx context.Context, name, tag string, auth *docker.RegistryAuth, progress func(docker.LayerProgress)) error
}

// Stages of a Download.
const (
	StageDownload = "download"
	StageUnpack   = "unpack"
)

// Download is how far Compass's image is. Done and Total are download bytes; while unpacking, Done counts the layers
// that are unpacked.
type Download struct {
	Stage string `json:"stage"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	// Speed is bytes per second over the last seconds, and Left the seconds it still takes at that speed; 0 is unknown.
	Speed int64 `json:"speed,omitempty"`
	Left  int64 `json:"left,omitempty"`
}

// speedWindow is how far back the speed looks: long enough to be calm, short enough to follow the connection.
const speedWindow = 12 * time.Second

type layerState struct {
	size, done int64
	// here: the box had the layer already, so it is no part of the download.
	here, unpacked bool
}

type sample struct {
	at   time.Time
	done int64
}

// tracker adds the layers' lines up to a Download.
type tracker struct {
	mu     sync.Mutex
	now    func() time.Time
	layers map[string]*layerState
	// known: the sizes came from the manifest, so a line about anything else (the image's own description) is left out.
	known   bool
	samples []sample
}

// shortID is a layer as the engine names it in a pull: the first 12 characters of its digest.
func shortID(digest string) string {
	_, hash, ok := strings.Cut(digest, ":")
	if !ok {
		hash = digest
	}
	return hash[:min(12, len(hash))]
}

func newTracker(layers []updates.Layer, now func() time.Time) *tracker {
	t := &tracker{now: now, layers: map[string]*layerState{}, known: len(layers) > 0}
	for _, l := range layers {
		t.layers[shortID(l.Digest)] = &layerState{size: l.Size}
	}
	return t
}

// add takes one line of the pull.
func (t *tracker) add(p docker.LayerProgress) {
	t.mu.Lock()
	defer t.mu.Unlock()
	l := t.layers[p.ID]
	if l == nil {
		if t.known || strings.HasPrefix(p.Status, "Pulling from") {
			return
		}
		l = &layerState{}
		t.layers[p.ID] = l
	}
	switch {
	case p.Status == "Already exists":
		l.here = true
	case p.Status == "Downloading":
		if !t.known && p.Total > 0 {
			l.size = p.Total
		}
		l.done = min(max(l.done, p.Current), l.size)
	case p.Status == "Download complete", p.Status == "Verifying Checksum", p.Status == "Extracting":
		l.done = l.size
	case p.Status == "Pull complete":
		l.done, l.unpacked = l.size, true
	}
}

// read is the Download now.
func (t *tracker) read() Download {
	t.mu.Lock()
	defer t.mu.Unlock()
	var got, unpacked int64
	d := Download{Stage: StageDownload}
	for _, l := range t.layers {
		if l.here {
			continue
		}
		d.Total += l.size
		got += l.done
		if l.unpacked {
			unpacked += l.size
		}
	}
	if d.Total > 0 && got == d.Total {
		d.Stage, d.Done = StageUnpack, unpacked
		return d
	}
	d.Done = got
	now := t.now()
	for len(t.samples) > 1 && now.Sub(t.samples[0].at) > speedWindow {
		t.samples = t.samples[1:]
	}
	if n := len(t.samples); n == 0 || now.Sub(t.samples[n-1].at) >= 500*time.Millisecond {
		t.samples = append(t.samples, sample{now, got})
	}
	if first := t.samples[0]; now.Sub(first.at) >= time.Second {
		d.Speed = int64(float64(got-first.done) / now.Sub(first.at).Seconds())
	}
	if d.Speed > 0 {
		d.Left = (d.Total-got)/d.Speed + 1
	}
	return d
}

// onBox reports whether the image is here already.
func (s *Service) onBox(ctx context.Context, image string) bool {
	_, err := s.opts.Images.InspectImageRaw(ctx, image)
	return err == nil
}

// fetch brings the image to this box when it is not here, or when newer is true also when it is (a tag can move).
func (s *Service) fetch(ctx context.Context, j *jobs.Job, actor, image string, newer bool) error {
	if s.localImage() {
		return nil
	}
	if s.opts.Images == nil {
		// `compose up` fetches a missing image by itself.
		if !newer {
			return nil
		}
		j.Progress(5, "Downloading "+image)
		return s.compose(ctx, actor, "pull")
	}
	if !newer && s.onBox(ctx, image) {
		return nil
	}
	ref, err := updates.ParseRef(image)
	if err != nil {
		return fmt.Errorf("compass's image: %w", err)
	}
	j.Logf("Downloading %s.", image)
	var layers []updates.Layer
	var auth *docker.RegistryAuth
	if r := s.opts.Registry; r != nil {
		if layers, err = r.Layers(ctx, ref); err != nil {
			j.Logf("The size of the download is not known yet: %v", err)
		}
		if r.Credentials != nil {
			if c, ok := r.Credentials(ref.Registry); ok {
				auth = &docker.RegistryAuth{Username: c.Username, Password: c.Secret, ServerAddress: ref.Registry}
			}
		}
	}
	t := newTracker(layers, s.opts.Now)
	s.setPulling(t)
	defer s.setPulling(nil)
	var said time.Time
	err = s.opts.Images.PullLayers(ctx, ref.Name(), ref.EffectiveTag(), auth, func(p docker.LayerProgress) {
		t.add(p)
		// The engine sends many lines a second.
		if now := s.opts.Now(); now.Sub(said) >= time.Second {
			said = now
			d := t.read()
			j.Progress(downloadPercent(d), downloadLine(d))
		}
	})
	if err != nil {
		return &fetchError{err}
	}
	j.Logf("The image is here.")
	return nil
}

// downloadPercent is the download's part of the job: 5 to 60 percent, most of it the download itself.
func downloadPercent(d Download) float64 {
	if d.Total == 0 {
		return 5
	}
	share := float64(d.Done) / float64(d.Total)
	if d.Stage == StageUnpack {
		return 50 + 10*share
	}
	return 5 + 45*share
}

func downloadLine(d Download) string {
	switch {
	case d.Stage == StageUnpack:
		return "Unpacking Compass"
	case d.Total == 0:
		return "Downloading Compass"
	}
	return fmt.Sprintf("Downloading Compass: %.1f of %.1f GB", float64(d.Done)/1e9, float64(d.Total)/1e9)
}

// fetchError is an image that did not arrive, so the page can say that and not "did not start".
type fetchError struct{ err error }

func (e *fetchError) Error() string { return "download compass's image: " + e.err.Error() }
func (e *fetchError) Unwrap() error { return e.err }

func isFetchError(err error) bool {
	var e *fetchError
	return errors.As(err, &e)
}

func (s *Service) setPulling(t *tracker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pulling = t
}

// download is how far the image is, nil when none is on its way.
func (s *Service) download() *Download {
	s.mu.Lock()
	t := s.pulling
	s.mu.Unlock()
	if t == nil {
		return nil
	}
	d := t.read()
	return &d
}
