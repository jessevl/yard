// @file keys.go
// @description Passwords and API keys of one media app: reset a password through the app's recipe (SABnzbd rewrites its file with the container stopped), reveal a key (audited, never logged, never cached), and rotate one: a new key into SABnzbd's file with the container stopped. A password is never kept.
// Used by: api.go.
package media

import (
	"context"
	"errors"
	"fmt"

	"yard/internal/audit"
	"yard/internal/catalogue"
	"yard/internal/jobs"
)

// Detail is what GET /api/yard/media/{id} answers.
type Detail struct {
	User    string      `json:"user"`
	APIKey  string      `json:"apiKey"`
	Folders FolderCheck `json:"folders"`
}

// Detail reads one app: its user, its key masked, its links.
func (s *Service) Detail(id string) (Detail, error) {
	if !s.known(id) {
		return Detail{}, ErrUnknown
	}
	if !s.installed(id) {
		return Detail{}, ErrNotInstalled
	}
	key, _ := s.key(id)
	return Detail{User: s.userOf(id), APIKey: mask(key), Folders: s.FolderCheck()}, nil
}

// RevealKey returns the key in clear. The audit record names the app only.
func (s *Service) RevealKey(actor, ip, id string) (string, error) {
	if !s.known(id) {
		return "", ErrUnknown
	}
	if !s.installed(id) {
		return "", ErrNotInstalled
	}
	key, err := s.key(id)
	if err != nil {
		return "", &Problem{catalogue.DisplayName(id) + " has no API key that Yard holds."}
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "media.key.reveal", Target: "media:" + id, IP: ip, Detail: map[string]any{"app": id}}); err != nil {
		return "", err
	}
	return key, nil
}

// ResetPassword starts the job that gives the app a new password.
func (s *Service) ResetPassword(actor, ip, id, password string) (string, error) {
	if !s.known(id) {
		return "", ErrUnknown
	}
	if !s.installed(id) {
		return "", ErrNotInstalled
	}
	if err := validPassword(password); err != nil {
		return "", err
	}
	if id == "sabnzbd" {
		if _, err := catalogue.INIValue(password); err != nil {
			return "", &Problem{err.Error()}
		}
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "media.password", Target: "media:" + id, IP: ip, Detail: map[string]any{"app": id}}); err != nil {
		return "", err
	}
	if err := s.pass.hold(password, 1); err != nil {
		return "", err
	}
	job, err := s.o.Jobs.Start(actor, JobPassword, lane, func(ctx context.Context, j *jobs.Job) error {
		defer s.pass.release()
		name := catalogue.DisplayName(id)
		j.Progress(10, "Giving "+name+" the new password")
		if err := s.recipe(id).ResetPassword(ctx, s.instance(id, actor, ip), s.userOf(id), password); err != nil {
			if errors.Is(err, catalogue.ErrNotSupported) {
				return fmt.Errorf("%s cannot be reset from Yard", name)
			}
			return fmt.Errorf("reset %s: %s", name, errText(err))
		}
		j.Logf("%s has the new password. Yard does not keep it.", name)
		return nil
	})
	if err != nil {
		s.pass.release()
		return "", fmt.Errorf("queue the reset of %s: %w", id, err)
	}
	return job.ID, nil
}

// RotateKey starts the job that makes a new key and puts it everywhere it is used.
func (s *Service) RotateKey(actor, ip, id string) (string, error) {
	if !s.known(id) {
		return "", ErrUnknown
	}
	if !s.installed(id) {
		return "", ErrNotInstalled
	}
	// Reel copies the key into its settings once, while they are empty: a new key could not reach it from here.
	if joiners := s.joiners(); len(joiners) > 0 {
		return "", &Problem{joiners[0].Name + " holds SABnzbd's key and cannot be given a new one from Yard. Remove " + joiners[0].Name + " first, or change the key in both places by hand."}
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "media.key.rotate", Target: "media:" + id, IP: ip, Detail: map[string]any{"app": id}}); err != nil {
		return "", err
	}
	job, err := s.o.Jobs.Start(actor, JobKey, lane, func(ctx context.Context, j *jobs.Job) error {
		name := catalogue.DisplayName(id)
		key, err := s.newKey()
		if err != nil {
			return err
		}
		j.Progress(10, "Giving "+name+" a new key")
		if err := s.recipe(id).RotateKey(ctx, s.instance(id, actor, ip), key); err != nil {
			return fmt.Errorf("new key for %s: %s", name, errText(err))
		}
		if err := s.saveKey(id, key); err != nil {
			return err
		}
		j.Progress(50, "Waiting for "+name)
		if err := s.waitReady(ctx, id, catalogue.Instance{Slug: id}); err != nil {
			return err
		}
		j.Logf("%s has a new key.", name)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("queue the new key of %s: %w", id, err)
	}
	return job.ID, nil
}
