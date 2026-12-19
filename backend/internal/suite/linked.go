// @file linked.go
// @description Drift's linked folders: the Yard folders Drift shows read-only. Setting the list is one job that rewrites Drift's compose file (a long-syntax read-only bind per folder at /linked/<name>, bind.create_host_path false, so a missing disk stops Drift instead of filling the disk underneath) and DRIFT_LINKED=<name>:/linked/<name>,… in its environment, then recreates Drift. The compose file is the record of what is linked: the list is read back from its mounts and matched to folders by host path, so there is no second copy to drift apart. Refused with "Update Drift first" for a release older than App.LinkedSince.
// Used by: api.go.
package suite

import (
	"context"
	"fmt"
	"path"
	"strings"

	"yard/internal/audit"
	"yard/internal/compose"
	"yard/internal/deploy"
	"yard/internal/diskguard"
	"yard/internal/folders"
	"yard/internal/jobs"
	"yard/internal/updates"
)

// JobLinked is the kind of the job that applies a linked-folder list.
const JobLinked = "suite.linked"

// linkedDir is where the folders appear inside the app's container.
const linkedDir = "/linked"

// ErrNoLinked is returned for an app that has no linked folders.
var ErrNoLinked = fmt.Errorf("this app cannot link folders")

// LinkedFolder is a linked folder as the API shows it.
type LinkedFolder struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DiskName  string `json:"diskName"`
	Path      string `json:"path"`
	Available bool   `json:"available"`
	// Link is the name Drift shows it under.
	Link string `json:"link"`
}

// Linked is the answer of GET.
type Linked struct {
	Folders []string       `json:"folders"`
	Linked  []LinkedFolder `json:"linked"`
	// Since is the first release that reads linked folders; Outdated is true when the installed one is older.
	Since    string `json:"since"`
	Outdated bool   `json:"outdated"`
}

func linkedApp(id string) (App, error) {
	a, ok := Find(id)
	if !ok {
		return App{}, ErrUnknown
	}
	if a.LinkedSince == "" {
		return App{}, ErrNoLinked
	}
	return a, nil
}

func (s *Service) allFolders(ctx context.Context) ([]folders.View, error) {
	if s.opts.Folders == nil {
		return nil, &Problem{"Yard has no folders to link."}
	}
	return s.opts.Folders.List(ctx)
}

// linkName makes a folder's name safe to appear in DRIFT_LINKED and in a mount target: letters, digits, dot,
// underscore and dash only, so no "/", ":" or ",". used holds the names taken so far, lower-cased, so every name is
// unique ignoring case.
func linkName(name string, used map[string]bool) string {
	var b strings.Builder
	dash := false
	for _, r := range name {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-.")
	if base == "" {
		base = "folder"
	}
	out := base
	for n := 2; used[strings.ToLower(out)]; n++ {
		out = fmt.Sprintf("%s-%d", base, n)
	}
	used[strings.ToLower(out)] = true
	return out
}

// currentLinked reads the app's linked mounts from its compose file and matches them to folders.
func (s *Service) currentLinked(a App, all []folders.View) ([]LinkedFolder, error) {
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return nil, err
	}
	ms, err := compose.ListMounts(text, a.ID, linkedDir)
	if err != nil {
		return nil, err
	}
	var out []LinkedFolder
	for _, m := range ms {
		for _, f := range all {
			if f.Abs == m.Source {
				out = append(out, LinkedFolder{ID: f.ID, Name: f.Name, DiskName: f.DiskName, Path: f.Path, Available: f.Available, Link: path.Base(m.Target)})
				break
			}
		}
	}
	return out, nil
}

// LinkedFolders is the app's linked folders and whether its release can show them.
func (s *Service) LinkedFolders(ctx context.Context, id string) (Linked, error) {
	a, err := linkedApp(id)
	if err != nil {
		return Linked{}, err
	}
	if _, ok := s.deploy.State(a.ID); !ok {
		return Linked{}, ErrNotInstalled
	}
	all, err := s.allFolders(ctx)
	if err != nil {
		return Linked{}, err
	}
	cur, err := s.currentLinked(a, all)
	if err != nil {
		return Linked{}, err
	}
	out := Linked{Folders: []string{}, Linked: cur, Since: a.LinkedSince}
	if out.Linked == nil {
		out.Linked = []LinkedFolder{}
	}
	for _, l := range cur {
		out.Folders = append(out.Folders, l.ID)
	}
	out.Outdated = s.tooOld(a, a.LinkedSince)
	return out, nil
}

// tooOld reports whether the release the compose file runs is older than since. A tag that is not a version
// (latest, a digest) is let through: Yard cannot tell.
func (s *Service) tooOld(a App, since string) bool {
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return false
	}
	tag, ok := imageTag(text, s.repo(a))
	if !ok {
		return false
	}
	have, ok := updates.ParseVersion(tag)
	need, ok2 := updates.ParseVersion(since)
	return ok && ok2 && have.Compare(need) < 0
}

