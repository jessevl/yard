// @file sysfs.go
// @description Reads hardware sensors from /sys/class/hwmon and picks the CPU package temperature the Overview shows.
//
// hwmon is a directory of one-value files rather than one file to parse, so the reader takes an fs.FS: the real
// source passes the host's /sys/class/hwmon and the tests pass captured fixture trees.
package metrics

import (
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// Sensor is one hwmon reading: a temperature in °C or a fan in RPM.
type Sensor struct {
	Chip  string  `json:"chip"`  // the driver's name: coretemp, k10temp, nvme, cpu_thermal…
	Label string  `json:"label"` // "Package id 0", "Tctl", "Composite"; temp1 when the driver gives no label
	Value float64 `json:"value"`
}

// ReadHwmon reads every temperature and fan under hwmon (the contents of /sys/class/hwmon). Unreadable entries are
// skipped: drivers come and go, and one odd sensor must not cost the rest.
func ReadHwmon(hwmon fs.FS) (temps, fans []Sensor) {
	chips, err := fs.ReadDir(hwmon, ".")
	if err != nil {
		return nil, nil
	}
	for _, c := range chips {
		dir := c.Name()
		chip := readTrim(hwmon, path.Join(dir, "name"))
		files, err := fs.ReadDir(hwmon, dir)
		if err != nil {
			continue
		}
		var names []string
		for _, f := range files {
			names = append(names, f.Name())
		}
		sort.Strings(names)
		for _, n := range names {
			kind, ok := strings.CutSuffix(n, "_input")
			if !ok {
				continue
			}
			raw, err := strconv.ParseFloat(readTrim(hwmon, path.Join(dir, n)), 64)
			if err != nil {
				continue
			}
			label := readTrim(hwmon, path.Join(dir, kind+"_label"))
			if label == "" {
				label = kind
			}
			switch {
			case strings.HasPrefix(kind, "temp"):
				temps = append(temps, Sensor{Chip: chip, Label: label, Value: raw / 1000}) // millidegrees
			case strings.HasPrefix(kind, "fan"):
				fans = append(fans, Sensor{Chip: chip, Label: label, Value: raw})
			}
		}
	}
	return temps, fans
}

// CPUTemp picks the CPU package temperature: Intel's package sensor, AMD's die (or control) temperature, an ARM
// SoC's thermal zone, and the hottest Intel core when no package sensor exists. ok is false when the hardware
// reports none (virtual machines, WSL).
func CPUTemp(temps []Sensor) (float64, bool) {
	find := func(chip string, labels ...string) (float64, bool) {
		for _, l := range labels {
			for _, t := range temps {
				if t.Chip == chip && strings.EqualFold(t.Label, l) {
					return t.Value, true
				}
			}
		}
		return 0, false
	}
	if v, ok := find("coretemp", "Package id 0"); ok {
		return v, true
	}
	for _, chip := range []string{"k10temp", "zenpower"} {
		if v, ok := find(chip, "Tdie", "Tctl", "temp1"); ok {
			return v, true
		}
	}
	for _, chip := range []string{"cpu_thermal", "soc_thermal", "cpu0_thermal"} {
		if v, ok := find(chip, "temp1"); ok {
			return v, true
		}
	}
	hottest, found := 0.0, false
	for _, t := range temps {
		if t.Chip == "coretemp" && (!found || t.Value > hottest) {
			hottest, found = t.Value, true
		}
	}
	return hottest, found
}

func readTrim(fsys fs.FS, name string) string {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
