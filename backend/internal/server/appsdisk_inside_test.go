// @file appsdisk_inside_test.go
// @description Tests of the files folders that lie inside an app's bind: from the yard.files label or the catalogue's files path, never when the files have a bind of their own or the app has no files.
package server

import (
	"context"
	"reflect"
	"testing"

	"yard/internal/docker"
)

func TestFilesInsideBinds(t *testing.T) {
	bind := func(src, dst string) docker.Mount { return docker.Mount{Type: "bind", Source: src, Destination: dst} }
	data := bind("/srv/yard/apps/lh/data", "/app/data")

	// the label names a path inside the data bind
	c := docker.Container{Labels: map[string]string{"yard.files": "/app/data/books/"}, Mounts: []docker.Mount{data}}
	if got := filesInsideBinds(c, nil); !reflect.DeepEqual(got, []string{"/srv/yard/apps/lh/data/books"}) {
		t.Errorf("labelled = %v", got)
	}
	// no label, the catalogue's path
	c = docker.Container{Mounts: []docker.Mount{data}}
	if got := filesInsideBinds(c, []string{"/app/data/books"}); !reflect.DeepEqual(got, []string{"/srv/yard/apps/lh/data/books"}) {
		t.Errorf("catalogue = %v", got)
	}
	// a split app: the files have a bind of their own
	c = docker.Container{Mounts: []docker.Mount{data, bind("/mnt/d/lh/books", "/app/data/books")}}
	if got := filesInsideBinds(c, []string{"/app/data/books"}); len(got) != 0 {
		t.Errorf("split = %v", got)
	}
	// an app without files
	c = docker.Container{Mounts: []docker.Mount{data}}
	if got := filesInsideBinds(c, nil); len(got) != 0 {
		t.Errorf("none = %v", got)
	}
}

func TestCatalogueFilesComeFromTheBundledCompose(t *testing.T) {
	if got := catalogueFiles("lighthouse"); len(got) == 0 {
		t.Errorf("lighthouse has no catalogue files path")
	}
	if got := catalogueFiles("not-an-app"); len(got) != 0 {
		t.Errorf("unknown app = %v", got)
	}
}

func TestAppMountsListFilesInsideTheDataBind(t *testing.T) {
	c := docker.Container{
		ID: "a", Names: []string{"/lh"},
		Labels: map[string]string{"com.docker.compose.project": "lh", "yard.files": "/app/data/books"},
		Mounts: []docker.Mount{{Type: "bind", Source: "/srv/yard/apps/lh/data", Destination: "/app/data"}},
	}
	got, err := dockerAppMounts{listEngine{cs: []docker.Container{c}}}.AppMounts(context.Background())
	if err != nil || len(got) != 1 {
		t.Fatalf("mounts: %+v %v", got, err)
	}
	if !reflect.DeepEqual(got[0].FilesInside, []string{"/srv/yard/apps/lh/data/books"}) || len(got[0].Files) != 0 {
		t.Errorf("mounts = %+v", got[0])
	}
}

func TestOwnedInsideBindsAndAppMounts(t *testing.T) {
	bind := docker.Mount{Type: "bind", Source: "/mnt/d/media-stack", Destination: "/data"}
	c := docker.Container{
		ID: "r", Names: []string{"/reel"},
		Labels: map[string]string{"com.docker.compose.project": "reel", "yard.files": "/data", "yard.files.owned": "/data/media/, /data/media/../x"},
		Mounts: []docker.Mount{bind},
	}
	if got := ownedInsideBinds(c); !reflect.DeepEqual(got, []string{"/mnt/d/media-stack/media", "/mnt/d/media-stack/x"}) {
		t.Errorf("owned = %v", got)
	}
	// a path that is a bind of its own, or in no bind, is not a part of a shared bind
	c.Labels = map[string]string{"yard.files.owned": "/data,/elsewhere"}
	if got := ownedInsideBinds(c); len(got) != 0 {
		t.Errorf("exact or outside = %v", got)
	}
	c.Labels = map[string]string{"com.docker.compose.project": "reel", "yard.files": "/data", "yard.files.owned": "/data/media"}
	got, err := dockerAppMounts{listEngine{cs: []docker.Container{c}}}.AppMounts(context.Background())
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Owned, []string{"/mnt/d/media-stack/media"}) || !reflect.DeepEqual(got[0].Files, []string{"/mnt/d/media-stack"}) {
		t.Errorf("mounts = %+v %v", got, err)
	}
}
