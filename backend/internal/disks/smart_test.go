// @file smart_test.go
// @description Golden-file tests for the smartctl parser (SATA HDD and SSD, NVMe, USB bridge) and for the health judgement against a baseline.
package disks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseSmartHDD(t *testing.T) {
	r, err := ParseSmart([]byte(fixture(t, "smartctl-sata-hdd.json")))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Supported || !r.Passed || r.Model != "ST4000VN006-3CW104" || r.Serial != "ZW6EXAMPLE" || r.Protocol != "ATA" {
		t.Errorf("identity: %+v", r)
	}
	if r.Reallocated != 8 || r.Pending != 0 || r.Uncorrectable != 0 || r.CRC != 3 || r.PowerOnHours != 47310 || r.WearUsed != -1 {
		t.Errorf("counts: %+v", r)
	}
	if r.Temperature == nil || *r.Temperature != 37 {
		t.Errorf("temperature: %v", r.Temperature)
	}
	if len(r.Tests) != 3 || r.Tests[0].Type != "Short offline" || !r.Tests[0].Passed || r.Tests[2].Passed || r.Tests[2].Result != "Completed: read failure" {
		t.Errorf("tests: %+v", r.Tests)
	}
	if r.TestRunning {
		t.Error("no test is running")
	}
}

func TestParseSmartSSDAndNVMe(t *testing.T) {
	ssd, err := ParseSmart([]byte(fixture(t, "smartctl-sata-ssd.json")))
	if err != nil {
		t.Fatal(err)
	}
	if ssd.WearUsed != 3 || ssd.PowerOnHours != 9120 || *ssd.Temperature != 34 {
		t.Errorf("ssd: %+v", ssd)
	}
	nv, err := ParseSmart([]byte(fixture(t, "smartctl-nvme.json")))
	if err != nil {
		t.Fatal(err)
	}
	if nv.Protocol != "NVMe" || nv.WearUsed != 4 || nv.NVMe == nil || nv.NVMe.AvailableSpare != 100 || nv.PowerOnHours != 12044 || *nv.Temperature != 41 || nv.Serial != "S64DNL0EXAMPLE" {
		t.Errorf("nvme: %+v %+v", nv, nv.NVMe)
	}
}

func TestParseSmartUSB(t *testing.T) {
	unk, err := ParseSmart([]byte(fixture(t, "smartctl-usb-unknown-bridge.json")))
	if err != nil {
		t.Fatal(err)
	}
	if unk.Supported || !needsDeviceType(unk) || len(unk.Problems) == 0 {
		t.Errorf("unknown bridge: %+v", unk)
	}
	sat, err := ParseSmart([]byte(fixture(t, "smartctl-usb-sat.json")))
	if err != nil {
		t.Fatal(err)
	}
	if !sat.Supported || !sat.TestRunning || sat.TestRemaining != 90 || sat.Serial != "WX12EXAMPLE" {
		t.Errorf("sat: %+v", sat)
	}
	if _, err := ParseSmart([]byte("not json")); err == nil {
		t.Error("garbage parsed")
	}
}

func TestReadSmartRetriesWithSAT(t *testing.T) {
	f := hostexec.NewFake(hostexec.Options{})
	// smartctl exits non-zero for the unknown bridge; the output still counts.
	f.On(hostexec.Answer{Stdout: fixture(t, "smartctl-usb-unknown-bridge.json"), ExitCode: 1}, "smartctl", "-j", "-a", "-n", "standby", "/dev/sdd")
	f.On(hostexec.Answer{Stdout: fixture(t, "smartctl-usb-sat.json")}, "smartctl", "-j", "-a", "-n", "standby", "-d", "sat", "/dev/sdd")
	rep, err := ReadSmart(context.Background(), f, "system", "/dev/sdd")
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Supported || rep.DeviceType != "sat" {
		t.Errorf("report: %+v", rep)
	}
	if len(f.Calls()) != 2 {
		t.Errorf("calls: %v", f.Calls())
	}
}

func TestStartTestArgv(t *testing.T) {
	f := hostexec.NewFake(hostexec.Options{})
	f.On(hostexec.Answer{}, "smartctl", "-t", "long", "-d", "sat", "/dev/sdd")
	if err := StartTest(context.Background(), f, "user:a", "/dev/sdd", "sat", "long"); err != nil {
		t.Fatal(err)
	}
	if err := StartTest(context.Background(), f, "user:a", "/dev/sdd", "", "conveyance"); err == nil {
		t.Error("unknown test kind accepted")
	}
}

