// @file dockerimages.go
// @description The Images page's panel and clean-up: an image's details, removing an image (never forced), and pruning unused or dangling images.
// Used by: dockercontainers.go (routes), docs/api/docker-pages.md.
//
// Removing an image only takes names off it and deletes the layers nothing else needs; containers keep running on
// their image either way, but an app that is recreated later pulls it again. The engine refuses an image a container
// uses (409) and Yard checks first so the answer names the containers. Bulk prune leaves the images an app's latest
// update can be rolled back to and Yard's own image.
package apps

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

// ImageHistoryLayer is one step of how an image was built.
type ImageHistoryLayer struct {
	CreatedBy string    `json:"createdBy"`
	Created   time.Time `json:"created"`
	Size      int64     `json:"size"`
}

// ImageDetail is GET /api/yard/docker/images/{id}: the list row plus the image's config, layers and users.
type ImageDetail struct {
	DockerImage
	Digests      []string            `json:"digests"`
	Architecture string              `json:"architecture"`
	OS           string              `json:"os"`
	Author       string              `json:"author,omitempty"`
	Registry     string              `json:"registry,omitempty"` // host of the first tag: "ghcr.io", "docker.io"
	Source       string              `json:"source,omitempty"`   // the image's org.opencontainers.image.source label, a web link
	Env          docker.Env          `json:"env"`
	Command      []string            `json:"command"`
	Entrypoint   []string            `json:"entrypoint"`
	WorkingDir   string              `json:"workingDir"`
	User         string              `json:"user"`
	Ports        []string            `json:"ports"` // "8080/tcp", sorted
	Labels       map[string]string   `json:"labels"`
	Layers       int                 `json:"layers"`
	History      []ImageHistoryLayer `json:"history"`
	UsedBy       []UsedBy            `json:"usedBy"`
}

// imageRow is the list row of an image, with whether it can be removed and what stops it.
func (inv inventory) imageRow(img docker.Image) DockerImage {
	users := inv.imageUsers(img)
	ids := make([]string, 0, len(users))
	for _, c := range users {
		ids = append(ids, c.ID)
	}
	roll := inv.rollbackTo[img.ID]
	if roll == nil {
		roll = []string{}
	}
	b := inv.imageBlock(img)
	return DockerImage{ID: img.ID, Tags: tags(img), Size: img.Size, Created: time.Unix(img.Created, 0).UTC(), Containers: len(users),
		Apps: inv.appsOf(ids), InUse: len(users) > 0, Dangling: img.Dangling(), RollbackFor: roll, Removable: b == nil, Blocked: b.text()}
}

// findImage resolves an ID (with or without "sha256:", full or a 12+ character prefix) or a tag.
func findImage(imgs []docker.Image, ref string) (docker.Image, bool) {
	bare := strings.TrimPrefix(ref, "sha256:")
	for _, img := range imgs {
		id := strings.TrimPrefix(img.ID, "sha256:")
		if id == bare || (len(bare) >= 12 && strings.HasPrefix(id, bare)) || slices.Contains(img.RepoTags, ref) {
			return img, true
		}
	}
	return docker.Image{}, false
}

