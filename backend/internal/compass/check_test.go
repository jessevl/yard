// @file check_test.go
// @description Compass's update check against a registry on this machine: Check now offers a newer release and says when it looked, a registry that fails is said in plain words and keeps what the last good check found, the watch loop asks again an hour after a failure and a day after a success, an offer for the release that already runs is not made, and the endpoint's refusals (admins only, Compass off, an image built on this box).
package compass

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/updates"
)

// tagServer is a registry that lists tags, or answers with a status when that is not 200.
type tagServer struct {
	tags   atomic.Value
	status atomic.Int64
	asked  atomic.Int64
}

func (h *harness) withRegistry(t *testing.T, tags ...string) *tagServer {
	t.Helper()
	r := &tagServer{}
	r.tags.Store(tags)
	r.status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.asked.Add(1)
		if s := int(r.status.Load()); s != http.StatusOK {
			w.WriteHeader(s)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tags": r.tags.Load()})
	}))
	t.Cleanup(srv.Close)
	h.svc.opts.Registry = &updates.Registry{BaseURL: func(string) string { return srv.URL }}
	return r
}

func (h *harness) check(t *testing.T) InsightUpdate {
	t.Helper()
	res := h.do("POST", "/api/yard/compass/check", h.admin, nil)
	var u InsightUpdate
	if err := json.Unmarshal(res.Body.Bytes(), &u); err != nil || res.Code != http.StatusOK {
		t.Fatalf("check %d %s", res.Code, res.Body)
	}
	return u
}

func TestCheckNow(t *testing.T) {
	h := newHarness(t)
	reg := h.withRegistry(t, Version, "99.0.0", "99.1.0-cuda", "latest")
	if res := h.do("POST", "/api/yard/compass/check", h.admin, nil); res.Code != http.StatusConflict {
		t.Errorf("check while off %d", res.Code)
	}
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	if res := h.do("POST", "/api/yard/compass/check", h.member, nil); res.Code != http.StatusForbidden {
		t.Errorf("a member's check %d", res.Code)
	}
	if reg.asked.Load() != 0 {
		t.Error("a refused check asked the registry")
	}

	u := h.check(t)
	if u.Latest != "99.0.0" || u.CheckedAt == nil || u.Problem != "" || !strings.HasSuffix(u.Notes, "/tag/v99.0.0") {
		t.Fatalf("after a check: %+v", u)
	}
	if st := h.status(t); st.Update != "99.0.0" {
		t.Errorf("the status offers %q", st.Update)
	}

	// The registry fails: said, and what the last good check found stays.
	reg.status.Store(http.StatusInternalServerError)
	bad := h.check(t)
	if bad.Problem != "Yard could not reach the registry." || bad.Latest != "99.0.0" || bad.CheckedAt == nil || !bad.CheckedAt.Equal(*u.CheckedAt) {
		t.Fatalf("after a failed check: %+v", bad)
	}
	// It answers again, and that release was withdrawn.
	reg.status.Store(http.StatusOK)
	reg.tags.Store([]string{Version})
	if u := h.check(t); u.Problem != "" || u.Latest != "" {
		t.Fatalf("after it answers again: %+v", u)
	}

	h.svc.opts.Image = "compass:dev"
	if res := h.do("POST", "/api/yard/compass/check", h.admin, nil); res.Code != http.StatusConflict {
		t.Errorf("check of an image built here %d", res.Code)
	}
}

func TestDailyCheckRetriesAfterAnHour(t *testing.T) {
	h := newHarness(t)
	reg := h.withRegistry(t, Version)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	now := time.Now()
	h.svc.opts.Now = func() time.Time { return now }
	asks := func(after time.Duration) bool {
		now = now.Add(after)
		before := reg.asked.Load()
		h.svc.tick(context.Background())
		return reg.asked.Load() > before
	}
	reg.status.Store(http.StatusInternalServerError)
	if !asks(0) {
		t.Fatal("no first check")
	}
	if asks(30 * time.Minute) {
		t.Error("asked again within the hour")
	}
	reg.status.Store(http.StatusOK)
	if !asks(31 * time.Minute) {
		t.Error("not asked again after an hour")
	}
	if asks(23 * time.Hour) {
		t.Error("asked twice in a day")
	}
	if !asks(2 * time.Hour) {
		t.Error("not asked after a day")
	}
}

func TestNoOfferForTheReleaseThatRuns(t *testing.T) {
	h := newHarness(t)
	h.job(t, h.do("PUT", "/api/yard/compass", h.admin, map[string]bool{"on": true}))
	// A check of an older Yard found the release that this Yard starts by itself.
	for _, found := range []string{Version, "0.0.1", ""} {
		if err := h.svc.save(func(r *core.Record) { r.Set("compassLatest", found) }); err != nil {
			t.Fatal(err)
		}
		if st, u := h.status(t), h.svc.update(); st.Update != "" || u.Latest != "" {
			t.Errorf("found %q: offers %q and %q", found, st.Update, u.Latest)
		}
	}
}