// linkedPlan is the compose text and environment a list produces.
type linkedPlan struct {
	mounts []compose.Mount
	value  string
}

func planLinked(a App, chosen []folders.View) (linkedPlan, error) {
	used := map[string]bool{}
	var p linkedPlan
	var pairs []string
	for _, f := range chosen {
		name := linkName(f.Name, used)
		target := linkedDir + "/" + name
		m := compose.Mount{Service: a.ID, Target: target, Source: f.Abs, ReadOnly: true}
		if _, err := compose.AddMounts("services:\n  "+a.ID+":\n    image: x:1\n", []compose.Mount{m}); err != nil {
			return p, &Problem{fmt.Sprintf("The folder %s (%s) has characters in its path that Yard cannot write into Drift's settings.", f.Name, f.Abs)}
		}
		p.mounts = append(p.mounts, m)
		pairs = append(pairs, name+":"+target)
	}
	p.value = strings.Join(pairs, ",")
	return p, nil
}

// apply gives the compose text with exactly the plan's linked mounts.
func (p linkedPlan) apply(a App, text string) (string, error) {
	keep := make([]string, 0, len(p.mounts))
	for _, m := range p.mounts {
		keep = append(keep, m.Target)
	}
	text, err := compose.RemoveMounts(text, a.ID, linkedDir, keep)
	if err != nil {
		return "", err
	}
	text, err = compose.AddMounts(text, p.mounts)
	if err != nil {
		return "", err
	}
	if p.value == "" {
		return withoutEnvLines(text, a.Prefix+"_LINKED"), nil
	}
	return WithEnvLines(text, a.Prefix+"_LINKED"), nil
}

// SetLinkedFolders starts the job that links exactly these folders and returns its id.
func (s *Service) SetLinkedFolders(ctx context.Context, actor, ip, id string, ids []string) (string, error) {
	a, err := linkedApp(id)
	if err != nil {
		return "", err
	}
	if _, ok := s.deploy.State(a.ID); !ok {
		return "", ErrNotInstalled
	}
	all, err := s.allFolders(ctx)
	if err != nil {
		return "", err
	}
	byID := map[string]folders.View{}
	for _, f := range all {
		byID[f.ID] = f
	}
	var chosen []folders.View
	seen := map[string]bool{}
	var missing []string
	for _, fid := range ids {
		f, ok := byID[fid]
		if !ok {
			return "", &Problem{"One of those folders is not known to Yard."}
		}
		if seen[fid] {
			continue
		}
		seen[fid] = true
		chosen = append(chosen, f)
		if !f.Available && f.DiskName != "" {
			missing = append(missing, f.DiskName)
		}
	}
	if len(missing) > 0 {
		return "", &diskguard.Error{Names: uniqueStrings(missing)}
	}
	before, err := s.currentLinked(a, all)
	if err != nil {
		return "", fmt.Errorf("read the linked folders of %s: %w", a.Name, err)
	}
	if len(chosen) > 0 && s.tooOld(a, a.LinkedSince) {
		return "", &TooOld{Message: fmt.Sprintf("Update %s first: this version cannot show linked folders (it needs %s or later).", a.Name, a.LinkedSince)}
	}
	plan, err := planLinked(a, chosen)
	if err != nil {
		return "", err
	}
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return "", err
	}
	if _, err := plan.apply(a, text); err != nil {
		return "", &Problem{"Yard cannot change Drift's settings safely: " + err.Error()}
	}
	beforeIDs := []string{}
	for _, l := range before {
		beforeIDs = append(beforeIDs, l.ID)
	}
	afterIDs := []string{}
	for _, f := range chosen {
		afterIDs = append(afterIDs, f.ID)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.linked", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID, "before": beforeIDs, "after": afterIDs}}); err != nil {
		return "", err
	}
	job, err := s.jobs.Start(actor, JobLinked, "app:"+a.ID, s.linkedJob(actor, a, plan))
	if err != nil {
		return "", fmt.Errorf("queue the linked folders of %s: %w", a.ID, err)
	}
	return job.ID, nil
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (s *Service) linkedJob(actor string, a App, plan linkedPlan) jobs.Func {
	name := a.Prefix + "_LINKED"
	return func(ctx context.Context, j *jobs.Job) error {
		j.Progress(10, "Changing the folders "+a.Name+" can see")
		text, err := s.deploy.ComposeText(a.ID)
		if err != nil {
			return err
		}
		next, err := plan.apply(a, text)
		if err != nil {
			return fmt.Errorf("change the settings of %s: %w", a.Name, err)
		}
		ch := deploy.Change{Compose: func(string) string { return next }}
		if plan.value == "" {
			ch.Remove = []string{name}
		} else {
			ch.Set = []deploy.EnvEntry{{Name: name, Value: plan.value}}
		}
		return s.deploy.Reconfigure(ctx, j, actor, a.ID, ch)
	}
}
