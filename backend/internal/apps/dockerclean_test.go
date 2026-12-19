// @file dockerclean_test.go
// @description Endpoint tests for the Docker pages' removal and clean-up: admin only, the refusals (Yard's own, managed apps, running, in use, built-in), the volume confirm token, prune candidates, audit records and the rows' removable flags.
package apps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"

	"yard/internal/auth"
	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/testutil"
)

// yardEngine adds Yard's own containers and image to the example box, which has neither.
type yardEngine struct{ *fakehost.Docker }

const yardImageID = "sha256:00000000000000000000000000000000000000000000000000000000yard0001"

func (w yardEngine) Containers(ctx context.Context) ([]docker.Container, error) {
	cs, err := w.Docker.Containers(ctx)
	return append(cs, docker.Container{ID: "yard1", Names: []string{"/yard"}, State: "running", Image: YardImage + ":0.1.1", ImageID: yardImageID,
		Labels: map[string]string{LabelRunSchema: "1"}}), err
}

func (w yardEngine) Images(ctx context.Context) ([]docker.Image, error) {
	imgs, err := w.Docker.Images(ctx)
	return append(imgs, docker.Image{ID: yardImageID, RepoTags: []string{YardImage + ":0.1.1"}, Size: 90 << 20},
		docker.Image{ID: "sha256:yardold", RepoTags: []string{YardImage + ":0.1.0"}, Size: 90 << 20}), err
}

type cleanHarness struct {
	*actionHarness
	engine yardEngine
}

func newCleanHarness(t *testing.T) *cleanHarness {
	t.Helper()
	h := &actionHarness{box: fakehost.New(func() time.Time { return t0 }, hostexec.Options{}), pinned: map[string]bool{}}
	c := &cleanHarness{actionHarness: h, engine: yardEngine{h.box.Docker}}
	h.srv = testutil.NewServer(t, func(app *tests.TestApp) {
		var err error
		h.runner, err = jobs.New(app, jobs.Options{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		h.runner.ShutdownOnCleanup(t)
		svc := New(app, c.engine, nil)
		act := NewActions(svc, ActionOptions{Local: h.box.Local, Jobs: h.runner})
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			svc.Routes(se.Router)
			act.Routes(se.Router)
			return se.Next()
		})
	})
	_, h.admin = newUser(t, h.srv.App, "jelle", auth.RoleAdmin)
	_, h.shares = newUser(t, h.srv.App, "sam", auth.RoleMember)
	return c
}

func (h *cleanHarness) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", h.admin)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return h.srv.Do(req)
}

func (h *cleanHarness) want(t *testing.T, res *httptest.ResponseRecorder, status int, out any) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status %d, want %d: %s", res.Code, status, res.Body)
	}
	if out != nil {
		if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s: %v", res.Body, err)
		}
	}
}

func (h *cleanHarness) token(t *testing.T, path, typed string) string {
	t.Helper()
	var c Confirmation
	h.want(t, h.do(t, http.MethodPost, path, `{"typed":"`+typed+`"}`), http.StatusOK, &c)
	if c.Token == "" || !c.Expires.After(time.Now()) {
		t.Fatalf("confirmation = %+v", c)
	}
	return c.Token
}

func (h *cleanHarness) audited(t *testing.T, want string) {
	t.Helper()
	if got := h.auditActions(t); !slices.Contains(got, want) {
		t.Errorf("audit lacks %q: %v", want, got)
	}
}

func (h *cleanHarness) scratch(t *testing.T, name string) {
	t.Helper()
	if _, err := h.box.Docker.CreateContainer(context.Background(), docker.CreateSpec{Name: name, Image: "docker.io/library/alpine:3.20"}); err != nil {
		t.Fatal(err)
	}
}

func (h *cleanHarness) exists(t *testing.T, kind, name string) bool {
	t.Helper()
	var out map[string]json.RawMessage
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/"+kind, ""), http.StatusOK, &out)
	return strings.Contains(string(out[kind]), `"`+name+`"`)
}

