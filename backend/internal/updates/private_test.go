// @file private_test.go
// @description Private registries: Bearer token requests carry the sign-in, a Basic challenge is answered with it, a wrong one is "needs sign-in", and CheckLogin tells good from bad credentials.
package updates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const goodBasic = "Basic dXNlcjpzM2NyZXQ=" // user:s3cret

func creds(registry string) (Credential, bool) {
	if registry == "ghcr.io" {
		return Credential{Username: "user", Secret: "s3cret"}, true
	}
	return Credential{}, false
}

// privateBearer is a registry whose token endpoint wants Basic credentials.
func privateBearer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var anon atomic.Int32
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != goodBasic {
			anon.Add(1)
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"token":"priv"}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		// Like ghcr.io: the base endpoint answers HEAD with 405, so the sign-in check must use GET.
		if r.URL.Path == "/v2/" && r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer priv" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="priv"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest("a"))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &anon
}

func TestPrivateImageChecksWithSealedCredentials(t *testing.T) {
	srv, _ := privateBearer(t)
	ref, _ := ParseRef("ghcr.io/org/app:v1")
	anonymous := &Registry{BaseURL: func(string) string { return srv.URL }}
	if _, err := anonymous.Digest(context.Background(), ref); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("without credentials: %v", err)
	}
	signedIn := &Registry{BaseURL: func(string) string { return srv.URL }, Credentials: creds}
	d, err := signedIn.Digest(context.Background(), ref)
	if err != nil || d != digest("a") {
		t.Fatalf("with credentials: %q %v", d, err)
	}
	// Credentials are for their registry only: another one stays anonymous.
	other, _ := ParseRef("quay.io/org/app:v1")
	if _, err := signedIn.Digest(context.Background(), other); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("other registry: %v", err)
	}
}

func TestBasicChallengeIsAnsweredWithCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != goodBasic {
			w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest("b"))
	}))
	defer srv.Close()
	ref, _ := ParseRef("ghcr.io/org/app:v1")
	reg := &Registry{BaseURL: func(string) string { return srv.URL }, Credentials: creds}
	if d, err := reg.Digest(context.Background(), ref); err != nil || d != digest("b") {
		t.Fatalf("%q %v", d, err)
	}
	wrong := &Registry{BaseURL: func(string) string { return srv.URL }, Credentials: func(string) (Credential, bool) {
		return Credential{Username: "user", Secret: "nope"}, true
	}}
	if _, err := wrong.Digest(context.Background(), ref); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("wrong password: %v", err)
	}
}

func TestCheckLogin(t *testing.T) {
	srv, _ := privateBearer(t)
	reg := &Registry{BaseURL: func(string) string { return srv.URL }}
	if err := reg.CheckLogin(context.Background(), "ghcr.io", Credential{Username: "user", Secret: "s3cret"}); err != nil {
		t.Errorf("good credentials: %v", err)
	}
	if err := reg.CheckLogin(context.Background(), "ghcr.io", Credential{Username: "user", Secret: "wrong"}); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("bad credentials: %v", err)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer down.Close()
	broken := &Registry{BaseURL: func(string) string { return down.URL }}
	err := broken.CheckLogin(context.Background(), "ghcr.io", Credential{Username: "u", Secret: "s"})
	if err == nil || errors.Is(err, ErrUnauthorized) || !strings.Contains(err.Error(), "500") {
		t.Errorf("broken registry: %v", err)
	}
}
