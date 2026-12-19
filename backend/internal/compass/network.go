// @file network.go
// @description Compass's networks. Each suite app that uses Compass has its own bridge network with it, yard-compass-<app>, made by Yard and named external in the app's compose file, so an app reaches Compass and nothing else: not another app, not PocketBase's admin pages behind the proxy. Compass joins every app's network with `docker network connect --alias compass` (through the local runner, argv pinned in hostexec's allowlist), so connecting an app never recreates Compass and its models stay loaded. Compass's own compose file only has its project's default network, which Yard (on the host's network) uses to reach it; after every `compose up` (a recreate, an update) Compass is joined again to the networks of the apps that name theirs. A network is removed once its app no longer names it: by the app's suite-apps job right after it took the network out, and by the watch loop's sweep for what is left over (a removed app, a race with Off).
// Used by: service.go (base), lifecycle.go (start, tick), internal/suite (EnsureNetwork, DropNetwork through suite.Compass).
package compass

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/suite"
)

// OwnNetwork is the default network of Compass's compose project, the one Yard reaches it on.
const OwnNetwork = Project + "_default"

// docker runs one pinned docker command through the local runner.
func (s *Service) docker(ctx context.Context, actor string, args ...string) error {
	res, err := s.opts.Run.Run(ctx, hostexec.Cmd{Name: "docker", Args: args, Actor: actor})
	if err != nil {
		return fmt.Errorf("docker %s: %w", strings.Join(args[:2], " "), err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("docker %s: %s", strings.Join(args[:2], " "), lastLine(string(res.Stderr)))
	}
	return nil
}

// joined lists the networks Compass's container is on; ok is false when there is no container.
func (s *Service) joined(ctx context.Context) (map[string]docker.EndpointSettings, bool) {
	d, err := s.opts.Engine.Inspect(ctx, ContainerName)
	if err != nil {
		return nil, false
	}
	return d.NetworkSettings.Networks, true
}

// EnsureNetwork implements suite.Compass: the app's network exists, and Compass is on it while Compass is on and its
// container exists. The engine answers an existing network as made.
func (s *Service) EnsureNetwork(ctx context.Context, appID string) error {
	if _, ok := suite.Find(appID); !ok {
		return fmt.Errorf("no suite app %q", appID)
	}
	net := suite.CompassNetwork(appID)
	if _, err := s.opts.Engine.CreateNetwork(ctx, net, map[string]string{"yard.system": "true", "yard.compass.app": appID}); err != nil {
		return fmt.Errorf("make the %s network: %w", net, err)
	}
	if !s.load().On {
		return nil
	}
	nets, ok := s.joined(ctx)
	if !ok {
		return nil // Compass is joined after its next start
	}
	if _, on := nets[net]; on {
		return nil
	}
	return s.docker(ctx, "system", "network", "connect", "--alias", "compass", net, ContainerName)
}

// DropNetwork implements suite.Compass: Compass leaves the app's network and the network goes. Errors are logged:
// the sweep tries again.
func (s *Service) DropNetwork(ctx context.Context, appID string) {
	net := suite.CompassNetwork(appID)
	if nets, ok := s.joined(ctx); ok {
		if _, on := nets[net]; on {
			if err := s.docker(ctx, "system", "network", "disconnect", net, ContainerName); err != nil {
				s.app.Logger().Warn("compass: leave an app's network", "network", net, "error", err)
			}
		}
	}
	if err := s.opts.Engine.RemoveNetwork(ctx, net); err != nil && !errors.Is(err, docker.ErrNotFound) {
		s.app.Logger().Warn("compass: remove an app's network", "network", net, "error", err)
	}
}

// joinApps joins Compass to the networks of the apps whose files name theirs, after a start that may have made a new
// container.
func (s *Service) joinApps(ctx context.Context) {
	if s.suite == nil {
		return
	}
	for _, a := range s.suite.CompassApps() {
		if !a.UsesNetwork {
			continue
		}
		if err := s.EnsureNetwork(ctx, a.ID); err != nil {
			s.app.Logger().Warn("compass: join an app's network", "app", a.ID, "error", err)
		}
	}
}

// sweepNetworks removes the app networks no installed app names any more.
func (s *Service) sweepNetworks(ctx context.Context) {
	nets, err := s.opts.Engine.Networks(ctx)
	if err != nil {
		return
	}
	used := map[string]bool{}
	if s.suite != nil {
		for _, a := range s.suite.CompassApps() {
			if a.UsesNetwork {
				used[suite.CompassNetwork(a.ID)] = true
			}
		}
	}
	for _, n := range nets {
		id, ok := strings.CutPrefix(n.Name, suite.CompassNetworkPrefix)
		if !ok || used[n.Name] {
			continue
		}
		if _, known := suite.Find(id); known {
			s.DropNetwork(ctx, id)
		}
	}
}

// anyAppNetwork reports whether an installed app's file still names its Compass network.
func (s *Service) anyAppNetwork() bool {
	if s.suite == nil {
		return false
	}
	for _, a := range s.suite.CompassApps() {
		if a.UsesNetwork {
			return true
		}
	}
	return false
}
