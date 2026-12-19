// @file guard_test.go
// @description Which unmounted disks own a path: the recorded mount, the longest prefix, ".." not a way around it.
package disks

import (
	"reflect"
	"testing"
)

func TestMissingOf(t *testing.T) {
	rec := []View{
		{Name: "data1", Mount: "/mnt/data1", Role: RoleData},
		{Name: "inner", Mount: "/mnt/data1/inner", Role: RoleData, Mounted: true},
		{Name: "usb1", Mount: "/mnt/usb1", Role: RoleBackup},
		{Name: "data10", Mount: "/mnt/data10", Role: RoleData, Mounted: true},
	}
	for name, c := range map[string]struct {
		paths []string
		want  []string
	}{
		"one disk":           {[]string{"/mnt/data1/apps/drift/storage"}, []string{"data1"}},
		"the mount itself":   {[]string{"/mnt/data1"}, []string{"data1"}},
		"mounted inner wins": {[]string{"/mnt/data1/inner/x"}, nil},
		"prefix is a path":   {[]string{"/mnt/data10/x"}, nil},
		"dotdot":             {[]string{"/mnt/data10/../data1/x"}, []string{"data1"}},
		"two disks, sorted":  {[]string{"/mnt/usb1/b", "/mnt/data1/a", "/mnt/data1/c"}, []string{"data1", "usb1"}},
		"system paths":       {[]string{"/srv/yard/apps/drift/data"}, nil},
	} {
		if got := MissingOf(rec, c.paths); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v want %v", name, got, c.want)
		}
	}
}
