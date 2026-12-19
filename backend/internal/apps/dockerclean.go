// @file dockerclean.go
// @description What the Docker pages may remove: the inventory that says which containers, images, volumes and networks belong to Yard or to one of its apps, the refusal rules, and the shared parts of every remove and prune endpoint.
// Used by: dockerpages.go (the lists mark each row removable or blocked) and the container, image, volume and network handlers in this package.
//
// Rules, in one place so a screen and the server can never disagree:
//   - Yard's own containers, its image and its helper network are never touched (403).
//   - A container of a managed app is not removed from here (409): Recreate rebuilds it, Remove app deletes the app.
//   - Only stopped containers are removed; nothing is forced; a volume or image in use is refused (409).
//   - The engine's built-in networks (bridge, host, none) are never removed (403).
//   - A volume that belongs to a managed app (compose project label) is not removed from here (403), even when no
//     container mounts it right now.
//
// Bulk clean-up never uses the engine's own prune for containers, volumes, networks or images, because those would also
// take what belongs to Yard's apps. Yard picks the candidates with these rules and removes them one at a time.
package apps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/docker"
)

// YardImage is the repository of Yard's own image; its tags are never removed from the Docker pages.
const YardImage = "ghcr.io/jessevl/yard"

// versionsCollection is internal/updates' History (repeated here, like the other collections, to avoid an import cycle).
const versionsCollection = "app_versions"

// block is why something may not be removed, as the status the endpoint answers and the words the person reads.
type block struct {
	status int
	msg    string
}

// text is the block's message, or "" for nil (nothing blocks).
func (b *block) text() string {
	if b == nil {
		return ""
	}
	return b.msg
}

// inventory is the box as the clean-up rules see it.
type inventory struct {
	owners
	managedID  map[string]bool     // container ID → part of a managed app
	projects   map[string]string   // compose project (or slug) of a managed app → its slug
	rollbackTo map[string][]string // image ID → apps whose latest update can be rolled back to it
}

func (s *Service) inventory(ctx context.Context) (inventory, error) {
	o, err := s.owners(ctx)
	if err != nil {
		return inventory{}, err
	}
	inv := inventory{owners: o, managedID: map[string]bool{}, projects: map[string]string{}, rollbackTo: s.rollbackImages()}
	groups, _ := s.split(o.cs)
	for _, g := range groups {
		if !g.managed {
			continue
		}
		inv.projects[g.project], inv.projects[g.slug] = g.slug, g.slug
		for _, c := range g.containers {
			inv.managedID[c.ID] = true
		}
	}
	for _, r := range s.records() {
		inv.projects[r.slug] = r.slug
		if r.project != "" {
			inv.projects[r.project] = r.slug
		}
	}
	return inv, nil
}

// rollbackImages maps image IDs to the apps that can still go back to them: the "from" images of an app's latest
// finished update (History). Pruning them would make Roll back impossible, so bulk clean-up leaves them.
func (s *Service) rollbackImages() map[string][]string {
	out := map[string][]string{}
	if s.app == nil {
		return out
	}
	recs, err := s.app.FindRecordsByFilter(versionsCollection, "result = 'updated' || result = 'restored'", "-created", 200, 0)
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	for _, r := range recs {
		slug := r.GetString("slug")
		if seen[slug] {
			continue
		}
		seen[slug] = true
		var from []struct {
			ImageID string `json:"imageId"`
		}
		_ = r.UnmarshalJSONField("from", &from)
		for _, f := range from {
			out[f.ImageID] = append(out[f.ImageID], slug)
		}
	}
	return out
}

// removableState is a state of a container that is not running and not on its way to running.
func removableState(state string) bool {
	return state == "exited" || state == "created" || state == "dead"
}

func (inv inventory) containerBlock(c docker.Container) *block {
	switch {
	case inv.system[c.ID]:
		return &block{http.StatusForbidden, "This is one of Yard's own containers; it is not changed from here."}
	case inv.managedID[c.ID]:
		return &block{http.StatusConflict, fmt.Sprintf("This container belongs to the app %s. Recreate rebuilds it; Remove app deletes the app.", inv.app[c.ID])}
	case !removableState(c.State):
		return &block{http.StatusConflict, "Stop the container first; Yard only removes stopped containers."}
	}
	return nil
}

// usersOf lists the containers (running or not) that match, by name.
func (inv inventory) usersOf(match func(docker.Container) bool) []docker.Container {
	var out []docker.Container
	for _, c := range inv.cs {
		if match(c) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b docker.Container) int { return strings.Compare(a.Name(), b.Name()) })
	return out
}

func nameList(cs []docker.Container) string {
	n := make([]string, 0, len(cs))
	for _, c := range cs {
		n = append(n, c.Name())
	}
	if len(n) > 4 {
		n = append(n[:4], fmt.Sprintf("and %d more", len(cs)-4))
	}
	return strings.Join(n, ", ")
}

func ownImage(tags []string) bool {
	return slices.ContainsFunc(tags, func(t string) bool { return strings.HasPrefix(t, YardImage+":") || t == YardImage })
}

func (inv inventory) imageUsers(img docker.Image) []docker.Container {
	return inv.usersOf(func(c docker.Container) bool { return c.ImageID == img.ID })
}

