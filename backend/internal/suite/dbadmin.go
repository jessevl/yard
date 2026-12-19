// @file dbadmin.go
// @description The "Database admin" switch of a suite app: one job that adds <PREFIX>_ALLOW_ADMIN_UI=true to the app's compose environment and .env, or takes it out, and recreates the app. With it on, the app serves PocketBase's dashboard at /_/. The sign-in is the app's separate superuser, which exists only while the switch is on: switching on does not make it, DBAdminLogin does, with a fresh random password that is pushed to the app and handed to the owner once and never stored (Yard keeps only the on/off state, which is the compose line); switching off removes the superuser from the app (DELETE /api/suite/dbadmin) once the app is back. The proxy keeps /_/ to home and tailnet clients on every route whether the switch is on or not (network/caddyconf.go), so the switch never makes the dashboard public. The value is a plain flag, not a secret, so unlike the reset it stays in the settings. Off by default.
// Used by: api.go.
package suite

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/jobs"
)

// JobDBAdmin is the kind of the switch job.
const JobDBAdmin = "suite.db-admin"

// ErrNoDBAdmin is returned for an app that has no database admin switch.
var ErrNoDBAdmin = fmt.Errorf("this app has no database admin switch")

// dbAdminOn reports whether the compose file passes the switch's variable to the app. The line is added together with
// the .env value, so the compose file alone says which state Yard last applied.
func (s *Service) dbAdminOn(a App) bool {
	if !a.DBAdmin {
		return false
	}
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return false
	}
	name := a.adminUIVar()
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == name+": ${"+name+"}" {
			return true
		}
	}
	return false
}

// SetDBAdmin starts the job that switches the app's database admin on or off and returns its id.
func (s *Service) SetDBAdmin(actor, ip, id string, enabled bool) (string, error) {
	a, ok := Find(id)
	if !ok {
		return "", ErrUnknown
	}
	if !a.DBAdmin {
		return "", ErrNoDBAdmin
	}
	if _, exists := s.deploy.State(a.ID); !exists {
		return "", ErrNotInstalled
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.db-admin", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID, "enabled": enabled}}); err != nil {
		return "", err
	}
	job, err := s.jobs.Start(actor, JobDBAdmin, "app:"+a.ID, s.dbAdminJob(actor, a, enabled))
	if err != nil {
		return "", fmt.Errorf("queue database admin change of %s: %w", a.ID, err)
	}
	return job.ID, nil
}

func (s *Service) dbAdminJob(actor string, a App, enabled bool) jobs.Func {
	name := a.adminUIVar()
	return func(ctx context.Context, j *jobs.Job) error {
		change := deploy.Change{
			Compose: func(t string) string { return withoutEnvLines(t, name) },
			Remove:  []string{name},
		}
		if enabled {
			j.Progress(10, "Switching database admin on for "+a.Name)
			change = deploy.Change{
				Compose: func(t string) string { return WithEnvLines(t, name) },
				Set:     []deploy.EnvEntry{{Name: name, Value: "true"}},
			}
		} else {
			j.Progress(10, "Switching database admin off for "+a.Name)
		}
		if err := s.deploy.Reconfigure(ctx, j, actor, a.ID, change); err != nil {
			return err
		}
		if enabled {
			return nil
		}
		// Off also takes the app's superuser away. A 404 means an app that predates the push routes: nothing to remove.
		j.Progress(80, "Removing the database admin account from "+a.Name)
		if !s.managedApp(a) {
			return nil // not managed by Yard: the app's own owner is its superuser and there is no push route
		}
		status, _, err := s.call(ctx, a, http.MethodDelete, "/api/suite/dbadmin", nil, 4<<10)
		if errors.Is(err, errUnsupported) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the database admin switch is off, but its account could not be removed from %s: %w", a.Name, err)
		}
		if status != http.StatusNoContent && status != http.StatusOK {
			return fmt.Errorf("the database admin switch is off, but %s did not remove its account (status %d)", a.Name, status)
		}
		return nil
	}
}

// managedApp reports whether the app has the suite secret, that is whether Yard manages its accounts.
func (s *Service) managedApp(a App) bool {
	_, err := s.deploy.Secret(a.ID, a.suiteSecretVar())
	return err == nil
}

// ErrDBAdminOff is returned by DBAdminLogin when the switch is off.
var ErrDBAdminOff = errors.New("the database admin is off")

// DBAdminLogin is what the owner is shown once after switching the database admin on: the e-mail and a new password.
// Yard keeps neither.
type DBAdminLogin struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// DBAdminLogin makes a new random password, sets it on the app's superuser (creating it) through the push route and
// returns it with the e-mail the app answered. The audit entry names the app only. The switch must be on.
func (s *Service) DBAdminLogin(ctx context.Context, actor, ip, id string) (DBAdminLogin, error) {
	a, ok := Find(id)
	if !ok {
		return DBAdminLogin{}, ErrUnknown
	}
	if !a.DBAdmin {
		return DBAdminLogin{}, ErrNoDBAdmin
	}
	if _, exists := s.deploy.State(a.ID); !exists {
		return DBAdminLogin{}, ErrNotInstalled
	}
	if !s.dbAdminOn(a) {
		return DBAdminLogin{}, ErrDBAdminOff
	}
	if !s.managedApp(a) {
		return DBAdminLogin{}, &Problem{Message: a.Name + " does not take its accounts from Yard yet: sign in to the dashboard with the owner's own e-mail and password."}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return DBAdminLogin{}, fmt.Errorf("generate a password: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(b) // 32 characters
	status, raw, err := s.call(ctx, a, http.MethodPut, "/api/suite/dbadmin", map[string]string{"password": password}, 4<<10)
	if errors.Is(err, errUnsupported) {
		return DBAdminLogin{}, &TooOld{Message: "Update " + a.Name + " to give it a database admin account."}
	}
	if err != nil {
		return DBAdminLogin{}, &Problem{Message: err.Error()}
	}
	var out struct {
		Email string `json:"email"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.Email == "" {
		return DBAdminLogin{}, &Problem{Message: messageOf(raw, status)}
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.db-admin-password", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID}}); err != nil {
		return DBAdminLogin{}, err
	}
	return DBAdminLogin{Email: out.Email, Password: password}, nil
}
