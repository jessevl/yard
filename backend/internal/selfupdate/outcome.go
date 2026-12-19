// @file outcome.go
// @description The result of a self-update, kept in a file under the data directory: the helper writes it, the Yard that starts afterwards reads it, audits it and settles the job.
// Used by: helper.go (writes), service.go (reads at start, serves it in the status).
//
// The helper must not open Yard's database (the old Yard still holds it until it is stopped), so the file is the only
// way the outcome crosses the restart. The file is written atomically, and replaced by the next update.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Outcome statuses.
const (
	// StatusSucceeded: the new version runs and answered /api/health.
	StatusSucceeded = "succeeded"
	// StatusRolledBack: the new version did not become healthy; the old version runs again.
	StatusRolledBack = "rolled_back"
	// StatusFailed: the update stopped early. The old version still runs, or could not be brought back (the message says which).
	StatusFailed = "failed"
)

// Step is one thing the helper did, with when.
type Step struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Outcome is what an update ended in.
type Outcome struct {
	JobID       string    `json:"jobId,omitempty"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
	FromImage   string    `json:"fromImage"`
	ToImage     string    `json:"toImage"`
	FromVersion string    `json:"fromVersion,omitempty"`
	ToVersion   string    `json:"toVersion,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
	FinishedAt  time.Time `json:"finishedAt"`
	Steps       []Step    `json:"steps"`
	// Reconciled is set by Yard once it audited the outcome and settled the job, so a later restart does not repeat it.
	Reconciled bool `json:"reconciled,omitempty"`
}

// Dir is where the self-update files live under the data root.
func Dir(dataRoot string) string { return filepath.Join(dataRoot, "selfupdate") }

// OutcomePath is the outcome file under the data root.
func OutcomePath(dataRoot string) string { return filepath.Join(Dir(dataRoot), "outcome.json") }

// ReadOutcome returns the stored outcome, or nil when there is none.
func ReadOutcome(path string) (*Outcome, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read self-update outcome: %w", err)
	}
	var o Outcome
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("parse self-update outcome: %w", err)
	}
	return &o, nil
}

// WriteOutcome stores o atomically (temp file, then rename).
func WriteOutcome(path string, o *Outcome) error {
	return writeJSON(path, o)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// readJSON reads a JSON file into v; a missing file leaves v alone and returns os.ErrNotExist.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
