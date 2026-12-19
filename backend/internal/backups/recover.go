// @file recover.go
// @description The recovery key and restoring Yard's settings on a new box: show the key, list settings restore points from a destination using only the recovery key and the connection details, stage one, and swap it in at the next start.
// Used by: api.go (recovery endpoints), cmd/yard (ApplyPendingRestore before PocketBase opens its database).
//
// A restic repository made by Yard is encrypted with a password derived from the recovery key, so the key and the
// destination's address and credentials are all a new box needs. Staging restores into <data>/restore-pending without
// touching the running system; the swap happens at start-up, before the database is opened, because replacing a
// SQLite file under a running Yard is never safe. The old database and key are kept beside the new ones.
package backups

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/notify"
	"yard/internal/secrets"
)

const stateRecoveryConfirmed = "recoveryKeyConfirmed"

// RecoveryKeyInfo is what the recovery key panel shows.
type RecoveryKeyInfo struct {
	Key string `json:"key"`
	// ConfirmedAt is when a person said they saved the key.
	ConfirmedAt *time.Time `json:"confirmedAt,omitempty"`
	// CloudDestinations counts destinations that are not a disk on this box, which the warning is about.
	CloudDestinations int    `json:"cloudDestinations"`
	Warning           string `json:"warning"`
}

// RecoveryWarning says what is lost without the recovery key.
const RecoveryWarning = "Without the recovery key, backups stored outside this box cannot be read, and neither can Yard's saved passwords. Keep it somewhere safe that is not on this server."

// RecoveryKey returns the key for display. The caller audits the read.
func (s *Service) RecoveryKey() RecoveryKeyInfo {
	info := RecoveryKeyInfo{Key: s.o.Box.RecoveryKey(), Warning: RecoveryWarning}
	if recs, err := s.o.App.FindAllRecords(ColDestinations); err == nil {
		for _, r := range recs {
			if offsite(r.GetString("kind")) {
				info.CloudDestinations++
			}
		}
	}
	if v := s.getState(stateRecoveryConfirmed); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			info.ConfirmedAt = &t
		}
	}
	return info
}

// ConfirmRecoveryKey records that the person saved the key.
func (s *Service) ConfirmRecoveryKey() error {
	return s.setState(stateRecoveryConfirmed, s.o.Now().UTC().Format(time.RFC3339))
}

func (s *Service) getState(key string) string {
	rec, err := s.o.App.FindFirstRecordByData(ColState, "key", key)
	if err != nil {
		return ""
	}
	var v string
	_ = rec.UnmarshalJSONField("value", &v)
	return v
}

func (s *Service) setState(key, value string) error {
	rec, err := s.o.App.FindFirstRecordByData(ColState, "key", key)
	if err != nil {
		col, err := s.o.App.FindCachedCollectionByNameOrId(ColState)
		if err != nil {
			return err
		}
		rec = core.NewRecord(col)
		rec.Set("key", key)
	}
	rec.Set("value", value)
	return s.o.App.Save(rec)
}

// RecoverInput identifies a settings backup on a new box.
type RecoverInput struct {
	RecoveryKey string           `json:"recoveryKey"`
	Destination DestinationInput `json:"destination"`
}

// recoverRepo opens the destination with the password the recovery key gives. Nothing is stored.
func (s *Service) recoverRepo(ctx context.Context, in RecoverInput) (resolved, error) {
	key, err := secrets.ParseRecoveryKey(in.RecoveryKey)
	if err != nil {
		return resolved{}, invalid("The recovery key does not look right. Check it for typing mistakes.")
	}
	box, err := secrets.New(key)
	if err != nil {
		return resolved{}, err
	}
	in.Destination.Name = "recovery"
	if err := in.Destination.validate(true); err != nil {
		return resolved{}, err
	}
	pw := box.Derive("restic-repository")
	if own := strings.TrimSpace(in.Destination.RepoPassword); own != "" {
		pw = own
	}
	r, err := s.repoOf(ctx, in.Destination.Kind, in.Destination.Config, in.Destination.Credentials, pw)
	if err != nil {
		return resolved{}, err
	}
	if err := s.restic.Probe(ctx, r.Repo, "setup"); err != nil {
		r.Close()
		if errors.Is(err, ErrWrongPassword) {
			return resolved{}, fmt.Errorf("%w: this repository was not made with that recovery key", err)
		}
		if errors.Is(err, ErrRepoMissing) {
			// The plain words for a missing repository are about a destination Yard already uses.
			return resolved{}, invalid("There are no Yard backups at that location.")
		}
		return resolved{}, err
	}
	return r, nil
}

