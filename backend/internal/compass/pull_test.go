// @file pull_test.go
// @description The download of Compass's image: the layers added up with their sizes from the manifest and without, speed and time left, unpacking, and a start that fetches only what is missing, shows how far it is and says why an image did not arrive.
package compass

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/docker"
	"yard/internal/updates"
)

const layerA, layerB, layerC = "aaaaaaaaaaaa", "bbbbbbbbbbbb", "cccccccccccc"

func line(id, status string, n ...int64) docker.LayerProgress {
	p := docker.LayerProgress{ID: id, Status: status}
	if len(n) == 2 {
		p.Current, p.Total = n[0], n[1]
	}
	return p
}

func TestDownloadAddsUpTheLayers(t *testing.T) {
	now := time.Unix(1000, 0)
	tr := newTracker([]updates.Layer{{Digest: "sha256:" + layerA + "11", Size: 1000}, {Digest: "sha256:" + layerB + "22", Size: 3000}, {Digest: "sha256:" + layerC + "33", Size: 500}},
		func() time.Time { return now })
	// The total is known before any layer started; a layer the box has is no part of it.
	if d := tr.read(); d != (Download{Stage: StageDownload, Total: 4500}) {
		t.Fatalf("at the start: %+v", d)
	}
	tr.add(line("0.6.0", "Pulling from jessevl/compass"))
	tr.add(line(layerC, "Already exists"))
	tr.add(line("dddddddddddd", "Downloading", 9, 99)) // the image's own description
	now = now.Add(4 * time.Second)
	tr.add(line(layerA, "Download complete"))
	tr.add(line(layerB, "Downloading", 1000, 3000))
	if d := tr.read(); d != (Download{Stage: StageDownload, Done: 2000, Total: 4000, Speed: 500, Left: 5}) {
		t.Fatalf("half way: %+v", d)
	}
	// A connection that stands still: the speed goes to nothing and no time is promised.
	for range 30 {
		now = now.Add(time.Second)
		tr.read()
	}
	if d := tr.read(); d.Speed != 0 || d.Left != 0 || d.Done != 2000 {
		t.Fatalf("stalled: %+v", d)
	}
	tr.add(line(layerB, "Download complete"))
	tr.add(line(layerA, "Pull complete"))
	if d := tr.read(); d != (Download{Stage: StageUnpack, Done: 1000, Total: 4000}) {
		t.Fatalf("unpacking: %+v", d)
	}
}

func TestDownloadWithoutTheManifest(t *testing.T) {
	tr := newTracker(nil, time.Now)
	if d := tr.read(); d != (Download{Stage: StageDownload}) {
		t.Fatalf("at the start: %+v", d)
	}
	tr.add(line("0.6.0", "Pulling from jessevl/compass"))
	tr.add(line(layerA, "Downloading", 10, 100))
	tr.add(line(layerB, "Downloading", 20, 300))
	if d := tr.read(); d.Done != 30 || d.Total != 400 {
		t.Fatalf("%+v", d)
	}
}

// pulls is the example box's image store, held at half the download until let go.
type pulls struct {
	*FakeBox
	got  []string
	half chan struct{}
	cont chan error
}

func (p *pulls) PullLayers(_ context.Context, name, tag string, _ *docker.RegistryAuth, progress func(docker.LayerProgress)) error {
	p.got = append(p.got, name+":"+tag)
	progress(line(layerA, "Downloading", 50, 100))
	p.half <- struct{}{}
	if err := <-p.cont; err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.images[name+":"+tag] = true
	return nil
}

func TestAStartShowsItsDownloadAndFetchesOnlyWhatIsMissing(t *testing.T) {
	h := newHarness(t)
	p := &pulls{FakeBox: h.box, half: make(chan struct{}), cont: make(chan error, 1)}
	h.svc.opts.Images = p

	res := h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true})
	<-p.half
	if st := h.status(t); st.State != StateStarting || st.Download == nil || st.Download.Done != 50 || st.Download.Total != 100 {
		t.Fatalf("while it downloads: %+v %+v", st, st.Download)
	}
	p.cont <- errors.New("pull ghcr.io/jessevl/compass: unexpected EOF")
	if rec := h.jobOf(t, res); rec.GetString("status") != "failed" {
		t.Fatalf("job %s", rec.GetString("status"))
	}
	if st := h.status(t); st.Download != nil || !strings.Contains(st.Error, "could not be downloaded") {
		t.Fatalf("after a failed download: %+v", st)
	}
	for _, l := range h.argv() {
		if strings.Contains(l, " up ") {
			t.Errorf("started without its image: %q", l)
		}
	}

	res = h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true})
	<-p.half
	p.cont <- nil
	h.job(t, res)
	// The image is here now: switching off and on downloads nothing.
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": false}))
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	want := Repo + ":" + Version
	if !slices.Equal(p.got, []string{want, want}) {
		t.Errorf("pulled %q", p.got)
	}
	// Update fetches it even so: a tag can move.
	res = h.do("POST", "/api/yard/compass/update", h.admin, nil)
	<-p.half
	if st := h.status(t); st.State == StateStarting || st.Download == nil {
		t.Errorf("Compass must keep answering while its update downloads: %+v", st)
	}
	p.cont <- nil
	h.job(t, res)
}
