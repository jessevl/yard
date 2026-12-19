// @file suite_test.go
// @description Tests of the suite: the bundled files analyse clean, the install and claim jobs against a fake app, the setup token (random, sealed, never logged, spent once) and the loopback-only claim call.
package suite

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"yard/internal/compose"
)

func TestBundledFilesAnalyseWithoutTheWarningsThatMatter(t *testing.T) {
	for _, a := range Apps {
		t.Run(a.ID, func(t *testing.T) {
			text, err := a.Compose()
			if err != nil {
				t.Fatal(err)
			}
			image, err := a.Image()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(text, "image: "+image+"\n") {
				t.Errorf("the file does not pin %s", image)
			}
			if strings.Contains(text, "build:") || strings.Contains(text, ":latest") {
				t.Error("a suite file never builds and never uses latest")
			}
			if want := fmt.Sprintf(`"127.0.0.1:%d:%d"`, a.Port, a.Port); !strings.Contains(text, want) {
				t.Errorf("the port is not published on loopback only: want %s", want)
			}
			env := []compose.EnvVar{
				{Name: a.publicURLVar(), Value: "https://" + a.ID + ".local"},
				{Name: a.setupTokenVar(), Value: "t"},
				{Name: a.trustedHeadersVar(), Value: TrustedProxyHeader},
				{Name: "SECRET_KEY", Value: "k"},
			}
			if a.Media {
				url, key := a.SABnzbdVars()
				env = append(env, compose.EnvVar{Name: mediaRootVar, Value: "/mnt/data/media-stack"}, compose.EnvVar{Name: "PUID", Value: "999"}, compose.EnvVar{Name: "PGID", Value: "999"},
					compose.EnvVar{Name: url, Value: "http://sabnzbd:8080"}, compose.EnvVar{Name: key, Value: "k"})
			}
			if a.SuiteAppsVar != "" {
				// The bundled file may lack the line: install adds it with the value (suiteAppsCompose).
				text := WithEnvLines(text, a.SuiteAppsVar)
				if want := "      " + a.SuiteAppsVar + ": ${" + a.SuiteAppsVar + "}\n"; !strings.Contains(text, want) {
					t.Errorf("the file needs %q", want)
				}
				env = append(env, compose.EnvVar{Name: a.SuiteAppsVar, Value: "Harbour=https://harbour.local"})
			}
			an := compose.Analyze(context.Background(), text, compose.Options{Slug: a.ID, AppsDir: "/srv/yard/apps", Env: env})
			if !an.Valid {
				t.Fatalf("errors: %+v", an.Errors)
			}
			for _, w := range an.Warnings {
				t.Logf("warning %s: %s", w.Code, w.Message)
				if w.Code == "no-healthcheck" || w.Code == "latest-tag" || w.Code == "network-label" {
					t.Errorf("warning %s: %s", w.Code, w.Message)
				}
			}
			if an.WebPort == nil || an.WebPort.Container != a.Port || an.WebPort.Published != a.Port || an.WebPort.Source != "label" {
				t.Errorf("web port %+v", an.WebPort)
			}
			if an.Labels.Network != "" {
				t.Errorf("yard.network = %q, want none", an.Labels.Network)
			}
			for _, v := range an.Variables {
				if v.Status == "missing" {
					t.Errorf("variable %s has no value", v.Name)
				}
			}
		})
	}
}

func TestInstallDeploysThenClaimsOnce(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})

	deployJob, claimJob := h.installApp(t, "harbour")
	if deployJob.GetString("status") != "succeeded" || claimJob.GetString("status") != "succeeded" {
		t.Fatalf("deploy %s %q, claim %s %q", deployJob.GetString("status"), deployJob.GetString("error"), claimJob.GetString("status"), claimJob.GetString("error"))
	}
	if deployJob.GetString("kind") != "app.deploy" || claimJob.GetString("kind") != JobClaim {
		t.Errorf("kinds %s, %s", deployJob.GetString("kind"), claimJob.GetString("kind"))
	}
	hits := app.hits()
	if len(hits) != 1 {
		t.Fatalf("the app was called %d times, want once", len(hits))
	}
	c := hits[0]
	if c.Body.Household.Name != "The Bakkers" || c.Body.Household.TimeZone != "Europe/Amsterdam" || c.Body.Admin.Email != "jelle@example.com" || c.Body.PublicURL != "https://harbour.local" {
		t.Errorf("claim body %+v", c.Body)
	}
	// The token the app got is the one in the app's .env, which is what the app was started with.
	if !strings.Contains(h.envOf(t, "harbour"), "HARBOUR_SETUP_TOKEN="+c.Token) {
		t.Error(".env does not hold the token the claim carried")
	}
	if !strings.Contains(h.envOf(t, "harbour"), "HARBOUR_TRUSTED_PROXY_HEADERS=X-Forwarded-For") {
		t.Error("the trusted proxy header is not set")
	}

	// The link is readable by an admin only, never cached.
	res := h.do("GET", "/api/yard/suite/harbour/claim", h.admin, nil)
	if res.Code != 200 || res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), fakeLink) {
		t.Errorf("claim = %d %q %s", res.Code, res.Header().Get("Cache-Control"), res.Body)
	}
	for _, tok := range []string{"", h.other} {
		if res := h.do("GET", "/api/yard/suite/harbour/claim", tok, nil); res.Code != 401 && res.Code != 403 {
			t.Errorf("claim with token %q = %d", tok, res.Code)
		}
	}
	var list struct {
		Apps []View `json:"apps"`
	}
	if err := json.Unmarshal(h.do("GET", "/api/yard/suite", h.admin, nil).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Apps) != 4 || list.Apps[0].ID != "harbour" || !list.Apps[0].Installed || list.Apps[0].State != "deployed" || list.Apps[0].Claim != "ready" || list.Apps[1].Installed {
		t.Errorf("list %+v", list.Apps)
	}

	// Installing again is refused, and the app is not called again.
	if res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, installBody()); res.Code != 409 {
		t.Errorf("second install = %d", res.Code)
	}
	if n := len(app.hits()); n != 1 {
		t.Errorf("%d calls after a second install", n)
	}
}

