// @file backupjobs.go
// @description Backup jobs: what to back up (apps, folders, Yard settings), where (several destinations), when (daily, weekly, custom) and how long to keep it, plus the default "Yard and host settings" job.
// Used by: api.go, run.go, schedule.go, coverage.go.
package backups

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/cron"
)

// Consistency says how an app is made safe to copy.
const (
	// ConsistencyAuto dumps a detected database and otherwise stops the app briefly.
	ConsistencyAuto = "auto"
	// ConsistencyDump dumps the database and leaves the app running; an app without a detected database is refused.
	ConsistencyDump = "dump"
	// ConsistencyStop stops the app for the length of the copy, database files included.
	ConsistencyStop = "stop"
	// ConsistencyLive copies the files while the app runs. The person has chosen this for apps that cope with it.
	ConsistencyLive = "live"
)

// AppSource is one app in a job.
type AppSource struct {
	Slug        string `json:"slug"`
	Consistency string `json:"consistency,omitempty"`
	// SkipFiles leaves the app's own files folders (the ones Yard made for it at install, such as "Drift files") out of
	// this job's snapshot of the app. They are in by default, because the app's database points at them.
	SkipFiles bool `json:"skipFiles,omitempty"`
}

// Sources is what a job backs up.
type Sources struct {
	Apps []AppSource `json:"apps"`
	// Folders are host paths. A path that is a folder of the folders collection is stored as that folder's id in
	// FolderIDs instead (it follows the folder when its disk mounts elsewhere); reads list both as paths here.
	Folders []string `json:"folders"`
	// FolderIDs reference records of the folders collection.
	FolderIDs []string `json:"folderIds,omitempty"`
	// Settings includes "Yard and host settings".
	Settings bool `json:"settings"`
}

// Schedule is when a job runs.
type Schedule struct {
	Kind string `json:"kind"` // daily, weekly, custom
	Time string `json:"time,omitempty"`
	// Weekday is 0 (Sunday) to 6, for weekly.
	Weekday int `json:"weekday,omitempty"`
	// Cron is a five-field expression, for custom.
	Cron string `json:"cron,omitempty"`
}

var timeRe = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

// cronExpr is the schedule as a cron expression.
func (sc Schedule) cronExpr() (string, error) {
	switch sc.Kind {
	case "daily", "weekly":
		m := timeRe.FindStringSubmatch(sc.Time)
		if m == nil {
			return "", invalid("Enter the time as HH:MM, for example 02:30.")
		}
		hh, mm := strings.TrimLeft(m[1], "0"), strings.TrimLeft(m[2], "0")
		if hh == "" {
			hh = "0"
		}
		if mm == "" {
			mm = "0"
		}
		dow := "*"
		if sc.Kind == "weekly" {
			if sc.Weekday < 0 || sc.Weekday > 6 {
				return "", invalid("Choose a day of the week.")
			}
			dow = fmt.Sprint(sc.Weekday)
		}
		return mm + " " + hh + " * * " + dow, nil
	case "custom":
		if _, err := cron.NewSchedule(sc.Cron); err != nil {
			return "", invalid("That is not a valid schedule (five fields: minute hour day month weekday).")
		}
		return sc.Cron, nil
	}
	return "", invalid("The schedule must be daily, weekly or custom.")
}

// BackupJob is a job as the API shows it, with its status.
type BackupJob struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Enabled      bool      `json:"enabled"`
	System       bool      `json:"system"`
	Sources      Sources   `json:"sources"`
	Destinations []string  `json:"destinations"`
	Schedule     Schedule  `json:"schedule"`
	Retention    Retention `json:"retention"`
	DumpMode     string    `json:"dumpMode"`
	Status       *JobState `json:"status,omitempty"`
}

// JobInput is what a person sends to create or change a job.
type JobInput struct {
	Name         string     `json:"name"`
	Enabled      *bool      `json:"enabled,omitempty"`
	Sources      Sources    `json:"sources"`
	Destinations []string   `json:"destinations"`
	Schedule     Schedule   `json:"schedule"`
	Retention    *Retention `json:"retention,omitempty"`
	DumpMode     string     `json:"dumpMode,omitempty"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,99}$`)

// DefaultRetention keeps a week of days, a month of weeks and a year of months.
var DefaultRetention = Retention{Daily: 7, Weekly: 4, Monthly: 12}

