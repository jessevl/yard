// @file measurenew_test.go
// @description Reading the storage map or the usage view on the example box starts measuring the folders and app paths that have no size yet, so a path that appeared after the last run does not stay "Measuring" until the next one.
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"

	"yard/internal/auth"
	"yard/internal/config"
	"yard/internal/folders"
	"yard/internal/testutil"
)

func adminToken(t *testing.T, s *testutil.Server) string {
	t.Helper()
	users, err := s.App.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", auth.RoleAdmin)
	u.SetPassword("a long password for jelle")
	if err := s.App.Save(u); err != nil {
		t.Fatal(err)
	}
	// A session the way a sign-in makes one: the middleware accepts only tokens that name a live session. The claim name is
	// internal/auth's own; this repeats it because a real sign-in needs a TOTP code.
	sessions, err := s.App.FindCollectionByNameOrId("sessions")
	if err != nil {
		t.Fatal(err)
	}
	sess := core.NewRecord(sessions)
	sess.Set("user", u.Id)
	sess.Set("lastSeen", time.Now())
	sess.Set("expires", time.Now().Add(time.Hour))
	if err := s.App.Save(sess); err != nil {
		t.Fatal(err)
	}
	tok, err := security.NewJWT(map[string]any{
		core.TokenClaimType:         core.TokenTypeAuth,
		core.TokenClaimId:           u.Id,
		core.TokenClaimCollectionId: u.Collection().Id,
		core.TokenClaimRefreshable:  false,
		"yardSession":               sess.Id,
	}, u.TokenKey()+u.Collection().AuthToken.Secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func adminGet(s *testutil.Server, tok, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", tok)
	return s.Do(req)
}

// The example box has never measured, and in tests its disks are not mounted, so the one path it can measure is an app's
// config folder, which the example's Size answers. A read finds that path unmeasured (pending), starts
// measuring it, and the next reads say its size (or why it failed), instead of "Measuring" for ever.
func TestStorageReadsStartMeasuringNewPaths(t *testing.T) {
	for _, read := range []string{"/api/yard/storage/map", "/api/yard/storage/usage"} {
		t.Run(read, func(t *testing.T) {
			s := newTestServer(t, config.Config{}, testFrontend)
			tok := adminToken(t, s)
			first := adminGet(s, tok, read)
			if first.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", read, first.Code, first.Body)
			}
			if read == "/api/yard/storage/usage" && !strings.Contains(first.Body.String(), `"pending"`) {
				t.Errorf("the first read should say the path is pending: %s", first.Body)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				var u folders.UsageView
				if err := json.Unmarshal(adminGet(s, tok, "/api/yard/storage/usage").Body.Bytes(), &u); err != nil {
					t.Fatal(err)
				}
				for _, a := range u.Apps {
					for _, p := range a.Places {
						if a.Slug == "speedtest" && (p.State == folders.StateMeasured && p.Bytes != nil || p.State == folders.StateFailed && p.Error != "") {
							return
						}
					}
				}
				if time.Now().After(deadline) {
					t.Fatalf("the read did not start measuring: %+v", u.Apps)
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}