func TestCleanEndpointsNeedAnAdmin(t *testing.T) {
	h := newCleanHarness(t)
	for _, ep := range []struct{ method, path string }{
		{"DELETE", "/api/yard/containers/immich-redis-1"}, {"GET", "/api/yard/docker/containers/prunable"}, {"POST", "/api/yard/docker/containers/prune"},
		{"GET", "/api/yard/docker/images/abc"}, {"DELETE", "/api/yard/docker/images/abc"}, {"GET", "/api/yard/docker/images/prunable"}, {"POST", "/api/yard/docker/images/prune"},
		{"GET", "/api/yard/docker/volumes/immich_pgdata"}, {"POST", "/api/yard/docker/volumes/immich_pgdata/remove-confirmation"},
		{"DELETE", "/api/yard/docker/volumes/immich_pgdata"}, {"GET", "/api/yard/docker/volumes/prunable"},
		{"POST", "/api/yard/docker/volumes/prune-confirmation"}, {"POST", "/api/yard/docker/volumes/prune"},
		{"GET", "/api/yard/docker/networks/yard"}, {"DELETE", "/api/yard/docker/networks/yard"}, {"GET", "/api/yard/docker/networks/prunable"},
		{"POST", "/api/yard/docker/networks/prune"}, {"POST", "/api/yard/docker/builder/prune"},
	} {
		for who, c := range map[string]struct {
			token string
			want  int
		}{"nobody": {"", http.StatusUnauthorized}, "shares": {h.shares, http.StatusForbidden}} {
			req := httptest.NewRequestWithContext(context.Background(), ep.method, ep.path, strings.NewReader("{}"))
			if c.token != "" {
				req.Header.Set("Authorization", c.token)
			}
			if res := h.srv.Do(req); res.Code != c.want {
				t.Errorf("%s %s as %s = %d, want %d", ep.method, ep.path, who, res.Code, c.want)
			}
		}
	}
	if got := h.auditActions(t); len(got) != 0 {
		t.Errorf("refused requests were audited as changes: %v", got)
	}
}

func TestRemoveContainerRules(t *testing.T) {
	h := newCleanHarness(t)
	cases := []struct {
		name   string
		status int
		in     string
	}{
		{"yard", http.StatusForbidden, "Yard's own"},
		{"immich-redis-1", http.StatusConflict, "belongs to the app immich"},
		{"speedtest-speedtest-tracker-1", http.StatusConflict, "belongs to the app speedtest"},
		{"nope", http.StatusNotFound, ""},
	}
	for _, c := range cases {
		res := h.do(t, http.MethodDelete, "/api/yard/containers/"+c.name, "")
		if res.Code != c.status || !strings.Contains(res.Body.String(), c.in) {
			t.Errorf("remove %s = %d %s, want %d %q", c.name, res.Code, res.Body, c.status, c.in)
		}
	}
	if len(h.auditActions(t)) != 0 {
		t.Errorf("a refused removal was audited: %v", h.auditActions(t))
	}

	h.scratch(t, "scratch-test")
	var done ContainerRemoved
	h.want(t, h.do(t, http.MethodDelete, "/api/yard/containers/scratch-test", ""), http.StatusOK, &done)
	if done.Name != "scratch-test" || done.Action != "remove" {
		t.Errorf("answer = %+v", done)
	}
	h.audited(t, "container.remove container:scratch-test")
	if h.exists(t, "containers", "scratch-test") {
		t.Error("the container is still listed")
	}
}

func TestPruneContainersKeepsAppsAndRunning(t *testing.T) {
	h := newCleanHarness(t)
	h.scratch(t, "scratch-a")
	h.scratch(t, "scratch-b")
	var p Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/containers/prunable", ""), http.StatusOK, &p)
	if got := itemNames(p.Items); !slices.Equal(got, []string{"scratch-a", "scratch-b"}) {
		t.Fatalf("candidates = %v", got)
	}
	if len(p.Kept) != 1 || p.Kept[0].Name != "speedtest-speedtest-tracker-1" {
		t.Errorf("kept = %+v, want the stopped speedtest app container", p.Kept)
	}
	var res PruneResult
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/containers/prune", ""), http.StatusOK, &res)
	if len(res.Removed) != 2 || len(res.Skipped) != 0 {
		t.Errorf("result = %+v", res)
	}
	h.audited(t, "docker.container.prune docker:containers")
	if !h.exists(t, "containers", "speedtest-speedtest-tracker-1") || !h.exists(t, "containers", "immich-redis-1") || h.exists(t, "containers", "scratch-a") {
		t.Error("prune removed the wrong containers")
	}
}

