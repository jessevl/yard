// @file wizard.go
// @description The first-run wizard's progress: which steps are done or skipped and whether the wizard is finished, kept in the settings record so a reload or a second device resumes where the person stopped.
// Used by: internal/server (wiring), the endpoints in api.go.
//
// Why on the server: the wizard is shown to whoever signs in until it is finished, so its state cannot live in one
// browser. The account step is not stored: it is done the moment an admin exists.
package firstrun

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Step ids, in the wizard's order. The account is not here: an admin exists before the wizard can be read.
const (
	StepName    = "name"
	StepDisks   = "disks"
	StepBring   = "bring"
	StepReach   = "reach"
	StepBackups = "backups"
	StepApp     = "app"
)

var steps = []string{StepName, StepDisks, StepBring, StepReach, StepBackups, StepApp}

// Step statuses. A step with no entry is still to do.
const (
	StatusDone    = "done"
	StatusSkipped = "skipped"
	StatusTodo    = "todo"
)

// ErrInvalid is a step or status the wizard does not know.
var ErrInvalid = errors.New("invalid wizard update")

// State is the wizard's progress.
type State struct {
	Finished bool `json:"finished"`
	// Steps maps a step id to "done", "skipped" or "todo"; every step id is present.
	Steps map[string]string `json:"steps"`
}

// Update changes some steps and/or the finished flag. A nil Finished leaves it as it is.
type Update struct {
	Steps    map[string]string `json:"steps"`
	Finished *bool             `json:"finished"`
}

// Store reads and writes the progress in the settings record.
type Store struct {
	app core.App
	mu  sync.Mutex
}

// NewStore returns a Store.
func NewStore(app core.App) *Store { return &Store{app: app} }

func (s *Store) record() (*core.Record, error) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return rec, nil
}

func decode(rec *core.Record) State {
	var raw struct {
		Finished bool              `json:"finished"`
		Steps    map[string]string `json:"steps"`
	}
	_ = rec.UnmarshalJSONField("wizard", &raw)
	st := State{Finished: raw.Finished, Steps: map[string]string{}}
	for _, id := range steps {
		status := raw.Steps[id]
		if status != StatusDone && status != StatusSkipped {
			status = StatusTodo
		}
		st.Steps[id] = status
	}
	return st
}

// Get returns the progress.
func (s *Store) Get() (State, error) {
	rec, err := s.record()
	if err != nil {
		return State{}, err
	}
	return decode(rec), nil
}

// Apply merges u into the progress and returns the result. Unknown steps and statuses are refused before anything is saved.
func (s *Store) Apply(u Update) (State, error) {
	for id, status := range u.Steps {
		if !slices.Contains(steps, id) || !slices.Contains([]string{StatusDone, StatusSkipped, StatusTodo}, status) {
			return State{}, fmt.Errorf("step %q as %q: %w", id, status, ErrInvalid)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, err := s.record()
	if err != nil {
		return State{}, err
	}
	st := decode(rec)
	for id, status := range u.Steps {
		st.Steps[id] = status
	}
	if u.Finished != nil {
		st.Finished = *u.Finished
	}
	stored := map[string]string{}
	for id, status := range st.Steps {
		if status != StatusTodo {
			stored[id] = status
		}
	}
	rec.Set("wizard", map[string]any{"finished": st.Finished, "steps": stored})
	if err := s.app.Save(rec); err != nil {
		return State{}, fmt.Errorf("save wizard progress: %w", err)
	}
	return st, nil
}
