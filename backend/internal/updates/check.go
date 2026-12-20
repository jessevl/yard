// @file check.go
// @description The update check: for each service of a managed app, compares the digest the registry has for the image's tag with the digest of the image running, and lists newer version tags. Results are stored per app (app_updates).
// Used by: schedule.go (the daily job), api.go (check now, update state).
//
// Read-only: it asks Docker for containers and images and the registry for digests; nothing is pulled or changed.
// An image built on the box (no repo digest), pinned by digest, or on a registry that needs a sign-in is reported as
// such on its row instead of failing the whole app.
package updates

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/docker"
)

// Collections created by migration 011.
const (
	StateCollection    = "app_updates"
	VersionsCollection = "app_versions"
)

// Policy is what Yard does about updates for one app.
type Policy string

const (
	// PolicyAsk shows the update and waits for a person (the default).
	PolicyAsk Policy = "ask"
	// PolicyPatch applies updates inside the same version line unattended, in the nightly window.
	PolicyPatch Policy = "patch"
	// PolicyOff skips the daily check.
	PolicyOff Policy = "off"
)

// Valid reports whether p is one of the three policies.
func (p Policy) Valid() bool { return p == PolicyAsk || p == PolicyPatch || p == PolicyOff }

// ImageStatus is the check of one service's image.
type ImageStatus struct {
	Service string `json:"service"`
	// Image is the reference the container runs, as the compose file spells it.
	Image string `json:"image"`
	// Current is the repo digest of the image running now; empty when it has none.
	Current string `json:"current,omitempty"`
	// Latest is the digest the registry has for the tag.
	Latest string `json:"latest,omitempty"`
	// Available is true when Latest differs from what runs.
	Available bool `json:"available"`
	// Newer lists newer version tags of the same shape.
	Newer Newer `json:"newer"`
	// Target is the version tag an update moves this service to: the newest patch or minor tag, or any newer tag for a
	// suite app. Empty when there is no newer tag (it then also covers a service that has a new build of its own tag). When set,
	// Available is true.
	Target string `json:"target,omitempty"`
	// Major is the newest tag of a newer major version, offered with its own button after reading What's new. Empty for
	// a suite app, whose Target takes majors too.
	Major string `json:"major,omitempty"`
	// MajorSkipped is true when the person skipped that major version.
	MajorSkipped bool `json:"majorSkipped,omitempty"`
	// CurrentVersion and LatestVersion are what the running image and the tag's newest image say they are (their OCI version
	// label), e.g. "2.4.1" and "2.5.0"; empty when an image does not say. LatestVersion is read only when the tag moved.
	CurrentVersion string `json:"currentVersion,omitempty"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	// LatestBuilt is when the tag's newest image was built (RFC 3339), so an update without a version reads "Newer build of
	// 2.4 (published 3 Nov)" instead of two digests. Empty when the image records no date.
	LatestBuilt string `json:"latestBuilt,omitempty"`
	// Notes is the image's source repository from its OCI labels, shown as the release notes link.
	Notes string `json:"notes,omitempty"`
	// SkippedVersion is true when a newer image exists but the person chose to skip it ("Skip this version"): Available stays
	// false until the registry has a different digest.
	SkippedVersion bool `json:"skippedVersion,omitempty"`
	// Skipped says why the image was not checked: "pinned by digest", "built on this machine".
	Skipped string `json:"skipped,omitempty"`
	// Error is why the registry check failed for this image.
	Error string `json:"error,omitempty"`
}

// State is the latest check of one app.
type State struct {
	Slug      string        `json:"slug"`
	Policy    Policy        `json:"policy"`
	CheckedAt *time.Time    `json:"checkedAt"`
	Available bool          `json:"available"`
	Images    []ImageStatus `json:"images"`
	Error     string        `json:"error,omitempty"`
}

// Checker runs update checks and keeps their results.
type Checker struct {
	app    core.App
	docker docker.Engine
	reg    *Registry
	now    func() time.Time
	// Suite says whether a service's image is one of the bundled suite apps (drift, harbour, lighthouse, reel), which take
	// any newer version, major included. Set by the server; nil means no app is.
	Suite func(slug, image string) bool
}

// NewChecker returns a checker. now defaults to time.Now.
func NewChecker(app core.App, engine docker.Engine, reg *Registry, now func() time.Time) *Checker {
	if now == nil {
		now = time.Now
	}
	return &Checker{app: app, docker: engine, reg: reg, now: now}
}

// ErrNoApp: Docker has no managed app with that slug.
var ErrNoApp = errors.New("no such app")

// State returns the stored check of an app; an app never checked has the default policy and no images.
func (c *Checker) State(slug string) (State, error) {
	rec, err := c.app.FindFirstRecordByData(StateCollection, "slug", slug)
	if errors.Is(err, sql.ErrNoRows) {
		return State{Slug: slug, Policy: c.policyOf(slug), Images: []ImageStatus{}}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("read update state of %s: %w", slug, err)
	}
	return stateOf(rec, c.policyOf(slug)), nil
}

// States returns every stored check, by slug.
func (c *Checker) States() ([]State, error) {
	var recs []*core.Record
	if err := c.app.RecordQuery(StateCollection).OrderBy("slug ASC").All(&recs); err != nil {
		return nil, fmt.Errorf("list update states: %w", err)
	}
	policies := c.policies()
	out := make([]State, 0, len(recs))
	for _, r := range recs {
		p := policies[r.GetString("slug")]
		if p == "" {
			p = PolicyAsk
		}
		out = append(out, stateOf(r, p))
	}
	return out, nil
}

func stateOf(rec *core.Record, policy Policy) State {
	s := State{
		Slug: rec.GetString("slug"), Policy: policy, Available: rec.GetBool("available"),
		Error: rec.GetString("error"), Images: []ImageStatus{},
	}
	if t := rec.GetDateTime("checkedAt"); !t.IsZero() {
		at := t.Time()
		s.CheckedAt = &at
	}
	_ = rec.UnmarshalJSONField("images", &s.Images)
	if s.Images == nil {
		s.Images = []ImageStatus{}
	}
	return s
}

// AppsCollection is where the update policy lives: the `updatePolicy` field of the app's record (migration 009,
// written by internal/deploy). The package reads it by name because deploy sits above this one.
const AppsCollection = "apps"

// ErrNoRecord: Yard has no record of the app (it is only a project in Yard's apps directory, or unmanaged), so it has
// no place to keep a policy and uses the default.
var ErrNoRecord = errors.New("yard has no record of this app")

func (c *Checker) appRecord(slug string) (*core.Record, error) {
	rec, err := c.app.FindFirstRecordByData(AppsCollection, "slug", slug)
	if err != nil {
		return nil, ErrNoRecord
	}
	return rec, nil
}

func policyFrom(rec *core.Record) Policy {
	if p := Policy(rec.GetString("updatePolicy")); p.Valid() {
		return p
	}
	return PolicyAsk
}

// policyOf is the app's update policy: its record's, else the default (ask).
func (c *Checker) policyOf(slug string) Policy {
	if rec, err := c.appRecord(slug); err == nil {
		return policyFrom(rec)
	}
	return PolicyAsk
}

// policies maps the slug of every app with a record to its policy.
func (c *Checker) policies() map[string]Policy {
	out := map[string]Policy{}
	recs, err := c.app.FindAllRecords(AppsCollection)
	if err != nil {
		return out
	}
	for _, r := range recs {
		out[r.GetString("slug")] = policyFrom(r)
	}
	return out
}

// SetPolicy stores the policy in the app's record; ErrNoRecord when it has none.
func (c *Checker) SetPolicy(slug string, p Policy) error {
	if !p.Valid() {
		return fmt.Errorf("unknown update policy %q", p)
	}
	rec, err := c.appRecord(slug)
	if err != nil {
		return err
	}
	rec.Set("updatePolicy", string(p))
	if err := c.app.Save(rec); err != nil {
		return fmt.Errorf("save update policy of %s: %w", slug, err)
	}
	return nil
}

// record finds or makes the app_updates row for slug.
func (c *Checker) record(slug string) (*core.Record, error) {
	rec, err := c.app.FindFirstRecordByData(StateCollection, "slug", slug)
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find update state of %s: %w", slug, err)
	}
	col, err := c.app.FindCachedCollectionByNameOrId(StateCollection)
	if err != nil {
		return nil, fmt.Errorf("updates: %w", err)
	}
	rec = core.NewRecord(col)
	rec.Set("slug", slug)
	return rec, nil
}

// service is what the check needs to know of one running service.
type service struct {
	name    string
	image   string
	imageID string
}

// projects lists the services of every managed app, by slug.
func (c *Checker) projects(ctx context.Context) (map[string][]service, error) {
	cs, err := c.docker.Containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	out := map[string][]service{}
	for _, p := range managedApps(c.app, cs, docker.AppsDir) {
		slug := p.slug
		seen := map[string]bool{}
		for _, ct := range p.containers {
			if ct.Labels[docker.LabelOneoff] == "True" {
				continue
			}
			name := ct.Labels[docker.LabelService]
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out[slug] = append(out[slug], service{name: name, image: docker.ImageRef(ct.Image, ct.Labels), imageID: ct.ImageID})
		}
		if out[slug] == nil {
			out[slug] = []service{}
		}
	}
	return out, nil
}

// CheckAll checks every managed app whose policy is not off. A failing app does not stop the others; the first
// error is returned after all were tried.
func (c *Checker) CheckAll(ctx context.Context) error {
	return c.checkDue(ctx, nil)
}

// CheckDue checks managed apps that were never checked or last checked before the cutoff, except those set to off.
func (c *Checker) CheckDue(ctx context.Context, cutoff time.Time) error {
	return c.checkDue(ctx, &cutoff)
}

func (c *Checker) checkDue(ctx context.Context, cutoff *time.Time) error {
	ps, err := c.projects(ctx)
	if err != nil {
		return err
	}
	imgs, err := c.docker.Images(ctx)
	if err != nil {
		return fmt.Errorf("list images: %w", err)
	}
	slugs := make([]string, 0, len(ps))
	for s := range ps {
		slugs = append(slugs, s)
	}
	sort.Strings(slugs)
	cache := map[string]remote{}
	var first error
	for _, slug := range slugs {
		st, err := c.State(slug)
		if err != nil {
			first = errors.Join(first, err)
			continue
		}
		if st.Policy == PolicyOff || (cutoff != nil && st.CheckedAt != nil && st.CheckedAt.After(*cutoff)) {
			continue
		}
		if _, err := c.check(ctx, slug, ps[slug], imgs, cache); err != nil && first == nil {
			first = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return first
}

// CheckApp checks one app now, whatever its policy says.
func (c *Checker) CheckApp(ctx context.Context, slug string) (State, error) {
	ps, err := c.projects(ctx)
	if err != nil {
		return State{}, err
	}
	svcs, ok := ps[slug]
	if !ok {
		return State{}, ErrNoApp
	}
	imgs, err := c.docker.Images(ctx)
	if err != nil {
		return State{}, fmt.Errorf("list images: %w", err)
	}
	return c.check(ctx, slug, svcs, imgs, map[string]remote{})
}

// remote is what the registry said about one reference during a run; services sharing an image ask once.
type remote struct {
	latest   string
	platform string
	newer    Newer
	version  string
	built    time.Time
	// gone: the registry no longer has the tag that runs, only newer versions.
	gone bool
	err  error
}

func (c *Checker) check(ctx context.Context, slug string, svcs []service, imgs []docker.Image, cache map[string]remote) (State, error) {
	prev, err := c.State(slug)
	if err != nil {
		return State{}, err
	}
	skipped := c.skippedDigests(slug)
	statuses := make([]ImageStatus, 0, len(svcs))
	for _, s := range svcs {
		st := c.checkService(ctx, s, imgs, cache)
		c.planVersion(&st, c.Suite != nil && c.Suite(slug, st.Image))
		if st.Available && skipped[st.Service] == st.updateKey() {
			st.Available, st.SkippedVersion = false, true
		}
		st.MajorSkipped = st.Major != "" && skipped[st.Service+majorKey] == st.Major
		statuses = append(statuses, st)
	}
	sort.Slice(statuses, func(i, j int) bool { return statuses[i].Service < statuses[j].Service })

	st := State{Slug: slug, Policy: prev.Policy, Images: statuses}
	now := c.now()
	st.CheckedAt = &now
	for _, s := range statuses {
		st.Available = st.Available || s.Available
	}
	rec, err := c.record(slug)
	if err != nil {
		return State{}, err
	}
	rec.Set("images", statuses)
	rec.Set("available", st.Available)
	rec.Set("checkedAt", now)
	rec.Set("error", "")
	if err := c.app.Save(rec); err != nil {
		return State{}, fmt.Errorf("save update state of %s: %w", slug, err)
	}
	if st.Available && newUpdate(prev, st) {
		c.announce(slug, st)
	}
	return st, nil
}

// newUpdate is true when st has an available image whose latest digest the previous check did not already report,
// so a daily check does not repeat the same news.
func newUpdate(prev, st State) bool {
	known := map[string]string{}
	for _, i := range prev.Images {
		if i.Available {
			known[i.Service] = i.updateKey()
		}
	}
	for _, i := range st.Images {
		if i.Available && known[i.Service] != i.updateKey() {
			return true
		}
	}
	return false
}

func (c *Checker) announce(slug string, st State) {
	var parts []string
	for _, i := range st.Images {
		switch {
		case i.Available && i.Target != "":
			parts = append(parts, i.Image+" → "+i.Target)
		case i.Available:
			parts = append(parts, i.Image)
		}
	}
	_, err := activity.Record(c.app, activity.Event{
		Kind: "app.update_available", Level: activity.Info, Actor: "system",
		Title:  slug + " has an update",
		Detail: "New version or image for " + strings.Join(parts, ", "),
		Link:   "/apps/" + slug, Key: "update:" + slug,
	})
	if err != nil {
		c.app.Logger().Error("activity for update", "app", slug, "error", err)
	}
}

func (c *Checker) checkService(ctx context.Context, s service, imgs []docker.Image, cache map[string]remote) ImageStatus {
	out := ImageStatus{Service: s.name, Image: s.image}
	ref, err := ParseRef(s.image)
	if err != nil {
		out.Skipped = "the container does not run a tagged image"
		return out
	}
	img, haveImg := imageByID(imgs, s.imageID)
	if haveImg {
		out.Notes = notesURL(img.Labels, ref)
		out.CurrentVersion = strings.TrimSpace(img.Labels["org.opencontainers.image.version"])
	}
	if ref.Pinned() {
		out.Skipped = "pinned by digest"
		return out
	}
	var local []string
	if haveImg {
		local = repoDigests(img, ref)
	}
	if len(local) == 0 {
		out.Skipped = "built on this machine"
		return out
	}
	out.Current = local[0]

	key := ref.Name() + ":" + ref.EffectiveTag()
	r, ok := cache[key]
	if !ok {
		r = c.askRegistry(ctx, ref, local)
		cache[key] = r
	}
	if r.err != nil {
		out.Error = friendly(r.err)
		return out
	}
	out.Newer = r.newer
	if r.gone {
		// Only a newer version can be an update (planVersion).
		return out
	}
	out.Latest = r.latest
	out.LatestVersion = r.version
	if !r.built.IsZero() {
		out.LatestBuilt = r.built.UTC().Format(time.RFC3339)
	}
	// A local digest equal to the tag's index digest, or to this platform's child, is up to date.
	out.Available = !slices.Contains(local, r.latest) && !slices.Contains(local, r.platform)
	return out
}

func (c *Checker) askRegistry(ctx context.Context, ref Ref, local []string) remote {
	var r remote
	digest, err := c.reg.Digest(ctx, ref)
	if errors.Is(err, ErrNotFound) {
		// The tag that runs was deleted (a registry cleaned up, a project moved and published again): there is nothing
		// to compare with, but newer versions are still updates.
		if v, ok := ParseVersion(ref.Tag); ok && len(v.Parts) > 0 {
			if tags, terr := c.reg.Tags(ctx, ref); terr == nil {
				if r.newer = NewerTags(ref.Tag, tags); r.newer.Any() {
					r.gone = true
					return r
				}
			}
		}
	}
	if err != nil {
		r.err = err
		return r
	}
	r.latest, r.platform = digest, digest
	if !slices.Contains(local, digest) {
		// The tag moved, or the box pulled a platform manifest by digest: fetch the index to tell.
		res, err := c.reg.ResolvePlatform(ctx, ref)
		if err != nil {
			r.err = err
			return r
		}
		r.latest, r.platform = res.Index, res.Platform
		// Best effort, like the tag listing: what the new image calls itself, for the headline.
		if v, err := c.reg.Version(ctx, ref); err == nil {
			r.version = v
		}
		if t, err := c.reg.Created(ctx, ref); err == nil {
			r.built = t
		}
	}
	if v, ok := ParseVersion(ref.Tag); ok && len(v.Parts) > 0 {
		// Tag listing is best effort: a registry without it still gets its digest check.
		if tags, err := c.reg.Tags(ctx, ref); err == nil {
			r.newer = NewerTags(ref.Tag, tags)
		}
	}
	return r
}

// friendly turns a registry error into a line for a row.
func friendly(err error) string {
	switch {
	case errors.Is(err, ErrUnauthorized):
		return "The registry needs a sign-in for this image."
	case errors.Is(err, ErrNotFound):
		return "The registry has no such image or tag."
	}
	return err.Error()
}

func imageByID(imgs []docker.Image, id string) (docker.Image, bool) {
	if id == "" {
		return docker.Image{}, false
	}
	for _, i := range imgs {
		if i.ID == id {
			return i, true
		}
	}
	return docker.Image{}, false
}

// repoDigests are the image's digests for ref's repository, sorted.
func repoDigests(img docker.Image, ref Ref) []string {
	var out []string
	for _, rd := range img.RepoDigests {
		name, digest, ok := strings.Cut(rd, "@")
		if !ok {
			continue
		}
		r, err := ParseRef(name)
		if err != nil || !r.SameRepo(ref) {
			continue
		}
		out = append(out, digest)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// notesURL is where to read what changed: the image's `org.opencontainers.image.source` label, else its
// `org.opencontainers.image.url`; else the repository of a publisher whose images live in one place (linuxserver.io images
// are built from github.com/linuxserver/docker-<name>); else the place the registry itself says: ghcr.io/<owner>/<repo>
// is built from github.com/<owner>/<repo>, and Docker Hub has a page for every image. A GitHub repository points at its
// releases page, which is the "what's new" a person wants. Only a web link is ever returned.
func notesURL(labels map[string]string, ref Ref) string {
	for _, key := range []string{"org.opencontainers.image.source", "org.opencontainers.image.url"} {
		s := labels[key]
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		return releasesPage(strings.TrimSuffix(s, ".git"))
	}
	if name, ok := strings.CutPrefix(ref.Repo, "linuxserver/"); ok && name != "" && !strings.Contains(name, "/") {
		switch ref.Registry {
		case "docker.io", "ghcr.io", "lscr.io":
			return releasesPage("https://github.com/linuxserver/docker-" + name)
		}
	}
	switch ref.Registry {
	case "ghcr.io":
		if parts := strings.Split(ref.Repo, "/"); len(parts) == 2 {
			return releasesPage("https://github.com/" + ref.Repo)
		}
	case "docker.io":
		if name, ok := strings.CutPrefix(ref.Repo, "library/"); ok && name != "" && !strings.Contains(name, "/") {
			return "https://hub.docker.com/_/" + name
		}
		if ref.Repo != "" {
			return "https://hub.docker.com/r/" + ref.Repo
		}
	}
	return ""
}

// NotesURL is notesURL for other packages: Compass's page links the release notes of its image.
func NotesURL(labels map[string]string, ref Ref) string { return notesURL(labels, ref) }

// releasesPage turns "https://github.com/owner/repo" into its releases page and leaves every other link as it is.
func releasesPage(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host != "github.com" {
		return link
	}
	if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); len(parts) == 2 {
		return "https://github.com/" + parts[0] + "/" + parts[1] + "/releases"
	}
	return link
}
