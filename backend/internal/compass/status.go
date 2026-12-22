// @file status.go
// @description What Settings, Compass shows (GET /api/yard/compass): on or off, where Compass is (off, starting, loading its models, ready, stopped), what it runs on (the processor or the card; a card Docker cannot hand over is said in one line), the image and the models still on their way with their progress, the installed suite apps with their switch, whether each is connected and when it last asked (or why its compose file could not be connected), why the last start failed, the disk the models and the cache take, an update and the Compass job in progress. Read live from the engine and Compass with short timeouts; nothing secret is in it.
// Used by: api.go.
package compass

import (
	"context"
	"slices"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/jobs"
)

// States of Compass in Status.State.
const (
	StateOff      = "off"
	StateStarting = "starting"
	StateLoading  = "loading"
	StateReady    = "ready"
	StateStopped  = "stopped"
)

// AppStatus is one installed suite app.
type AppStatus struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	On        bool       `json:"on"`
	Connected bool       `json:"connected"`
	LastUsed  *time.Time `json:"lastUsed,omitempty"`
	// Problem says why the app's compose file could not be connected, in plain words.
	Problem string `json:"problem,omitempty"`
}

// Status is the answer of GET /api/yard/compass.
type Status struct {
	On bool `json:"on"`
	// Installed is true when Compass's files are on this server (Remove is offered).
	Installed bool   `json:"installed"`
	State     string `json:"state"`
	Version   string `json:"version"`
	// Device is what Compass says it runs on ("cpu", "cuda"), when it answers.
	Device  string            `json:"device,omitempty"`
	GPU     GPU               `json:"gpu"`
	Models  map[string]string `json:"models"`
	Tasks   int               `json:"tasks"`
	Loading []Loading         `json:"loading"`
	Apps    []AppStatus       `json:"apps"`
	Disk    struct {
		Models int64 `json:"models"`
		Cache  int64 `json:"cache"`
	} `json:"disk"`
	// Download is how far Compass's image is, while it is on its way.
	Download *Download `json:"download,omitempty"`
	// Error is why the last start failed, in plain words; Yard does not start Compass by itself until Start again.
	Error string `json:"error,omitempty"`
	// Update is the newer release the last check found, "" when none.
	Update string `json:"update,omitempty"`
	// Job is the Compass job queued or running, if any.
	Job *JobRef `json:"job,omitempty"`
}

// JobRef names a job.
type JobRef struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// Status reads Compass's state now.
func (s *Service) Status(ctx context.Context) Status {
	st := s.load()
	out := Status{On: st.On, Installed: s.installed(), State: StateOff, Version: s.tag(st), Models: map[string]string{}, Loading: []Loading{}, Apps: []AppStatus{}}
	if s.opts.Image != "" {
		out.Version = s.opts.Image
	}
	out.GPU = s.gpu(ctx)
	out.Disk.Models, out.Disk.Cache = s.opts.Usage(s.dataDir())
	if st.On {
		out.Update, out.Error = s.offer(st), st.Error
	}
	out.Job, out.Download = s.currentJob(), s.download()

	var used map[string]time.Time
	if st.On {
		out.State = StateStopped
		if out.Job != nil {
			out.State = StateStarting
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if base, err := s.base(cctx); err == nil {
			out.State = StateStarting
			if admin, err := s.openAdmin(); err == nil {
				if c, err := s.opts.API.Capabilities(cctx, base, admin); err == nil {
					out.Device, out.Tasks = c.Device, len(c.Tasks)
					if c.Models != nil {
						out.Models = c.Models
					}
					if c.Loading != nil {
						out.Loading = c.Loading
					}
					out.State = StateReady
					if len(c.Loading) > 0 {
						out.State = StateLoading
					}
				}
				if ts, err := s.opts.API.Tokens(cctx, base, admin); err == nil {
					used = map[string]time.Time{}
					for _, t := range ts {
						if !t.Admin && !t.LastUsed.IsZero() {
							used[t.App] = t.LastUsed
						}
					}
				}
			}
		}
	}
	if s.suite != nil {
		for _, a := range s.suite.CompassApps() {
			as := AppStatus{ID: a.ID, Name: a.Name, On: !slices.Contains(st.AppsOff, a.ID), Connected: st.On && a.Connected, Problem: a.Problem}
			if t, ok := used[a.ID]; ok {
				as.LastUsed = &t
			}
			out.Apps = append(out.Apps, as)
		}
	}
	return out
}

// openAdmin is the stored admin token, opened; it does not make one.
func (s *Service) openAdmin() (string, error) {
	return s.box.Open(s.load().Admin)
}

// currentJob is the oldest Compass job still queued or running.
func (s *Service) currentJob() *JobRef {
	recs, err := s.app.FindRecordsByFilter(jobs.Collection, "resource = {:r} && (status = {:q} || status = {:run})", "created", 1, 0,
		dbx.Params{"r": Resource, "q": string(jobs.Queued), "run": string(jobs.Running)})
	if err != nil || len(recs) == 0 {
		return nil
	}
	return &JobRef{ID: recs[0].Id, Kind: recs[0].GetString("kind")}
}