// RecoverList lists the settings restore points of a destination, newest first.
func (s *Service) RecoverList(ctx context.Context, in RecoverInput) ([]RestorePoint, error) {
	r, err := s.recoverRepo(ctx, in)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	snaps, err := s.restic.Snapshots(ctx, r.Repo, "setup", "settings")
	if err != nil {
		return nil, err
	}
	out := make([]RestorePoint, 0, len(snaps))
	for i := len(snaps) - 1; i >= 0; i-- {
		out = append(out, s.pointOf(snaps[i]))
	}
	return out, nil
}

type pendingRestore struct {
	RecoveryKey string    `json:"recoveryKey"`
	Snapshot    string    `json:"snapshot"`
	At          time.Time `json:"at"`
	// Attempts counts starts that began to apply this restore. It is written before the swap, so a start that died
	// half way (power cut) is seen as a failed attempt and does not repeat.
	Attempts int `json:"attempts,omitempty"`
}

// RecoverStage restores a settings restore point into the pending directory and records the recovery key there. The
// running system is untouched until the next start.
func (s *Service) RecoverStage(ctx context.Context, in RecoverInput, snapID string) error {
	r, err := s.recoverRepo(ctx, in)
	if err != nil {
		return err
	}
	defer r.Close()
	return s.stageSettings(ctx, r, "setup", in.RecoveryKey, snapID)
}

// stageSettings restores the settings snapshot snapID of the open repository into the pending directory. key is the
// recovery key the restored box will use (the box's own key when restoring on a running box).
func (s *Service) stageSettings(ctx context.Context, r resolved, actor, key, snapID string) error {
	sn, err := s.snapshot(ctx, r, actor, snapID)
	if err != nil {
		return err
	}
	if !slices.Contains(sn.Tags, "settings") {
		return invalid("That restore point is not a settings backup.")
	}
	dir := s.o.RecoveryDir
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := s.restic.Restore(ctx, r.Repo, actor, sn.ID, filepath.Join(dir, "files"), sn.Paths, nil); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	archive := filepath.Join(under(filepath.Join(dir, "files"), s.stagingDir("settings")), SettingsArchive)
	if _, err := os.Stat(archive); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("the restore point has no copy of Yard's database: %w", err)
	}
	b, _ := json.Marshal(pendingRestore{RecoveryKey: key, Snapshot: sn.ID, At: s.o.Now()})
	return os.WriteFile(filepath.Join(dir, "pending.json"), b, 0o600)
}

// PendingRestore reports whether a staged settings restore waits for a restart.
func (s *Service) PendingRestore() bool {
	_, err := os.Stat(filepath.Join(s.o.RecoveryDir, "pending.json"))
	return err == nil
}

// Restart asks Yard to restart, which applies a staged restore.
func (s *Service) Restart() bool {
	if s.o.Restart == nil {
		return false
	}
	go func() {
		time.Sleep(time.Second)
		s.o.Restart()
	}()
	return true
}

// PendingOptions locate what ApplyPendingRestore replaces.
type PendingOptions struct {
	// RecoveryDir is <data>/restore-pending.
	RecoveryDir string
	// PBDataDir is PocketBase's data directory.
	PBDataDir string
	// KeyFile is secret.key.
	KeyFile string
	// AppsDir is /srv/yard/apps.
	AppsDir string
	Now     func() time.Time
}

