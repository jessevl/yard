// @file deploy_test.go
// @description Tests the adapter between deploy's route hook and the network side: container lookup by compose labels, conflicts, removal.
package server

import (
	"context"
	"errors"
	"testing"

	"yard/internal/deploy"
	"yard/internal/docker"
	"yard/internal/network"
)

type fakeEngine struct {
	docker.Engine
	cs []docker.Container
}

func (f fakeEngine) Containers(context.Context) ([]docker.Container, error) { return f.cs, nil }

type fakeRoutes struct {
	ensured []network.AppRouteSpec
	actors  []string
	removed []string
	err     error
}

func (f *fakeRoutes) EnsureAppRoute(_ context.Context, actor string, s network.AppRouteSpec) (network.View, error) {
	f.ensured, f.actors = append(f.ensured, s), append(f.actors, actor)
	return network.View{}, f.err
}

func (f *fakeRoutes) FreeAppHost(_ context.Context, app string) (string, error) {
	return app + ".local", f.err
}

func (f *fakeRoutes) RemoveAppRoutes(_ context.Context, actor, app string) error {
	f.removed = append(f.removed, actor+":"+app)
	return nil
}

func box(project, service, name, state string) docker.Container {
	return docker.Container{Names: []string{"/" + name}, State: state, Labels: map[string]string{docker.LabelProject: project, docker.LabelService: service}}
}

func TestAppRoutesUsesTheRealContainerName(t *testing.T) {
	fr := &fakeRoutes{}
	r := appRoutes{routes: fr, engine: fakeEngine{cs: []docker.Container{
		box("other", "web", "other-web-1", "running"),
		box("drift", "web", "drift-web-old", "exited"),
		box("drift", "web", "my-drift", "running"),
	}}}
	info := deploy.AppInfo{Slug: "drift", Project: "drift", WebService: "web", WebPort: 8080, Actor: "jelle"}
	if err := r.AppDeployed(context.Background(), info); err != nil {
		t.Fatal(err)
	}
	want := network.AppRouteSpec{App: "drift", Container: "my-drift", Port: 8080}
	if len(fr.ensured) != 1 || fr.ensured[0] != want || fr.actors[0] != "jelle" {
		t.Errorf("ensured = %+v by %v", fr.ensured, fr.actors)
	}
}

func TestAppRoutesUsesTheNameTheAppWasGiven(t *testing.T) {
	fr := &fakeRoutes{}
	r := appRoutes{routes: fr, engine: fakeEngine{cs: []docker.Container{box("drift", "web", "drift-web-1", "running")}},
		host: func(slug string) string { return slug + "-orchard.local" }}
	if err := r.AppDeployed(context.Background(), deploy.AppInfo{Slug: "drift", Project: "drift", WebService: "web", WebPort: 80}); err != nil {
		t.Fatal(err)
	}
	if len(fr.ensured) != 1 || fr.ensured[0].Host != "drift-orchard.local" {
		t.Errorf("ensured = %+v", fr.ensured)
	}
}

func TestAppRoutesSkipsAppsWithoutWebPort(t *testing.T) {
	fr := &fakeRoutes{}
	r := appRoutes{routes: fr, engine: fakeEngine{}}
	if err := r.AppDeployed(context.Background(), deploy.AppInfo{Slug: "db", Project: "db"}); err != nil || len(fr.ensured) != 0 {
		t.Errorf("err = %v, ensured = %v", err, fr.ensured)
	}
}

func TestAppRoutesConflictIsReturnedForTheJobLog(t *testing.T) {
	fr := &fakeRoutes{err: network.ErrConflict}
	r := appRoutes{routes: fr, engine: fakeEngine{cs: []docker.Container{box("drift", "web", "drift-web-1", "running")}}}
	err := r.AppDeployed(context.Background(), deploy.AppInfo{Slug: "drift", Project: "drift", WebService: "web", WebPort: 80})
	if !errors.Is(err, network.ErrConflict) {
		t.Errorf("err = %v", err)
	}
}

func TestAppRoutesNoContainerIsAnError(t *testing.T) {
	r := appRoutes{routes: &fakeRoutes{}, engine: fakeEngine{}}
	if err := r.AppDeployed(context.Background(), deploy.AppInfo{Slug: "drift", Project: "drift", WebService: "web", WebPort: 80}); err == nil {
		t.Error("want an error")
	}
}

func TestAppRoutesRemoveDeletesRoutes(t *testing.T) {
	fr := &fakeRoutes{}
	if err := (appRoutes{routes: fr}).AppRemoved(context.Background(), "jelle", "drift"); err != nil || len(fr.removed) != 1 || fr.removed[0] != "jelle:drift" {
		t.Errorf("err = %v, removed = %v", err, fr.removed)
	}
}