func TestImageDetailAndRemoval(t *testing.T) {
	h := newCleanHarness(t)
	var list struct {
		Images []DockerImage `json:"images"`
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images", ""), http.StatusOK, &list)
	var inUse, unused, own DockerImage
	for _, i := range list.Images {
		switch {
		case slices.Contains(i.Tags, "ghcr.io/jessevl/drift:2.4.1"):
			inUse = i
		case slices.Contains(i.Tags, "ghcr.io/jessevl/drift:2.4.0"):
			unused = i
		case slices.Contains(i.Tags, YardImage+":0.1.0"):
			own = i
		}
	}
	if inUse.Removable || !strings.Contains(inUse.Blocked, "drift-drift-1") || !unused.Removable || own.Removable {
		t.Fatalf("rows: in use %+v, unused %+v, own %+v", inUse, unused, own)
	}

	var d ImageDetail
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images/"+inUse.ID, ""), http.StatusOK, &d)
	if d.Registry != "ghcr.io" || d.Architecture != "amd64" || d.Layers < 5 || len(d.History) == 0 || len(d.UsedBy) != 1 || d.UsedBy[0].App != "drift" ||
		d.Source != "https://github.com/jessevl/drift" || len(d.Digests) != 1 || d.Env == nil {
		t.Errorf("detail = %+v", d)
	}
	if res := h.do(t, http.MethodGet, "/api/yard/docker/images/sha256:nothing", ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown image = %d", res.Code)
	}

	for _, c := range []struct {
		id     string
		status int
		in     string
	}{{inUse.ID, http.StatusConflict, "In use by drift-drift-1"}, {own.ID, http.StatusForbidden, "Yard's own image"}, {unused.ID + "?tag=other:1", http.StatusNotFound, ""}} {
		if res := h.do(t, http.MethodDelete, "/api/yard/docker/images/"+c.id, ""); res.Code != c.status || !strings.Contains(res.Body.String(), c.in) {
			t.Errorf("remove %s = %d %s", c.id, res.Code, res.Body)
		}
	}
	if got := h.auditActions(t); len(got) != 0 {
		t.Fatalf("refusals were audited: %v", got)
	}
	var rm ImageRemoved
	h.want(t, h.do(t, http.MethodDelete, "/api/yard/docker/images/"+unused.ID, ""), http.StatusOK, &rm)
	if !slices.Equal(rm.Removed, []string{"ghcr.io/jessevl/drift:2.4.0"}) {
		t.Errorf("removed = %v", rm.Removed)
	}
	h.audited(t, "docker.image.remove image:ghcr.io/jessevl/drift:2.4.0")
	if res := h.do(t, http.MethodDelete, "/api/yard/docker/images/"+unused.ID, ""); res.Code != http.StatusNotFound {
		t.Errorf("removing it again = %d", res.Code)
	}
}

func TestPruneImagesLeavesRollbackAndYardsOwn(t *testing.T) {
	h := newCleanHarness(t)
	var before struct {
		Counts ImageCounts `json:"counts"`
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images", ""), http.StatusOK, &before)

	var p Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images/prunable", ""), http.StatusOK, &p)
	if len(p.Items) != before.Counts.Dangling || p.Size <= 0 {
		t.Fatalf("dangling candidates = %d (%d bytes), counts say %d", len(p.Items), p.Size, before.Counts.Dangling)
	}
	var all Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images/prunable?dangling=false", ""), http.StatusOK, &all)
	if len(all.Items) <= len(p.Items) || !slices.ContainsFunc(all.Kept, func(k PruneSkip) bool { return strings.Contains(k.Name, YardImage) }) {
		t.Fatalf("all unused = %d items, kept %+v", len(all.Items), all.Kept)
	}

	// The latest update of drift can be rolled back to 2.4.0, so a full prune leaves it.
	imgs, _ := h.engine.Images(context.Background())
	img, _ := findImage(imgs, "ghcr.io/jessevl/drift:2.4.0")
	col, err := h.srv.App.FindCollectionByNameOrId(versionsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("slug", "drift")
	r.Set("kind", "update")
	r.Set("result", "updated")
	r.Set("from", []map[string]string{{"service": "drift", "image": "ghcr.io/jessevl/drift:2.4.0", "imageId": img.ID}})
	if err := h.srv.App.Save(r); err != nil {
		t.Fatal(err)
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images/prunable?dangling=false", ""), http.StatusOK, &all)
	if !slices.ContainsFunc(all.Kept, func(k PruneSkip) bool { return strings.Contains(k.Reason, "roll back drift") }) {
		t.Errorf("rollback image is not kept: %+v", all.Kept)
	}
	var d ImageDetail
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images/"+img.ID, ""), http.StatusOK, &d)
	if !slices.Equal(d.RollbackFor, []string{"drift"}) || !d.Removable {
		t.Errorf("rollbackFor = %v removable=%v (a single removal is allowed; the screen warns)", d.RollbackFor, d.Removable)
	}

	var res PruneResult
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/images/prune", `{"dangling":false}`), http.StatusOK, &res)
	if len(res.Removed) != len(all.Items) || res.Freed <= 0 {
		t.Errorf("pruned %d (%d bytes), planned %d", len(res.Removed), res.Freed, len(all.Items))
	}
	h.audited(t, "docker.image.prune docker:images")
	var after struct {
		Images []DockerImage `json:"images"`
		Counts ImageCounts   `json:"counts"`
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/images", ""), http.StatusOK, &after)
	if after.Counts.Unused != 2 { // Yard's old image and the rollback image
		t.Errorf("unused after prune = %d, want 2", after.Counts.Unused)
	}
	// An empty body means dangling only.
	var again PruneResult
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/images/prune", ""), http.StatusOK, &again)
	if len(again.Removed) != 0 {
		t.Errorf("second prune removed %v", again.Removed)
	}
}

func TestVolumeRemovalNeedsATypedConfirmation(t *testing.T) {
	h := newCleanHarness(t)
	// portainer is not managed by Yard, so its volume is refused only for being mounted.
	const stray, mounted, appData = "nextcloud_data", "portainer_data", "immich_pgdata"

	var d VolumeDetail
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/volumes/"+stray, ""), http.StatusOK, &d)
	if !d.Removable || d.InUse || d.Size != 8200<<20 || d.Project != "nextcloud" || len(d.UsedBy) != 0 {
		t.Errorf("stray = %+v", d)
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/volumes/"+mounted, ""), http.StatusOK, &d)
	if d.Removable || !d.InUse || len(d.UsedBy) != 1 || d.UsedBy[0].Name != "portainer" || !strings.Contains(d.Blocked, "In use by portainer") {
		t.Errorf("mounted = %+v", d)
	}
	// An app's containers always mount its volumes, so the managed-app answer wins over "in use".
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/volumes/"+appData, ""), http.StatusOK, &d)
	if d.Removable || !d.InUse || len(d.UsedBy) != 1 || d.UsedBy[0].App != "immich" || !strings.Contains(d.Blocked, "Remove the app") {
		t.Errorf("app data = %+v", d)
	}
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/"+appData+"/remove-confirmation", `{"typed":"`+appData+`"}`); res.Code != http.StatusForbidden {
		t.Errorf("confirmation for an app's volume = %d", res.Code)
	}
	if res := h.do(t, http.MethodGet, "/api/yard/docker/volumes/nope", ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown volume = %d", res.Code)
	}

	// A volume in use is refused before the person is asked to type anything.
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/"+mounted+"/remove-confirmation", `{"typed":"`+mounted+`"}`); res.Code != http.StatusConflict {
		t.Errorf("confirmation for a mounted volume = %d", res.Code)
	}
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/"+stray+"/remove-confirmation", `{"typed":"yes"}`); res.Code != http.StatusBadRequest {
		t.Errorf("wrong word = %d", res.Code)
	}
	// Without a token, with a token for another volume, and with a made-up one: nothing is removed.
	other := h.token(t, "/api/yard/docker/volumes/"+hexName(h)+"/remove-confirmation", hexName(h))
	for _, body := range []string{``, `{"confirm":""}`, `{"confirm":"made-up"}`, `{"confirm":"` + other + `"}`} {
		if res := h.do(t, http.MethodDelete, "/api/yard/docker/volumes/"+stray, body); res.Code != http.StatusBadRequest {
			t.Errorf("DELETE with %q = %d", body, res.Code)
		}
	}
	if !h.exists(t, "volumes", stray) || len(h.auditActions(t)) != 0 {
		t.Fatal("a refused removal changed something")
	}
	tok := h.token(t, "/api/yard/docker/volumes/"+stray+"/remove-confirmation", stray)
	var rm VolumeRemoved
	h.want(t, h.do(t, http.MethodDelete, "/api/yard/docker/volumes/"+stray, `{"confirm":"`+tok+`"}`), http.StatusOK, &rm)
	if rm.Name != stray || rm.Freed != 8200<<20 {
		t.Errorf("answer = %+v", rm)
	}
	h.audited(t, "docker.volume.remove volume:"+stray)
	if h.exists(t, "volumes", stray) {
		t.Error("the volume is still listed")
	}
	if res := h.do(t, http.MethodDelete, "/api/yard/docker/volumes/"+stray, `{"confirm":"`+tok+`"}`); res.Code != http.StatusNotFound {
		t.Errorf("again = %d", res.Code)
	}
	// Even a valid token cannot remove a mounted volume.
	tok = h.token(t, "/api/yard/docker/volumes/"+hexName(h)+"/remove-confirmation", hexName(h))
	if res := h.do(t, http.MethodDelete, "/api/yard/docker/volumes/"+mounted, `{"confirm":"`+tok+`"}`); res.Code != http.StatusConflict {
		t.Errorf("mounted volume with a token = %d", res.Code)
	}
}

// hexName is the anonymous volume's name on the example box.
func hexName(h *cleanHarness) string {
	vs, _ := h.box.Docker.Volumes(context.Background())
	for _, v := range vs {
		if len(v.Name) == 64 {
			return v.Name
		}
	}
	return ""
}

func TestAVolumeOfAManagedAppIsNeverRemovedFromHere(t *testing.T) {
	h := newCleanHarness(t)
	col, err := h.srv.App.FindCollectionByNameOrId(recordsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("slug", "nextcloud")
	r.Set("name", "Nextcloud")
	r.Set("project", "nextcloud")
	r.Set("source", "compose")
	r.Set("state", "deployed")
	if err := h.srv.App.Save(r); err != nil {
		t.Fatal(err)
	}
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/nextcloud_data/remove-confirmation", `{"typed":"nextcloud_data"}`); res.Code != http.StatusForbidden ||
		!strings.Contains(res.Body.String(), "Remove the app") {
		t.Errorf("confirmation = %d %s", res.Code, res.Body)
	}
	var p Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/volumes/prunable", ""), http.StatusOK, &p)
	if got := itemNames(p.Items); len(got) != 1 || len(got[0]) != 64 || len(p.Kept) != 1 || p.Kept[0].Name != "nextcloud_data" {
		t.Errorf("candidates %v, kept %+v", got, p.Kept)
	}
}

func TestPruneVolumes(t *testing.T) {
	h := newCleanHarness(t)
	var p Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/volumes/prunable", ""), http.StatusOK, &p)
	if len(p.Items) != 2 || p.Size != (14+8200)<<20 {
		t.Fatalf("candidates = %+v", p)
	}
	names := itemNames(p.Items)

	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune-confirmation", `{"typed":"delete"}`); res.Code != http.StatusBadRequest {
		t.Errorf("wrong phrase = %d", res.Code)
	}
	body := func(tok string, names ...string) string {
		b, _ := json.Marshal(map[string]any{"names": names, "confirm": tok})
		return string(b)
	}
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune", body("", names...)); res.Code != http.StatusBadRequest {
		t.Errorf("no token = %d", res.Code)
	}
	// A volume token does not allow a prune.
	vtok := h.token(t, "/api/yard/docker/volumes/"+names[0]+"/remove-confirmation", names[0])
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune", body(vtok, names...)); res.Code != http.StatusBadRequest {
		t.Errorf("a remove token pruned = %d", res.Code)
	}
	tok := h.token(t, "/api/yard/docker/volumes/prune-confirmation", VolumePrunePhrase)
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune", `{"confirm":"`+tok+`"}`); res.Code != http.StatusBadRequest {
		t.Errorf("no names = %d", res.Code)
	}
	if len(h.auditActions(t)) != 0 || !h.exists(t, "volumes", "nextcloud_data") {
		t.Fatal("a refused prune changed something")
	}
	// The person reviewed two stray volumes and one in-use volume was added to the request: it is skipped, not removed.
	var res PruneResult
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune", body(tok, append(names, "immich_pgdata")...)), http.StatusOK, &res)
	if len(res.Removed) != 2 || res.Freed != (14+8200)<<20 || len(res.Skipped) != 1 || res.Skipped[0].Name != "immich_pgdata" {
		t.Errorf("result = %+v", res)
	}
	h.audited(t, "docker.volume.prune docker:volumes")
	if !h.exists(t, "volumes", "immich_pgdata") || h.exists(t, "volumes", "nextcloud_data") {
		t.Error("prune removed the wrong volumes")
	}
	if res := h.do(t, http.MethodPost, "/api/yard/docker/volumes/prune", body(tok, names...)); res.Code != http.StatusBadRequest {
		t.Errorf("the token worked twice = %d", res.Code)
	}
}

