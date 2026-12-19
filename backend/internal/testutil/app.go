// @file app.go
// @description Test helpers: a temporary PocketBase app with Yard's schema, and a server built from it for request tests.
// Used by: tests in every backend package.
//
// NewApp returns a bare app (schema only). Each test registers the hooks and routes it exercises, which keeps this
// package free of imports from the packages under test.
package testutil

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"github.com/jessevl/frameer/go/testkit"

	// Registers Yard's migrations; tests.NewTestApp applies them to the temporary database.
	_ "yard/migrations"
)

// NewApp creates a temporary PocketBase app with Yard's schema applied and removes it when the test ends.
func NewApp(t testing.TB) *tests.TestApp {
	t.Helper()
	// An empty data dir (instead of PocketBase's bundled fixtures) gives a clean database with only the system collections.
	dir, err := os.MkdirTemp("", "yard-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: dir, EncryptionEnv: "pb_test_env"})
	if err != nil {
		t.Fatalf("create test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

// Server is a test app with its router built, for request-level tests without a network listener.
type Server struct {
	App *tests.TestApp
	mux atomic.Pointer[http.Handler]
}

// NewServer creates a test app, lets setup register hooks and OnServe routes, then builds the router with
// Frameer's Go kit testkit.BuildMux.
func NewServer(t testing.TB, setup func(app *tests.TestApp)) *Server {
	t.Helper()
	app := NewApp(t)
	if setup != nil {
		setup(app)
	}
	s := &Server{App: app}
	mux, err := testkit.BuildMux(app)
	if err != nil {
		t.Fatal(err)
	}
	s.mux.Store(&mux)
	return s
}

// Do serves req and returns the recorded response.
// httptest's default peer (192.0.2.1) is a public address and Yard refuses public peers, so a request that still
// has it is served as coming from the home network. Tests that need another peer set RemoteAddr themselves.
func (s *Server) Do(req *http.Request) *httptest.ResponseRecorder {
	if req.RemoteAddr == "192.0.2.1:1234" {
		req.RemoteAddr = "192.168.1.10:40000"
	}
	rec := httptest.NewRecorder()
	(*s.mux.Load()).ServeHTTP(rec, req)
	return rec
}

// Get serves a GET request for path.
func (s *Server) Get(path string) *httptest.ResponseRecorder {
	return s.Do(httptest.NewRequest(http.MethodGet, path, nil))
}

// Handler is the server's router as an http.Handler, for tests that need a real listener (WebSocket upgrades cannot
// be served into a recorder).
func (s *Server) Handler() http.Handler { return *s.mux.Load() }