// ApplyPendingRestore swaps a staged settings restore in. It must run before PocketBase opens its database. The old
// database and key are renamed, not deleted. Apps whose directory already exists are left as they are. It reports
// whether it applied anything.
//
// It tries once. A restore that fails (or that an earlier start began and never finished) is undone as far as it got,
// and the staged folder is moved to <RecoveryDir>.failed-<time> with a failure.json, so the next start is a normal one
// and ReportFailedRestore can tell the person; nothing staged is deleted.
func ApplyPendingRestore(o PendingOptions) (bool, error) {
	var undo undoLog
	applied, err := applyPending(o, &undo)
	if err == nil {
		return applied, nil
	}
	undo.run()
	if _, statErr := os.Stat(filepath.Join(o.RecoveryDir, "pending.json")); statErr != nil {
		return false, err // nothing staged to put aside
	}
	if aerr := setAside(o, err); aerr != nil {
		return false, fmt.Errorf("%w (and the staged restore could not be put aside: %v)", err, aerr)
	}
	return false, err
}

// undoLog collects the steps that reverse a half-applied restore.
type undoLog struct{ steps []func() }

func (u *undoLog) add(f func()) { u.steps = append(u.steps, f) }

func (u *undoLog) run() {
	for i := len(u.steps) - 1; i >= 0; i-- {
		u.steps[i]()
	}
}

// failedRestore is failure.json in a staged folder that was put aside.
type failedRestore struct {
	Error    string    `json:"error"`
	At       time.Time `json:"at"`
	Snapshot string    `json:"snapshot,omitempty"`
	Reported bool      `json:"reported"`
}

const failedSuffix = ".failed-"

// setAside moves the staged folder next to itself under a name that says it failed, and records why.
func setAside(o PendingOptions, cause error) error {
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	at := now().UTC()
	dest := o.RecoveryDir + failedSuffix + at.Format("20060102T150405")
	if err := os.Rename(o.RecoveryDir, dest); err != nil {
		return err
	}
	f := failedRestore{Error: cause.Error(), At: at}
	if raw, err := os.ReadFile(filepath.Join(dest, "pending.json")); err == nil {
		var p pendingRestore
		if json.Unmarshal(raw, &p) == nil {
			f.Snapshot = p.Snapshot
		}
	}
	b, _ := json.Marshal(f)
	return os.WriteFile(filepath.Join(dest, "failure.json"), b, 0o600)
}

// ReportFailedRestore tells the person, once, about each staged restore that failed and was put aside: an activity
// entry that links to Backups and a notification. The staged data stays where it is.
func (s *Service) ReportFailedRestore() {
	dirs, _ := filepath.Glob(s.o.RecoveryDir + failedSuffix + "*")
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "failure.json"))
		if err != nil {
			continue
		}
		var f failedRestore
		if json.Unmarshal(raw, &f) != nil || f.Reported {
			continue
		}
		detail := fmt.Sprintf("%s The staged files are kept in %s.", truncate(f.Error, 300), dir)
		if _, err := activity.Record(s.o.App, activity.Event{Kind: "backup.restore-failed", Level: activity.Failed, Actor: "system",
			Title: "Restoring the settings backup failed", Detail: detail, Link: "/backups", Key: "backup.restore-failed:" + filepath.Base(dir)}); err != nil {
			s.o.App.Logger().Error("record the failed settings restore", "error", err)
			continue
		}
		if s.o.Notifier != nil {
			s.o.Notifier.Enqueue(notify.Message{Group: "backup-restore-failed", Level: notify.LevelFailed, Title: "Restoring the settings backup failed", Detail: detail, Link: "/backups"})
		}
		f.Reported = true
		b, _ := json.Marshal(f)
		_ = os.WriteFile(filepath.Join(dir, "failure.json"), b, 0o600)
	}
}

