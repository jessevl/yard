// @file client_test.go
// @description Tests the Engine API client against an httptest engine that serves the Docker 28 fixtures in testdata/.
package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeEngine serves fixtures by request path and records the last request.
type fakeEngine struct {
	t       *testing.T
	routes  map[string]http.HandlerFunc
	lastReq *http.Request
}

func newTestClient(t *testing.T, routes map[string]http.HandlerFunc) (*Client, *fakeEngine) {
	t.Helper()
	fe := &fakeEngine{t: t, routes: routes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fe.lastReq = r
		h, ok := fe.routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(fixture(t, "error-404.json"))
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	var d net.Dialer
	c := newClient(func(ctx context.Context, _, _ string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", addr)
	})
	return c, fe
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func serve(t *testing.T, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture(t, name))
	}
}

const v = "/v" + APIVersion

func TestVersionUsesUnversionedPath(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{"/version": serve(t, "version.json")})
	got, err := c.Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "28.4.0" || got.APIVersion != "1.51" || got.MinAPIVersion != "1.24" {
		t.Fatalf("version = %+v", got)
	}
	if err := CheckVersion(got); err != nil {
		t.Fatalf("CheckVersion(28.4) = %v", err)
	}
}

func TestCheckVersion(t *testing.T) {
	for _, tc := range []struct {
		api string
		ok  bool
	}{{"1.43", false}, {"1.44", true}, {"1.51", true}, {"1.9", false}, {"2.0", true}, {"", false}} {
		err := CheckVersion(Version{Version: "x", APIVersion: tc.api})
		if (err == nil) != tc.ok {
			t.Errorf("CheckVersion(%q) = %v, want ok=%v", tc.api, err, tc.ok)
		}
	}
}

func TestInfo(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/info": serve(t, "info.json")})
	got, err := c.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.URL.Path != v+"/info" {
		t.Fatalf("path = %s", fe.lastReq.URL.Path)
	}
	if got.Name != "orchard" || got.NCPU != 4 || got.OperatingSystem != "Ubuntu 24.04.3 LTS" || got.MemTotal != 16404975616 || got.CgroupVersion != "2" {
		t.Fatalf("info = %+v", got)
	}
}

func TestContainers(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/json": serve(t, "containers.json")})
	got, err := c.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if q := fe.lastReq.URL.RawQuery; q != "all=1" {
		t.Fatalf("query = %q, want all=1", q)
	}
	if len(got) != 4 {
		t.Fatalf("got %d containers", len(got))
	}
	srv := got[0]
	if srv.Name() != "immich-immich-server-1" || srv.Health() != HealthHealthy || srv.State != "running" {
		t.Fatalf("immich-server = %s %q %q", srv.Name(), srv.Health(), srv.State)
	}
	if srv.NetworkSettings.Networks["immich_default"].IPAddress != "172.19.0.4" || len(srv.Mounts) != 2 || len(srv.Ports) != 2 {
		t.Fatalf("immich-server networks/mounts/ports = %+v", srv)
	}
	if got[1].State != "restarting" || got[1].Health() != HealthNone {
		t.Fatalf("paperless = %q %q", got[1].State, got[1].Health())
	}
}

func TestInspect(t *testing.T) {
	routes := map[string]http.HandlerFunc{
		v + "/containers/immich-immich-server-1/json": serve(t, "inspect-immich-server.json"),
		v + "/containers/paperless-webserver-1/json":  serve(t, "inspect-paperless-webserver.json"),
	}
	c, _ := newTestClient(t, routes)
	ctx := context.Background()

	srv, err := c.Inspect(ctx, "immich-immich-server-1")
	if err != nil {
		t.Fatal(err)
	}
	h := srv.State.Health
	if h == nil || h.Status != HealthHealthy || len(h.Log) != 3 || h.Log[2].ExitCode != 0 {
		t.Fatalf("health = %+v", h)
	}
	if srv.HostConfig.RestartPolicy.Name != "always" || len(srv.HostConfig.Devices) != 1 || srv.Config.Tty {
		t.Fatalf("hostconfig = %+v", srv.HostConfig)
	}
	if srv.NetworkSettings.Ports["2283/tcp"][0].HostPort != "2283" || srv.Config.Labels[LabelService] != "immich-server" {
		t.Fatalf("ports/labels = %+v %+v", srv.NetworkSettings.Ports, srv.Config.Labels)
	}
	// Env is masked while decoding, so nothing Yard re-encodes can carry an app's secrets.
	out, _ := json.Marshal(srv)
	if bytes.Contains(out, []byte("do-not-leak")) {
		t.Fatal("inspect answer kept a secret from the container's environment")
	}
	if env := srv.Config.Env; len(env) != 2 || env[0] != (EnvVar{Name: "DB_PASSWORD", Masked: true}) || env[1].Name != "PATH" || env[1].Masked || env[1].Value == "" {
		t.Fatalf("env = %+v", env)
	}

	pl, err := c.Inspect(ctx, "paperless-webserver-1")
	if err != nil {
		t.Fatal(err)
	}
	st := pl.State
	if !st.Restarting || !st.OOMKilled || st.ExitCode != 137 || pl.RestartCount != 3 || st.Health.FailingStreak != 3 {
		t.Fatalf("paperless state = %+v restarts=%d", st, pl.RestartCount)
	}
	hc := pl.HostConfig
	if hc.Memory != 1<<30 || hc.NanoCPUs != 2e9 || hc.PidsLimit == nil || *hc.PidsLimit != 512 {
		t.Fatalf("limits = %+v", hc)
	}
	if len(pl.Mounts) != 2 || pl.Mounts[1].Name != "paperless_media" {
		t.Fatalf("mounts = %+v", pl.Mounts)
	}
}

