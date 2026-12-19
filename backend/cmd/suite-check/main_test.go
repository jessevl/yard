// @file main_test.go
// @description Runs the conformance check against a small conformant fake app (written from the contract with the same token code), then against fakes that break one rule each (accepts alg none, skips the jti memory, ignores the push key, answers 200 when disabled), and checks that standalone mode wants 404s. No real app is needed for make check.
// Used by: go test.
package main

import (
	"bytes"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jessevl/frameer/go/suitetoken"
	"github.com/jessevl/frameer/go/suitetoken/suitetokentest"
)

const testSecret = "0f0e0d0c0b0a09080706050403020100ffeeddccbbaa99887766554433221100"

type fakeSuiteApp struct {
	mu                                                sync.Mutex
	people                                            map[string]map[string]any
	seen                                              map[string]bool
	allowNone, skipJTI, ignorePushKey, ignoreDisabled bool
	standalone                                        bool
	// allowPassword lets password sign-in work; dbadminOpen skips the key on the dbadmin routes.
	allowPassword, dbadminOpen bool
	dbadmin                    bool
	// config makes the app serve the optional PUT /api/suite/config; the others break it on purpose.
	config, configIgnoreKey, configAcceptsAnything bool
}

func (f *fakeSuiteApp) handler(t *testing.T) http.Handler {
	keys, _ := suitetoken.Derive(testSecret)
	pushKey, key := keys.Push, keys.Signin
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.standalone {
			http.NotFound(w, r)
			return
		}
		reply := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			if v != nil {
				_ = json.NewEncoder(w).Encode(v)
			}
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/api/collections/users/auth-with-password" {
			if f.allowPassword {
				reply(200, map[string]any{"token": "x"})
			} else {
				reply(403, map[string]string{"message": "Sign in with Yard."})
			}
			return
		}
		if r.URL.Path == "/api/suite/dbadmin" {
			if !f.dbadminOpen && !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Suite "+pushKey)) {
				reply(401, nil)
				return
			}
			switch r.Method {
			case "PUT":
				if pw, _ := body["password"].(string); len(pw) < 8 {
					reply(400, map[string]string{"message": "bad password"})
					return
				}
				f.dbadmin = true
				reply(200, map[string]string{"email": "dbadmin@drift.yard.local"})
			case "DELETE":
				f.dbadmin = false
				reply(204, nil)
			default:
				reply(200, map[string]any{"enabled": f.dbadmin, "email": "dbadmin@drift.yard.local"})
			}
			return
		}
		if r.URL.Path == "/api/suite/config" {
			if !f.config {
				http.NotFound(w, r)
				return
			}
			if !f.configIgnoreKey && !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Suite "+pushKey)) {
				reply(401, nil)
				return
			}
			origins, ok := body["publicOrigins"].([]any)
			signin, _ := body["signinUrl"].(string)
			bad := !ok || (signin != "" && !strings.HasPrefix(signin, "https://"))
			for _, o := range origins {
				if s, _ := o.(string); !strings.HasPrefix(s, "https://") {
					bad = true
				}
			}
			if bad && !f.configAcceptsAnything {
				reply(400, map[string]string{"message": "bad"})
				return
			}
			reply(200, body)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/suite/people") || r.URL.Path == "/api/suite/roles" {
			if !f.ignorePushKey && !hmac.Equal([]byte(r.Header.Get("Authorization")), []byte("Suite "+pushKey)) {
				reply(401, nil)
				return
			}
			sub := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/suite/people"), "/")
			switch {
			case r.URL.Path == "/api/suite/roles":
				reply(200, map[string]any{"roles": map[string]string{"admin": "Settings", "member": "Own data"}})
			case r.Method == "GET":
				var list []map[string]any
				for _, p := range f.people {
					list = append(list, p)
				}
				reply(200, map[string]any{"people": list})
			case r.Method == "PUT":
				role, _ := body["role"].(string)
				email, _ := body["email"].(string)
				if (role != "admin" && role != "member" && role != "owner") || !strings.Contains(email, "@") {
					reply(400, map[string]string{"message": "bad"})
					return
				}
				body["sub"] = sub
				f.people[sub] = body
				reply(200, body)
			case r.Method == "DELETE":
				delete(f.people, sub)
				reply(204, nil)
			}
			return
		}
		if r.URL.Path != "/api/suite/signin" {
			http.NotFound(w, r)
			return
		}
		tok, _ := body["idToken"].(string)
		nonce, _ := body["nonce"].(string)
		if tok == "" {
			reply(400, nil)
			return
		}
		parts := strings.Split(tok, ".")
		if len(parts) != 3 {
			reply(400, nil)
			return
		}
		var cl suitetoken.Claims
		if f.allowNone && strings.HasSuffix(tok, ".") {
			pb, _ := b64.DecodeString(parts[1])
			_ = json.Unmarshal(pb, &cl)
		} else {
			var err error
			if cl, err = suitetokentest.Parse(tok, key); err != nil {
				reply(401, nil)
				return
			}
		}
		now := time.Now().Unix()
		window := int64(suitetoken.ReplayWindow / time.Second)
		if cl.Iss != "https://box.local" || cl.Aud != "drift" || cl.Exp <= now || cl.Iat > now+300 || cl.Nonce != nonce || (!f.skipJTI && f.seen[cl.Jti]) ||
			cl.Iat <= 0 || cl.Exp > now+window || cl.Exp-cl.Iat > window || !suitetoken.SubPattern.MatchString(cl.Sub) {
			reply(401, nil)
			return
		}
		f.seen[cl.Jti] = true
		p := f.people[cl.Sub]
		if p == nil {
			p = map[string]any{"sub": cl.Sub, "enabled": true}
			f.people[cl.Sub] = p
		}
		if en, _ := p["enabled"].(bool); !en && !f.ignoreDisabled {
			reply(403, nil)
			return
		}
		reply(200, map[string]any{"ok": true})
	})
}