func (s *Service) validateJob(in *JobInput, system bool) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return invalid("Give the job a name.")
	}
	if in.Retention == nil {
		r := DefaultRetention
		in.Retention = &r
	}
	if !in.Retention.Valid() {
		return invalid("Keep at least one restore point: set daily, weekly or monthly above zero.")
	}
	switch in.DumpMode {
	case "":
		in.DumpMode = ConsistencyAuto
	case ConsistencyAuto, ConsistencyDump, ConsistencyStop, ConsistencyLive:
	default:
		return invalid("The default for apps must be auto, dump, stop or live.")
	}
	seen := map[string]bool{}
	for i := range in.Sources.Apps {
		a := &in.Sources.Apps[i]
		if !slugRe.MatchString(a.Slug) || seen[a.Slug] {
			return invalid("%q is not an app of this box.", a.Slug)
		}
		seen[a.Slug] = true
		switch a.Consistency {
		case "", ConsistencyAuto, ConsistencyDump, ConsistencyStop, ConsistencyLive:
		default:
			return invalid("The choice for %s must be auto, dump, stop or live.", a.Slug)
		}
	}
	folders := make([]string, 0, len(in.Sources.Folders))
	for _, f := range in.Sources.Folders {
		if !path.IsAbs(f) || strings.ContainsAny(f, "\x00\n") {
			return invalid("%q is not a full folder path.", f)
		}
		f = path.Clean(f)
		if f == "/" {
			return invalid("Choose folders, not the whole disk.")
		}
		if !slices.Contains(folders, f) {
			folders = append(folders, f)
		}
	}
	known, err := s.knownFolders()
	if err != nil {
		return err
	}
	byPath := map[string]string{}
	byID := map[string]bool{}
	for _, k := range known {
		if k.ID != "" {
			byPath[path.Clean(k.Path)] = k.ID
			byID[k.ID] = true
		}
	}
	ids := make([]string, 0, len(in.Sources.FolderIDs))
	for _, id := range in.Sources.FolderIDs {
		if !byID[id] {
			return invalid("One of the folders does not exist any more.")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	free := make([]string, 0, len(folders))
	for _, f := range folders {
		if id, ok := byPath[f]; ok {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			continue
		}
		free = append(free, f)
	}
	in.Sources.Folders, in.Sources.FolderIDs = free, ids
	if in.Sources.Apps == nil {
		in.Sources.Apps = []AppSource{}
	}
	if len(in.Sources.Apps) == 0 && len(folders) == 0 && len(ids) == 0 && !in.Sources.Settings {
		return invalid("Choose something to back up: an app, a folder or Yard's settings.")
	}
	if len(in.Destinations) == 0 {
		return invalid("Choose where to back up to.")
	}
	for _, d := range in.Destinations {
		if _, err := s.o.App.FindRecordById(ColDestinations, d); err != nil {
			return invalid("One of the destinations does not exist any more.")
		}
	}
	if _, err := in.Schedule.cronExpr(); err != nil {
		return err
	}
	return nil
}

// knownFolders lists the folders Storage knows (none when no source is wired).
func (s *Service) knownFolders() ([]FolderInfo, error) {
	if s.o.Folders == nil {
		return nil, nil
	}
	fs, err := s.o.Folders.Folders(context.Background())
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	return fs, nil
}

func (s *Service) jobView(rec *core.Record) BackupJob {
	j := BackupJob{ID: rec.Id, Name: rec.GetString("name"), Enabled: rec.GetBool("enabled"), System: rec.GetBool("system"),
		DumpMode: rec.GetString("dumpMode"), Sources: Sources{Apps: []AppSource{}, Folders: []string{}}, Destinations: []string{}}
	_ = rec.UnmarshalJSONField("sources", &j.Sources)
	_ = rec.UnmarshalJSONField("destinations", &j.Destinations)
	_ = rec.UnmarshalJSONField("schedule", &j.Schedule)
	_ = rec.UnmarshalJSONField("retention", &j.Retention)
	if j.Sources.Apps == nil {
		j.Sources.Apps = []AppSource{}
	}
	if j.Sources.Folders == nil {
		j.Sources.Folders = []string{}
	}
	if len(j.Sources.FolderIDs) > 0 {
		// A folder record is read as its place on the host today, so it follows the disk and the UI lists it as a path.
		known, _ := s.knownFolders()
		for _, id := range j.Sources.FolderIDs {
			for _, k := range known {
				if k.ID == id && !slices.Contains(j.Sources.Folders, path.Clean(k.Path)) {
					j.Sources.Folders = append(j.Sources.Folders, path.Clean(k.Path))
				}
			}
		}
	}
	return j
}

func (s *Service) applyJob(rec *core.Record, in JobInput) {
	rec.Set("name", in.Name)
	if in.Enabled != nil {
		rec.Set("enabled", *in.Enabled)
	}
	rec.Set("sources", in.Sources)
	rec.Set("destinations", in.Destinations)
	rec.Set("schedule", in.Schedule)
	rec.Set("retention", in.Retention)
	rec.Set("dumpMode", in.DumpMode)
}

// CreateJob stores a new job.
func (s *Service) CreateJob(in JobInput) (BackupJob, error) {
	if err := s.validateJob(&in, false); err != nil {
		return BackupJob{}, err
	}
	if _, err := s.o.App.FindFirstRecordByData(ColJobs, "name", in.Name); err == nil {
		return BackupJob{}, invalid("There is already a job called %s.", in.Name)
	}
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColJobs)
	if err != nil {
		return BackupJob{}, err
	}
	rec := core.NewRecord(col)
	rec.Set("enabled", true)
	s.applyJob(rec, in)
	if err := s.o.App.Save(rec); err != nil {
		return BackupJob{}, fmt.Errorf("save job: %w", err)
	}
	return s.jobView(rec), nil
}

