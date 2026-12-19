// @file check.go
// @description Looks for a newer Yard release: the latest GitHub release of jessevl/yard (version and notes) and the digest of its image on ghcr.io, with a clear "can't check" state when the repository or package is private and no token is set.
// Used by: service.go.
//
// While the repository is private, GitHub answers an anonymous request for its releases with 404 and ghcr.io answers 401.
// Both are reported as reason "needs_token" instead of as errors: the check did not fail, it is not allowed yet.
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"yard/internal/updates"
)

// Check states and reasons, as the API reports them.
const (
	StateNever     = "never"
	StateOK        = "ok"
	StateCantCheck = "cant_check"

	ReasonNeedsToken = "needs_token"
	// ReasonTokenRejected: a token is saved but GitHub does not accept it (401) or it cannot read the repository (404);
	// the message says which.
	ReasonTokenRejected = "token_rejected"
	ReasonRateLimited   = "rate_limited"
	ReasonOffline       = "offline"
	ReasonError         = "error"
)

// maxNotes bounds the release notes kept and shown.
const maxNotes = 20000

// Release is the newest release, as the API shows it.
type Release struct {
	Version string `json:"version"`
	Tag     string `json:"tag"`
	Notes   string `json:"notes"`
	URL     string `json:"url"`
	// PublishedAt is zero when only the registry was read and it did not say when the image was made.
	PublishedAt time.Time `json:"publishedAt,omitzero"`
	// Digest is what the version tag points at on the registry; empty when it could not be read.
	Digest string `json:"digest,omitempty"`
	Image  string `json:"image"`
}

