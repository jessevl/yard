// @file dockervolumes.go
// @description The Volumes page's panel and clean-up: a volume's details, removing one volume and pruning the unused ones. Both removals need a one-time confirm token that the server hands out only after the person typed the volume's name or "delete volumes".
// Used by: dockercontainers.go (routes), docs/api/docker-pages.md.
//
// A volume is data: nothing brings it back unless a backup covers it. So removal is never a side effect of anything else,
// is refused for a volume a container mounts or an app owns (dockerclean.go), and needs two requests: the confirmation
// (typed word checked here, token issued) and the removal (token spent). Prune takes the list of names the person
// saw and removes only those that are still unused, so a volume that became unused in between is not lost unseen.
package apps

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/confirm"
	"yard/internal/docker"
)

// VolumePrunePhrase is what a person types to prune volumes.
const VolumePrunePhrase = "delete volumes"

// VolumeDetail is GET /api/yard/docker/volumes/{name}: the list row plus the volume's labels and the containers that use it.
type VolumeDetail struct {
	DockerVolume
	Scope   string            `json:"scope"`
	Project string            `json:"project,omitempty"` // compose project label
	Labels  map[string]string `json:"labels"`
	Options map[string]string `json:"options"`
	UsedBy  []UsedBy          `json:"usedBy"`
}

// volumeRow is the list row of a volume, with whether it can be removed and what stops it.
func (inv inventory) volumeRow(v docker.Volume) DockerVolume {
	r := DockerVolume{Name: v.Name, Driver: v.Driver, Mountpoint: v.Mountpoint, Created: v.CreatedAt, Size: -1,
		Containers: []string{}, Anonymous: isAnonymous(v)}
	if v.UsageData != nil {
		r.Size = v.UsageData.Size
	}
	users := inv.volumeUsers(v)
	ids := make([]string, 0, len(users))
	for _, c := range users {
		r.Containers = append(r.Containers, c.Name())
		ids = append(ids, c.ID)
	}
	r.Apps = inv.appsOf(ids)
	r.InUse = len(users) > 0
	b := inv.volumeBlock(v)
	r.Removable, r.Blocked = b == nil, b.text()
	return r
}

// volumes reads the volumes with their sizes (system df is the only call that has them).
func (s *Service) volumes(e *core.RequestEvent) ([]docker.Volume, error) {
	df, err := s.engine.DiskUsage(e.Request.Context())
	if err != nil {
		return nil, engineError(e, err)
	}
	return df.Volumes, nil
}

func findVolume(vs []docker.Volume, name string) (docker.Volume, bool) {
	i := slices.IndexFunc(vs, func(v docker.Volume) bool { return v.Name == name })
	if i < 0 {
		return docker.Volume{}, false
	}
	return vs[i], true
}

func (s *Service) volumeDetail(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	inv, err := s.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	vs, err := s.volumes(e)
	if err != nil {
		return err
	}
	v, ok := findVolume(vs, e.Request.PathValue("name"))
	if !ok {
		return e.NotFoundError("There is no such volume.", nil)
	}
	out := VolumeDetail{DockerVolume: inv.volumeRow(v), Scope: v.Scope, Project: v.Labels[docker.LabelProject], Labels: v.Labels, Options: v.Options,
		UsedBy: inv.usedBy(inv.volumeUsers(v))}
	if out.Labels == nil {
		out.Labels = map[string]string{}
	}
	if out.Options == nil {
		out.Options = map[string]string{}
	}
	return e.JSON(http.StatusOK, out)
}

// Confirmation is the answer to the *-confirmation endpoints: send the token with the removal within a few minutes.
type Confirmation struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

func (a *Actions) volumeRemoveConfirmation(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Typed string `json:"typed"`
	}
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Send the volume name you typed: {\"typed\": \"…\"}.", err)
	}
	name := e.Request.PathValue("name")
	inv, err := a.svc.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	vs, err := a.svc.volumes(e)
	if err != nil {
		return err
	}
	v, ok := findVolume(vs, name)
	if !ok {
		return e.NotFoundError("There is no such volume.", nil)
	}
	if b := inv.volumeBlock(v); b != nil {
		return b.refuse(e)
	}
	if strings.TrimSpace(req.Typed) != name {
		return e.BadRequestError("Type the volume name to confirm: "+name, nil)
	}
	tok, exp := a.opts.Confirm.IssueTarget(confirm.ActionVolumeRemove, name)
	return e.JSON(http.StatusOK, Confirmation{Token: tok, Expires: exp})
}

// VolumeRemoved is the answer to DELETE /docker/volumes/{name}.
type VolumeRemoved struct {
	Name  string `json:"name"`
	Freed int64  `json:"freed"` // the volume's size in bytes, -1 when the engine had not computed it
}

