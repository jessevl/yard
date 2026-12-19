// @file dns_test.go
// @description ReadDNS follows symbolic links inside the host's root: on WSL /etc/resolv.conf links to /mnt/wsl/resolv.conf.
package hostsys

import (
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestReadDNSFollowsAbsoluteLinksInsideTheRoot(t *testing.T) {
	link := func(target string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(target), Mode: fs.ModeSymlink}
	}
	cases := []struct {
		name   string
		root   fstest.MapFS
		want   []string
		source string
	}{
		{"WSL", fstest.MapFS{
			"etc/resolv.conf":     link("/mnt/wsl/resolv.conf"),
			"mnt/wsl/resolv.conf": {Data: []byte("# generated\nnameserver 10.255.255.254\n")},
		}, []string{"10.255.255.254"}, "resolv.conf"},
		{"Debian with systemd-resolved", fstest.MapFS{
			"etc/resolv.conf":                      link("/run/systemd/resolve/stub-resolv.conf"),
			"run/systemd/resolve/stub-resolv.conf": {Data: []byte("nameserver 127.0.0.53\n")},
			"run/systemd/resolve/resolv.conf":      {Data: []byte("nameserver 192.168.1.1\nnameserver 1.1.1.1\n")},
		}, []string{"192.168.1.1", "1.1.1.1"}, "systemd-resolved"},
		{"a relative link", fstest.MapFS{
			"etc/resolv.conf":                link("../run/NetworkManager/resolv.conf"),
			"run/NetworkManager/resolv.conf": {Data: []byte("nameserver 192.168.1.1\n")},
		}, []string{"192.168.1.1"}, "resolv.conf"},
		{"a plain file", fstest.MapFS{"etc/resolv.conf": {Data: []byte("nameserver 9.9.9.9\n")}}, []string{"9.9.9.9"}, "resolv.conf"},
		{"a loop", fstest.MapFS{"etc/resolv.conf": link("/etc/resolv.conf")}, []string{}, "resolv.conf"},
	}
	for _, c := range cases {
		got, source := ReadDNS(c.root)
		if !reflect.DeepEqual(got, c.want) || source != c.source {
			t.Errorf("%s: got %v from %s, want %v from %s", c.name, got, source, c.want, c.source)
		}
	}
}
