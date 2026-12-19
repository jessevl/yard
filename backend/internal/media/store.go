// @file store.go
// @description What Yard remembers about the media apps (migration 031): per app the user name it made, its API key sealed with internal/secrets and whether its first configuration ran; and the setup password's short life, sealed in memory only until the jobs that need it have finished, then wiped.
// Used by: service.go, setup.go, links.go, api.go.
package media

import (
	"fmt"
	"strings"
	"sync"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/catalogue"
	"yard/internal/secrets"
)

const (
	colApps = "media_apps"
)

func (s *Service) appRecord(id string) *core.Record {
	rec, err := s.app.FindFirstRecordByFilter(colApps, "app = {:app}", dbx.Params{"app": id})
	if err != nil {
		return nil
	}
	return rec
}

func (s *Service) ensureRecord(id string) (*core.Record, error) {
	if rec := s.appRecord(id); rec != nil {
		return rec, nil
	}
	col, err := s.app.FindCachedCollectionByNameOrId(colApps)
	if err != nil {
		return nil, err
	}
	rec := core.NewRecord(col)
	rec.Set("app", id)
	if err := s.app.Save(rec); err != nil {
		return nil, fmt.Errorf("save %s: %w", id, err)
	}
	return rec, nil
}

// key is Yard's API key for the app; the value is opened here and goes nowhere but the recipes.
func (s *Service) key(id string) (string, error) {
	rec := s.appRecord(id)
	if rec == nil || rec.GetString("apiKey") == "" {
		return "", fmt.Errorf("no key for %s", id)
	}
	return s.o.Box.Open(rec.GetString("apiKey"))
}

func (s *Service) saveKey(id, key string) error {
	sealed, err := s.o.Box.Seal(key)
	if err != nil {
		return fmt.Errorf("seal the key of %s: %w", id, err)
	}
	rec, err := s.ensureRecord(id)
	if err != nil {
		return err
	}
	rec.Set("apiKey", sealed)
	return s.app.Save(rec)
}

func (s *Service) userOf(id string) string {
	if rec := s.appRecord(id); rec != nil {
		return rec.GetString("user")
	}
	return ""
}

func (s *Service) setUser(id, user string) error {
	rec, err := s.ensureRecord(id)
	if err != nil {
		return err
	}
	rec.Set("user", user)
	return s.app.Save(rec)
}

func (s *Service) configured(id string) bool {
	rec := s.appRecord(id)
	return rec != nil && rec.GetBool("configured")
}

func (s *Service) setConfigured(id string, v bool) error {
	rec, err := s.ensureRecord(id)
	if err != nil {
		return err
	}
	rec.Set("configured", v)
	return s.app.Save(rec)
}

// login is the user name Yard made in the app and the password while the setup (or a reset) still holds it.
func (s *Service) login(id string) (string, catalogue.Secret) {
	user := s.userOf(id)
	pw, ok := s.pass.get(id)
	if !ok {
		return user, ""
	}
	return user, catalogue.Secret(pw)
}

// mask shows the last four characters of a key, as every read of one does.
func mask(key string) string {
	if key == "" {
		return ""
	}
	r := []rune(key)
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}

// deleteApp forgets an app.
func (s *Service) deleteApp(id string) {
	if rec := s.appRecord(id); rec != nil {
		_ = s.app.Delete(rec)
	}
}

// vault holds the person's setup password between the request and the end of the jobs that need it. It is sealed in
// memory and wiped when the last job has finished, so it is never on disk and never in a record.
type vault struct {
	box *secrets.Box
	mu  sync.Mutex
	// sealed is the password sealed with the box; an empty value means none is held.
	sealed string
	refs   int
}

// hold stores a password for n jobs.
func (v *vault) hold(password string, n int) error {
	sealed, err := v.box.Seal(password)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sealed, v.refs = sealed, v.refs+n
	return nil
}

// release says one job is done; the last one wipes the password.
func (v *vault) release() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.refs > 0 {
		v.refs--
	}
	if v.refs == 0 {
		v.sealed = ""
	}
}

func (v *vault) get(string) (string, bool) {
	v.mu.Lock()
	sealed := v.sealed
	v.mu.Unlock()
	if sealed == "" {
		return "", false
	}
	pw, err := v.box.Open(sealed)
	return pw, err == nil
}

// dataSource finds the host path a compose file mounts as /data.
func dataSource(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "target: /data" {
			continue
		}
		for j := i - 1; j >= 0 && j >= i-4; j-- {
			if v, ok := strings.CutPrefix(strings.TrimSpace(lines[j]), "source:"); ok {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}
