// @file nvidiasmi.go
// @description The one nvidia-smi command Yard runs: a reading of one card. nvidia-smi can also change clocks, power limits and reset a card, so the whole argv is pinned.
// Used by: allowlist.go, internal/graphics (usage.go).
package hostexec

import (
	"fmt"
	"regexp"
	"slices"
)

var pciSlot = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)

// CardReading are the arguments that read the card at a PCI slot: use in percent, memory used and in all (MiB),
// temperature, watts drawn and the limit, as one CSV line.
func CardReading(slot string) []string {
	return []string{"--id=" + slot, "--query-gpu=utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,power.limit", "--format=csv,noheader,nounits"}
}

func cardReadingOnly(args []string) error {
	if len(args) == 3 && len(args[0]) > 5 {
		if slot := args[0][5:]; pciSlot.MatchString(slot) && slices.Equal(args, CardReading(slot)) {
			return nil
		}
	}
	return fmt.Errorf("nvidia-smi may only read one card")
}
