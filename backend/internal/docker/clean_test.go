// @file clean_test.go
// @description Tests the inspect and removal calls of Cleaner against an httptest engine: exact paths, methods and queries, decoded answers, and the engine's refusals reaching the caller.
package docker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func jsonAnswer(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func refuse(status int, msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"` + msg + `"}`))
	}
}

func TestInspectImageMasksEnvAndReadsConfig(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/images/ghcr.io/jessevl/drift:2.4.1/json": jsonAnswer(`{
		"Id":"sha256:abc","RepoTags":["ghcr.io/jessevl/drift:2.4.1"],"RepoDigests":["ghcr.io/jessevl/drift@sha256:def"],
		"Created":"2026-10-01T10:00:00Z","Architecture":"amd64","Os":"linux","Size":99,
		"Config":{"Env":["PATH=/bin","API_TOKEN=hunter2"],"Cmd":["serve"],"ExposedPorts":{"3000/tcp":{}},"Labels":{"a":"b"}},
		"RootFS":{"Layers":["sha256:1","sha256:2"]}}`)})
	got, err := c.InspectImage(context.Background(), "ghcr.io/jessevl/drift:2.4.1")
	if err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.Method != http.MethodGet || got.ID != "sha256:abc" || len(got.RootFS.Layers) != 2 || len(got.Config.ExposedPorts) != 1 {
		t.Fatalf("details = %+v", got)
	}
	if !got.Config.Env[1].Masked || got.Config.Env[1].Value != "" || got.Config.Env[0].Value != "/bin" {
		t.Errorf("env = %+v, want API_TOKEN masked", got.Config.Env)
	}
}

func TestImageHistory(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{v + "/images/sha256:abc/history": jsonAnswer(
		`[{"Id":"sha256:abc","Created":1700000000,"CreatedBy":"CMD [\"serve\"]","Tags":["x:1"],"Size":0,"Comment":""},
		  {"Id":"<missing>","Created":1690000000,"CreatedBy":"ADD rootfs","Tags":null,"Size":1234,"Comment":""}]`)})
	got, err := c.ImageHistory(context.Background(), "sha256:abc")
	if err != nil || len(got) != 2 || got[1].Size != 1234 || got[0].Tags[0] != "x:1" {
		t.Fatalf("history = %+v, %v", got, err)
	}
}

func TestRemoveImageNeverForces(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{
		v + "/images/sha256:abc": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[{"Deleted":"sha256:abc"}]`)) },
		v + "/images/sha256:busy": refuse(http.StatusConflict,
			"conflict: unable to delete sha256:busy (cannot be forced) - image is being used by running container 1234"),
	})
	if err := c.RemoveImage(context.Background(), "sha256:abc"); err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.Method != http.MethodDelete || fe.lastReq.URL.Query().Get("force") != "" {
		t.Errorf("%s %s: image removal must never send force", fe.lastReq.Method, fe.lastReq.URL)
	}
	err := c.RemoveImage(context.Background(), "sha256:busy")
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusConflict || !strings.Contains(api.Message, "being used") {
		t.Fatalf("err = %v, want the engine's 409 in words", err)
	}
}

func TestInspectNetworkListsContainers(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{v + "/networks/n1": jsonAnswer(`{
		"Name":"immich_default","Id":"n1","Driver":"bridge","Scope":"local","Internal":false,
		"IPAM":{"Driver":"default","Config":[{"Subnet":"172.19.0.0/16","Gateway":"172.19.0.1"}]},
		"Containers":{"c1":{"Name":"immich-db-1","EndpointID":"e1","MacAddress":"02:42:ac:13:00:02","IPv4Address":"172.19.0.2/16","IPv6Address":""}}}`)})
	got, err := c.InspectNetwork(context.Background(), "n1")
	if err != nil || got.Name != "immich_default" || got.Containers["c1"].IPv4Address != "172.19.0.2/16" || got.IPAM.Config[0].Gateway != "172.19.0.1" {
		t.Fatalf("network = %+v, %v", got, err)
	}
	if _, err := c.InspectNetwork(context.Background(), "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown network = %v, want ErrNotFound", err)
	}
}

func TestRemoveNetworkAndVolume(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{
		v + "/networks/n1":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		v + "/volumes/pgdata":   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		v + "/volumes/inuse":    refuse(http.StatusConflict, "remove inuse: volume is in use - [abc]"),
		v + "/networks/builtin": refuse(http.StatusForbidden, "bridge is a pre-defined network and cannot be removed"),
	})
	ctx := context.Background()
	if err := c.RemoveNetwork(ctx, "n1"); err != nil || fe.lastReq.Method != http.MethodDelete {
		t.Fatalf("remove network: %v %s", err, fe.lastReq.Method)
	}
	if err := c.RemoveVolume(ctx, "pgdata"); err != nil || fe.lastReq.Method != http.MethodDelete || fe.lastReq.URL.Query().Get("force") != "0" {
		t.Fatalf("remove volume: %v %s", err, fe.lastReq.URL)
	}
	var api *APIError
	if err := c.RemoveVolume(ctx, "inuse"); !errors.As(err, &api) || api.Status != http.StatusConflict {
		t.Errorf("volume in use = %v", err)
	}
	if err := c.RemoveNetwork(ctx, "builtin"); !errors.As(err, &api) || api.Status != http.StatusForbidden {
		t.Errorf("built-in network = %v", err)
	}
}

func TestPruneBuildCache(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/build/prune": jsonAnswer(`{"CachesDeleted":["a","b"],"SpaceReclaimed":1887436800}`)})
	n, err := c.PruneBuildCache(context.Background())
	if err != nil || n != 1887436800 {
		t.Fatalf("freed = %d, %v", n, err)
	}
	if fe.lastReq.Method != http.MethodPost || fe.lastReq.URL.Query().Get("all") != "1" {
		t.Errorf("%s %s", fe.lastReq.Method, fe.lastReq.URL)
	}
}
