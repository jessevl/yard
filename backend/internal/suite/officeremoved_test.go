// @file officeremoved_test.go
// @description Tests of taking Drift's former document server away (officeremoved.go): a Drift whose file has the
// service, volumes and variables Yard's old switch wrote loses all of them, the container goes with the recreate, the
// route and the three volumes compose made for Drift go, other volumes stay, and every volume removal is audited; the
// person's own service named office, a Drift without the service and a Drift not installed are left alone.
// Used by: go test.
package suite

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/docker"
)

// legacyOfficeService is the service the removed switch wrote at the end of Drift's file.
const legacyOfficeService = `  office:
    image: ghcr.io/euro-office/documentserver:v9.3.1
    # Workaround for ghcr.io/euro-office/documentserver:v9.3.1 (Drift docs/api/office.md): its /entrypoint.sh writes the WOPI
    # private key into local.json with a literal backslash-n, so the document server cannot sign its requests. The script
    # patches that one line in a copy of the entrypoint and runs the copy; it does nothing when the line is not there.
    entrypoint:
      - /bin/sh
      - -c
      - |
        f=/entrypoint.sh
        if grep -q 'WOPI_PRIVATE_KEY_DATA=$$(awk' "$$f" 2>/dev/null; then
          sed 's|^\( *\)WOPI_PRIVATE_KEY_DATA=\$$(awk.*|\1WOPI_PRIVATE_KEY_DATA=$$(cat "$$WOPI_PRIVATE_KEY")|' "$$f" > /tmp/entrypoint.sh
          exec sh /tmp/entrypoint.sh
        fi
        exec "$$f"
    environment:
      JWT_ENABLED: "true"
      JWT_SECRET: ${DRIFT_OFFICE_SECRET}
      WOPI_ENABLED: "true"
      ALLOW_PRIVATE_IP_ADDRESS: "true"
      NODE_CONFIG: '{"services":{"CoAuthoring":{"autoAssembly":{"enable":true,"interval":"5m","step":"1m"}}}}'
    volumes:
      # The data volume holds the WOPI proof keys: without it they change on every recreation. It is kept when the switch goes off.
      - office-data:/var/www/euro-office/Data
      - office-lib:/var/lib/euro-office/documentserver
      - office-log:/var/log/euro-office/documentserver
    healthcheck:
      test: ["CMD", "curl", "-fs", "http://localhost/healthcheck"]
      interval: 15s
      retries: 20
    labels:
      yard.name: Euro-Office
    deploy:
      resources:
        reservations:
          memory: 4g
`

const legacyOfficeVolumes = `volumes:
  office-data:
  office-lib:
  office-log:
`

type fakeOfficeCleanup struct {
	mu           sync.Mutex
	volumes      []docker.Volume
	removed      []string
	routeRemoved int
}

func (f *fakeOfficeCleanup) RemoveOfficeRoute(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routeRemoved++
	return nil
}

func (f *fakeOfficeCleanup) Volumes(context.Context) ([]docker.Volume, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.volumes), nil
}

func (f *fakeOfficeCleanup) RemoveVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, name)
	return nil
}

func composeVolume(project, name string) docker.Volume {
	return docker.Volume{Name: project + "_" + name, Labels: map[string]string{docker.LabelProject: project, docker.LabelVolume: name}}
}

// withLegacyOffice gives the installed Drift what the removed switch wrote: the service, its volumes, the compose lines
// of the four variables and their values in .env.
func withLegacyOffice(t *testing.T, h *harness) string {
	t.Helper()
	base := mustCompose(t, h, "drift")
	text := strings.TrimRight(WithEnvLines(base, officeVars...), "\n") + "\n" + legacyOfficeService + legacyOfficeVolumes
	h.writeCompose(t, "drift", text)
	for _, line := range []string{"DRIFT_OFFICE_URL=http://office", "DRIFT_OFFICE_PUBLIC_URL=https://drift-office.local", "DRIFT_WOPI_HOST_URL=http://drift:8090", "DRIFT_OFFICE_SECRET=" + strings.Repeat("ab", 32)} {
		h.writeEnvLine(t, "drift", line)
	}
	return base
}

func TestFormerOfficeComposeRoundTrips(t *testing.T) {
	drift, _ := Find("drift")
	base, err := drift.Compose()
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.TrimRight(WithEnvLines(base, officeVars...), "\n") + "\n" + legacyOfficeService + legacyOfficeVolumes
	if !hasYardOffice(legacy) || hasYardOffice(base) {
		t.Fatal("the marker does not tell Yard's service")
	}
	if got := withoutOffice(legacy); got != strings.TrimRight(base, "\n")+"\n" {
		t.Errorf("not back to the bundled file:\n%s", got)
	}
	// The person's own service named office has no Yard label: not Yard's to remove.
	own := strings.TrimRight(base, "\n") + "\n  office:\n    image: example/office:1\n"
	if hasYardOffice(own) {
		t.Error("the person's own office service was taken for Yard's")
	}
}

