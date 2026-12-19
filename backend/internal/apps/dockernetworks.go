// @file dockernetworks.go
// @description The Networks page's panel and clean-up: a network's details with each connected container's address, removing a network and pruning unused ones.
// Used by: dockercontainers.go (routes), docs/api/docker-pages.md.
//
// Only networks nothing is connected to are removed, never the engine's built-in ones or Yard's own. A compose network
// of a managed app can be removed when empty (compose makes it again on the next `up`), but bulk prune leaves those alone.
package apps

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

// NetworkContainer is a container on a network, with its address there.
type NetworkContainer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	State   string   `json:"state"`
	App     string   `json:"app,omitempty"`
	IPv4    string   `json:"ipv4"` // without the prefix length; empty when the container is stopped
	IPv6    string   `json:"ipv6"`
	MAC     string   `json:"mac"`
	Aliases []string `json:"aliases"`
}

// NetworkDetail is GET /api/yard/docker/networks/{id}: the list row plus the network's settings and its containers.
type NetworkDetail struct {
	DockerNetwork
	Created    time.Time          `json:"created"`
	IPv6       bool               `json:"ipv6"`
	Attachable bool               `json:"attachable"`
	Project    string             `json:"project,omitempty"`   // compose project label
	ManagedBy  string             `json:"managedBy,omitempty"` // slug of the Yard app whose compose project created it
	Labels     map[string]string  `json:"labels"`
	Options    map[string]string  `json:"options"`
	Endpoints  []NetworkContainer `json:"endpoints"`
}

// networkRow is the list row of a network, with whether it can be removed and what stops it.
func (inv inventory) networkRow(nw docker.Network) DockerNetwork {
	r := DockerNetwork{ID: nw.ID, Name: nw.Name, Driver: nw.Driver, Scope: nw.Scope, Internal: nw.Internal, Builtin: builtinNetwork(nw.Name), Containers: []string{}}
	if len(nw.IPAM.Config) > 0 {
		r.Subnet, r.Gateway = nw.IPAM.Config[0].Subnet, nw.IPAM.Config[0].Gateway
	}
	users := inv.networkUsers(nw)
	ids := make([]string, 0, len(users))
	for _, c := range users {
		r.Containers = append(r.Containers, c.Name())
		ids = append(ids, c.ID)
	}
	slices.Sort(r.Containers)
	r.Apps = inv.appsOf(ids)
	r.InUse = len(users) > 0
	b := inv.networkBlock(nw)
	r.Removable, r.Blocked = b == nil, b.text()
	return r
}

func findNetwork(nets []docker.Network, ref string) (docker.Network, bool) {
	i := slices.IndexFunc(nets, func(n docker.Network) bool {
		return n.ID == ref || n.Name == ref || (len(ref) >= 12 && strings.HasPrefix(n.ID, ref))
	})
	if i < 0 {
		return docker.Network{}, false
	}
	return nets[i], true
}