// UpdateJob replaces a job's settings. The system job keeps its settings source and cannot be renamed.
func (s *Service) UpdateJob(id string, in JobInput) (BackupJob, error) {
	rec, err := s.o.App.FindRecordById(ColJobs, id)
	if err != nil {
		return BackupJob{}, ErrNotFound
	}
	system := rec.GetBool("system")
	if system {
		in.Name = rec.GetString("name")
	}
	if err := s.validateJob(&in, system); err != nil {
		return BackupJob{}, err
	}
	if system {
		in.Sources.Settings = true
	}
	if other, err := s.o.App.FindFirstRecordByData(ColJobs, "name", in.Name); err == nil && other.Id != id {
		return BackupJob{}, invalid("There is already a job called %s.", in.Name)
	}
	s.applyJob(rec, in)
	if err := s.o.App.Save(rec); err != nil {
		return BackupJob{}, fmt.Errorf("save job: %w", err)
	}
	return s.jobView(rec), nil
}

// DeleteJob removes a job; its restore points stay in the destinations. The default settings job cannot be deleted.
func (s *Service) DeleteJob(id string) error {
	rec, err := s.o.App.FindRecordById(ColJobs, id)
	if err != nil {
		return ErrNotFound
	}
	if rec.GetBool("system") {
		return invalid("The Yard and host settings job always exists. You can turn it off or change where it goes.")
	}
	return s.o.App.Delete(rec)
}

func (s *Service) jobsUsing(destID string) int {
	recs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range recs {
		if slices.Contains(s.jobView(r).Destinations, destID) {
			n++
		}
	}
	return n
}

// SystemJobName is the name of the default settings job.
const SystemJobName = "Yard and host settings"

// EnsureSystemJob creates the default settings job when it is missing. It starts disabled and without
// destinations until the first destination exists; AttachSystemJob then points it there.
func (s *Service) EnsureSystemJob() error {
	if _, err := s.o.App.FindFirstRecordByData(ColJobs, "system", true); err == nil {
		return nil
	}
	col, err := s.o.App.FindCachedCollectionByNameOrId(ColJobs)
	if err != nil {
		return err
	}
	rec := core.NewRecord(col)
	rec.Set("name", SystemJobName)
	rec.Set("enabled", true)
	rec.Set("system", true)
	rec.Set("sources", Sources{Apps: []AppSource{}, Folders: []string{}, Settings: true})
	rec.Set("destinations", []string{})
	rec.Set("schedule", Schedule{Kind: "daily", Time: "03:00"})
	rec.Set("retention", DefaultRetention)
	rec.Set("dumpMode", ConsistencyAuto)
	return s.o.App.Save(rec)
}

// attachSystemJob adds destID to the settings job when that job has no destination yet, so the first destination a
// person makes also protects Yard's own settings.
func (s *Service) attachSystemJob(destID string) {
	rec, err := s.o.App.FindFirstRecordByData(ColJobs, "system", true)
	if err != nil {
		return
	}
	if v := s.jobView(rec); len(v.Destinations) == 0 {
		rec.Set("destinations", []string{destID})
		_ = s.o.App.Save(rec)
	}
}

// ListJobs returns every job with its status, system job first.
func (s *Service) ListJobs() ([]BackupJob, error) {
	recs, err := s.o.App.FindAllRecords(ColJobs)
	if err != nil {
		return nil, err
	}
	out := make([]BackupJob, 0, len(recs))
	for _, r := range recs {
		j := s.jobView(r)
		st := s.jobState(r)
		j.Status = &st
		out = append(out, j)
	}
	slices.SortStableFunc(out, func(a, b BackupJob) int {
		if a.System != b.System {
			if a.System {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// slotBefore returns the latest scheduled moment at or before now within 62 days, or the zero time.
func (sc Schedule) slotBefore(now time.Time) time.Time {
	expr, err := sc.cronExpr()
	if err != nil {
		return time.Time{}
	}
	sched, err := cron.NewSchedule(expr)
	if err != nil {
		return time.Time{}
	}
	t := now.Truncate(time.Minute)
	for i := 0; i < 62*24*60; i++ {
		if sched.IsDue(cron.NewMoment(t)) {
			return t
		}
		t = t.Add(-time.Minute)
	}
	return time.Time{}
}

// nextSlot returns the next scheduled moment after now within 62 days, or the zero time.
func (sc Schedule) nextSlot(now time.Time) time.Time {
	expr, err := sc.cronExpr()
	if err != nil {
		return time.Time{}
	}
	sched, err := cron.NewSchedule(expr)
	if err != nil {
		return time.Time{}
	}
	t := now.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 62*24*60; i++ {
		if sched.IsDue(cron.NewMoment(t)) {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}
