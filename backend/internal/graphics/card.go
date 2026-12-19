// @file card.go
// @description Finding the NVIDIA card and its running driver, from /sys and /proc only: the display-class PCI device of vendor 0x10de, whether its generation is new enough, its name (from the driver, else the host's pci.ids) and the version of the driver that runs.
// Used by: status.go.
package graphics

import (
	"bufio"
	"bytes"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"

	"yard/internal/hostsys"
)

const (
	nvidiaVendor = "0x10de"
	// firstSupportedID is the first PCI device id of the Turing generation (GTX 16, RTX 20). NVIDIA's open kernel
	// modules and CUDA 13, which Compass's image is built on, both start there; every older card has a lower id.
	firstSupportedID = 0x1e00
	// MinBranch is the oldest driver branch that runs CUDA 13.
	MinBranch = 580
)

// Card is the NVIDIA graphics card Yard looks at.
type Card struct {
	Slot     string `json:"slot"`
	DeviceID string `json:"deviceId"`
	// Name is the model ("NVIDIA RTX A2000"), or "NVIDIA graphics card" when neither the driver nor pci.ids knows it.
	Name   string `json:"name"`
	tooOld bool
}

// findCard returns the first NVIDIA card that is new enough, or else the first one.
func findCard(sys fs.FS) (Card, bool) {
	var found []Card
	if sys != nil {
		for _, g := range hostsys.ReadGPUs(sys, nil) {
			if g.VendorID != nvidiaVendor {
				continue
			}
			id, err := strconv.ParseUint(strings.TrimPrefix(g.DeviceID, "0x"), 16, 32)
			c := Card{Slot: g.Slot, DeviceID: g.DeviceID, tooOld: err == nil && id < firstSupportedID}
			if !c.tooOld {
				return c, true
			}
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return Card{}, false
	}
	return found[0], true
}

var driverVersion = regexp.MustCompile(`\b(\d{3,}\.\d+(?:\.\d+)?)\b`)

// runningDriver is the version of the NVIDIA driver the kernel has loaded ("595.112.07"), or "".
func runningDriver(proc fs.FS) string {
	if proc == nil {
		return ""
	}
	b, err := fs.ReadFile(proc, "driver/nvidia/version")
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(b), "\n")
	return driverVersion.FindString(line)
}

// driverModel reads "Model: NVIDIA RTX A2000" from the driver's file of the card at slot. ok is false when the
// running driver does not have this card: it is loaded for nothing, or nouveau still holds the card.
func driverModel(proc fs.FS, slot string) (model string, ok bool) {
	if proc == nil {
		return "", false
	}
	b, err := fs.ReadFile(proc, path.Join("driver/nvidia/gpus", slot, "information"))
	if err != nil {
		return "", false
	}
	for line := range strings.Lines(string(b)) {
		if v, found := strings.CutPrefix(line, "Model:"); found {
			return strings.TrimSpace(v), true
		}
	}
	return "", true
}

// pciName finds an NVIDIA device's name in a pci.ids file: "2531  GA106 [RTX A2000]" under vendor 10de reads as
// "NVIDIA RTX A2000". "" when the file does not know it.
func pciName(ids []byte, deviceID string) string {
	want := "\t" + strings.ToLower(strings.TrimPrefix(deviceID, "0x")) + "  "
	nvidia := false
	sc := bufio.NewScanner(bytes.NewReader(ids))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] != '\t' {
			if nvidia {
				return ""
			}
			nvidia = strings.HasPrefix(line, "10de ")
			continue
		}
		if name, ok := strings.CutPrefix(line, want); nvidia && ok {
			if i, j := strings.IndexByte(name, '['), strings.LastIndexByte(name, ']'); i >= 0 && j > i {
				name = name[i+1 : j]
			}
			return "NVIDIA " + name
		}
	}
	return ""
}

// branch is a driver version's first number: 595 for "595.112.07".
func branch(version string) int {
	first, _, _ := strings.Cut(version, ".")
	n, _ := strconv.Atoi(first)
	return n
}
