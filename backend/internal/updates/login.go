// @file login.go
// @description Tries a registry sign-in without touching an image: a GET on /v2/ answered with the credentials the registry's own challenge asks for.
// Used by: internal/registries (the "Test" button).
package updates

import (
	"context"
	"fmt"
	"net/http"
)

// CheckLogin reports whether the registry accepts cred. The answer is nil, ErrUnauthorized (wrong or not allowed) or an
// error for a registry that could not be reached or spoke nonsense. registry is a name as in an image reference
// ("docker.io", "ghcr.io", "nas.lan:5000"). The secret is only ever sent to that registry and to the token realm it names.
func (r *Registry) CheckLogin(ctx context.Context, registry string, cred Credential) error {
	ref := Ref{Registry: registry}
	u := r.base(ref.APIHost()) + "/v2/"
	// GET, as the distribution spec and the docker CLI use: ghcr.io answers HEAD /v2/ with 405 Method Not Allowed.
	ping := func(authorization string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, fmt.Errorf("request %s: %w", u, err)
		}
		req.Header.Set("User-Agent", "yard-update-check")
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		resp, err := r.client().Do(req)
		if err != nil {
			return nil, fmt.Errorf("ask %s: %w", ref.APIHost(), err)
		}
		resp.Body.Close()
		return resp, nil
	}
	resp, err := ping("")
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		// An open registry accepts anything; the sign-in is simply not needed.
		return nil
	case http.StatusUnauthorized:
	default:
		return fmt.Errorf("%s answered %d", ref.APIHost(), resp.StatusCode)
	}
	key := ref.APIHost() + " login " + cred.Username
	r.mu.Lock()
	delete(r.tokens, key)
	r.mu.Unlock()
	if err := r.authorize(ctx, key, resp.Header.Get("WWW-Authenticate"), "", cred, true); err != nil {
		return err
	}
	resp, err = ping(r.cachedToken(key))
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	}
	return fmt.Errorf("%s answered %d", ref.APIHost(), resp.StatusCode)
}
