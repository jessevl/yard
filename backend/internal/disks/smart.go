// @file smart.go
// @description SMART: parses `smartctl -j -a` output into one report (health, temperature, power-on time, the watched counts, NVMe wear, self-test history), and judges a report against its baseline in plain words.
// Used by: internal/disks (inventory, scheduled tests, health alerts), the Disks screen.
//
// smartctl's exit status is a bit mask: the low bits mean "could not read the device", the high bits mean "the drive
// reports a problem". Yard therefore reads the JSON whatever the exit code and decides from its content.
package disks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"yard/internal/hostexec"
)

// SelfTest is one entry of the drive's self-test log, newest first.
type SelfTest struct {
	Type          string `json:"type"`   // "Short offline", "Extended offline"
	Result        string `json:"result"` // "Completed without error"
	Passed        bool   `json:"passed"`
	LifetimeHours int64  `json:"lifetimeHours"` // power-on hours when it ran
}

// NVMe is the NVMe health log.
type NVMe struct {
	CriticalWarning int   `json:"criticalWarning"`
	PercentUsed     int   `json:"percentUsed"`
	AvailableSpare  int   `json:"availableSpare"`
	SpareThreshold  int   `json:"spareThreshold"`
	MediaErrors     int64 `json:"mediaErrors"`
	UnsafeShutdowns int64 `json:"unsafeShutdowns"`
}

// Report is what Yard keeps from one smartctl reading.
type Report struct {
	Model    string `json:"model"`
	Serial   string `json:"serial"`
	Protocol string `json:"protocol"` // ATA, NVMe, SCSI
	// DeviceType is the `-d` type that worked ("sat" for a USB bridge); empty for auto-detection.
	DeviceType string `json:"deviceType,omitempty"`
	// Supported is false when the drive or its USB bridge gives no SMART data.
	Supported bool `json:"supported"`
	// Passed is the drive's own overall verdict; only meaningful when Supported.
	Passed        bool  `json:"passed"`
	Temperature   *int  `json:"temperature"`
	PowerOnHours  int64 `json:"powerOnHours"`
	Reallocated   int64 `json:"reallocated"`
	Pending       int64 `json:"pending"`
	Uncorrectable int64 `json:"uncorrectable"`
	CRC           int64 `json:"crc"`
	// WearUsed is the share of the drive's rated writes used, 0–100, for SSDs and NVMe; -1 when unknown.
	WearUsed int   `json:"wearUsed"`
	NVMe     *NVMe `json:"nvme,omitempty"`
	// TestRunning is set while a self-test is in progress; TestRemaining is the percent left.
	TestRunning   bool       `json:"testRunning"`
	TestRemaining int        `json:"testRemaining"`
	Tests         []SelfTest `json:"tests"`
	// Problems are smartctl's own error messages, when it could not read the drive.
	Problems []string `json:"problems,omitempty"`
	// Asleep is set when the drive was in standby and the reading was skipped on purpose (`-n standby`), so the report
	// holds no new numbers; Service keeps the last real reading and marks it.
	Asleep bool `json:"asleep,omitempty"`
}