func TestNetworks(t *testing.T) {
	h := newCleanHarness(t)
	var d NetworkDetail
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/networks/immich_default", ""), http.StatusOK, &d)
	if d.Removable || d.Subnet != "172.19.0.0/16" || len(d.Endpoints) != 4 || d.Project != "immich" || d.ManagedBy != "immich" {
		t.Fatalf("immich_default = %+v", d)
	}
	for _, ep := range d.Endpoints {
		if !strings.HasPrefix(ep.IPv4, "172.19.0.") || strings.Contains(ep.IPv4, "/") || ep.App != "immich" || ep.State != "running" {
			t.Errorf("endpoint = %+v", ep)
		}
	}
	if res := h.do(t, http.MethodGet, "/api/yard/docker/networks/nope", ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown network = %d", res.Code)
	}
	for name, status := range map[string]int{"bridge": http.StatusForbidden, "host": http.StatusForbidden, "yard": http.StatusForbidden, "immich_default": http.StatusConflict, "nope": http.StatusNotFound} {
		if res := h.do(t, http.MethodDelete, "/api/yard/docker/networks/"+name, ""); res.Code != status {
			t.Errorf("remove %s = %d %s, want %d", name, res.Code, res.Body, status)
		}
	}
	if len(h.auditActions(t)) != 0 {
		t.Fatalf("refusals were audited: %v", h.auditActions(t))
	}
	var p Prunable
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/networks/prunable", ""), http.StatusOK, &p)
	if got := itemNames(p.Items); !slices.Equal(got, []string{"nextcloud_default"}) {
		t.Fatalf("candidates = %v, kept %+v", got, p.Kept)
	}
	var res PruneResult
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/networks/prune", ""), http.StatusOK, &res)
	if len(res.Removed) != 1 || res.Removed[0].Name != "nextcloud_default" {
		t.Errorf("result = %+v", res)
	}
	h.audited(t, "docker.network.prune docker:networks")
	if h.exists(t, "networks", "nextcloud_default") || !h.exists(t, "networks", "immich_default") {
		t.Error("prune removed the wrong networks")
	}
	if res := h.do(t, http.MethodDelete, "/api/yard/docker/networks/nextcloud_default", ""); res.Code != http.StatusNotFound {
		t.Errorf("already gone = %d", res.Code)
	}
}