func TestNotFoundError(t *testing.T) {
	c, _ := newTestClient(t, nil)
	_, err := c.Inspect(context.Background(), "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Message != "No such container: nope" {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(err.Error(), "inspect container nope") {
		t.Fatalf("err lacks context: %v", err)
	}
}

func TestPlainTextError(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{v + "/info": func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "page not found", http.StatusBadRequest)
	}})
	_, err := c.Info(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 || apiErr.Message != "page not found" || errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %#v", err)
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	c, _ := newTestClient(t, map[string]http.HandlerFunc{v + "/info": func(http.ResponseWriter, *http.Request) { <-release }})
	// Registered after the server's cleanup so it runs first: srv.Close waits for this handler to return.
	t.Cleanup(func() { close(release) })
	c.Timeout = 50 * time.Millisecond
	start := time.Now()
	_, err := c.Info(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout did not apply")
	}
}

func TestListsAndDiskUsage(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		v + "/images/json": serve(t, "images.json"),
		v + "/volumes":     serve(t, "volumes.json"),
		v + "/networks":    serve(t, "networks.json"),
		v + "/system/df":   serve(t, "system-df.json"),
	})
	ctx := context.Background()
	imgs, err := c.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(imgs) != 4 || imgs[0].Dangling() || !imgs[2].Dangling() || imgs[0].Size != 1873920512 {
		t.Fatalf("images = %+v", imgs)
	}
	vols, err := c.Volumes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 3 || vols[0].Labels[LabelProject] != "paperless" || vols[0].UsageData != nil {
		t.Fatalf("volumes = %+v", vols)
	}
	nets, err := c.Networks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nets) != 3 || nets[2].IPAM.Config[0].Subnet != "172.19.0.0/16" {
		t.Fatalf("networks = %+v", nets)
	}
	df, err := c.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if df.LayersSize != 12884901888 || df.Containers[0].SizeRw != 52428800 || df.Volumes[0].UsageData.Size != 734003200 || len(df.BuildCache) != 1 {
		t.Fatalf("df = %+v", df)
	}
}

