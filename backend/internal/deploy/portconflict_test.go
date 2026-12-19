// @file portconflict_test.go
// @description The port-in-use parser against Docker's error text (golden files in testdata/portconflict, one .txt of compose stderr and one .golden with "<port> <proto>" or "none"), and a deploy that fails on a taken port: the job error names the port and the owner (a Yard app by its name, a container, or another program), and the app is failed.
package deploy

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

func TestParsePortConflictGolden(t *testing.T) {
	inputs, err := filepath.Glob("testdata/portconflict/*.txt")
	if err != nil || len(inputs) < 6 {
		t.Fatalf("golden inputs = %v, %v", inputs, err)
	}
	for _, in := range inputs {
		text, err := os.ReadFile(in)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(strings.TrimSuffix(in, ".txt") + ".golden")
		if err != nil {
			t.Fatal(err)
		}
		got := "none"
		if pc, ok := ParsePortConflict(string(text)); ok {
			proto := pc.Proto
			if proto == "" {
				proto = "tcp"
			}
			got = strconv.Itoa(pc.Port) + " " + proto
		}
		if got != strings.TrimSpace(string(want)) {
			t.Errorf("%s: got %q, want %q", filepath.Base(in), got, strings.TrimSpace(string(want)))
		}
	}
}

func TestDeployNamesWhoHoldsThePort(t *testing.T) {
	cases := []struct {
		name       string
		containers []docker.Container
		want       string
	}{
		{"a container", []docker.Container{{Names: []string{"/watchtower"}, State: "running", Ports: []docker.Port{{PublicPort: 8080, PrivatePort: 8080, Type: "tcp"}}}}, "Port 8080 is in use by watchtower."},
		{"a compose project that is not Yard's", []docker.Container{{Names: []string{"/p-web-1"}, State: "running", Labels: map[string]string{docker.LabelProject: "portainer"}, Ports: []docker.Port{{PublicPort: 8080, Type: "tcp"}}}}, "Port 8080 is in use by portainer."},
		{"nothing in Docker", nil, "Port 8080 is in use by another program."},
		{"a stopped container does not hold it", []docker.Container{{Names: []string{"/old"}, State: "exited", Ports: []docker.Port{{PublicPort: 8080, Type: "tcp"}}}}, "Port 8080 is in use by another program."},
		{"a udp port is not a tcp port", []docker.Container{{Names: []string{"/dns"}, State: "running", Ports: []docker.Port{{PublicPort: 8080, Type: "udp"}}}}, "Port 8080 is in use by another program."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.engine.containers = c.containers
			text, _ := os.ReadFile("testdata/portconflict/docker29-address-in-use.txt")
			base := []string{"compose", "-p", "drift", "--project-directory", "/srv/yard/apps/drift"}
			h.exec.On(hostexec.Answer{}, "docker", append(append([]string{}, base...), "pull")...)
			h.exec.On(hostexec.Answer{ExitCode: 1, Stderr: string(text)}, "docker", append(append([]string{}, base...), "up", "-d", "--wait")...)
			job := h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
			if job.GetString("status") != "failed" || !strings.HasPrefix(job.GetString("error"), c.want) {
				t.Fatalf("job = %s: %q, want prefix %q", job.GetString("status"), job.GetString("error"), c.want)
			}
			if rec, _ := h.svc.find("drift"); rec.GetString("state") != StateFailed {
				t.Errorf("state = %s", rec.GetString("state"))
			}
			// Docker's own words stay in the job log.
			if !strings.Contains(h.jobLog(t, job), "address already in use") {
				t.Error("the job log lost Docker's message")
			}
		})
	}
}

func TestDeployNamesAYardApp(t *testing.T) {
	h := newHarness(t)
	h.answerOK("drift", "/srv/yard/apps/drift")
	h.await(t, h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted))
	// A second app holds 8080; the first one to deploy is a Yard app named Drift.
	h.engine.containers = []docker.Container{{Names: []string{"/drift-web-1"}, State: "running", Labels: map[string]string{docker.LabelProject: "drift"}, Ports: []docker.Port{{PublicPort: 8080, Type: "tcp"}}}}
	pc := PortConflict{Port: 8080, Proto: "tcp"}
	if got := h.svc.portOwner(t.Context(), pc, "other"); got != "Drift" {
		t.Errorf("owner = %q", got)
	}
	if got := h.svc.portOwner(t.Context(), pc, "drift"); got != "another program" {
		t.Errorf("the project being deployed must not conflict with itself, got %q", got)
	}
}
