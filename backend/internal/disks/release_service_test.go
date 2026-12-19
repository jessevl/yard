// @file release_service_test.go
// @description Tests erasing a disk that holds a storage set from another system against the real confirm store and the fake runner: the exact argv of the release and the wipe, the confirmation token on each destructive command, a failing vgchange and a failing mdadm --stop (the wipe never runs), every refusal (nothing runs), and the audit records.
package disks_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"yard/internal/hostexec"
)

const synologySerial = "S5Y1NX0W000000A"

// storageHost is a stateful host for the Synology disk: lsblk shows the golden tree until the arrays are stopped, then the bare
// partitions, then what parted, mkfs and mount make of it. Commands listed in fail exit non-zero.
type storageHost struct {
	mu    sync.Mutex
	stage string // assembled, released, partitioned, formatted, mounted
	tree  string // lsblk answer while assembled
	fail  map[string]string
	left  int    // arrays still running
	pvs   string // what `pvs` prints; empty means the host has no lvm2 (the command fails)
}

const sysJSON = `{"name":"sda","path":"/dev/sda","type":"disk","size":549755813888,"serial":"SYSEXAMPLE0001","rota":false,"mountpoints":[null],"children":[{"name":"sda2","path":"/dev/sda2","type":"part","size":1,"fstype":"ext4","mountpoints":["/"]}]}`

func sdbJSON(kids string) string {
	return `{"blockdevices":[` + sysJSON + `,{"name":"sdb","path":"/dev/sdb","type":"disk","size":8001563222016,"model":"Samsung SSD 870","serial":"` + synologySerial + `","tran":"sata","rota":false,"mountpoints":[null],"children":[` + kids + `]}]}`
}

func part(n, fs, mp string) string {
	if fs == "" {
		return `{"name":"sdb` + n + `","path":"/dev/sdb` + n + `","type":"part","size":1000000000,"mountpoints":[null]}`
	}
	m := "null"
	if mp != "" {
		m = `"` + mp + `"`
	}
	return `{"name":"sdb` + n + `","path":"/dev/sdb` + n + `","type":"part","size":1000000000,"fstype":"` + fs + `","uuid":"` + map[string]string{"linux_raid_member": "aaaa", "ext4": "5b0e7a41-62c3-4d3e-9a57-8c1f2d3e4f50"}[fs] + `","mountpoints":[` + m + `]}`
}

func (h *storageHost) answer(c hostexec.Cmd) (hostexec.Answer, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if msg, bad := h.fail[c.Line()]; bad {
		return hostexec.Answer{ExitCode: 5, Stderr: msg}, true
	}
	switch c.Name {
	case "pvs":
		if h.pvs == "" {
			return hostexec.Answer{ExitCode: 127, Stderr: "pvs: not found"}, true
		}
		return hostexec.Answer{Stdout: h.pvs}, true
	case "lsblk":
		switch h.stage {
		case "assembled":
			return hostexec.Answer{Stdout: h.tree}, true
		case "released":
			return hostexec.Answer{Stdout: sdbJSON(part("1", "linux_raid_member", "") + "," + part("2", "linux_raid_member", "") + "," + part("3", "linux_raid_member", ""))}, true
		case "partitioned":
			return hostexec.Answer{Stdout: sdbJSON(part("1", "", ""))}, true
		case "formatted":
			return hostexec.Answer{Stdout: sdbJSON(part("1", "ext4", ""))}, true
		}
		return hostexec.Answer{Stdout: sdbJSON(part("1", "ext4", "/mnt/data3"))}, true
	case "mdadm":
		h.left--
		if h.left == 0 {
			h.stage = "released"
		}
	case "parted":
		h.stage = "partitioned"
	case "mkfs.ext4":
		h.stage = "formatted"
	case "mount":
		h.stage = "mounted"
	case "blkid":
		return hostexec.Answer{Stdout: "5b0e7a41-62c3-4d3e-9a57-8c1f2d3e4f50\n"}, true
	}
	return hostexec.Answer{}, true
}

func newStorageRig(t *testing.T, golden string) (*rig, *storageHost) {
	t.Helper()
	r := newRig(t)
	b, err := os.ReadFile("testdata/" + golden)
	if err != nil {
		t.Fatal(err)
	}
	h := &storageHost{stage: "assembled", tree: string(b), fail: map[string]string{}, left: 3}
	r.box.Exec.Handle(h.answer)
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.baseline = len(r.box.Exec.Calls())
	return r, h
}