func TestAssess(t *testing.T) {
	rep, _ := ParseSmart([]byte(fixture(t, "smartctl-sata-hdd.json")))
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	// First sight: the baseline is today's values, so a disk with old remaps is not alarming until they rise.
	if got := Assess(rep, WatchedOf(rep, now)); len(got) != 0 {
		t.Errorf("at baseline: %+v", got)
	}
	// The example box's data2: the count was 0 and is now 8, and 3 CRC errors came with it.
	fs := Assess(rep, Watched{})
	if WorstLevel(fs) != HealthWatch || len(fs) != 2 {
		t.Fatalf("rising: %+v", fs)
	}
	if fs[0].Title != "8 sectors were remapped" || !strings.Contains(fs[0].Advice, "replace it if the number grows") {
		t.Errorf("finding: %+v", fs[0])
	}
	if !strings.Contains(fs[1].Advice, "cable") {
		t.Errorf("crc advice: %+v", fs[1])
	}

	bad := rep
	bad.Passed = false
	if WorstLevel(Assess(bad, WatchedOf(rep, now))) != HealthFailed {
		t.Error("failing verdict is not failed")
	}
	pend := rep
	pend.Pending = 2
	if WorstLevel(Assess(pend, WatchedOf(pend, now))) != HealthWatch {
		t.Error("pending sectors at baseline should still watch")
	}
	worn := Report{Supported: true, Passed: true, WearUsed: 92, NVMe: &NVMe{AvailableSpare: 100, SpareThreshold: 10}}
	if WorstLevel(Assess(worn, Watched{})) != HealthWatch {
		t.Error("92% wear should watch")
	}
	if Assess(Report{}, Watched{}) != nil {
		t.Error("unsupported disk should have no findings")
	}
}

func TestBaselineRecord(t *testing.T) {
	d1 := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	b := Baseline{}.Record(Watched{At: d1, Reallocated: 0})
	b = b.Record(Watched{At: d1.Add(2 * time.Hour), Reallocated: 1})
	if len(b.History) != 1 || b.History[0].Reallocated != 1 || b.Base.Reallocated != 0 {
		t.Errorf("same day: %+v", b)
	}
	b = b.Record(Watched{At: d1.Add(24 * time.Hour), Reallocated: 8})
	if len(b.History) != 2 || b.Base.Reallocated != 0 {
		t.Errorf("next day: %+v", b)
	}
	for i := 0; i < 120; i++ {
		b = b.Record(Watched{At: d1.Add(time.Duration(48+i*24) * time.Hour)})
	}
	if len(b.History) != maxHistory {
		t.Errorf("history not bounded: %d", len(b.History))
	}
}

func TestParseSmartStandby(t *testing.T) {
	r, err := ParseSmart([]byte(fixture(t, "smartctl-standby.json")))
	if err != nil {
		t.Fatal(err)
	}
	// A sleeping disk is neither an error nor an unsupported disk's problem: it is asleep, with no new numbers.
	if !r.Asleep || r.Supported || len(r.Problems) != 0 {
		t.Errorf("standby report: %+v", r)
	}
	// The same message with the OS-level wording and a sleeping (not standby) drive.
	for _, msg := range []string{"Device is in STANDBY (OS) mode, exit(2)", "Device is in SLEEP mode, exit(2)"} {
		doc := `{"smartctl":{"messages":[{"string":"` + msg + `","severity":"information"}],"exit_status":2}}`
		if r, _ := ParseSmart([]byte(doc)); !r.Asleep {
			t.Errorf("%q not read as asleep", msg)
		}
	}
	if r, _ := ParseSmart([]byte(`{"smartctl":{"messages":[{"string":"Device is in IDLE mode","severity":"information"}]}}`)); r.Asleep {
		t.Error("an idle disk is not asleep")
	}
}

func TestReadSmartAsleepDoesNotRetry(t *testing.T) {
	f := hostexec.NewFake(hostexec.Options{})
	f.On(hostexec.Answer{Stdout: fixture(t, "smartctl-standby.json"), ExitCode: 2}, "smartctl", "-j", "-a", "-n", "standby", "/dev/sdb")
	rep, err := ReadSmart(context.Background(), f, "system", "/dev/sdb")
	if err != nil || !rep.Asleep {
		t.Fatalf("report %+v, err %v", rep, err)
	}
	if len(f.Calls()) != 1 {
		t.Errorf("a sleeping ATA disk was read again: %v", f.Calls())
	}
}