func TestFormerOfficeVolumesAreOnlyDriftsComposeVolumes(t *testing.T) {
	vs := []docker.Volume{
		composeVolume("drift", "office-data"), composeVolume("drift", "office-lib"), composeVolume("drift", "office-log"),
		composeVolume("drift", "drift-data"),               // Drift's own data
		composeVolume("other", "office-data"),              // another project's
		{Name: "drift_office-data-copy"},                   // made by hand
		{Name: "office-data", Labels: map[string]string{}}, // made by hand, no compose labels
		{Name: "drift_office-lib", Labels: map[string]string{docker.LabelProject: "drift", docker.LabelVolume: "office-lib-old"}},
	}
	got := formerOfficeVolumes(vs, "drift")
	want := []string{"drift_office-data", "drift_office-lib", "drift_office-log"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestStartTakesTheFormerOfficeOutOfDrift(t *testing.T) {
	h := newHarness(t, ports("drift")(t))
	cleanup := &fakeOfficeCleanup{volumes: []docker.Volume{
		composeVolume("drift", "office-data"), composeVolume("drift", "office-lib"), composeVolume("drift", "office-log"),
		composeVolume("drift", "drift-data"), composeVolume("other", "office-data"),
	}}
	h.svc.opts.OfficeCleanup = cleanup
	installAt(t, h, "drift", "")
	if id := h.svc.RemoveFormerOffice("system"); id != "" {
		t.Fatal("a job for a Drift without the document server")
	}
	withLegacyOffice(t, h)
	ups := len(h.upsBy["drift"])

	id := h.svc.RemoveFormerOffice("system")
	if id == "" {
		t.Fatal("no job for a Drift with the document server")
	}
	job := h.await(t, id)
	if job.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s", job.GetString("status"), job.GetString("error"))
	}
	text, env := mustCompose(t, h, "drift"), h.envOf(t, "drift")
	if strings.Contains(text, "office") || strings.Contains(text, "OFFICE") || strings.Contains(text, "WOPI") {
		t.Errorf("compose still has the document server:\n%s", text)
	}
	if strings.Contains(env, "OFFICE") || strings.Contains(env, "WOPI") {
		t.Errorf(".env still has its variables:\n%s", env)
	}
	if len(h.upsBy["drift"]) != ups+1 || strings.Contains(h.upsBy["drift"][ups].Compose, "office") {
		t.Fatal("Drift was not recreated without the service")
	}
	// The recreate removes the container of the service that left the file.
	var orphans bool
	for _, c := range h.exec.Calls() {
		if slices.Contains(c.Args, "up") && slices.Contains(c.Args, "--remove-orphans") && slices.Contains(c.Args, "drift") {
			orphans = true
		}
	}
	if !orphans {
		t.Error("no compose up --remove-orphans for drift")
	}
	cleanup.mu.Lock()
	if cleanup.routeRemoved != 1 {
		t.Errorf("route removed %d times", cleanup.routeRemoved)
	}
	if want := []string{"drift_office-data", "drift_office-lib", "drift_office-log"}; !slices.Equal(cleanup.removed, want) {
		t.Errorf("volumes removed %v, want %v", cleanup.removed, want)
	}
	cleanup.mu.Unlock()
	log, err := os.ReadFile(job.GetString("logPath"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Removed the volume drift_office-data.", "Removed the route drift-office", "DRIFT_OFFICE_SECRET"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("job log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(string(log), strings.Repeat("ab", 32)) {
		t.Error("the editor secret reached the job log")
	}
	audits, err := h.srv.App.FindRecordsByFilter("audit", "action = 'docker.volume.remove'", "", 0, 0)
	if err != nil || len(audits) != 3 {
		t.Errorf("volume audits = %d (%v)", len(audits), err)
	}
	if again := h.svc.RemoveFormerOffice("system"); again != "" {
		t.Error("a second job after the document server was gone")
	}
}

func TestDeployOfDriftTakesTheFormerOfficeOut(t *testing.T) {
	h := newHarness(t, ports("drift")(t))
	installAt(t, h, "drift", "")
	withLegacyOffice(t, h)
	h.svc.Sync("system", "drift")
	recs, err := h.srv.App.FindRecordsByFilter("jobs", "kind = {:kind}", "created", 0, 0, dbx.Params{"kind": JobOfficeRemoved})
	if err != nil || len(recs) != 1 {
		t.Fatalf("jobs = %d (%v)", len(recs), err)
	}
	if job := h.await(t, recs[0].Id); job.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s", job.GetString("status"), job.GetString("error"))
	}
	if strings.Contains(mustCompose(t, h, "drift"), "office") {
		t.Error("the file still has the document server")
	}
}

func TestFormerOfficeLeavesOtherFilesAlone(t *testing.T) {
	h := newHarness(t, ports("drift", "harbour")(t))
	if id := h.svc.RemoveFormerOffice("system"); id != "" {
		t.Error("a job without Drift")
	}
	installAt(t, h, "drift", "")
	own := strings.TrimRight(mustCompose(t, h, "drift"), "\n") + "\n  office:\n    image: example/office:1\n"
	h.writeCompose(t, "drift", own)
	if id := h.svc.RemoveFormerOffice("system"); id != "" {
		t.Error("a job for the person's own office service")
	}
	if mustCompose(t, h, "drift") != own {
		t.Error("the person's file changed")
	}
}
