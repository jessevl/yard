// @file registry.go
// @description A small OCI distribution client: anonymous token auth as the registry's own challenge asks for it, the digest a tag points at (for this platform), the sizes of its layers, and tag listing.
// Used by: check.go, internal/compass (how much its image downloads).
//
// Any registry that speaks the OCI distribution API works (Docker Hub, ghcr.io, quay.io, a self-hosted one): the host
// comes from the image reference and the token endpoint from the registry's WWW-Authenticate challenge, so no
// registry is built in. Only anonymous access is supported; a private image reports ErrUnauthorized and its check
// shows "needs sign-in" instead of failing silently. Credentials for a registry (Registry.Credentials) answer a
// Basic challenge directly and are sent to a Bearer token endpoint, which is how private images are checked.
package updates

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnauthorized: the registry wants credentials Yard does not have.
	ErrUnauthorized = errors.New("the registry needs a sign-in")
	// ErrNotFound: the registry has no such repository or tag.
	ErrNotFound = errors.New("the registry has no such image or tag")
)

// Manifest media types, newest first: a registry answers with whichever of these it has for the tag.
var manifestAccept = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

// Platform is the machine the images run on.
type Platform struct {
	OS, Arch, Variant string
}

// Registry talks to registries.
type Registry struct {
	// HTTP is the client; nil means one with a 30 s timeout.
	HTTP *http.Client
	// BaseURL turns a registry API host into its base URL. Nil means "https://" + host ("http://" for a registry on this machine). Tests point it at a server.
	BaseURL func(host string) string
	// Credentials returns the sign-in for a registry name as it appears in an image reference ("docker.io", "ghcr.io"),
	// or ok=false for none. Nil means anonymous only. It is called per request, so changes apply at once.
	Credentials func(registry string) (Credential, bool)
	// Platform selects the manifest in an index; the zero value means linux on the architecture Yard runs on.
	Platform Platform

	mu     sync.Mutex
	tokens map[string]token
}

// Credential is a username and password or access token for one registry.
type Credential struct{ Username, Secret string }

func (c Credential) basic() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Username+":"+c.Secret))
}

func (r *Registry) credential(registry string) (Credential, bool) {
	if r.Credentials == nil {
		return Credential{}, false
	}
	return r.Credentials(registry)
}

// token is an Authorization header value (Bearer or Basic) with its expiry.
type token struct {
	value   string
	expires time.Time
}

func (r *Registry) client() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (r *Registry) base(host string) string {
	if r.BaseURL != nil {
		return strings.TrimRight(r.BaseURL(host), "/")
	}
	if isLoopback(host) {
		return "http://" + host
	}
	return "https://" + host
}

// isLoopback is a registry on this machine (localhost, 127.0.0.0/8, ::1). Docker itself talks plain HTTP to those
// without any setting, so a registry run next to Yard for a home lab works in `docker pull` and has to work here.
func isLoopback(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.IsLoopback()
}

// Resolved is what a tag points at today.
type Resolved struct {
	// Index is the digest of the tag's manifest or manifest list; it is what `docker pull` records in RepoDigests.
	Index string
	// Platform is the digest of the manifest for this machine's platform; equal to Index for a single manifest.
	Platform string
}

// Digest is the digest the tag points at, from a HEAD request, which does not count against Docker Hub's pull limit.
func (r *Registry) Digest(ctx context.Context, ref Ref) (string, error) {
	resp, err := r.get(ctx, ref, http.MethodHead, "/manifests/"+ref.EffectiveTag(), manifestAccept)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if d := resp.Header.Get("Docker-Content-Digest"); d != "" {
		return d, nil
	}
	// A registry that does not send the header: read the manifest and hash it.
	res, err := r.ResolvePlatform(ctx, ref)
	return res.Index, err
}

// ResolvePlatform fetches the tag's manifest and, for an index, the digest of the child for this platform.
func (r *Registry) ResolvePlatform(ctx context.Context, ref Ref) (Resolved, error) {
	out, _, err := r.resolve(ctx, ref)
	return out, err
}

// resolve is ResolvePlatform with the manifest's body when the tag points at one directly (nil for an index).
func (r *Registry) resolve(ctx context.Context, ref Ref) (Resolved, []byte, error) {
	body, mediaType, digest, err := r.manifest(ctx, ref, ref.EffectiveTag())
	if err != nil {
		return Resolved{}, nil, err
	}
	out := Resolved{Index: digest, Platform: digest}
	if !isIndex(mediaType, body) {
		return out, body, nil
	}
	child, err := PickPlatform(body, r.platform())
	if err != nil {
		return Resolved{}, nil, fmt.Errorf("%s: %w", ref.Name(), err)
	}
	out.Platform = child
	return out, nil, nil
}

// manifest fetches the manifest a tag or digest names, with its media type and digest.
func (r *Registry) manifest(ctx context.Context, ref Ref, reference string) (body []byte, mediaType, digest string, err error) {
	resp, err := r.get(ctx, ref, http.MethodGet, "/manifests/"+reference, manifestAccept)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", "", fmt.Errorf("read manifest of %s: %w", ref.Name(), err)
	}
	mediaType, _, _ = strings.Cut(resp.Header.Get("Content-Type"), ";")
	digest = resp.Header.Get("Docker-Content-Digest")
	if digest == "" {
		sum := sha256.Sum256(body)
		digest = "sha256:" + hex.EncodeToString(sum[:])
	}
	return body, strings.TrimSpace(mediaType), digest, nil
}