func TestRemoveOneNetwork(t *testing.T) {
	h := newCleanHarness(t)
	var rm NetworkRemoved
	h.want(t, h.do(t, http.MethodDelete, "/api/yard/docker/networks/nextcloud_default", ""), http.StatusOK, &rm)
	if rm.Name != "nextcloud_default" {
		t.Errorf("answer = %+v", rm)
	}
	h.audited(t, "docker.network.remove network:nextcloud_default")
}

func TestPruneBuildCache(t *testing.T) {
	h := newCleanHarness(t)
	var out BuilderPruned
	h.want(t, h.do(t, http.MethodPost, "/api/yard/docker/builder/prune", ""), http.StatusOK, &out)
	if out.Freed != (740+12+168)<<20 {
		t.Errorf("freed = %d", out.Freed)
	}
	h.audited(t, "docker.buildcache.prune docker:buildcache")
	var df DF
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/df", ""), http.StatusOK, &df)
}

func TestRowsSayWhetherTheyCanBeRemoved(t *testing.T) {
	h := newCleanHarness(t)
	var cs struct {
		Containers []DockerContainer `json:"containers"`
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/containers", ""), http.StatusOK, &cs)
	for _, c := range cs.Containers {
		if c.Removable {
			t.Errorf("%s is removable on a box with no loose stopped container", c.Name)
		}
		if c.System && !strings.Contains(c.Blocked, "Yard's own") || c.Name == "speedtest-speedtest-tracker-1" && !strings.Contains(c.Blocked, "app speedtest") {
			t.Errorf("%s blocked = %q", c.Name, c.Blocked)
		}
	}
	h.scratch(t, "scratch-row")
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/containers", ""), http.StatusOK, &cs)
	if i := slices.IndexFunc(cs.Containers, func(c DockerContainer) bool { return c.Name == "scratch-row" }); i < 0 || !cs.Containers[i].Removable {
		t.Errorf("scratch container = %+v", cs.Containers)
	}
	var nets struct {
		Networks []DockerNetwork `json:"networks"`
	}
	h.want(t, h.do(t, http.MethodGet, "/api/yard/docker/networks", ""), http.StatusOK, &nets)
	for _, n := range nets.Networks {
		if want := n.Name == "nextcloud_default"; n.Removable != want {
			t.Errorf("network %s removable = %v", n.Name, n.Removable)
		}
	}
}
