// @file store.go
// @description The note of an unfinished recreate: Begin writes it to the database before an operation runs `docker compose up` on an app, the returned end function strikes it out when the operation is over.
// Used by: internal/updates, internal/deploy and internal/apps write it; Repairer reads it at start-up.
//
// Why the database and not the jobs table: a job row records that something ran, not what it was doing to which
// containers, and Runner.Recover turns every unfinished job into "failed" before anything could look at it. A row of its
// own survives the kill, is written in one transaction and keeps what rolling back needs.
package recreate

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/docker"
)

// Collection is the PocketBase collection the notes are stored in.
const Collection = "recreate_intents"

// Operations a note can record.
const (
	OpUpdate   = "update"
	OpRollback = "rollback"
	OpSettings = "settings"
	OpInstall  = "install"
	OpRecreate = "recreate"
)

// Intent is what Yard was about to do to one app.
type Intent struct {
	ID      string
	Slug    string
	Project string
	// Dir is the app's directory; Files are the compose files the operation used, without the rollback pin.
	Dir   string
	Files []string
	Op    string
	// WasRunning: the app had running containers before the operation (true for an install). A stopped app stays stopped.
	WasRunning bool
	Actor      string
	// Before is what the operation keeps for going back; the operation's package defines and reads it (an update: its images).
	Before  json.RawMessage
	Started time.Time
}

// Store reads and writes the notes. A nil Store is valid and records nothing, so tests and callers without a database
// need no setup.
type Store struct {
	app    core.App
	engine docker.Engine

	mu    sync.Mutex
	owned map[string]bool // slugs whose note this process wrote and has not yet struck out
	// stopping is set when Yard is asked to stop. A stop cancels every job, the cancelled `compose up` returns and the
	// operation ends like any failure; striking the note out then would lose exactly the case the note is for.
	stopping atomic.Bool
}

// NewStore returns a store on app's database; engine answers Running.
func NewStore(app core.App, engine docker.Engine) *Store {
	return &Store{app: app, engine: engine, owned: map[string]bool{}}
}

// Running reports whether the compose project has a running container (a one-off `docker compose run` does not count).
func (s *Store) Running(ctx context.Context, project string) bool {
	if s == nil || s.engine == nil {
		return false
	}
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return false
	}
	for _, c := range cs {
		if c.Labels[docker.LabelProject] == project && c.Labels[docker.LabelOneoff] != "True" && (c.State == "running" || c.State == "restarting") {
			return true
		}
	}
	return false
}

// Stopping tells the store that Yard is being stopped. Call it before the jobs are cancelled: from then on an operation
// that ends leaves its note, and the next start finishes it. An operation that ended well in that same moment leaves a
// note too; the repair then finds nothing to do and `up` changes nothing.
func (s *Store) Stopping() {
	if s != nil {
		s.stopping.Store(true)
	}
}

// IsStopping reports whether Stopping was called, so an operation cut short by the stop does not begin an undo it
// cannot finish.
func (s *Store) IsStopping() bool { return s != nil && s.stopping.Load() }

// Begin writes the note and returns the function that strikes it out; call it when the operation has ended, however it
// ended. When this process already holds a note for the app (an update that rolls back is one operation), Begin
// writes nothing and the returned function does nothing: the outer operation owns the note. A note that cannot be
// written is logged and the operation goes on: refusing to update an app because of a bookkeeping failure would be worse
// than the rare half state.
func (s *Store) Begin(in Intent) (end func()) {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	if s.owned[in.Slug] {
		s.mu.Unlock()
		return func() {}
	}
	s.owned[in.Slug] = true
	s.mu.Unlock()

	if err := s.write(in); err != nil {
		s.app.Logger().Error("recreate: could not record the intent", "app", in.Slug, "op", in.Op, "error", err)
	}
	return func() {
		s.mu.Lock()
		delete(s.owned, in.Slug)
		s.mu.Unlock()
		if s.stopping.Load() {
			return
		}
		if err := s.clearSlug(in.Slug); err != nil {
			s.app.Logger().Error("recreate: could not clear the intent", "app", in.Slug, "op", in.Op, "error", err)
		}
	}
}

func (s *Store) write(in Intent) error {
	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return err
	}
	rec, err := s.app.FindFirstRecordByFilter(Collection, "slug = {:s}", dbx.Params{"s": in.Slug})
	if err != nil {
		rec = core.NewRecord(col)
	}
	files := in.Files
	if files == nil {
		files = []string{}
	}
	before := in.Before
	if len(before) == 0 {
		before = json.RawMessage("null")
	}
	rec.Set("slug", in.Slug)
	rec.Set("project", in.Project)
	rec.Set("dir", in.Dir)
	rec.Set("files", files)
	rec.Set("op", in.Op)
	rec.Set("wasRunning", in.WasRunning)
	rec.Set("actor", in.Actor)
	rec.Set("before", before)
	rec.Set("started", types.NowDateTime())
	return s.app.Save(rec)
}

func (s *Store) clearSlug(slug string) error {
	recs, err := s.app.FindAllRecords(Collection, dbx.HashExp{"slug": slug})
	if err != nil {
		return err
	}
	for _, r := range recs {
		if err := s.app.Delete(r); err != nil {
			return err
		}
	}
	return nil
}

// Pending returns every note left in the database.
func (s *Store) Pending() ([]Intent, error) {
	if s == nil {
		return nil, nil
	}
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return nil, fmt.Errorf("read recreate intents: %w", err)
	}
	var out []Intent
	for _, r := range recs {
		in := Intent{ID: r.Id, Slug: r.GetString("slug"), Project: r.GetString("project"), Dir: r.GetString("dir"),
			Op: r.GetString("op"), WasRunning: r.GetBool("wasRunning"), Actor: r.GetString("actor"), Started: r.GetDateTime("started").Time()}
		_ = r.UnmarshalJSONField("files", &in.Files)
		if raw := r.GetString("before"); raw != "" && raw != "null" {
			in.Before = json.RawMessage(raw)
		}
		out = append(out, in)
	}
	return out, nil
}

// Forget deletes one note by id (the repair does it before its single attempt, so a crash while repairing never repeats it).
func (s *Store) Forget(id string) error {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return nil
	}
	return s.app.Delete(rec)
}