func applyPending(o PendingOptions, undo *undoLog) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(o.RecoveryDir, "pending.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var p pendingRestore
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, fmt.Errorf("pending restore is damaged: %w", err)
	}
	if p.Attempts >= 1 {
		return false, errors.New("an earlier start began this restore and did not finish it")
	}
	p.Attempts++
	if b, merr := json.Marshal(p); merr == nil {
		if err := os.WriteFile(filepath.Join(o.RecoveryDir, "pending.json"), b, 0o600); err != nil {
			return false, fmt.Errorf("record the attempt: %w", err)
		}
	}
	key, err := secrets.ParseRecoveryKey(p.RecoveryKey)
	if err != nil {
		return false, err
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	stamp := now().UTC().Format("20060102T150405")
	files := filepath.Join(o.RecoveryDir, "files")
	archive := ""
	_ = filepath.WalkDir(files, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == SettingsArchive {
			archive = path
		}
		return nil
	})
	if archive == "" {
		return false, errors.New("pending restore has no database copy")
	}

	fresh := o.PBDataDir + ".restoring"
	_ = os.RemoveAll(fresh)
	if err := unzipTo(archive, fresh); err != nil {
		_ = os.RemoveAll(fresh)
		return false, fmt.Errorf("unpack Yard's database: %w", err)
	}
	if _, err := os.Stat(filepath.Join(fresh, "data.db")); err != nil {
		_ = os.RemoveAll(fresh)
		return false, errors.New("the database copy has no data.db")
	}
	if _, err := os.Stat(o.PBDataDir); err == nil {
		before := o.PBDataDir + ".before-restore-" + stamp
		if err := os.Rename(o.PBDataDir, before); err != nil {
			return false, err
		}
		undo.add(func() { _ = os.Rename(before, o.PBDataDir) })
	}
	if err := os.Rename(fresh, o.PBDataDir); err != nil {
		return false, err
	}
	undo.add(func() { _ = os.Rename(o.PBDataDir, fresh) })
	if _, err := os.Stat(o.KeyFile); err == nil {
		before := o.KeyFile + ".before-restore-" + stamp
		if err := os.Rename(o.KeyFile, before); err != nil {
			return false, fmt.Errorf("keep the old key: %w", err)
		}
		undo.add(func() { _ = os.Remove(o.KeyFile); _ = os.Rename(before, o.KeyFile) })
	}
	if err := secrets.WriteKey(o.KeyFile, key); err != nil {
		return false, err
	}
	// Apps: restore the compose directories that are not on this box yet.
	// A fresh box has no apps directory until its first deploy.
	if err := os.MkdirAll(o.AppsDir, 0o755); err != nil {
		return false, fmt.Errorf("create %s: %w", o.AppsDir, err)
	}
	if entries, err := os.ReadDir(under(files, o.AppsDir)); err == nil {
		for _, e := range entries {
			dst := filepath.Join(o.AppsDir, e.Name())
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			src := filepath.Join(under(files, o.AppsDir), e.Name())
			if err := os.Rename(src, dst); err != nil {
				return false, fmt.Errorf("restore app %s: %w", e.Name(), err)
			}
			undo.add(func() { _ = os.Rename(dst, src) })
		}
	}
	// What is left (host files) stays for the host step (RestoredHost*): pending.json becomes restored.json, so this
	// swap runs once and the host step knows a restore just happened.
	if err := os.Rename(filepath.Join(o.RecoveryDir, "pending.json"), filepath.Join(o.RecoveryDir, restoredMarker)); err != nil {
		return false, fmt.Errorf("mark the restore as applied: %w", err)
	}
	return true, nil
}

const restoredMarker = "restored.json"

// RestoredHostPending reports whether a settings restore was swapped in and its host files wait to be applied.
func (s *Service) RestoredHostPending() bool {
	_, err := os.Stat(filepath.Join(s.o.RecoveryDir, restoredMarker))
	return err == nil
}

// RestoredHostFile reads a host file (/etc/shadow, ...) as the restored settings backup held it. The caller picks what
// to use from it; none of these files is ever copied over the box's own.
func (s *Service) RestoredHostFile(abs string) ([]byte, error) {
	return os.ReadFile(under(filepath.Join(s.o.RecoveryDir, "files"), s.hostPath(abs)))
}

// FinishRestoredHost removes the staged files (they include password hashes) once the host step has run.
func (s *Service) FinishRestoredHost() error {
	return os.RemoveAll(s.o.RecoveryDir)
}

// unzipTo extracts a zip into dir, refusing names that leave it.
func unzipTo(archive, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root := filepath.Clean(dir) + string(os.PathSeparator)
	for _, f := range zr.File {
		target := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(target, root) && filepath.Clean(target) != filepath.Clean(dir) {
			return fmt.Errorf("unsafe path %q in the archive", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// under is where the absolute path abs lands when a restore targets base. On Linux that is base+abs; the volume name
// is dropped so the same code works in tests on Windows.
func under(base, abs string) string {
	abs = filepath.FromSlash(abs)
	return filepath.Join(base, strings.TrimPrefix(abs, filepath.VolumeName(abs)))
}