func TestSetupTokenIsRandomSealedAndNeverLogged(t *testing.T) {
	harbour := newFakeApp(t, okAnswer)
	drift := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": harbour.port(), "drift": drift.port()})
	h.installApp(t, "harbour")
	h.installApp(t, "drift")

	t1, t2 := harbour.hits()[0].Token, drift.hits()[0].Token
	for _, tok := range []string{t1, t2} {
		raw, err := hex.DecodeString(tok)
		if err != nil || len(raw) != 32 {
			t.Fatalf("token %q is not 32 hex-encoded bytes", tok)
		}
	}
	if t1 == t2 {
		t.Error("two installs got the same token")
	}

	// Sealed at rest, the way Yard seals every other secret.
	rec, err := h.srv.App.FindFirstRecordByData("apps", "slug", "harbour")
	if err != nil {
		t.Fatal(err)
	}
	var sealed map[string]string
	if err := rec.UnmarshalJSONField("secrets", &sealed); err != nil {
		t.Fatal(err)
	}
	s := sealed["HARBOUR_SETUP_TOKEN"]
	if !strings.HasPrefix(s, "v1:") || strings.Contains(s, t1) {
		t.Errorf("token is not sealed: %q", s)
	}
	if plain, err := h.box.Open(s); err != nil || plain != t1 {
		t.Errorf("sealed token opens to %q, %v", plain, err)
	}

	// Never anywhere else Yard writes or answers.
	all := h.everythingYardKeeps(t)
	for _, secret := range []string{t1, t2, fakeLink, "ZmFrZS1jbGFpbS1zZWNyZXQ"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q leaked into Yard's records, logs or answers", secret)
		}
	}
	if !strings.Contains(all, "one-time link is ready") {
		t.Error("the log should say a link is ready (without showing it)")
	}
}

func TestAnErrorFromTheAppNeverEchoesTheToken(t *testing.T) {
	var seen atomic.Value
	app := newFakeApp(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("X-Setup-Token"))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"status":400,"message":"bad token %s"}`, r.Header.Get("X-Setup-Token"))
	})
	h := newHarness(t, map[string]int{"harbour": app.port()})
	_, claim := h.installApp(t, "harbour")
	tok, _ := seen.Load().(string)
	if claim.GetString("status") != "failed" || tok == "" {
		t.Fatalf("claim %s %q", claim.GetString("status"), claim.GetString("error"))
	}
	if !strings.Contains(claim.GetString("error"), "400") || strings.Contains(h.everythingYardKeeps(t), tok) {
		t.Errorf("error %q, or the token leaked", claim.GetString("error"))
	}
	if n := len(app.hits()); n != 1 {
		t.Errorf("a 400 is final: %d calls", n)
	}
	if got := h.do("GET", "/api/yard/suite/harbour/claim", h.admin, nil).Code; got != 404 {
		t.Errorf("claim after a failure = %d", got)
	}
}

func TestClaimIsSpentOnce(t *testing.T) {
	app := newFakeApp(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 0 {
			okAnswer(n, w, r)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"status":409,"message":"already claimed"}`))
	})
	h := newHarness(t, map[string]int{"harbour": app.port()})
	_, claim := h.installApp(t, "harbour")
	if claim.GetString("status") != "succeeded" {
		t.Fatal(claim.GetString("error"))
	}
	// Nothing in Yard calls twice: a second call straight to the client gets the app's 409, which is final.
	_, err := postClaim(context.Background(), loopbackClient(), app.port(), "x", claimRequest{})
	var se *statusError
	if err == nil || !errors.As(err, &se) || se.Status != 409 {
		t.Fatalf("second call: %v", err)
	}
	if n := len(app.hits()); n != 2 {
		t.Errorf("%d calls", n)
	}
}

