// @file suite.go
// @description The suite apps as the first catalogue entries. Their recipe is what internal/suite does: the setup token and claim (Install and RefreshClaim), the reset through the app's environment, and the database admin switch. They install through /api/yard/suite/{id}/install, which also decides the placement.
// Used by: catalogue.go.
package catalogue

import (
	"context"
	"fmt"

	"yard/internal/suite"
)

// SuiteOps is the part of the suite service the recipe delegates to; *suite.Service satisfies it.
type SuiteOps interface {
	RefreshClaim(actor, ip, id string) (string, error)
	ResetPassword(actor, ip, id, password string) (string, error)
	SetDBAdmin(actor, ip, id string, enabled bool) (string, error)
}

// suiteRecipe delegates to the suite service. The jobs it starts are found in Jobs.
type suiteRecipe struct {
	app suite.App
	ops SuiteOps
}

// Prepare does nothing: Install writes the app's variables (public address, setup token, trusted header) and files
// mounts in one step, before the first start, and so before the recipe exists.
func (suiteRecipe) Prepare(context.Context, Instance) error { return nil }

// Configure asks the app for its setup link (the claim).
func (r suiteRecipe) Configure(_ context.Context, inst Instance) error {
	if _, err := r.ops.RefreshClaim(inst.Actor, inst.IP, r.app.ID); err != nil {
		return fmt.Errorf("claim %s: %w", r.app.ID, err)
	}
	return nil
}

// ResetPassword sets the admin password through the app's environment; the suite apps have one admin, so user is ignored.
func (r suiteRecipe) ResetPassword(_ context.Context, inst Instance, _, password string) error {
	if _, err := r.ops.ResetPassword(inst.Actor, inst.IP, r.app.ID, password); err != nil {
		return fmt.Errorf("reset %s: %w", r.app.ID, err)
	}
	return nil
}

// SetDBAdmin switches PocketBase's dashboard; an extra of the suite apps, not part of Recipe.
func (r suiteRecipe) SetDBAdmin(_ context.Context, inst Instance, on bool) error {
	if _, err := r.ops.SetDBAdmin(inst.Actor, inst.IP, r.app.ID, on); err != nil {
		return fmt.Errorf("database admin of %s: %w", r.app.ID, err)
	}
	return nil
}

// SuiteEntries are the suite apps as entries. ops may be nil when only the list is read.
func SuiteEntries(ops SuiteOps) ([]Entry, error) {
	var out []Entry
	for _, a := range suite.Apps {
		floor, err := a.Version()
		if err != nil {
			return nil, err
		}
		text, err := a.Compose()
		if err != nil {
			return nil, err
		}
		files, err := suite.FilesPaths(text, a.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Entry{ID: a.ID, Name: a.Name, Summary: a.Summary, Section: SectionYard, Image: a.Repo, Floor: floor, Compose: []byte(text), WebPort: a.Port, Files: files, Recipe: suiteRecipe{app: a, ops: ops}, InstallPath: "/api/yard/suite/" + a.ID + "/install"})
	}
	return out, nil
}
