// @file raw_test.go
// @description Tests the raw definition calls against an httptest engine: exact paths and bodies, the pull stream's error line, and the registry header.
package docker

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestCreateRawPassesBodyThrough(t *testing.T) {
	var uri, body string
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/create": func(w http.ResponseWriter, r *http.Request) {
			uri = r.URL.RequestURI()
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			_, _ = w.Write([]byte(`{"Id":"new1"}`))
		},
	})
	id, err := c.CreateRaw(t.Context(), "yard-next", []byte(`{"Image":"x","HostConfig":{"Privileged":true}}`))
	if err != nil || id != "new1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if uri != "/v1.44/containers/create?name=yard-next" || body != `{"Image":"x","HostConfig":{"Privileged":true}}` {
		t.Fatalf("uri=%s body=%s", uri, body)
	}
}

func TestRenameAndInspectRaw(t *testing.T) {
	var got []string
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/containers/abc/rename": func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Method+" "+r.URL.RequestURI())
			w.WriteHeader(http.StatusNoContent)
		},
		"/v1.44/containers/abc/json":                func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"Id":"abc","Extra":1}`)) },
		"/v1.44/images/ghcr.io/jessevl/yard:1/json": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"Id":"sha256:1"}`)) },
	})
	if err := c.RenameContainer(t.Context(), "abc", "yard-previous"); err != nil {
		t.Fatal(err)
	}
	if got[0] != "POST /v1.44/containers/abc/rename?name=yard-previous" {
		t.Fatalf("got %v", got)
	}
	b, err := c.InspectRaw(t.Context(), "abc")
	if err != nil || !strings.Contains(string(b), `"Extra":1`) {
		t.Fatalf("raw inspect lost fields: %s %v", b, err)
	}
	if _, err := c.InspectImageRaw(t.Context(), "ghcr.io/jessevl/yard:1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InspectImageRaw(t.Context(), "ghcr.io/jessevl/yard:2"); err == nil {
		t.Fatal("a missing image must be an error")
	}
}

func TestPullImageStreamAndAuth(t *testing.T) {
	var uri, auth string
	stream := `{"status":"Pulling from jessevl/yard","id":"1"}` + "\n" +
		`{"status":"Downloading","id":"abc"}` + "\n" + `{"status":"Downloading","id":"abc"}` + "\n" +
		`{"status":"Pull complete","id":"abc"}` + "\n"
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/images/create": func(w http.ResponseWriter, r *http.Request) {
			uri, auth = r.URL.RequestURI(), r.Header.Get("X-Registry-Auth")
			_, _ = w.Write([]byte(stream))
		},
	})
	var lines []string
	err := c.PullImage(t.Context(), "ghcr.io/jessevl/yard", "0.2.0", &RegistryAuth{Username: "u", Password: "p", ServerAddress: "ghcr.io"}, func(s string) { lines = append(lines, s) })
	if err != nil {
		t.Fatal(err)
	}
	if uri != "/v1.44/images/create?fromImage=ghcr.io%2Fjessevl%2Fyard&tag=0.2.0" {
		t.Fatalf("uri = %s", uri)
	}
	raw, _ := base64.URLEncoding.DecodeString(auth)
	var a RegistryAuth
	if json.Unmarshal(raw, &a) != nil || a.Username != "u" || a.ServerAddress != "ghcr.io" {
		t.Fatalf("auth header = %s", raw)
	}
	if len(lines) != 3 { // the second Downloading is not repeated
		t.Fatalf("progress = %v", lines)
	}
}

func TestPullLayersSaysHowFarEachLayerIs(t *testing.T) {
	stream := `{"status":"Pulling from jessevl/compass","id":"0.6.0"}` + "\n" +
		`{"status":"Already exists","progressDetail":{},"id":"aaa"}` + "\n" +
		`{"status":"Downloading","progressDetail":{"current":512,"total":2048},"id":"bbb"}` + "\n" +
		`{"status":"Extracting","progressDetail":{"current":3,"units":"s"},"id":"bbb"}` + "\n" +
		`{"status":"Digest: sha256:ccc"}` + "\n"
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/images/create": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(stream)) },
	})
	var got []LayerProgress
	if err := c.PullLayers(t.Context(), "ghcr.io/jessevl/compass", "0.6.0", nil, func(p LayerProgress) { got = append(got, p) }); err != nil {
		t.Fatal(err)
	}
	// Seconds spent unpacking are not bytes, and a line about no layer is left out.
	want := []LayerProgress{{ID: "0.6.0", Status: "Pulling from jessevl/compass"}, {ID: "aaa", Status: "Already exists"},
		{ID: "bbb", Status: "Downloading", Current: 512, Total: 2048}, {ID: "bbb", Status: "Extracting"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestPullImageReportsStreamError(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/images/create": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"Pulling"}` + "\n" + `{"error":"denied: requested access to the resource is denied"}` + "\n"))
		},
	})
	err := c.PullImage(t.Context(), "ghcr.io/jessevl/yard", "9", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("err = %v", err)
	}
}

func TestTagAndRemoveImage(t *testing.T) {
	var calls []string
	h := func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(http.StatusCreated)
	}
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		"/v1.44/images/sha256:abc/tag":  h,
		"/v1.44/images/yard:rollback-1": h,
	})
	if err := c.TagImage(t.Context(), "sha256:abc", "yard", "rollback-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveImage(t.Context(), "yard:rollback-1"); err != nil {
		t.Fatal(err)
	}
	want := "POST /v1.44/images/sha256:abc/tag?repo=yard&tag=rollback-1|DELETE /v1.44/images/yard:rollback-1?noprune=1"
	if got := strings.Join(calls, "|"); got != want {
		t.Fatalf("calls = %s", got)
	}
}