// Layers lists the layers of the tag's image for this platform with their download sizes, each once.
func (r *Registry) Layers(ctx context.Context, ref Ref) ([]Layer, error) {
	res, body, err := r.resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if body == nil {
		if body, _, _, err = r.manifest(ctx, ref, res.Platform); err != nil {
			return nil, err
		}
	}
	layers, err := ParseLayers(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref.Name(), err)
	}
	return layers, nil
}

// Tags lists a repository's tags, following the registry's pagination up to a limit.
func (r *Registry) Tags(ctx context.Context, ref Ref) ([]string, error) {
	var all []string
	path := "/tags/list?n=1000"
	for page := 0; page < 10 && path != ""; page++ {
		resp, err := r.get(ctx, ref, http.MethodGet, path, "application/json")
		if err != nil {
			return all, err
		}
		var out struct {
			Tags []string `json:"tags"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out)
		next := nextLink(resp.Header.Get("Link"))
		resp.Body.Close()
		if err != nil {
			return all, fmt.Errorf("read tags of %s: %w", ref.Name(), err)
		}
		all = append(all, out.Tags...)
		path = ""
		if next != "" {
			// A Link may be absolute or relative to the registry; keep only what follows /v2/<repo>.
			if u, err := url.Parse(next); err == nil {
				path = strings.TrimPrefix(u.RequestURI(), "/v2/"+ref.Repo)
			}
		}
	}
	return all, nil
}

var linkRe = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

// nextLink reads the rel="next" target of an RFC 5988 Link header.
func nextLink(h string) string {
	if m := linkRe.FindStringSubmatch(h); m != nil {
		return m[1]
	}
	return ""
}

// get requests /v2/<repo><path>, answering one authentication challenge. The caller closes the body.
func (r *Registry) get(ctx context.Context, ref Ref, method, path, accept string) (*http.Response, error) {
	u := r.base(ref.APIHost()) + "/v2/" + ref.Repo + path
	scope := "repository:" + ref.Repo + ":pull"
	cred, haveCred := r.credential(ref.Registry)
	tokKey := ref.APIHost() + " " + scope
	if haveCred {
		// A sign-in change must not reuse a token the old one obtained.
		tokKey += " " + cred.Username
	}

	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, fmt.Errorf("request %s: %w", u, err)
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "yard-update-check")
		if t := r.cachedToken(tokKey); t != "" {
			req.Header.Set("Authorization", t)
		}
		resp, err := r.client().Do(req)
		if err != nil {
			return nil, fmt.Errorf("ask %s: %w", ref.APIHost(), err)
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return resp, nil
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			challenge := resp.Header.Get("WWW-Authenticate")
			resp.Body.Close()
			if err := r.authorize(ctx, tokKey, challenge, scope, cred, haveCred); err != nil {
				return nil, fmt.Errorf("%s: %w", ref.Name(), err)
			}
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			resp.Body.Close()
			return nil, fmt.Errorf("%s: %w", ref.Name(), ErrUnauthorized)
		case resp.StatusCode == http.StatusNotFound:
			resp.Body.Close()
			return nil, fmt.Errorf("%s: %w", ref.Name(), ErrNotFound)
		default:
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
			resp.Body.Close()
			return nil, fmt.Errorf("%s answered %d for %s: %s", ref.APIHost(), resp.StatusCode, ref.Name(), strings.TrimSpace(string(msg)))
		}
	}
}

func (r *Registry) cachedToken(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tokens[key]; ok && time.Now().Before(t.expires) {
		return t.value
	}
	return ""
}

// authorize answers a challenge. A Bearer challenge is answered by asking the realm for a token, signed in with the
// registry's credentials when Yard has some and anonymously otherwise; a Basic challenge needs credentials.
func (r *Registry) authorize(ctx context.Context, key, header, scope string, cred Credential, haveCred bool) error {
	ch, err := ParseChallenge(header)
	if err != nil {
		return err
	}
	if strings.EqualFold(ch.Scheme, "basic") {
		if !haveCred {
			return ErrUnauthorized
		}
		r.remember(key, token{value: cred.basic(), expires: time.Now().Add(5 * time.Minute)})
		return nil
	}
	if !strings.EqualFold(ch.Scheme, "bearer") {
		return ErrUnauthorized
	}
	realm, err := url.Parse(ch.Params["realm"])
	if err != nil || realm.Scheme == "" || realm.Host == "" {
		return fmt.Errorf("the registry sent a bad token realm %q", ch.Params["realm"])
	}
	q := realm.Query()
	if s := ch.Params["service"]; s != "" {
		q.Set("service", s)
	}
	// Ask for the scope we need, not whatever the challenge carries, so one token answers one repository.
	if scope != "" {
		q.Set("scope", scope)
	}
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return fmt.Errorf("token request: %w", err)
	}
	req.Header.Set("User-Agent", "yard-update-check")
	if haveCred {
		req.Header.Set("Authorization", cred.basic())
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return fmt.Errorf("ask %s for a token: %w", realm.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d for a token", realm.Host, resp.StatusCode)
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return fmt.Errorf("read token from %s: %w", realm.Host, err)
	}
	tok := out.Token
	if tok == "" {
		tok = out.AccessToken
	}
	if tok == "" {
		return fmt.Errorf("%s sent no token", realm.Host)
	}
	// The spec's default lifetime is 60 s; renew a little early.
	life := time.Duration(out.ExpiresIn) * time.Second
	if life <= 0 {
		life = 60 * time.Second
	}
	r.remember(key, token{value: "Bearer " + tok, expires: time.Now().Add(life - 10*time.Second)})
	return nil
}

func (r *Registry) remember(key string, t token) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tokens == nil {
		r.tokens = map[string]token{}
	}
	r.tokens[key] = t
}