func TestClaimRetriesOnlyWhileTheAppIsNotReady(t *testing.T) {
	app := newFakeApp(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		okAnswer(n, w, r)
	})
	h := newHarness(t, map[string]int{"harbour": app.port()})
	_, claim := h.installApp(t, "harbour")
	if claim.GetString("status") != "succeeded" || len(app.hits()) != 3 {
		t.Errorf("status %s %q after %d calls", claim.GetString("status"), claim.GetString("error"), len(app.hits()))
	}
}

func TestNoClaimWhenTheDeployFailed(t *testing.T) {
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.upFails = true
	deployJob, claim := h.installApp(t, "harbour")
	if deployJob.GetString("status") != "failed" || claim.GetString("status") != "failed" {
		t.Errorf("deploy %s, claim %s", deployJob.GetString("status"), claim.GetString("status"))
	}
	if n := len(app.hits()); n != 0 {
		t.Errorf("the app was called %d times although it never started", n)
	}
}

func TestClaimGoesOnlyToLoopback(t *testing.T) {
	if got := claimURL(8070); got != "http://127.0.0.1:8070/api/setup/claim" {
		t.Errorf("claim URL %q", got)
	}
	// The call reaches the fake app on 127.0.0.1 and nothing names another host.
	app := newFakeApp(t, okAnswer)
	h := newHarness(t, map[string]int{"harbour": app.port()})
	h.installApp(t, "harbour")
	c := app.hits()[0]
	if !strings.HasPrefix(c.Remote, "127.0.0.1:") || !strings.HasPrefix(c.Host, "127.0.0.1:") {
		t.Errorf("call from %s to host %s", c.Remote, c.Host)
	}

	// The dialer refuses everything else, whatever a URL says.
	cl := loopbackClient()
	for _, target := range []string{"http://localhost:8070/", "http://10.0.0.5:8070/", "http://[::1]:8070/", "http://example.com/"} {
		resp, err := cl.Get(target)
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s was dialed", target)
		} else if !strings.Contains(err.Error(), "refusing to dial") {
			t.Errorf("%s: %v", target, err)
		}
	}

	// A redirect is not followed, so an app cannot send Yard's token elsewhere.
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	redirecting := newFakeApp(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	})
	h2 := newHarness(t, map[string]int{"harbour": redirecting.port()})
	_, claim := h2.installApp(t, "harbour")
	if elsewhere.Load() != 0 {
		t.Error("the redirect was followed")
	}
	if claim.GetString("status") != "failed" || !strings.Contains(claim.GetString("error"), "302") {
		t.Errorf("claim %s %q", claim.GetString("status"), claim.GetString("error"))
	}
}

func TestInstallEndpointRules(t *testing.T) {
	h := newHarness(t, nil)
	if res := h.do("POST", "/api/yard/suite/harbour/install", "", installBody()); res.Code != 401 {
		t.Errorf("no session = %d", res.Code)
	}
	if res := h.do("POST", "/api/yard/suite/harbour/install", h.other, installBody()); res.Code != 403 {
		t.Errorf("shares account = %d", res.Code)
	}
	if res := h.do("POST", "/api/yard/suite/nextcloud/install", h.admin, installBody()); res.Code != 404 {
		t.Errorf("an app outside the suite = %d", res.Code)
	}
	for name, mutate := range map[string]func(m map[string]any){
		"no household name": func(m map[string]any) { m["household"] = map[string]any{"name": " ", "timeZone": "UTC"} },
		"bad zone":          func(m map[string]any) { m["household"] = map[string]any{"name": "H", "timeZone": "../etc"} },
		"bad e-mail":        func(m map[string]any) { m["admin"] = map[string]any{"name": "J", "email": "nope"} },
		"address with path": func(m map[string]any) { m["publicUrl"] = "https://harbour.local/x" },
		"ftp address":       func(m map[string]any) { m["publicUrl"] = "ftp://harbour.local" },
	} {
		body := installBody()
		mutate(body)
		if res := h.do("POST", "/api/yard/suite/harbour/install", h.admin, body); res.Code != 422 {
			t.Errorf("%s = %d: %s", name, res.Code, res.Body)
		}
	}
	if _, ok := h.dep.State("harbour"); ok {
		t.Error("a refused install left an app behind")
	}
}

func TestLighthouseGetsAGeneratedSecretKey(t *testing.T) {
	for _, id := range []string{"lighthouse"} {
		t.Run(id, func(t *testing.T) {
			app := newFakeApp(t, okAnswer)
			h := newHarness(t, map[string]int{id: app.port()})
			h.installApp(t, id)
			env := h.envOf(t, id)
			m := regexp.MustCompile(`(?m)^SECRET_KEY=(.+)$`).FindStringSubmatch(env)
			if m == nil || len(m[1]) < 24 {
				t.Errorf("SECRET_KEY missing or short in .env")
			}
		})
	}
}
