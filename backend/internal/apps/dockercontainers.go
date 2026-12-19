// @file dockercontainers.go
// @description Removing stopped containers and clearing the build cache from the Docker pages: DELETE /containers/{id}, the prunable list and prune for containers, and POST /docker/builder/prune. Also registers every clean-up route.
// Used by: actions.go (Routes), docs/api/docker-pages.md.
//
// A container is removed without force and without its anonymous volumes: a running container is refused by the engine
// as well as by the rules in dockerclean.go, and the volumes it leaves behind show up on the Volumes page where removing
// them needs a typed confirmation, so data never goes as a side effect of removing a container.
package apps

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
	"yard/internal/docker"
)

// cleanRoutes registers the removal and prune endpoints of the Docker pages.
func (a *Actions) cleanRoutes(rt *router.Router[*core.RequestEvent]) {
	rt.DELETE("/api/yard/containers/{id}", a.removeContainer)
	rt.GET("/api/yard/docker/containers/prunable", a.prunableContainers)
	rt.POST("/api/yard/docker/containers/prune", a.pruneContainers)

	rt.GET("/api/yard/docker/images/{id}", a.svc.imageDetail)
	rt.DELETE("/api/yard/docker/images/{id}", a.removeImage)
	rt.GET("/api/yard/docker/images/prunable", a.prunableImages)
	rt.POST("/api/yard/docker/images/prune", a.pruneImages)

	rt.GET("/api/yard/docker/volumes/{name}", a.svc.volumeDetail)
	rt.POST("/api/yard/docker/volumes/{name}/remove-confirmation", a.volumeRemoveConfirmation)
	rt.DELETE("/api/yard/docker/volumes/{name}", a.removeVolume)
	rt.GET("/api/yard/docker/volumes/prunable", a.prunableVolumes)
	rt.POST("/api/yard/docker/volumes/prune-confirmation", a.volumePruneConfirmation)
	rt.POST("/api/yard/docker/volumes/prune", a.pruneVolumes)

	rt.GET("/api/yard/docker/networks/{id}", a.svc.networkDetail)
	rt.DELETE("/api/yard/docker/networks/{id}", a.removeNetwork)
	rt.GET("/api/yard/docker/networks/prunable", a.prunableNetworks)
	rt.POST("/api/yard/docker/networks/prune", a.pruneNetworks)

	rt.POST("/api/yard/docker/builder/prune", a.pruneBuilder)
}

// ContainerRemoved is the answer to DELETE /containers/{id}.
type ContainerRemoved struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Action string `json:"action"` // "remove"
}

func (a *Actions) removeContainer(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	ref := strings.TrimPrefix(e.Request.PathValue("id"), "/")
	i := slices.IndexFunc(inv.cs, func(c docker.Container) bool {
		return c.ID == ref || c.Name() == ref || (len(ref) >= 12 && strings.HasPrefix(c.ID, ref))
	})
	if i < 0 {
		return e.NotFoundError("There is no such container.", nil)
	}
	c := inv.cs[i]
	if b := inv.containerBlock(c); b != nil {
		return b.refuse(e)
	}
	if err := a.logChange(e, "container.remove", "container:"+c.Name(), map[string]any{"id": c.ID, "image": c.Image, "state": c.State}); err != nil {
		return err
	}
	if err := a.svc.engine.RemoveContainer(ctx, c.ID, docker.RemoveOptions{}); err != nil {
		return cleanError(e, "container", err)
	}
	return e.JSON(http.StatusOK, ContainerRemoved{ID: c.ID, Name: c.Name(), Action: "remove"})
}

// containerCandidates are the stopped containers a prune may remove, and the stopped ones it keeps with the reason.
func (inv inventory) containerCandidates() Prunable {
	p := newPrunable()
	for _, c := range inv.cs {
		if !removableState(c.State) {
			continue
		}
		if b := inv.containerBlock(c); b != nil {
			p.Kept = append(p.Kept, PruneSkip{Name: c.Name(), Reason: b.msg})
			continue
		}
		p.add(PruneItem{ID: c.ID, Name: c.Name(), Detail: c.Image + ", " + c.Status})
	}
	slices.SortFunc(p.Items, func(x, y PruneItem) int { return strings.Compare(x.Name, y.Name) })
	return p
}

func (a *Actions) prunableContainers(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	inv, err := a.svc.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, inv.containerCandidates())
}

func (a *Actions) pruneContainers(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	cand := inv.containerCandidates()
	if err := a.logChange(e, "docker.container.prune", "docker:containers", map[string]any{"containers": itemNames(cand.Items)}); err != nil {
		return err
	}
	res := newPruneResult()
	for _, it := range cand.Items {
		err := a.svc.engine.RemoveContainer(ctx, it.ID, docker.RemoveOptions{})
		switch {
		case err == nil, errors.Is(err, docker.ErrNotFound):
			res.Removed = append(res.Removed, it)
		default:
			res.Skipped = append(res.Skipped, PruneSkip{Name: it.Name, Reason: err.Error()})
		}
	}
	return e.JSON(http.StatusOK, res)
}

// BuilderPruned is the answer to POST /docker/builder/prune.
type BuilderPruned struct {
	Freed int64 `json:"freed"`
}

func (a *Actions) pruneBuilder(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	if err := a.logChange(e, "docker.buildcache.prune", "docker:buildcache", nil); err != nil {
		return err
	}
	freed, err := a.svc.engine.PruneBuildCache(e.Request.Context())
	if err != nil {
		return cleanError(e, "build cache", fmt.Errorf("clear the build cache: %w", err))
	}
	return e.JSON(http.StatusOK, BuilderPruned{Freed: freed})
}
