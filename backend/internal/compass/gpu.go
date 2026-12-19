// @file gpu.go
// @description What Compass can run on: the host's NVIDIA graphics card, found as a display-class PCI device with vendor 0x10de (hostsys.ReadGPUs) and named from the driver's /proc/driver/nvidia/gpus/<slot>/information when the driver is loaded, and whether Docker can hand it to a container (the engine lists an "nvidia" runtime, which the NVIDIA container toolkit configures). Compass gets the card only when both are true; otherwise it runs on the processor. Detect, never require.
// Used by: service.go (status and the compose file).
package compass

import (
	"bufio"
	"bytes"
	"io/fs"
	"path"
	"strings"

	"yard/internal/hostsys"
)

// GPU is what Settings, Compass says about the graphics card.
type GPU struct {
	// Present is true when the host has an NVIDIA graphics card.
	Present bool `json:"present"`
	// Name is the card's model ("NVIDIA RTX A2000 12GB"), or "NVIDIA graphics card" when the driver does not say.
	Name string `json:"name,omitempty"`
	// Runtime is true when Docker can hand the card to a container.
	Runtime bool `json:"runtime"`
}

// Usable is true when Compass is started with the card.
func (g GPU) Usable() bool { return g.Present && g.Runtime }

// DetectGPU reads the PCI devices in sys (/sys), the NVIDIA driver's files in proc (/proc, may be nil) and the
// engine's runtimes.
func DetectGPU(sys, proc fs.FS, runtimes map[string]struct{}) GPU {
	var g GPU
	if sys == nil {
		return g
	}
	for _, card := range hostsys.ReadGPUs(sys, nil) {
		if card.VendorID != "0x10de" {
			continue
		}
		g.Present = true
		g.Name = nvidiaModel(proc, card.Slot)
		break
	}
	if g.Present && g.Name == "" {
		g.Name = "NVIDIA graphics card"
	}
	_, g.Runtime = runtimes["nvidia"]
	return g
}

// nvidiaModel reads "Model: NVIDIA RTX A2000 12GB" from the driver's information file of the card at slot.
func nvidiaModel(proc fs.FS, slot string) string {
	if proc == nil {
		return ""
	}
	b, err := fs.ReadFile(proc, path.Join("driver/nvidia/gpus", slot, "information"))
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Model:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