func (s *Service) networkDetail(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := s.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nets, err := s.engine.Networks(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nw, ok := findNetwork(nets, e.Request.PathValue("id"))
	if !ok {
		return e.NotFoundError("There is no such network.", nil)
	}
	det, err := s.engine.InspectNetwork(ctx, nw.ID)
	if err != nil {
		return cleanError(e, "network", err)
	}
	project := nw.Labels[docker.LabelProject]
	out := NetworkDetail{DockerNetwork: inv.networkRow(nw), Created: nw.Created, IPv6: nw.EnableIPv6, Attachable: nw.Attachable, Project: project,
		ManagedBy: inv.projects[project], Labels: nw.Labels, Options: nw.Options, Endpoints: []NetworkContainer{}}
	if project == "" {
		out.ManagedBy = ""
	}
	if out.Labels == nil {
		out.Labels = map[string]string{}
	}
	if out.Options == nil {
		out.Options = map[string]string{}
	}
	seen := map[string]bool{}
	for _, c := range inv.networkUsers(nw) {
		seen[c.ID] = true
		ep := det.Containers[c.ID]
		set := c.NetworkSettings.Networks[nw.Name]
		out.Endpoints = append(out.Endpoints, NetworkContainer{ID: c.ID, Name: c.Name(), State: c.State, App: inv.app[c.ID],
			IPv4: stripPrefix(ep.IPv4Address, set.IPAddress), IPv6: stripPrefix(ep.IPv6Address, ""), MAC: first(ep.MacAddress, set.MacAddress),
			Aliases: aliasesOf(c.Name(), set)})
	}
	// Containers the engine lists on the network that the container list did not (another project's, or just created).
	for id, ep := range det.Containers {
		if !seen[id] {
			out.Endpoints = append(out.Endpoints, NetworkContainer{ID: id, Name: ep.Name, State: "unknown", IPv4: stripPrefix(ep.IPv4Address, ""),
				IPv6: stripPrefix(ep.IPv6Address, ""), MAC: ep.MacAddress, Aliases: []string{}})
		}
	}
	slices.SortFunc(out.Endpoints, func(a, b NetworkContainer) int { return strings.Compare(a.Name, b.Name) })
	return e.JSON(http.StatusOK, out)
}

// stripPrefix cuts "/16" off an address, falling back to alt when the engine had none.
func stripPrefix(addr, alt string) string {
	if addr == "" {
		return alt
	}
	ip, _, _ := strings.Cut(addr, "/")
	return ip
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// aliasesOf are the names other containers on the network reach this one by, without the container's own short ID.
func aliasesOf(name string, ep docker.EndpointSettings) []string {
	out := []string{}
	for _, a := range append(append([]string(nil), ep.Aliases...), ep.DNSNames...) {
		if a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	_ = name
	return out
}

// networkCandidates are the networks a prune may remove: no container connected, not built in, not Yard's own, and not
// the compose network of a managed app (listed as kept).
func (inv inventory) networkCandidates(nets []docker.Network) Prunable {
	p := newPrunable()
	for _, nw := range nets {
		b := inv.networkBlock(nw)
		switch {
		case builtinNetwork(nw.Name), b != nil && b.status == http.StatusConflict:
			continue
		case b != nil:
			p.Kept = append(p.Kept, PruneSkip{Name: nw.Name, Reason: b.msg})
			continue
		}
		if app := inv.projects[nw.Labels[docker.LabelProject]]; nw.Labels[docker.LabelProject] != "" && app != "" {
			p.Kept = append(p.Kept, PruneSkip{Name: nw.Name, Reason: "Network of the app " + app + "; compose manages it."})
			continue
		}
		detail := nw.Driver
		if len(nw.IPAM.Config) > 0 {
			detail += ", " + nw.IPAM.Config[0].Subnet
		}
		p.add(PruneItem{ID: nw.ID, Name: nw.Name, Detail: detail})
	}
	slices.SortStableFunc(p.Items, func(x, y PruneItem) int { return strings.Compare(x.Name, y.Name) })
	return p
}

// NetworkRemoved is the answer to DELETE /docker/networks/{id}.
type NetworkRemoved struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *Actions) removeNetwork(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nets, err := a.svc.engine.Networks(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nw, ok := findNetwork(nets, e.Request.PathValue("id"))
	if !ok {
		return e.NotFoundError("There is no such network.", nil)
	}
	if b := inv.networkBlock(nw); b != nil {
		return b.refuse(e)
	}
	if err := a.logChange(e, "docker.network.remove", "network:"+nw.Name, map[string]any{"id": nw.ID, "project": nw.Labels[docker.LabelProject]}); err != nil {
		return err
	}
	if err := a.svc.engine.RemoveNetwork(ctx, nw.ID); err != nil {
		return cleanError(e, "network", err)
	}
	return e.JSON(http.StatusOK, NetworkRemoved{ID: nw.ID, Name: nw.Name})
}

func (a *Actions) prunableNetworks(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nets, err := a.svc.engine.Networks(ctx)
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, inv.networkCandidates(nets))
}

func (a *Actions) pruneNetworks(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := a.svc.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nets, err := a.svc.engine.Networks(ctx)
	if err != nil {
		return engineError(e, err)
	}
	cand := inv.networkCandidates(nets)
	if err := a.logChange(e, "docker.network.prune", "docker:networks", map[string]any{"networks": itemNames(cand.Items)}); err != nil {
		return err
	}
	res := newPruneResult()
	for _, it := range cand.Items {
		if err := a.svc.engine.RemoveNetwork(ctx, it.ID); err != nil {
			res.Skipped = append(res.Skipped, PruneSkip{Name: it.Name, Reason: err.Error()})
			continue
		}
		res.Removed = append(res.Removed, it)
	}
	return e.JSON(http.StatusOK, res)
}