var b64 = base64.RawURLEncoding

func runAgainst(t *testing.T, f *fakeSuiteApp, standalone bool) (string, int) {
	f.people, f.seen = map[string]map[string]any{}, map[string]bool{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	var out bytes.Buffer
	n := run(Config{App: "drift", URL: srv.URL, Secret: testSecret, YardURL: "https://box.local", Standalone: standalone}, &out)
	return out.String(), n
}

func TestConformantAppPasses(t *testing.T) {
	out, n := runAgainst(t, &fakeSuiteApp{}, false)
	if n != 0 {
		t.Fatalf("%d failures:\n%s", n, out)
	}
	for _, want := range []string{"sign-in with alg none is 401", "a replayed jti is 401", "a disabled person is 403", "sign-in with wrong key is 401", "iat in the future", "password sign-in is refused for the owner", "PUT dbadmin creates the superuser", "GET dbadmin with wrong key is 401"} {
		if !strings.Contains(out, want) {
			t.Errorf("check %q did not run:\n%s", want, out)
		}
	}
}

func TestEachBrokenRuleIsCaught(t *testing.T) {
	for name, f := range map[string]*fakeSuiteApp{
		"alg none accepted":        {allowNone: true},
		"jti not remembered":       {skipJTI: true},
		"push key not checked":     {ignorePushKey: true},
		"disabled person signs in": {ignoreDisabled: true},
		"the owner has a password": {allowPassword: true},
		"dbadmin without the key":  {dbadminOpen: true},
	} {
		if out, n := runAgainst(t, f, false); n == 0 {
			t.Errorf("%s was not caught:\n%s", name, out)
		}
	}
}

func TestConfigRouteIsOptionalButCheckedWhenPresent(t *testing.T) {
	out, n := runAgainst(t, &fakeSuiteApp{}, false)
	if n != 0 || !strings.Contains(out, "PUT /api/suite/config is optional") {
		t.Fatalf("an app without the route:\n%s", out)
	}
	out, n = runAgainst(t, &fakeSuiteApp{config: true}, false)
	if n != 0 {
		t.Fatalf("an app with the route failed:\n%s", out)
	}
	for _, want := range []string{"config without authorization is 401", "config with a wrong key is 401", "PUT config", "an origin that is not https is 400", "PUT config with empty values clears them"} {
		if !strings.Contains(out, want) {
			t.Errorf("check %q did not run:\n%s", want, out)
		}
	}
	for name, f := range map[string]*fakeSuiteApp{
		"config key not checked": {config: true, configIgnoreKey: true},
		"config takes anything":  {config: true, configAcceptsAnything: true},
	} {
		if out, n := runAgainst(t, f, false); n == 0 {
			t.Errorf("%s was not caught:\n%s", name, out)
		}
	}
}

func TestStandaloneWants404(t *testing.T) {
	if out, n := runAgainst(t, &fakeSuiteApp{standalone: true}, true); n != 0 {
		t.Errorf("a standalone app failed:\n%s", out)
	}
	if _, n := runAgainst(t, &fakeSuiteApp{}, true); n == 0 {
		t.Error("a managed app passed as standalone")
	}
}

func TestTokenMintingMatchesTheContract(t *testing.T) {
	keys, _ := suitetoken.Derive(testSecret)
	key := keys.Signin
	now := time.Now().Unix()
	tok, err := suitetoken.Sign(suitetoken.Claims{Iss: "https://box.local", Aud: "drift", Sub: "abc", Iat: now, Exp: now + 120, Nonce: "n", Jti: "j", Name: "A", Email: "a@x.y", Role: "admin"}, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := suitetokentest.Parse(tok, key)
	if err != nil || c.Role != "admin" || c.Exp-c.Iat != 120 {
		t.Fatalf("parse: %+v %v", c, err)
	}
	if _, err := suitetokentest.Parse(tok, make([]byte, 32)); err == nil {
		t.Error("a wrong key verified")
	}
	none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + strings.Split(tok, ".")[1] + "."
	if _, err := suitetokentest.Parse(none, key); err == nil {
		t.Error("alg none verified")
	}
	if len(keys.Push) != 64 || keys.Push == string(key) {
		t.Error("push key shape")
	}
	if _, err := suitetoken.Derive("zz"); err == nil {
		t.Error("a short secret was accepted")
	}
}

// An app that rate-limits sign-in answers 429 during the burst of negative cases: the check waits and tries again
// instead of counting the 429 as the app's answer.
func TestSignInWaitsOutARateLimit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	var out bytes.Buffer
	c := &checker{cfg: Config{URL: srv.URL, RateWait: time.Millisecond}, out: &out, client: srv.Client()}
	if st, _ := c.signinWith("x", "y"); st != http.StatusUnauthorized || calls != 3 {
		t.Fatalf("status %d after %d calls, want 401 after 3", st, calls)
	}
	if !strings.Contains(out.String(), "rate limited") {
		t.Errorf("the wait is not reported: %q", out.String())
	}
}