func (a *Actions) removeVolume(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	_ = e.BindBody(&req)
	name := e.Request.PathValue("name")
	inv, err := a.svc.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	vs, err := a.svc.volumes(e)
	if err != nil {
		return err
	}
	v, ok := findVolume(vs, name)
	if !ok {
		return e.NotFoundError("There is no such volume.", nil)
	}
	if b := inv.volumeBlock(v); b != nil {
		return b.refuse(e)
	}
	if !a.opts.Confirm.Consume(req.Confirm, confirm.ActionVolumeRemove, name) {
		return e.BadRequestError("Confirm the removal first: type the volume name. The confirmation expires after a few minutes and works once.", nil)
	}
	row := inv.volumeRow(v)
	if err := a.logChange(e, "docker.volume.remove", "volume:"+name, map[string]any{"size": row.Size, "anonymous": row.Anonymous, "project": v.Labels[docker.LabelProject]}); err != nil {
		return err
	}
	if err := a.svc.engine.RemoveVolume(e.Request.Context(), name); err != nil {
		return cleanError(e, "volume", err)
	}
	return e.JSON(http.StatusOK, VolumeRemoved{Name: name, Freed: row.Size})
}

// volumeCandidates are the volumes a prune may remove: mounted by no container and not owned by a managed app. Volumes
// that are unused but owned by an app are listed as kept; volumes in use are not news.
func (inv inventory) volumeCandidates(vs []docker.Volume) Prunable {
	p := newPrunable()
	for _, v := range vs {
		if len(inv.volumeUsers(v)) > 0 {
			continue
		}
		if b := inv.volumeBlock(v); b != nil {
			p.Kept = append(p.Kept, PruneSkip{Name: v.Name, Reason: b.msg})
			continue
		}
		row := inv.volumeRow(v)
		detail := "unused"
		if row.Anonymous {
			detail = "anonymous, left by a removed container"
		}
		p.add(PruneItem{ID: v.Name, Name: v.Name, Size: row.Size, Detail: detail})
	}
	slices.SortStableFunc(p.Items, func(x, y PruneItem) int { return strings.Compare(x.Name, y.Name) })
	return p
}

func (a *Actions) prunableVolumes(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	inv, err := a.svc.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	vs, err := a.svc.volumes(e)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, inv.volumeCandidates(vs))
}

func (a *Actions) volumePruneConfirmation(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Typed string `json:"typed"`
	}
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Send the words you typed: {\"typed\": \"…\"}.", err)
	}
	if strings.TrimSpace(req.Typed) != VolumePrunePhrase {
		return e.BadRequestError("Type \""+VolumePrunePhrase+"\" to confirm.", nil)
	}
	tok, exp := a.opts.Confirm.IssueTarget(confirm.ActionVolumePrune, confirm.TargetUnusedVolumes)
	return e.JSON(http.StatusOK, Confirmation{Token: tok, Expires: exp})
}

func (a *Actions) pruneVolumes(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	var req struct {
		Names   []string `json:"names"`
		Confirm string   `json:"confirm"`
	}
	if err := e.BindBody(&req); err != nil || len(req.Names) == 0 {
		return e.BadRequestError("Send the volumes you reviewed: {\"names\": […], \"confirm\": \"<token>\"}.", err)
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	vs, err := a.svc.volumes(e)
	if err != nil {
		return err
	}
	cand := inv.volumeCandidates(vs)
	if !a.opts.Confirm.Consume(req.Confirm, confirm.ActionVolumePrune, confirm.TargetUnusedVolumes) {
		return e.BadRequestError("Confirm the clean-up first: type \""+VolumePrunePhrase+"\". The confirmation expires after a few minutes and works once.", nil)
	}
	res := newPruneResult()
	var todo []PruneItem
	for _, name := range req.Names {
		i := slices.IndexFunc(cand.Items, func(it PruneItem) bool { return it.Name == name })
		if i < 0 {
			res.Skipped = append(res.Skipped, PruneSkip{Name: name, Reason: "No longer unused, or not Yard's to remove. Left alone."})
			continue
		}
		todo = append(todo, cand.Items[i])
	}
	if err := a.logChange(e, "docker.volume.prune", "docker:volumes", map[string]any{"volumes": itemNames(todo), "skipped": len(res.Skipped)}); err != nil {
		return err
	}
	for _, it := range todo {
		if err := a.svc.engine.RemoveVolume(ctx, it.Name); err != nil {
			res.Skipped = append(res.Skipped, PruneSkip{Name: it.Name, Reason: err.Error()})
			continue
		}
		res.Removed = append(res.Removed, it)
		res.Freed += max(it.Size, 0)
	}
	return e.JSON(http.StatusOK, res)
}
