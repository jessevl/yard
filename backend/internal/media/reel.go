// @file reel.go
// @description What the media stack does for the suite apps that join it (Reel) once they exist: hands over SABnzbd's address and key to a joining app that was installed before SABnzbd (its compose file gets the two variables and the app is recreated; Reel copies them into its settings while those are empty), and keeps downloads and library on one folder: a check that reads every app's /data source and a job that points the apps that differ at the folder the joining app uses. Installing in either order ends in the same place: SABnzbd with Reel's categories, the same /data in both containers, and Reel holding SABnzbd's address and key.
// Used by: setup.go, keys.go, api.go.
package media

import (
	"context"
	"fmt"
	"strings"

	"yard/internal/audit"
	"yard/internal/catalogue"
	"yard/internal/deploy"
	"yard/internal/jobs"
	"yard/internal/suite"
)

// JobFolders is the job that points the apps at one media folder.
const JobFolders = "media.folders"

// joiners are the installed suite apps that join the media stack.
func (s *Service) joiners() []suite.App {
	var out []suite.App
	for _, a := range suite.Apps {
		if a.Media && s.installed(a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// handSABnzbd gives every installed joining app SABnzbd's address and key when its compose file has no place for them
// (it was installed before SABnzbd: Yard then took the two lines out). An app that has them is left alone: it holds the
// key already, and the app copies a new one into its settings only while those are empty.
func (s *Service) handSABnzbd(ctx context.Context, j *jobs.Job, actor string) error {
	if !s.installed("sabnzbd") {
		return nil
	}
	key, err := s.key("sabnzbd")
	if err != nil || key == "" {
		return nil
	}
	url := fmt.Sprintf("http://sabnzbd:%d", catalogue.InternalPort("sabnzbd"))
	for _, a := range s.joiners() {
		text, err := s.o.Deploy.ComposeText(a.ID)
		if err != nil {
			return fmt.Errorf("read the compose file of %s: %w", a.Name, err)
		}
		urlVar, keyVar := a.SABnzbdVars()
		if strings.Contains(text, urlVar+":") && strings.Contains(text, keyVar+":") {
			continue
		}
		j.Logf("Giving %s SABnzbd's address and key.", a.Name)
		err = s.o.Deploy.Reconfigure(ctx, j, actor, a.ID, deploy.Change{
			Compose: func(t string) string { return suite.WithEnvLines(t, urlVar, keyVar) },
			Set:     []deploy.EnvEntry{{Name: urlVar, Value: url}, {Name: keyVar, Value: key, Secret: true}},
		})
		if err != nil {
			return fmt.Errorf("give %s SABnzbd's address and key: %s", a.Name, errText(err))
		}
	}
	return nil
}

// TreeUse is one app's /data folder.
type TreeUse struct {
	App  string `json:"app"`
	Name string `json:"name"`
	Path string `json:"path"`
	Disk string `json:"disk"`
}

// FolderCheck is where each installed app that uses the media tree keeps it, and a sentence when they differ.
type FolderCheck struct {
	Uses    []TreeUse `json:"uses"`
	Problem string    `json:"problem"`
}

func (s *Service) nameOf(id string) string {
	for _, a := range suite.Apps {
		if a.ID == id {
			return a.Name
		}
	}
	return catalogue.DisplayName(id)
}

// FolderCheck reads every installed app's /data source. When they are not all the same folder an import is a copy, not
// a hardlink, and downloads and library may sit on different disks.
func (s *Service) FolderCheck() FolderCheck {
	out := FolderCheck{Uses: []TreeUse{}}
	var distinct []string
	for _, id := range treeUsers() {
		if !s.installed(id) {
			continue
		}
		text, err := s.o.Deploy.ComposeText(id)
		if err != nil {
			continue
		}
		src := dataSource(text)
		if src == "" {
			continue
		}
		use := TreeUse{App: id, Name: s.nameOf(id), Path: src}
		if d := s.diskUnder(src); d != nil {
			use.Disk = d.Name
		}
		out.Uses = append(out.Uses, use)
		seen := false
		for _, p := range distinct {
			seen = seen || p == src
		}
		if !seen {
			distinct = append(distinct, src)
		}
	}
	if len(distinct) > 1 {
		var parts []string
		for _, u := range out.Uses {
			where := u.Path
			if u.Disk != "" {
				where += " on " + u.Disk
			}
			parts = append(parts, u.Name+" uses "+where)
		}
		out.Problem = strings.Join(parts, "; ") + ". They do not share one folder, so a finished download is copied into the library instead of moved. Use one folder for both."
	}
	return out
}

// replaceSource points a compose file's /data bind at another folder.
func replaceSource(text, from, to string) string {
	return strings.Replace(text, "source: "+from+"\n", "source: "+to+"\n", 1)
}

// MatchFolders starts the job that points every app that uses another folder at the one the joining app (Reel) uses, or
// else the first app's, and recreates it. Nothing is moved or deleted: the old folder keeps its files.
func (s *Service) MatchFolders(actor, ip string) (string, error) {
	chk := s.FolderCheck()
	if chk.Problem == "" {
		return "", &Problem{"The media apps already use one folder."}
	}
	target := chk.Uses[0].Path
	for _, u := range chk.Uses {
		for _, a := range suite.Apps {
			if a.Media && a.ID == u.App {
				target = u.Path
			}
		}
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "media.folders.match", Target: "media", IP: ip, Detail: map[string]any{"folder": target}}); err != nil {
		return "", err
	}
	job, err := s.o.Jobs.Start(actor, JobFolders, lane, func(ctx context.Context, j *jobs.Job) error {
		for _, u := range chk.Uses {
			if u.Path == target {
				continue
			}
			j.Logf("Pointing %s at %s.", u.Name, target)
			from := u.Path
			err := s.o.Deploy.Reconfigure(ctx, j, actor, u.App, deploy.Change{Compose: func(t string) string { return replaceSource(t, from, target) }})
			if err != nil {
				return fmt.Errorf("point %s at %s: %s", u.Name, target, errText(err))
			}
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("queue the folder match: %w", err)
	}
	return job.ID, nil
}
