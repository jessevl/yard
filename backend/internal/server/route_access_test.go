// @file route_access_test.go
// @description Calls every route the assembled router serves without a session and as a member, and checks that only
// the routes named here answer. A new route that forgets its access check fails this test.
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unsafe"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tests"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
	"yard/internal/config"
	"yard/internal/testutil"
)

// openRoutes answer without a session; each one guards itself.
var openRoutes = map[string]bool{
	"GET /api/yard/setup":                      true, // says only whether setup is still open
	"POST /api/yard/setup/start":               true, // needs the setup code from the server's log
	"POST /api/yard/setup/finish":              true, // needs the token setup/start gave
	"POST /api/yard/auth/login":                true,
	"POST /api/yard/me/password":               true, // home network only, with the current password and code
	"GET /api/yard/network/ca/root.crt":        true, // the public half of the local CA, for devices that must trust it
	"GET /api/yard/backups/downloads/{ticket}": true, // the ticket is a one-time secret an admin asked for
}

// memberRoutes answer a member too, about that member only.
var memberRoutes = map[string]bool{
	"GET /api/yard/me":                        true,
	"GET /api/yard/account":                   true,
	"PATCH /api/yard/account":                 true,
	"GET /api/yard/account/shares":            true,
	"POST /api/yard/account/two-step":         true,
	"POST /api/yard/account/two-step/confirm": true,
	"DELETE /api/yard/account/two-step":       true,
	"GET /api/yard/suite/apps":                true, // the apps this person may open
	"POST /api/yard/oidc/authorize":           true, // signs this person in to a suite app they have access to
	"POST /api/yard/auth/forward/grant":       true, // checks the person's access to the app it is asked for
}

// registeredRoutes lists "METHOD /path" for every route. PocketBase keeps a group's children private, so they are read
// by reflection; a list kept by hand would miss exactly the route someone forgot.
func registeredRoutes(r *router.Router[*core.RequestEvent]) []string {
	var out []string
	var walk func(group reflect.Value, prefix string)
	walk = func(group reflect.Value, prefix string) {
		prefix += group.FieldByName("Prefix").String()
		children := group.FieldByName("children")
		children = reflect.NewAt(children.Type(), unsafe.Pointer(children.UnsafeAddr())).Elem()
		for i := 0; i < children.Len(); i++ {
			child := children.Index(i).Elem()
			if child.Kind() == reflect.Ptr {
				child = child.Elem()
			}
			if child.FieldByName("Action").IsValid() {
				out = append(out, strings.TrimSpace(child.FieldByName("Method").String()+" "+prefix+child.FieldByName("Path").String()))
				continue
			}
			walk(child, prefix)
		}
	}
	walk(reflect.ValueOf(r.RouterGroup).Elem(), "")
	sort.Strings(out)
	return out
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestRouteAccess(t *testing.T) {
	var r *router.Router[*core.RequestEvent]
	cfg := config.Config{Host: config.HostFake, SecretKeyFile: filepath.Join(t.TempDir(), "secret.key"), DataRoot: t.TempDir()}
	s := testutil.NewServer(t, func(app *tests.TestApp) {
		Setup(app, cfg, "1.2.3", testFrontend)
		app.OnServe().BindFunc(func(se *core.ServeEvent) error {
			err := se.Next()
			r = se.Router
			return err
		})
	})
	users, err := s.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	member := core.NewRecord(users)
	member.Set("linuxName", "guest")
	member.Set("role", auth.RoleMember)
	member.SetPassword("a long password for guest")
	if err := s.App.Save(member); err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRequest(http.MethodPost, "/api/yard/auth/login", strings.NewReader(`{"name":"guest","password":"a long password for guest"}`))
	login.Header.Set("Content-Type", "application/json")
	var session struct {
		Token string `json:"token"`
	}
	if rec := s.Do(login); json.Unmarshal(rec.Body.Bytes(), &session) != nil || session.Token == "" {
		t.Fatalf("the member could not sign in: %d %s", rec.Code, rec.Body)
	}
	token := session.Token
	call := func(route, token string) int {
		method, path, ok := strings.Cut(route, " ")
		if !ok {
			method, path = http.MethodGet, route
		}
		req := httptest.NewRequest(method, pathParam.ReplaceAllString(path, "x"), strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		return s.Do(req).Code
	}
	refused := func(code int) bool { return code == http.StatusUnauthorized || code == http.StatusForbidden }
	seen := map[string]bool{}
	n := 0
	for _, route := range registeredRoutes(r) {
		if !strings.Contains(route, "/api/yard/") {
			continue // PocketBase's own routes follow the collections' rules
		}
		n++
		seen[route] = true
		if route == "POST /api/yard/auth/logout" {
			continue // it would end the member's session halfway through the list
		}
		if code := call(route, ""); !openRoutes[route] && !refused(code) {
			t.Errorf("%s answers %d without a session", route, code)
		}
		if code := call(route, token); !openRoutes[route] && !memberRoutes[route] && !refused(code) {
			t.Errorf("%s answers %d to a member", route, code)
		}
	}
	if n < 200 {
		t.Fatalf("only %d routes found: the route walk is broken", n)
	}
	for _, m := range []map[string]bool{openRoutes, memberRoutes} {
		for route := range m {
			if !seen[route] {
				t.Errorf("%s is listed here but no longer exists", route)
			}
		}
	}
}
