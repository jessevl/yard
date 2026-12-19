// @file seed.go
// @description Example shares and people for the fake box (YARD_HOST=fake), so `make dev` shows the Shares screen with example data.
// Used by: internal/server (fake host only).
package shares

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// SeedExample uses the example people (sam and nina, the example box's shares-only accounts; created here when the people feature is not wired) and three shares when there are no
// shares yet. It writes records only: the 60 s loop applies them to the fake host. It is idempotent.
func (s *Service) SeedExample(ctx context.Context) error {
	if n, err := s.app.CountRecords("shares"); err != nil || n > 0 {
		return err
	}
	folders, err := s.opts.Folders.List(ctx)
	if err != nil {
		return err
	}
	byName := map[string]Folder{}
	for _, f := range folders {
		byName[f.Name] = f
	}
	people := map[string]string{}
	for _, name := range []string{"sam", "nina"} {
		id, err := s.ensurePerson(name)
		if err != nil {
			return err
		}
		people[name] = id
	}
	if admin, err := s.app.FindFirstRecordByData("users", "role", "admin"); err == nil {
		people["admin"] = admin.Id
	}
	type example struct {
		folder string
		in     Input
	}
	media := Input{Name: "Media", Browseable: true, RecycleDays: 30, Access: []AccessInput{
		{User: people["nina"], Level: LevelWrite}, {User: people["sam"], Level: LevelRead}}}
	photos := Input{Name: "Photos", Browseable: true, Access: []AccessInput{
		{User: people["sam"], Level: LevelWrite}, {User: people["nina"], Level: LevelRead}}}
	tm := Input{Name: "Time Machine", Browseable: true, TimeMachine: true, TMQuotaGB: 500, Access: []AccessInput{
		{User: people["nina"], Level: LevelWrite}}}
	scans := Input{Name: "Scans", Browseable: true, Guests: true, Access: []AccessInput{
		{User: people["nina"], Level: LevelWrite}}}
	if people["admin"] != "" {
		media.Access = append(media.Access, AccessInput{User: people["admin"], Level: LevelWrite})
		photos.Access = append(photos.Access, AccessInput{User: people["admin"], Level: LevelWrite})
	}
	for _, e := range []example{{"Media", media}, {"Photos", photos}, {"Time Machine", tm}, {"Scans", scans}} {
		f, ok := byName[e.folder]
		if !ok {
			continue
		}
		e.in.Folder = f.ID
		col, err := s.app.FindCollectionByNameOrId("shares")
		if err != nil {
			return err
		}
		if err := s.save(core.NewRecord(col), e.in); err != nil {
			return fmt.Errorf("example share %s: %w", e.in.Name, err)
		}
	}
	return nil
}

// ensurePerson returns the id of the shares-only account called name, creating it when missing.
func (s *Service) ensurePerson(name string) (string, error) {
	if rec, err := s.app.FindFirstRecordByData("users", "linuxName", name); err == nil {
		return rec.Id, nil
	}
	col, err := s.app.FindCollectionByNameOrId("users")
	if err != nil {
		return "", err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	rec := core.NewRecord(col)
	rec.Set("linuxName", name)
	rec.Set("role", "member")
	rec.SetPassword(hex.EncodeToString(raw))
	if err := s.app.Save(rec); err != nil {
		return "", fmt.Errorf("example person %s: %w", name, err)
	}
	return rec.Id, nil
}
