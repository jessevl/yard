// @file uevent_test.go
// @description Tests that only block-device uevents wake the service.
package disks

import "testing"

func TestBlockEvent(t *testing.T) {
	cases := map[string]bool{
		"add@/devices/pci0000:00/usb1/1-2/host6/target6:0:0/6:0:0:0/block/sdd\x00ACTION=add\x00DEVPATH=/x\x00SUBSYSTEM=block\x00DEVNAME=sdd\x00DEVTYPE=disk\x00": true,
		"remove@/devices/x/block/sdd/sdd1\x00ACTION=remove\x00SUBSYSTEM=block\x00":                                                                               true,
		"change@/devices/x\x00ACTION=change\x00SUBSYSTEM=block\x00":                                                                                              true,
		"add@/devices/x/usb\x00ACTION=add\x00SUBSYSTEM=usb\x00":                                                                                                  false,
		"bind@/devices/x\x00ACTION=bind\x00SUBSYSTEM=block\x00":                                                                                                  false,
		"": false,
	}
	for msg, want := range cases {
		if got := blockEvent([]byte(msg)); got != want {
			t.Errorf("%q: got %v", msg, got)
		}
	}
}