// release lines are the commands after the inventory reads, with their confirmation tokens.
func commandsWithoutLsblk(r *rig) []hostexec.Cmd {
	var out []hostexec.Cmd
	for _, c := range r.box.Exec.Calls()[r.baseline:] {
		if c.Name != "lsblk" && c.Name != "pvs" {
			out = append(out, c)
		}
	}
	return out
}

func lines(cs []hostexec.Cmd) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Line())
	}
	return out
}

func TestErasingTheSynologyDiskReleasesThenWipes(t *testing.T) {
	r, _ := newStorageRig(t, "lsblk-synology.json")
	v, ok := r.svc.ViewOf(synologySerial)
	if !ok || v.Release == nil || v.Release.Blocker != "" || !slices.Equal(v.Release.Groups, []string{"vg1"}) || !slices.Equal(v.Release.Arrays, []string{"md125", "md127", "md126"}) {
		t.Fatalf("the view must offer the release: %+v", v.Release)
	}
	tok := r.eraseToken(synologySerial, "erase")
	rec := r.do(http.MethodPost, "/api/yard/disks/"+synologySerial+"/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`)
	if got := r.wait(rec); got.Status != "succeeded" {
		t.Fatalf("job: %+v", got)
	}
	cmds := commandsWithoutLsblk(r)
	want := []string{
		"apt-get install -y --no-install-recommends parted",
		"vgchange -an vg1",
		"mdadm --stop /dev/md125",
		"mdadm --stop /dev/md127",
		"mdadm --stop /dev/md126",
		"wipefs --all /dev/sdb1",
		"wipefs --all /dev/sdb2",
		"wipefs --all /dev/sdb3",
		"wipefs --all /dev/sdb",
		"parted --script /dev/sdb mklabel gpt mkpart data3 ext4 1MiB 100%",
		"mkfs.ext4 -F -L data3 /dev/sdb1",
		"blkid -s UUID -o value /dev/sdb1",
		"mount /mnt/data3",
	}
	if got := lines(cmds); !slices.Equal(got[:len(want)], want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range cmds {
		destructive := slices.Contains([]string{"vgchange", "mdadm", "wipefs", "parted", "mkfs.ext4"}, c.Name)
		if destructive && c.Confirm != tok {
			t.Errorf("%s ran without the erase token", c.Line())
		}
	}
	// Every release and wipe step is audited by the runner, with the actor.
	r.auditMu.Lock()
	defer r.auditMu.Unlock()
	var audited []string
	for _, a := range r.audits {
		if strings.HasPrefix(a.Line, "vgchange") || strings.HasPrefix(a.Line, "mdadm") || strings.HasPrefix(a.Line, "wipefs") {
			audited = append(audited, a.Line)
			if a.Actor == "" || a.ExitCode != 0 {
				t.Errorf("audit record %+v", a)
			}
		}
	}
	if len(audited) != 8 || audited[0] != "vgchange -an vg1" || audited[1] != "mdadm --stop /dev/md125" {
		t.Errorf("audited %v", audited)
	}
}

func TestReleaseStepsNeedTheEraseTokenForThatDisk(t *testing.T) {
	r, _ := newStorageRig(t, "lsblk-synology.json")
	ctx := context.Background()
	stop := hostexec.Cmd{Name: "mdadm", Args: []string{"--stop", "/dev/md126"}}
	vg := hostexec.Cmd{Name: "vgchange", Args: []string{"-an", "vg1"}}
	for _, c := range []hostexec.Cmd{stop, vg} {
		if _, err := r.box.Exec.Run(ctx, c); !errors.Is(err, hostexec.ErrNeedsConfirmation) {
			t.Errorf("%s without a token: %v", c.Line(), err)
		}
	}
	// A real erase token for the disk is still not enough until the plan was registered: it names nothing yet.
	tok := r.eraseToken(synologySerial, "erase")
	for _, c := range []hostexec.Cmd{stop, vg} {
		c.Confirm = tok
		if _, err := r.box.Exec.Run(ctx, c); !errors.Is(err, hostexec.ErrNeedsConfirmation) {
			t.Errorf("%s with an unregistered token: %v", c.Line(), err)
		}
	}
	if len(commandsWithoutLsblk(r)) != 0 {
		t.Errorf("refused commands ran: %v", lines(commandsWithoutLsblk(r)))
	}
}

func TestAFailingReleaseStepStopsBeforeTheWipe(t *testing.T) {
	cases := []struct {
		name, failLine, say string
		ran                 []string
	}{
		{"vgchange", "vgchange -an vg1", "LVM group vg1", []string{"vgchange -an vg1"}},
		{"mdadm", "mdadm --stop /dev/md127", "RAID array /dev/md127", []string{"vgchange -an vg1", "mdadm --stop /dev/md125", "mdadm --stop /dev/md127"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, h := newStorageRig(t, "lsblk-synology.json")
			h.fail[c.failLine] = "Logical volume vg1/volume_1 in use"
			tok := r.eraseToken(synologySerial, "erase")
			rec := r.do(http.MethodPost, "/api/yard/disks/"+synologySerial+"/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`)
			got := r.wait(rec)
			if got.Status != "failed" || !strings.Contains(got.Error, c.say) || !strings.Contains(got.Error, "not erased") {
				t.Fatalf("job %+v", got)
			}
			ran := lines(commandsWithoutLsblk(r))
			ran = slices.DeleteFunc(ran, func(l string) bool { return strings.HasPrefix(l, "apt-get") })
			if !slices.Equal(ran, c.ran) {
				t.Errorf("ran %v, want %v", ran, c.ran)
			}
			for _, l := range ran {
				if strings.HasPrefix(l, "wipefs") || strings.HasPrefix(l, "parted") || strings.HasPrefix(l, "mkfs") {
					t.Errorf("%s ran after a failed release", l)
				}
			}
		})
	}
}

func TestRefusalsChangeNothing(t *testing.T) {
	cases := []struct {
		name, golden, serial string
		say                  []string
	}{
		{"system disk", "lsblk-synology.json", "SYSEXAMPLE0001", []string{"system disk"}},
		{"array on two disks", "lsblk-release-array-two-disks.json", "RAIDA0000000001", []string{"RAID array md0", "disk sdc", "Detach sdc"}},
		{"group on two disks", "lsblk-release-vg-two-disks.json", "VGA00000000001", []string{`LVM group "pool"`, "disk sdc"}},
		{"mounted logical volume", "lsblk-release-lv-mounted.json", "LVMMNT000000001", []string{"in use"}},
		{"swap on an array", "lsblk-release-swap-md.json", "SWAPMD000000001", []string{"swap"}},
		{"open encrypted mapping", "lsblk-release-crypt.json", "CRYPT0000000001", []string{"encrypted"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := newStorageRig(t, c.golden)
			rec := r.do(http.MethodPost, "/api/yard/disks/"+c.serial+"/erase-confirmation", `{"typed":"erase"}`)
			if rec.Code != http.StatusConflict {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			var out struct{ Message string }
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			for _, w := range c.say {
				if !strings.Contains(out.Message, w) {
					t.Errorf("the message lacks %q: %s", w, rec.Body)
				}
			}
			if cmds := commandsWithoutLsblk(r); len(cmds) != 0 {
				t.Errorf("commands ran: %v", lines(cmds))
			}
		})
	}
}

func TestARefusalAfterTheConfirmationStillChangesNothing(t *testing.T) {
	// The person confirmed on a clean disk; before the job another disk joined the set. Setup re-reads the plan and refuses.
	r, h := newStorageRig(t, "lsblk-synology.json")
	tok := r.eraseToken(synologySerial, "erase")
	two, err := os.ReadFile("testdata/lsblk-release-array-two-disks.json")
	if err != nil {
		t.Fatal(err)
	}
	// The same serial on the two-disk layout is not what the file holds; use the Synology tree plus a second member instead.
	h.mu.Lock()
	h.tree = strings.Replace(string(two), "RAIDA0000000001", synologySerial, 1)
	h.mu.Unlock()
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec := r.do(http.MethodPost, "/api/yard/disks/"+synologySerial+"/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "disk sdc") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if cmds := commandsWithoutLsblk(r); len(cmds) != 0 {
		t.Errorf("commands ran: %v", lines(cmds))
	}
}

func TestACleanDiskRunsNoReleaseStep(t *testing.T) {
	r, _ := newStorageRig(t, "lsblk-release-clean.json")
	if v, _ := r.svc.ViewOf("BLANK0000000001"); v.Release != nil {
		t.Errorf("a clean disk has nothing to release: %+v", v.Release)
	}
	tok := r.eraseToken("BLANK0000000001", "")
	// The golden disk never grows a partition, so the job ends at that step; only the steps before it matter here.
	r.wait(r.do(http.MethodPost, "/api/yard/disks/BLANK0000000001/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`))
	got := lines(commandsWithoutLsblk(r))
	if want := []string{"apt-get install -y --no-install-recommends parted", "wipefs --all /dev/sdb", "parted --script /dev/sdb mklabel gpt mkpart data3 ext4 1MiB 100%"}; !slices.Equal(got, want) {
		t.Errorf("commands %v, want %v", got, want)
	}
}

func TestAMountedLogicalVolumeShowsAsABlockerInTheView(t *testing.T) {
	r, _ := newStorageRig(t, "lsblk-release-lv-mounted.json")
	v, ok := r.svc.ViewOf("LVMMNT000000001")
	if !ok || v.Release == nil || !strings.Contains(v.Release.Blocker, "/srv/media") || !slices.Equal(v.Release.Groups, []string{"data-vg"}) {
		t.Fatalf("view release %+v", v.Release)
	}
}

func (h *storageHost) setPvs(t *testing.T, r *rig, body string) {
	t.Helper()
	h.mu.Lock()
	h.pvs = body
	h.mu.Unlock()
	if err := r.svc.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A disk that is a physical volume of a group with another member elsewhere is refused, from what `pvs` says, though lsblk shows
// no logical volume at all; a host without lvm2 (pvs fails) goes by lsblk alone.
func TestPvsRefusesAMemberOfAGroupThatSpansDisks(t *testing.T) {
	r, h := newStorageRig(t, "lsblk-release-pv-two-disks.json")
	const sdb = "BLANK0000000001"
	if v, _ := r.svc.ViewOf(sdb); v.Release != nil {
		t.Fatalf("without pvs the disk looks plain: %+v", v.Release)
	}
	h.setPvs(t, r, `{"report":[{"pv":[{"pv_name":"/dev/sdb1","vg_name":"pool"},{"pv_name":"/dev/sdc1","vg_name":"pool"}]}]}`)
	v, _ := r.svc.ViewOf(sdb)
	if v.Release == nil || !strings.Contains(v.Release.Blocker, "disk sdc") {
		t.Fatalf("the view must carry the blocker: %+v", v.Release)
	}
	rec := r.do(http.MethodPost, "/api/yard/disks/"+sdb+"/erase-confirmation", `{"typed":"erase"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `LVM group \"pool\"`) || !strings.Contains(rec.Body.String(), "disk sdc") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if cmds := commandsWithoutLsblk(r); len(cmds) != 0 {
		t.Errorf("commands ran: %v", lines(cmds))
	}
	// pvs gone again (lvm2 removed): the erase is offered.
	h.setPvs(t, r, "")
	if v, _ := r.svc.ViewOf(sdb); v.Release != nil {
		t.Errorf("without lvm2 the disk looks plain: %+v", v.Release)
	}
	r.eraseToken(sdb, "erase")
}

func TestPvsReleasesAGroupWithoutAVolumeThatOnlyRestsOnTheDisk(t *testing.T) {
	r, h := newStorageRig(t, "lsblk-release-pv-two-disks.json")
	const sdb = "BLANK0000000001"
	h.setPvs(t, r, `{"report":[{"pv":[{"pv_name":"/dev/sdb1","vg_name":"solo"},{"pv_name":"/dev/sdc1","vg_name":"other"}]}]}`)
	if v, _ := r.svc.ViewOf(sdb); v.Release == nil || v.Release.Blocker != "" || !slices.Equal(v.Release.Groups, []string{"solo"}) || v.Release.GroupBytes != 0 {
		t.Fatalf("the view must offer the release: %+v", v.Release)
	}
	tok := r.eraseToken(sdb, "erase")
	r.wait(r.do(http.MethodPost, "/api/yard/disks/"+sdb+"/setup", `{"mode":"format","name":"data3","confirm":"`+tok+`"}`))
	got := lines(commandsWithoutLsblk(r))
	want := []string{"apt-get install -y --no-install-recommends parted", "vgchange -an solo", "wipefs --all /dev/sdb1", "wipefs --all /dev/sdb"}
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("commands %v, want it to start with %v", got, want)
	}
}
