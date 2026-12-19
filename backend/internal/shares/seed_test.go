// @file seed_test.go
// @description Tests for the example shares of the fake box and for reading folders when the collection is missing.
package shares

import (
	"context"
	"strings"
	"testing"

	"yard/internal/folders"
)

func TestSeedExampleIsIdempotentAndApplies(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	if err := h.svc.SeedExample(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SeedExample(ctx); err != nil {
		t.Fatal(err)
	}
	views, err := h.svc.List(ctx)
	if err != nil || len(views) != 3 {
		t.Fatalf("views %+v %v", views, err)
	}
	if err := h.svc.Reconcile(ctx, "system"); err != nil {
		t.Fatal(err)
	}
	conf := h.read(t, ConfPath)
	for _, want := range []string{"[Media]", "[Photos]", "[Time Machine]", "fruit:time machine max size = 500G"} {
		if !strings.Contains(conf, want) {
			t.Errorf("yard.conf lacks %q", want)
		}
	}
}

// The example shares use the folders the fake box seeds; Media is there in the harness, the others are skipped.
func TestRecordFoldersResolveThroughTheFoldersHelper(t *testing.T) {
	h := newHarness(t, true)
	got, err := RecordFolders{App: h.srv.App}.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, f := range got {
		paths[f.Name] = f.Path
	}
	for name, want := range map[string]string{"Media": "/mnt/data/Media", "Time Machine": "/mnt/backup/TimeMachine", "Oops": "/etc/samba"} {
		if paths[name] != want {
			t.Errorf("%s resolves to %q, want %q", name, paths[name], want)
		}
	}
	if folders.HostPath("/", "etc/samba") != "/etc/samba" || folders.HostPath("/mnt/data/", "a") != "/mnt/data/a" {
		t.Error("HostPath joins wrongly")
	}
}