type rawSmart struct {
	Smartctl struct {
		Messages []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
		ExitStatus int `json:"exit_status"`
	} `json:"smartctl"`
	Device struct {
		Type     string `json:"type"`
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName   string `json:"model_name"`
	Serial      string `json:"serial_number"`
	Rotation    int    `json:"rotation_rate"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	ATAData struct {
		SelfTest struct {
			Status struct {
				Value     int `json:"value"`
				Remaining int `json:"remaining_percent"`
			} `json:"status"`
		} `json:"self_test"`
	} `json:"ata_smart_data"`
	ATAAttributes struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value int64 `json:"value"`
			} `json:"raw"`
			Value int `json:"value"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	PowerOn struct {
		Hours int64 `json:"hours"`
	} `json:"power_on_time"`
	Temperature *struct {
		Current int `json:"current"`
	} `json:"temperature"`
	TestLog struct {
		Standard struct {
			Table []struct {
				Type struct {
					String string `json:"string"`
				} `json:"type"`
				Status struct {
					String string `json:"string"`
					Passed bool   `json:"passed"`
				} `json:"status"`
				Lifetime int64 `json:"lifetime_hours"`
			} `json:"table"`
		} `json:"standard"`
	} `json:"ata_smart_self_test_log"`
	NVMeLog *struct {
		CriticalWarning int   `json:"critical_warning"`
		Temperature     int   `json:"temperature"`
		AvailableSpare  int   `json:"available_spare"`
		SpareThreshold  int   `json:"available_spare_threshold"`
		PercentageUsed  int   `json:"percentage_used"`
		PowerOnHours    int64 `json:"power_on_hours"`
		UnsafeShutdowns int64 `json:"unsafe_shutdowns"`
		MediaErrors     int64 `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
}

// ParseSmart parses `smartctl -j -a` output. A drive that gives no SMART data is a Report with Supported false and
// smartctl's messages in Problems, not an error; an error means the output was not smartctl's JSON.
func ParseSmart(data []byte) (Report, error) {
	var r rawSmart
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&r); err != nil {
		return Report{}, fmt.Errorf("parse smartctl output: %w", err)
	}
	rep := Report{Model: r.ModelName, Serial: r.Serial, Protocol: r.Device.Protocol, WearUsed: -1, Tests: []SelfTest{}}
	for _, m := range r.Smartctl.Messages {
		if isSleepMessage(m.String) {
			rep.Asleep = true
			continue
		}
		if m.Severity == "error" || m.Severity == "warning" {
			rep.Problems = append(rep.Problems, m.String)
		}
	}
	if r.SmartStatus == nil {
		return rep, nil
	}
	rep.Supported = true
	rep.Passed = r.SmartStatus.Passed
	rep.PowerOnHours = r.PowerOn.Hours
	if r.Temperature != nil {
		t := r.Temperature.Current
		rep.Temperature = &t
	}
	for _, a := range r.ATAAttributes.Table {
		switch a.ID {
		case 5:
			rep.Reallocated = a.Raw.Value
		case 197:
			rep.Pending = a.Raw.Value
		case 198:
			rep.Uncorrectable = a.Raw.Value
		case 199:
			rep.CRC = a.Raw.Value
		case 202, 231, 233:
			// Percent_Lifetime_Remain (Crucial, Micron), SSD_Life_Left and Media_Wearout_Indicator count down from 100.
			if r.Rotation == 0 && a.Value > 0 && a.Value <= 100 {
				rep.WearUsed = 100 - a.Value
			}
		}
	}
	if n := r.NVMeLog; n != nil {
		rep.NVMe = &NVMe{CriticalWarning: n.CriticalWarning, PercentUsed: n.PercentageUsed, AvailableSpare: n.AvailableSpare,
			SpareThreshold: n.SpareThreshold, MediaErrors: n.MediaErrors, UnsafeShutdowns: n.UnsafeShutdowns}
		rep.WearUsed = n.PercentageUsed
		rep.Uncorrectable = n.MediaErrors
		if rep.PowerOnHours == 0 {
			rep.PowerOnHours = n.PowerOnHours
		}
		if rep.Temperature == nil {
			t := n.Temperature
			rep.Temperature = &t
		}
	}
	// Status values 241–255 mean a self-test is running; the low nibble is the tenths of the test left.
	if v := r.ATAData.SelfTest.Status.Value; v >= 241 && v <= 255 {
		rep.TestRunning = true
		rep.TestRemaining = r.ATAData.SelfTest.Status.Remaining
	}
	for _, t := range r.TestLog.Standard.Table {
		rep.Tests = append(rep.Tests, SelfTest{Type: t.Type.String, Result: t.Status.String, Passed: t.Status.Passed, LifetimeHours: t.Lifetime})
	}
	return rep, nil
}

// needsDeviceType reports whether smartctl said it cannot tell what a USB bridge is, so the reading should be retried
// with `-d sat` (most USB-to-SATA bridges speak ATA pass-through).
func needsDeviceType(rep Report) bool {
	for _, p := range rep.Problems {
		if strings.Contains(p, "Unknown USB bridge") || strings.Contains(p, "specify device type") {
			return true
		}
	}
	return !rep.Supported && rep.Protocol == "SCSI"
}

// smartArgs are the arguments for a reading; deviceType is empty for auto-detection.
func smartArgs(path, deviceType string) []string {
	// -n standby leaves a sleeping disk asleep: smartctl exits with status 2 instead of spinning it up for a reading.
	args := []string{"-j", "-a", "-n", "standby"}
	if deviceType != "" {
		args = append(args, "-d", deviceType)
	}
	return append(args, path)
}

// ReadSmart reads a disk's SMART data. It retries once with `-d sat` for USB bridges smartctl does not know.
func ReadSmart(ctx context.Context, r hostexec.Runner, actor, path string) (Report, error) {
	run := func(deviceType string) (Report, error) {
		// A non-zero exit is normal (it is a bit mask); only a missing binary or unreadable output is an error.
		res, err := r.Run(ctx, hostexec.Cmd{Name: "smartctl", Args: smartArgs(path, deviceType), Actor: actor})
		if err != nil && len(res.Stdout) == 0 {
			return Report{}, fmt.Errorf("smartctl %s: %w", path, err)
		}
		rep, perr := ParseSmart(res.Stdout)
		if perr != nil {
			return Report{}, fmt.Errorf("smartctl %s: %w", path, perr)
		}
		rep.DeviceType = deviceType
		return rep, nil
	}
	rep, err := run("")
	if err != nil {
		return rep, err
	}
	if rep.Asleep {
		return rep, nil
	}
	if needsDeviceType(rep) {
		if sat, serr := run("sat"); serr == nil && (sat.Supported || sat.Asleep) {
			return sat, nil
		}
	}
	return rep, nil
}

// StartTest starts a self-test ("short" or "long") on the drive. It runs inside the drive and finishes later.
func StartTest(ctx context.Context, r hostexec.Runner, actor, path, deviceType, kind string) error {
	if kind != "short" && kind != "long" {
		return fmt.Errorf("self-test %q: want short or long", kind)
	}
	args := []string{"-t", kind}
	if deviceType != "" {
		args = append(args, "-d", deviceType)
	}
	if _, err := r.Run(ctx, hostexec.Cmd{Name: "smartctl", Args: append(args, path), Actor: actor}); err != nil {
		return fmt.Errorf("start %s test on %s: %w", kind, path, err)
	}
	return nil
}

// Watched is the set of values a disk is judged by, as of one reading.
type Watched struct {
	At            time.Time `json:"at"`
	Reallocated   int64     `json:"reallocated"`
	Pending       int64     `json:"pending"`
	Uncorrectable int64     `json:"uncorrectable"`
	CRC           int64     `json:"crc"`
	WearUsed      int       `json:"wearUsed"`
}

// WatchedOf takes the watched values of a report.
func WatchedOf(rep Report, at time.Time) Watched {
	return Watched{At: at, Reallocated: rep.Reallocated, Pending: rep.Pending, Uncorrectable: rep.Uncorrectable, CRC: rep.CRC, WearUsed: rep.WearUsed}
}

// maxHistory bounds the trend kept per disk: one reading a day for about three months.
const maxHistory = 90

// Baseline is what a disk is compared with: its first reading (or the last one a person accepted) and a daily trend.
// It is stored in the disks collection's smartBaseline field.
type Baseline struct {
	Base    Watched   `json:"base"`
	History []Watched `json:"history"`
}

// Record adds a reading to the trend (at most one per UTC day, the latest of the day) and returns the baseline. A
// baseline without a base takes the reading as its base.
func (b Baseline) Record(w Watched) Baseline {
	if b.Base.At.IsZero() {
		b.Base = w
	}
	day := w.At.UTC().Format("2006-01-02")
	if n := len(b.History); n > 0 && b.History[n-1].At.UTC().Format("2006-01-02") == day {
		b.History[n-1] = w
	} else {
		b.History = append(b.History, w)
	}
	if len(b.History) > maxHistory {
		b.History = append([]Watched(nil), b.History[len(b.History)-maxHistory:]...)
	}
	return b
}

// Health levels. They match the alert levels so the Disks screen and the attention strip agree.
const (
	HealthOK     = "ok"
	HealthWatch  = "watch"
	HealthFailed = "failed"
)

// Finding is one thing wrong with a disk, in words for the person who owns it.
type Finding struct {
	// Kind names what was found ("reallocated", "pending", "crc", "wear", "failed"…); with the disk it keys the alert.
	Kind   string `json:"kind"`
	Level  string `json:"level"`
	Title  string `json:"title"`
	Advice string `json:"advice"`
}

// Assess judges a report against the baseline. A count that rose above the baseline is a Watch; a failing
// verdict from the drive itself, or an NVMe critical warning, is Failed. Pending and uncorrectable sectors are never
// fine, rising or not.
func Assess(rep Report, base Watched) []Finding {
	if !rep.Supported {
		return nil
	}
	var out []Finding
	add := func(kind, level, title, advice string) {
		out = append(out, Finding{Kind: kind, Level: level, Title: title, Advice: advice})
	}
	if !rep.Passed {
		add("failed", HealthFailed, "The drive says it is failing",
			"Back up what is on it now and replace it. SMART's own overall verdict has turned to failing.")
	}
	if rep.NVMe != nil && rep.NVMe.CriticalWarning != 0 {
		add("critical", HealthFailed, "The drive reports a critical warning",
			"The drive's controller raised a warning (low spare capacity, high temperature or a read-only state). Back up what is on it and plan a replacement.")
	}
	if rep.Reallocated > base.Reallocated {
		add("reallocated", HealthWatch, fmt.Sprintf("%d sectors were remapped", rep.Reallocated),
			fmt.Sprintf("Back it up now; replace it if the number grows. The count was %d when Yard first looked, and a few is not a failure, but a rising number usually is.", base.Reallocated))
	}
	if rep.Pending > 0 {
		add("pending", HealthWatch, fmt.Sprintf("%d sectors are waiting to be remapped", rep.Pending),
			"The drive found sectors it cannot read reliably. Check your backups; a long self-test will tell whether they are real.")
	}
	if rep.Uncorrectable > base.Uncorrectable || (rep.Uncorrectable > 0 && rep.NVMe == nil) {
		title := fmt.Sprintf("%d uncorrectable errors", rep.Uncorrectable)
		add("uncorrectable", HealthWatch, title, "Some data could not be read back. Check your backups and plan a replacement.")
	}
	if rep.CRC > base.CRC {
		add("crc", HealthWatch, fmt.Sprintf("%d interface errors", rep.CRC),
			"Data got garbled between the drive and the computer. This is usually a loose or poor SATA or USB cable, not the drive. Reseat or replace the cable.")
	}
	switch {
	case rep.WearUsed >= 100:
		add("wear", HealthFailed, "The drive has used all its rated writes", "It can fail at any time. Replace it.")
	case rep.WearUsed >= 90:
		add("wear", HealthWatch, fmt.Sprintf("%d%% of the drive's rated writes are used", rep.WearUsed), "Plan a replacement before it runs out.")
	}
	if rep.NVMe != nil && rep.NVMe.AvailableSpare < rep.NVMe.SpareThreshold {
		add("spare", HealthWatch, "The drive is running out of spare cells", "Plan a replacement.")
	}
	if t := rep.Temperature; t != nil && *t >= 60 {
		add("temperature", HealthWatch, fmt.Sprintf("The drive is at %d °C", *t), "Check airflow and fans around the drive.")
	}
	return out
}

// WorstLevel is the most serious level among findings, or HealthOK.
func WorstLevel(fs []Finding) string {
	level := HealthOK
	for _, f := range fs {
		if f.Level == HealthFailed {
			return HealthFailed
		}
		if f.Level == HealthWatch {
			level = HealthWatch
		}
	}
	return level
}

// isSleepMessage reports whether a smartctl message says the drive was skipped because it is asleep: "Device is in
// STANDBY mode, exit(2)", "…STANDBY (OS) mode…" or "…SLEEP mode…". Drives that are only IDLE are spinning and read normally.
func isSleepMessage(s string) bool {
	return strings.HasPrefix(s, "Device is in ") && (strings.Contains(s, "STANDBY") || strings.Contains(s, "SLEEP")) && strings.Contains(s, "exit(2)")
}
