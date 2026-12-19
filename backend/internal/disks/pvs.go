// @file pvs.go
// @description What LVM itself says about its physical volumes: `pvs` names every physical volume and the group it belongs to, which the lsblk tree does not show for a group that has no volume or whose volumes sit on other disks. Parse is a pure function (golden file from a real run); Read runs the one pinned argv and treats a host without lvm2 as having no physical volumes.
// Used by: service.go (Refresh keeps the answer with the inventory), release.go (PlanRelease).
package disks

import (
	"context"
	"encoding/json"
	"fmt"

	"yard/internal/hostexec"
)

// PV is one LVM physical volume: the device it is on and the group it belongs to (empty when it is in none).
type PV struct {
	Name string
	VG   string
}

// ParsePvs reads the output of `pvs --reportformat json -o pv_name,vg_name`. A volume whose device is missing is reported by LVM as
// "[unknown]"; it is on no disk Yard can name, so it is left out.
func ParsePvs(raw []byte) ([]PV, error) {
	var doc struct {
		Report []struct {
			PV []struct {
				Name string `json:"pv_name"`
				VG   string `json:"vg_name"`
			} `json:"pv"`
		} `json:"report"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse pvs output: %w", err)
	}
	var out []PV
	for _, r := range doc.Report {
		for _, p := range r.PV {
			if p.Name == "" || p.Name == "[unknown]" {
				continue
			}
			out = append(out, PV{Name: p.Name, VG: p.VG})
		}
	}
	return out, nil
}

// ReadPvs asks LVM for its physical volumes. Any failure (no lvm2 on the host, a command that cannot run) gives no volumes and no
// error: the plan then rests on the lsblk tree alone.
func ReadPvs(ctx context.Context, r hostexec.Runner, actor string) []PV {
	res, err := r.Run(ctx, hostexec.Cmd{Name: "pvs", Args: hostexec.PvsArgs, Actor: actor})
	if err != nil {
		return nil
	}
	pvs, err := ParsePvs(res.Stdout)
	if err != nil {
		return nil
	}
	return pvs
}