func (inv inventory) imageBlock(img docker.Image) *block {
	if ownImage(img.RepoTags) {
		return &block{http.StatusForbidden, "This is Yard's own image; Yard's updates manage it."}
	}
	if users := inv.imageUsers(img); len(users) > 0 {
		return &block{http.StatusConflict, fmt.Sprintf("In use by %s. Remove or recreate those containers first.", nameList(users))}
	}
	return nil
}

func (inv inventory) volumeUsers(v docker.Volume) []docker.Container {
	return inv.usersOf(func(c docker.Container) bool {
		return slices.ContainsFunc(c.Mounts, func(m docker.Mount) bool { return m.Type == "volume" && m.Name == v.Name })
	})
}

// A managed app's volume is checked first: its containers always mount it, so "remove the containers" would be the
// wrong advice.
func (inv inventory) volumeBlock(v docker.Volume) *block {
	if project := v.Labels[docker.LabelProject]; project != "" && inv.projects[project] != "" {
		return &block{http.StatusForbidden, fmt.Sprintf("This volume holds data of the app %s. Remove the app (with its data) to delete it.", inv.projects[project])}
	}
	if users := inv.volumeUsers(v); len(users) > 0 {
		return &block{http.StatusConflict, fmt.Sprintf("In use by %s. Remove the containers first.", nameList(users))}
	}
	return nil
}

// yardNetwork is the shared network Yard's proxy and its apps join.
const yardNetwork = "yard"

func builtinNetwork(name string) bool {
	return slices.Contains([]string{"bridge", "host", "none"}, name)
}

func (inv inventory) networkUsers(n docker.Network) []docker.Container {
	return inv.usersOf(func(c docker.Container) bool { _, ok := c.NetworkSettings.Networks[n.Name]; return ok })
}

func (inv inventory) networkBlock(n docker.Network) *block {
	switch {
	case builtinNetwork(n.Name):
		return &block{http.StatusForbidden, "bridge, host and none come with Docker and cannot be removed."}
	case n.Name == yardNetwork || hasYardLabel(n.Labels):
		return &block{http.StatusForbidden, "This is Yard's own network; apps and the proxy rely on it."}
	}
	if users := inv.networkUsers(n); len(users) > 0 {
		return &block{http.StatusConflict, fmt.Sprintf("Containers are connected: %s. Remove or recreate them first.", nameList(users))}
	}
	return nil
}

func hasYardLabel(l map[string]string) bool {
	for k := range l {
		if strings.HasPrefix(k, "yard.") {
			return true
		}
	}
	return false
}

// refuse is the response for a block.
func (b *block) refuse(e *core.RequestEvent) error {
	return e.Error(b.status, b.msg, nil)
}

// cleanError turns an engine failure of a removal into the response. The engine's own reason is kept: "conflict:
// unable to delete … image is being used by running container" is what the person needs to read. 403 and 409 from the
// engine both mean "refused because of state", so both answer 409.
func cleanError(e *core.RequestEvent, what string, err error) error {
	var apiErr *docker.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusNotFound:
			return e.NotFoundError("That "+what+" no longer exists.", nil)
		case http.StatusConflict, http.StatusForbidden:
			return e.Error(http.StatusConflict, "Docker refused: "+apiErr.Message, err)
		}
		return e.Error(http.StatusBadGateway, "Docker refused: "+apiErr.Message, err)
	}
	return engineError(e, err)
}

// logChange writes the audit record that must exist before anything is removed; if it can't be written nothing is changed.
func (a *Actions) logChange(e *core.RequestEvent, action, target string, detail map[string]any) error {
	if err := audit.Log(a.svc.app, audit.Entry{Actor: audit.UserActor(e.Auth), Action: action, Target: target, IP: e.RealIP(), Detail: detail}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	return nil
}

// PruneItem is one thing a clean-up lists or removed. Size is in bytes, 0 when the engine does not say (containers).
type PruneItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Detail string `json:"detail,omitempty"` // a few words: what it is
}

// PruneSkip is a candidate that was left alone, with the reason in words.
type PruneSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Prunable answers the GET …/prunable endpoints: what a prune would remove right now, and what it keeps and why.
type Prunable struct {
	Items []PruneItem `json:"items"`
	Size  int64       `json:"size"`
	Kept  []PruneSkip `json:"kept"`
}

// PruneResult answers the prune endpoints. Freed is bytes the engine got back.
type PruneResult struct {
	Removed []PruneItem `json:"removed"`
	Skipped []PruneSkip `json:"skipped"`
	Freed   int64       `json:"freed"`
}

func newPrunable() Prunable       { return Prunable{Items: []PruneItem{}, Kept: []PruneSkip{}} }
func newPruneResult() PruneResult { return PruneResult{Removed: []PruneItem{}, Skipped: []PruneSkip{}} }

func (p *Prunable) add(it PruneItem) {
	p.Items = append(p.Items, it)
	p.Size += max(it.Size, 0)
}

func itemNames(items []PruneItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

// UsedBy is a container that uses an image, volume or network, for the side panels.
type UsedBy struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	App   string `json:"app,omitempty"`
}

func (inv inventory) usedBy(cs []docker.Container) []UsedBy {
	out := make([]UsedBy, 0, len(cs))
	for _, c := range cs {
		out = append(out, UsedBy{ID: c.ID, Name: c.Name(), State: c.State, App: inv.app[c.ID]})
	}
	return out
}
