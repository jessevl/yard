// @file tree.go
// @description The example box's /proc, /sys, /dev and configuration files as small in-memory trees, for the hardware, network and port views in development.
// Used by: internal/server (fake wiring for hostsys).
package fakehost

import (
	"io/fs"
	"testing/fstest"
)

// Tree returns the box's host root (configuration), /proc, /sys and /dev.
func Tree() (root, proc, sys, dev fs.FS) {
	f := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	link := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s), Mode: fs.ModeSymlink | 0o777} }
	root = fstest.MapFS{
		"etc/locale.gen":              f("en_GB.UTF-8 UTF-8\nen_US.UTF-8 UTF-8\nnl_NL.UTF-8 UTF-8\n"),
		"etc/netplan/50-orchard.yaml": f("network:\n  version: 2\n  ethernets:\n    enp1s0:\n      addresses: [192.168.1.20/24]\n      routes:\n        - to: default\n          via: 192.168.1.1\n      nameservers:\n        addresses: [192.168.1.1, 1.1.1.1]\n"),
		"etc/resolv.conf":             f("nameserver 192.168.1.1\nnameserver 1.1.1.1\n"),
	}
	proc = fstest.MapFS{
		"cpuinfo": f("processor\t: 0\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 0\nprocessor\t: 1\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 1\nprocessor\t: 2\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 2\nprocessor\t: 3\nmodel name\t: Intel(R) N100\nphysical id\t: 0\ncore id\t\t: 3\n"),
		"meminfo": f("MemTotal:       16253124 kB\nMemFree:         9000000 kB\nSwapTotal:       2097148 kB\n"),
		"net/route": f("Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
			"enp1s0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"),
		"net/tcp": f("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
			"   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1001 1 0 100 0 0 10 0\n" +
			"   1: 00000000:01BD 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1002 1 0 100 0 0 10 0\n" +
			"   2: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1003 1 0 100 0 0 10 0\n"),
		"100/comm":   f("sshd\n"),
		"100/fd/3":   link("socket:[1001]"),
		"100/cgroup": f("0::/system.slice/ssh.service\n"),
		"200/comm":   f("smbd\n"),
		"200/fd/3":   link("socket:[1002]"),
		"200/cgroup": f("0::/system.slice/smbd.service\n"),
		"300/comm":   f("caddy\n"),
		"300/fd/3":   link("socket:[1003]"),
		"300/cgroup": f("0::/system.slice/docker.service\n"),
	}
	sys = fstest.MapFS{
		"bus/pci/devices/0000:00:02.0/class":  f("0x030000\n"),
		"bus/pci/devices/0000:00:02.0/vendor": f("0x8086\n"),
		"bus/pci/devices/0000:00:02.0/device": f("0x46d1\n"),
		"bus/pci/devices/0000:00:02.0/uevent": f("DRIVER=i915\nPCI_SLOT_NAME=0000:00:02.0\n"),
		"class/drm/card0/device/uevent":       f("DRIVER=i915\nPCI_SLOT_NAME=0000:00:02.0\n"),
		"class/drm/renderD128/device/uevent":  f("DRIVER=i915\nPCI_SLOT_NAME=0000:00:02.0\n"),
		"class/hwmon/hwmon0/name":             f("coretemp\n"),
		"class/hwmon/hwmon0/temp1_input":      f("47000\n"),
		"class/hwmon/hwmon0/temp1_label":      f("Package id 0\n"),
		"class/net/enp1s0/speed":              f("1000\n"),
	}
	dev = fstest.MapFS{"dri/card0": {}, "dri/renderD128": {}}
	return root, proc, sys, dev
}
