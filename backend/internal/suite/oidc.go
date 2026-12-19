// @file oidc.go
// @description Sign-in with Yard for the suite apps (docs/api/suite-accounts.md): POST /api/yard/oidc/authorize. The browser arrives at Yard's /authorize page with the app's query; once the person is signed in the page posts it here. Yard checks the client (an installed, managed suite app), the redirect (<origin>/suite/callback with an origin Yard routes to that app), the exact response_type, response_mode and scope, state and nonce, and that the person has the app; then it answers the redirect with an HS256 id_token in the fragment. A bad client or redirect never gets a redirect. Every sign-in issued is audited (who, which app; never the token).
// Used by: api.go.
package suite

import (
	"net/http"
	"net/url"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/jessevl/frameer/go/suitetoken"

	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/network"
)

type authorizeRequest struct {
	ClientID     string `json:"client_id"`
	RedirectURI  string `json:"redirect_uri"`
	ResponseType string `json:"response_type"`
	ResponseMode string `json:"response_mode"`
	Scope        string `json:"scope"`
	State        string `json:"state"`
	Nonce        string `json:"nonce"`
}

// authorizeError is the answer for a request Yard refuses; Kind tells the page which screen to show.
func authorizeError(e *core.RequestEvent, status int, kind, msg string, extra map[string]any) error {
	data := map[string]any{"kind": kind}
	for k, v := range extra {
		data[k] = v
	}
	return e.JSON(status, map[string]any{"status": status, "message": msg, "data": data})
}

func validParam(v string) bool {
	if len(v) < 1 || len(v) > 128 {
		return false
	}
	for _, r := range v {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

func (s *Service) authorizeHandler(e *core.RequestEvent) error {
	if err := auth.RequireUser(e); err != nil {
		return err
	}
	var req authorizeRequest
	if err := e.BindBody(&req); err != nil {
		return authorizeError(e, http.StatusBadRequest, "request", "This sign-in link is not complete.", nil)
	}
	a, ok := Find(req.ClientID)
	if !ok {
		return authorizeError(e, http.StatusBadRequest, "client", "Yard does not know this app.", nil)
	}
	if st, installed := s.deploy.State(a.ID); !installed || st == "failed" {
		return authorizeError(e, http.StatusBadRequest, "client", a.Name+" is not installed on this Yard.", nil)
	}
	if !s.redirectAllowed(a, req.RedirectURI) {
		return authorizeError(e, http.StatusBadRequest, "redirect", "This sign-in link points somewhere "+a.Name+" does not live.", map[string]any{"app": a.Name})
	}
	if req.ResponseType != "id_token" || req.ResponseMode != "fragment" || req.Scope != "openid profile email" || !validParam(req.State) || !validParam(req.Nonce) {
		return authorizeError(e, http.StatusBadRequest, "request", "This sign-in link is not complete.", map[string]any{"app": a.Name})
	}
	issuer, ok, err := s.deploy.EnvValue(a.ID, a.yardURLVar())
	secret, serr := s.deploy.Secret(a.ID, a.suiteSecretVar())
	if err != nil || !ok || serr != nil {
		return authorizeError(e, http.StatusBadRequest, "client", a.Name+" is not set up to sign in with Yard yet.", map[string]any{"app": a.Name})
	}
	s.ensureOwnerRows()
	person, err := s.app.FindRecordById("users", e.Auth.Id)
	if err != nil {
		return e.UnauthorizedError("Sign in first.", nil)
	}
	role := s.RoleOf(person, a.ID)
	if role == "" {
		owner := ""
		if o := s.ownerRecord(); o != nil {
			owner = o.GetString("name")
		}
		return authorizeError(e, http.StatusForbidden, "no-access", "You don't have "+a.Name+" yet.", map[string]any{"app": a.Name, "owner": owner})
	}
	keys, err := suitetoken.Derive(secret)
	if err != nil {
		return e.InternalServerError("", err)
	}
	claims, err := suitetoken.NewClaims(issuer, a.ID, person.Id, req.Nonce, s.opts.Now())
	if err != nil {
		return e.InternalServerError("", err)
	}
	claims.Name, claims.Email, claims.Role = personName(person), person.GetString("email"), role
	tok, err := suitetoken.Sign(claims, keys.Signin)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: "suite.signin", Target: "app:" + a.ID, IP: network.ClientAddr(e.Request),
		Detail: map[string]any{"app": a.ID, "person": person.GetString("name"), "role": role}}); err != nil {
		return e.InternalServerError("", err)
	}
	frag := url.Values{"id_token": {tok}, "state": {req.State}}.Encode()
	return e.JSON(http.StatusOK, map[string]string{"redirect": req.RedirectURI + "#" + frag})
}

// redirectAllowed: <origin>/suite/callback with nothing else, where origin is one Yard routes to the app.
func (s *Service) redirectAllowed(a App, uri string) bool {
	const suffix = "/suite/callback"
	if !strings.HasSuffix(uri, suffix) {
		return false
	}
	u, err := url.Parse(uri)
	if err != nil || u.Path != suffix || u.RawQuery != "" || u.Fragment != "" || u.User != nil || u.Opaque != "" || strings.Contains(uri, "#") || strings.Contains(uri, "?") {
		return false
	}
	origin := strings.TrimSuffix(uri, suffix)
	for _, o := range s.originsOf(a) {
		if strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}