func TestOneShotStats(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/abc/stats": serve(t, "stats-cgroup2.json")})
	s, err := c.Stats(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if fe.lastReq.URL.RawQuery != "stream=0" {
		t.Fatalf("query = %q", fe.lastReq.URL.RawQuery)
	}
	if s.PreCPU.CPUUsage.TotalUsage == 0 || s.Memory.Stats["inactive_file"] != 75497472 {
		t.Fatalf("stats = %+v", s)
	}
}

func TestStatsNowAsksForOneShot(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/abc/stats": serve(t, "stats-cgroup2.json")})
	if _, err := c.StatsNow(context.Background(), "abc"); err != nil {
		t.Fatal(err)
	}
	// url.Values encodes keys in order: one-shot sorts before stream.
	if fe.lastReq.URL.RawQuery != "one-shot=1&stream=0" {
		t.Fatalf("query = %q", fe.lastReq.URL.RawQuery)
	}
}

// streamHandler writes each fixture line and flushes, then holds the stream open until the client goes away.
func streamHandler(lines [][]byte, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		for _, l := range lines {
			_, _ = w.Write(l)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}
}

func TestEventsFiltersAndCancel(t *testing.T) {
	lines := bytes.SplitAfter(bytes.TrimSpace(fixture(t, "events.jsonl")), []byte("\n"))
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/events": streamHandler(lines, "application/json")})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var got []Event
	f := EventFilter{Types: []string{"container"}, Actions: []string{"die", "health_status"}, Since: time.Unix(1792663000, 5)}
	err := c.Events(ctx, f, func(e Event) error {
		got = append(got, e)
		if len(got) == len(lines) {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	q := fe.lastReq.URL.Query()
	if q.Get("filters") != `{"event":["die","health_status"],"type":["container"]}` || q.Get("since") != "1792663000.000000005" {
		t.Fatalf("query = %v", q)
	}
	if len(got) != 5 || got[0].Actor.Attributes["exitCode"] != "137" || got[3].HealthStatus() != HealthUnhealthy {
		t.Fatalf("events = %+v", got)
	}
	if want := time.Unix(0, 1792663072019283746).UTC(); !got[0].When().Equal(want) {
		t.Fatalf("When = %v, want %v", got[0].When(), want)
	}
}

func TestStreamStatsStopsWhenFnFails(t *testing.T) {
	one := fixture(t, "stats-cgroup2.json")
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/abc/stats": streamHandler([][]byte{one, one, one}, "application/json")})
	stop := errors.New("enough")
	n := 0
	err := c.StreamStats(context.Background(), "abc", func(Stats) error {
		n++
		if n == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || n != 2 {
		t.Fatalf("err = %v after %d samples", err, n)
	}
	if fe.lastReq.URL.RawQuery != "stream=1" {
		t.Fatalf("query = %q", fe.lastReq.URL.RawQuery)
	}
}

func frame(stream byte, payload string) []byte {
	b := make([]byte, 8, 8+len(payload))
	b[0] = stream
	binary.BigEndian.PutUint32(b[4:], uint32(len(payload)))
	return append(b, payload...)
}

func TestLogsMultiplexed(t *testing.T) {
	body := [][]byte{
		frame(1, "2026-10-22T11:58:01.000000001Z [Nest] 7  - LOG Starting"),
		frame(1, " server\n2026-10-22T11:58:02.5Z second\n"),
		frame(2, "2026-10-22T11:58:03Z WARN slow query\n"),
	}
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/abc/logs": func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", multiplexedStream)
		_, _ = w.Write(bytes.Join(body, nil))
	}})
	var got []LogLine
	since := time.Date(2026, 10, 22, 11, 0, 0, 0, time.UTC)
	err := c.Logs(context.Background(), "abc", LogOptions{Tail: 200, Since: since, Timestamps: true}, func(l LogLine) error {
		got = append(got, l)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := fe.lastReq.URL.Query()
	if q.Get("tail") != "200" || q.Get("since") != "1792666800.000000000" || q.Get("timestamps") != "1" || q.Get("follow") != "" || q.Get("stdout") != "1" || q.Get("stderr") != "1" {
		t.Fatalf("query = %v", q)
	}
	want := []LogLine{
		{Stdout, time.Date(2026, 10, 22, 11, 58, 1, 1, time.UTC), "[Nest] 7  - LOG Starting server"},
		{Stdout, time.Date(2026, 10, 22, 11, 58, 2, 5e8, time.UTC), "second"},
		{Stderr, time.Date(2026, 10, 22, 11, 58, 3, 0, time.UTC), "WARN slow query"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Stream != want[i].Stream || !got[i].Time.Equal(want[i].Time) || got[i].Text != want[i].Text {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestLogsRawTTY(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/tty/logs": func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", rawStream)
		_, _ = w.Write([]byte("one\r\ntwo\r\nlast without newline"))
	}})
	var got []string
	if err := c.Logs(context.Background(), "tty", LogOptions{}, func(l LogLine) error {
		if l.Stream != Stdout {
			t.Errorf("stream = %s", l.Stream)
		}
		got = append(got, l.Text)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "one|two|last without newline" {
		t.Fatalf("got %q", got)
	}
}

func TestLogsWithoutContentTypeAsksForTTY(t *testing.T) {
	c, _ := newTestClient(t, map[string]http.HandlerFunc{
		v + "/containers/immich-immich-server-1/logs": func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Type"] = nil // stop net/http sniffing one
			_, _ = w.Write(frame(1, "hello\n"))
		},
		v + "/containers/immich-immich-server-1/json": serve(t, "inspect-immich-server.json"),
	})
	var got []string
	if err := c.Logs(context.Background(), "immich-immich-server-1", LogOptions{}, func(l LogLine) error {
		got = append(got, l.Text)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "hello" {
		t.Fatalf("got %q (the frame header was not stripped)", got)
	}
}

func TestLogsFollowCancel(t *testing.T) {
	c, fe := newTestClient(t, map[string]http.HandlerFunc{v + "/containers/abc/logs": streamHandler([][]byte{frame(1, "a\n"), frame(1, "b\n")}, multiplexedStream)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	err := c.Logs(ctx, "abc", LogOptions{Follow: true}, func(LogLine) error {
		n++
		if n == 2 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || n != 2 {
		t.Fatalf("err = %v after %d lines", err, n)
	}
	if fe.lastReq.URL.Query().Get("follow") != "1" {
		t.Fatal("follow not sent")
	}
}