func (s *Service) imageDetail(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := s.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	imgs, err := s.engine.Images(ctx)
	if err != nil {
		return engineError(e, err)
	}
	img, ok := findImage(imgs, e.Request.PathValue("id"))
	if !ok {
		return e.NotFoundError("There is no such image.", nil)
	}
	det, err := s.engine.InspectImage(ctx, img.ID)
	if err != nil {
		return cleanError(e, "image", err)
	}
	hist, err := s.engine.ImageHistory(ctx, img.ID)
	if err != nil && !errors.Is(err, docker.ErrNotFound) {
		return engineError(e, err)
	}
	out := ImageDetail{DockerImage: inv.imageRow(img), Digests: nonNil(det.RepoDigests), Architecture: det.Architecture, OS: det.Os, Author: det.Author,
		Env: det.Config.Env, Command: nonNil(det.Config.Cmd), Entrypoint: nonNil(det.Config.Entrypoint), WorkingDir: det.Config.WorkingDir,
		User: det.Config.User, Labels: det.Config.Labels, Layers: len(det.RootFS.Layers), Ports: []string{}, History: []ImageHistoryLayer{},
		Source: det.Config.Labels["org.opencontainers.image.source"]}
	if out.Env == nil {
		out.Env = docker.Env{}
	}
	if out.Labels == nil {
		out.Labels = map[string]string{}
	}
	if len(out.Tags) > 0 {
		out.Registry = registryOf(out.Tags[0])
	}
	for p := range det.Config.ExposedPorts {
		out.Ports = append(out.Ports, p)
	}
	slices.Sort(out.Ports)
	for _, l := range hist {
		out.History = append(out.History, ImageHistoryLayer{CreatedBy: l.CreatedBy, Created: time.Unix(l.Created, 0).UTC(), Size: l.Size})
	}
	out.UsedBy = inv.usedBy(inv.imageUsers(img))
	return e.JSON(http.StatusOK, out)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// registryOf is the registry host of an image reference: the first path part when it looks like a host, else Docker Hub.
func registryOf(ref string) string {
	first, _, ok := strings.Cut(ref, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		return first
	}
	return "docker.io"
}

// ImageRemoved is the answer to DELETE /docker/images/{id}.
type ImageRemoved struct {
	ID      string   `json:"id"`
	Removed []string `json:"removed"` // the names taken off (the ID when it had none)
}

func (a *Actions) removeImage(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	imgs, err := a.svc.engine.Images(ctx)
	if err != nil {
		return engineError(e, err)
	}
	img, ok := findImage(imgs, e.Request.PathValue("id"))
	if !ok {
		return e.NotFoundError("There is no such image.", nil)
	}
	if b := inv.imageBlock(img); b != nil {
		return b.refuse(e)
	}
	names := tags(img)
	if tag := e.Request.URL.Query().Get("tag"); tag != "" {
		if !slices.Contains(names, tag) {
			return e.NotFoundError("That image has no such tag.", nil)
		}
		names = []string{tag}
	}
	if len(names) == 0 {
		names = []string{img.ID}
	}
	if err := a.logChange(e, "docker.image.remove", "image:"+names[0], map[string]any{"id": img.ID, "names": names, "size": img.Size, "rollbackFor": inv.rollbackTo[img.ID]}); err != nil {
		return err
	}
	if err := a.svc.removeNames(ctx, names); err != nil {
		return cleanError(e, "image", err)
	}
	return e.JSON(http.StatusOK, ImageRemoved{ID: img.ID, Removed: names})
}

// removeNames removes each name (a tag, or the ID of an untagged image). Taking the last tag off an image deletes it,
// so a many-tagged image goes without force.
func (s *Service) removeNames(ctx context.Context, names []string) error {
	for _, n := range names {
		if err := s.engine.RemoveImage(ctx, n); err != nil && !errors.Is(err, docker.ErrNotFound) {
			return err
		}
	}
	return nil
}

// imageCandidates are the images a prune may remove: unused ones, only untagged ones when dangling is set. In-use
// images are left out of Kept (there are dozens and they are not news); Yard's own and rollback images are listed.
func (inv inventory) imageCandidates(imgs []docker.Image, dangling bool) Prunable {
	p := newPrunable()
	for _, img := range imgs {
		if dangling && !img.Dangling() {
			continue
		}
		label := imageLabel(img)
		switch b := inv.imageBlock(img); {
		case b != nil && b.status == http.StatusForbidden:
			p.Kept = append(p.Kept, PruneSkip{Name: label, Reason: b.msg})
			continue
		case b != nil:
			continue
		}
		if apps := inv.rollbackTo[img.ID]; len(apps) > 0 {
			p.Kept = append(p.Kept, PruneSkip{Name: label, Reason: "Needed to roll back " + strings.Join(apps, ", ") + "."})
			continue
		}
		detail := "unused"
		if img.Dangling() {
			detail = "untagged"
		}
		p.add(PruneItem{ID: img.ID, Name: label, Size: img.Size, Detail: detail})
	}
	slices.SortStableFunc(p.Items, func(x, y PruneItem) int { return int(y.Size - x.Size) })
	return p
}

func imageLabel(img docker.Image) string {
	if t := tags(img); len(t) > 0 {
		return strings.Join(t, ", ")
	}
	return "<none> " + strings.TrimPrefix(img.ID, "sha256:")[:12]
}

func (a *Actions) prunableImages(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	dangling := e.Request.URL.Query().Get("dangling") != "false"
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	imgs, err := a.svc.engine.Images(ctx)
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, inv.imageCandidates(imgs, dangling))
}

func (a *Actions) pruneImages(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Dangling *bool `json:"dangling"`
	}
	_ = e.BindBody(&req)
	dangling := req.Dangling == nil || *req.Dangling
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	imgs, err := a.svc.engine.Images(ctx)
	if err != nil {
		return engineError(e, err)
	}
	cand := inv.imageCandidates(imgs, dangling)
	if err := a.logChange(e, "docker.image.prune", "docker:images", map[string]any{"dangling": dangling, "images": itemNames(cand.Items)}); err != nil {
		return err
	}
	before, _ := a.svc.engine.DiskUsage(ctx)
	res := newPruneResult()
	for _, it := range cand.Items {
		img, _ := findImage(imgs, it.ID)
		names := tags(img)
		if len(names) == 0 {
			names = []string{img.ID}
		}
		if err := a.svc.removeNames(ctx, names); err != nil {
			res.Skipped = append(res.Skipped, PruneSkip{Name: it.Name, Reason: err.Error()})
			continue
		}
		res.Removed = append(res.Removed, it)
	}
	// Layers shared with images that stay are not freed, so measure instead of adding up sizes.
	if after, err := a.svc.engine.DiskUsage(ctx); err == nil && before.LayersSize > 0 {
		res.Freed = max(before.LayersSize-after.LayersSize, 0)
	} else {
		for _, it := range res.Removed {
			res.Freed += it.Size
		}
	}
	return e.JSON(http.StatusOK, res)
}
