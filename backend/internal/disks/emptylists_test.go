// @file emptylists_test.go
// @description The disk view sends empty lists as [] and never null: the Storage screens read their length, and a new loop or USB
// disk with an unformatted partition, or a partition that is not mounted, crashed the page ("reading 'length'").
package disks

import (
	"encoding/json"
	"testing"
)

func TestEmptyListsAreSentAsArrays(t *testing.T) {
	blank := Device{Name: "loop19", Path: "/dev/loop19", Children: []Device{{Name: "loop19p1", Path: "/dev/loop19p1"}}}
	if got := mustJSON(t, partitionsOf(blank)); got != "[]" {
		t.Errorf("partitions of a disk without a filesystem = %s, want []", got)
	}
	unmounted := Device{Name: "loop18", Path: "/dev/loop18", Children: []Device{{Name: "loop18p1", Path: "/dev/loop18p1", FSType: "ext4"}}}
	parts := partitionsOf(unmounted)
	if len(parts) != 1 {
		t.Fatalf("partitions = %d, want 1", len(parts))
	}
	if got := mustJSON(t, parts[0].Mountpoints); got != "[]" {
		t.Errorf("mountpoints of an unmounted partition = %s, want []", got)
	}
	if got := mustJSON(t, mountpoints(blank)); got != "[]" {
		t.Errorf("mountpoints of an unmounted disk = %s, want []", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