// CheckResult is the stored answer of the last check.
type CheckResult struct {
	State     string    `json:"state"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	Reason    string    `json:"reason,omitempty"`
	Message   string    `json:"message,omitempty"`
	Latest    *Release  `json:"latest,omitempty"`
	// Note is a warning that does not stop the check: the release was found but the image could not be reached with the
	// sign-ins Yard has (an update would then fail at the pull).
	Note string `json:"note,omitempty"`
}

// checker asks GitHub and the registry.
type checker struct {
	http     *http.Client
	apiBase  string
	repo     string // "jessevl/yard"
	image    string // "ghcr.io/jessevl/yard"
	registry *updates.Registry
	// alt is tried when registry's sign-in is refused: the other sign-in Yard has for ghcr.io (the self-update token
	// when Registries has its own, or the reverse).
	alt *updates.Registry
	now func() time.Time
}

func (c *checker) check(ctx context.Context, token string) CheckResult {
	res := CheckResult{CheckedAt: c.now().UTC()}
	rel, err := c.latestRelease(ctx, token)
	if errors.Is(err, errNeedsToken) || errors.Is(err, errTokenNoAccess) {
		// GitHub's release API needs the repo scope for a private repository, but the images need only read:packages,
		// which is what an app's registry sign-in usually has. The newest version tag on ghcr.io says the same thing
		// without the notes, so one read:packages token is enough to update.
		if r, rerr := c.latestFromRegistry(ctx); rerr == nil {
			rel, err = r, nil
		}
	}
	if err != nil {
		res.State = StateCantCheck
		res.Reason, res.Message = explain(err)
		return res
	}
	rel.Image = c.image + ":" + rel.Version
	if ref, perr := updates.ParseRef(rel.Image); perr == nil && c.registry != nil {
		d, derr := c.registry.Digest(ctx, ref)
		if errors.Is(derr, updates.ErrUnauthorized) && c.alt != nil {
			d, derr = c.alt.Digest(ctx, ref)
		}
		if derr == nil {
			rel.Digest = d
		} else {
			// A digest that cannot be read does not stop the check, but the update would fail at the pull: say so now.
			res.Note = imageNote(ref.Name(), derr)
		}
	}
	res.State, res.Latest = StateOK, rel
	return res
}

var (
	errNeedsToken    = errors.New("needs token")
	errTokenRejected = errors.New("token rejected")
	// errTokenNoAccess: GitHub accepts the token but it cannot see the private repository (404), so it lacks the repo scope.
	errTokenNoAccess = errors.New("token cannot read the repository")
	errRateLimited   = errors.New("rate limited")
)

func (c *checker) latestRelease(ctx context.Context, token string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBase+"/repos/"+c.repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "yard-selfupdate")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusNotFound:
		if token != "" {
			// 401: GitHub does not accept the token (expired, deleted or mistyped). 404: the repository is private and this
			// token cannot read it.
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, errTokenRejected
			}
			return nil, errTokenNoAccess
		}
		return nil, errNeedsToken
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.StatusCode == http.StatusTooManyRequests {
			return nil, errRateLimited
		}
		return nil, errNeedsToken
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		Tag         string    `json:"tag_name"`
		Notes       string    `json:"body"`
		URL         string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("read GitHub's answer: %w", err)
	}
	version := strings.TrimPrefix(body.Tag, "v")
	if _, ok := updates.ParseVersion(version); !ok || body.Draft || body.Prerelease {
		return nil, fmt.Errorf("the latest release %q is not a version number", body.Tag)
	}
	notes := body.Notes
	if len(notes) > maxNotes {
		notes = notes[:maxNotes] + "\n..."
	}
	return &Release{Version: version, Tag: body.Tag, Notes: notes, URL: body.URL, PublishedAt: body.PublishedAt}, nil
}

// latestFromRegistry finds the newest release from the image's tags on ghcr.io, with Yard's registry sign-ins: the
// highest plain x.y.z tag (a "v" prefix allowed; nothing after the number, so no candidates or branch builds).
func (c *checker) latestFromRegistry(ctx context.Context) (*Release, error) {
	ref, err := updates.ParseRef(c.image + ":latest")
	if err != nil || c.registry == nil {
		return nil, fmt.Errorf("no registry to ask")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tags, err := c.registry.Tags(ctx, ref)
	if errors.Is(err, updates.ErrUnauthorized) && c.alt != nil {
		tags, err = c.alt.Tags(ctx, ref)
	}
	if err != nil {
		return nil, err
	}
	var best updates.Version
	found := ""
	for _, t := range tags {
		v := strings.TrimPrefix(t, "v")
		if !plainVersion.MatchString(v) {
			continue
		}
		pv, ok := updates.ParseVersion(v)
		if ok && (found == "" || pv.Compare(best) > 0) {
			best, found = pv, v
		}
	}
	if found == "" {
		return nil, fmt.Errorf("no version tag on %s", ref.Name())
	}
	rel := &Release{Version: found, Tag: "v" + found, URL: "https://github.com/" + c.repo + "/releases/tag/v" + found,
		Notes: "Release notes are on GitHub. The saved sign-in can read Yard's images but not its repository, which is enough to update."}
	if vref, err := updates.ParseRef(c.image + ":" + found); err == nil {
		if t, err := c.registry.Created(ctx, vref); err == nil {
			rel.PublishedAt = t
		}
	}
	return rel, nil
}

var plainVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// explain turns a check error into the reason code and the sentence the screen shows.
func explain(err error) (reason, message string) {
	switch {
	case errors.Is(err, errNeedsToken):
		return ReasonNeedsToken, "Yard can't check for updates: the repository is private. Add a GitHub access token that can read it."
	case errors.Is(err, errTokenRejected):
		return ReasonTokenRejected, "GitHub did not accept the saved token: it has expired, was deleted on GitHub, or was mistyped. Make a new classic token (ghp_…) with the repo and read:packages scopes, and save it here."
	case errors.Is(err, errTokenNoAccess):
		return ReasonTokenRejected, "The saved token works but cannot read the jessevl/yard repository. Make a classic token (ghp_…) with the repo and read:packages scopes, and save it here."
	case errors.Is(err, errRateLimited):
		return ReasonRateLimited, "GitHub's rate limit for anonymous requests is used up. Add an access token or try again later."
	}
	if strings.Contains(err.Error(), "reach GitHub") {
		return ReasonOffline, "Yard can't reach GitHub right now."
	}
	return ReasonError, err.Error()
}

// newer reports whether latest is a higher version than current. ok is false when current is not a version number
// (a development or CI build), in which case Yard cannot say.
func newer(latest, current string) (isNewer, ok bool) {
	l, lok := updates.ParseVersion(latest)
	c, cok := updates.ParseVersion(strings.TrimPrefix(current, "v"))
	if !lok || !cok {
		return false, false
	}
	return l.Compare(c) > 0, true
}

// imageNote explains in one sentence why the image's digest could not be read.
func imageNote(image string, err error) string {
	if errors.Is(err, updates.ErrUnauthorized) {
		return "ghcr.io refused the sign-in for " + image + ", so an update would fail at the pull. ghcr.io accepts only a classic GitHub token (ghp_…) with read:packages, not a fine-grained one (github_pat_…): save one in Registries or as the token here."
	}
	if errors.Is(err, updates.ErrNotFound) {
		return image + " is not on ghcr.io (yet), so an update would fail at the pull."
	}
	return "Could not read " + image + " on the registry: " + err.Error()
}
