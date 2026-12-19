// @file media.go
// @description A suite app that joins the media stack (App.Media: Reel). At install it gets what the media apps get: the media-stack tree as /data (a long-syntax bind with bind.create_host_path false, so a missing disk stops it), yardshare's ids as PUID and PGID, and the yard-media network; and, when Yard installed SABnzbd, SABnzbd's address on that network and its key. Without SABnzbd the two SABnzbd lines are taken out of the compose file, so the app starts with them unset and asks in its own settings. The media stack itself is reached through the MediaStack interface (internal/media implements it), so this package never imports it.
// Used by: install.go, placement.go, internal/server (wiring).
package suite

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"yard/internal/compose"
	"yard/internal/deploy"
	"yard/internal/disks"
)

// MediaJoin is what an app that joins the media stack is given at install.
type MediaJoin struct {
	// Root is the host path of the media-stack folder, mounted as /data.
	Root string
	// UID and GID are the yardshare account's ids.
	UID, GID int
	// SABnzbdURL and SABnzbdKey are SABnzbd's address on the yard-media network and its API key, both empty when Yard
	// did not install SABnzbd.
	SABnzbdURL string
	SABnzbdKey string
}

// MediaStack is the media stack as a joining suite app needs it; *media.Service satisfies it.
type MediaStack interface {
	// Join makes sure the yardshare account, the media-stack folder and the yard-media network exist, making them as
	// the media setup does when they are not there yet (on filesDisk, or the disk Yard would pick), and answers what
	// the app is given. A choice the person can fix comes back as a *Problem.
	Join(ctx context.Context, actor, filesDisk string) (MediaJoin, error)
	// Root is the media-stack folder the media apps (and joining apps) already use, or "" when there is none yet.
	Root() string
}

// Variables of a joining app's compose file (Reel's deploy/yard.yml).
const (
	mediaRootVar = "MEDIA_ROOT"
	mediaDataDir = "/data"
)

// SABnzbdVars are the app's SABnzbd variables: <PREFIX>_SABNZBD_URL and <PREFIX>_SABNZBD_API_KEY.
func (a App) SABnzbdVars() (url, key string) {
	return a.Prefix + "_SABNZBD_URL", a.Prefix + "_SABNZBD_API_KEY"
}

// SetMedia hands the service the media stack once it exists (the media service is made after this one).
func (s *Service) SetMedia(m MediaStack) { s.opts.Media = m }

// joinMedia fills a joining app's compose file and variables. Without a media stack (no media service) it refuses
// with a sentence: the app cannot run without the tree.
func (s *Service) joinMedia(ctx context.Context, actor string, a App, text string, req InstallRequest) (string, []deploy.EnvEntry, MediaJoin, error) {
	if s.opts.Media == nil {
		return "", nil, MediaJoin{}, &Problem{a.Name + " needs the media folders, and Yard cannot make them here."}
	}
	j, err := s.opts.Media.Join(ctx, actor, req.FilesDisk)
	if err != nil {
		return "", nil, MediaJoin{}, err
	}
	text, env, err := mediaCompose(a, text, j)
	return text, env, j, err
}

// mediaCompose is the pure part of joinMedia: the compose file with the tree's bind written in place of
// ${MEDIA_ROOT}:/data (long syntax, create_host_path false, as every bind Yard writes onto a Files disk) and the
// SABnzbd lines taken out when there is no SABnzbd, and the variables to write into .env.
func mediaCompose(a App, text string, j MediaJoin) (string, []deploy.EnvEntry, error) {
	if j.Root == "" {
		return "", nil, fmt.Errorf("no media folder for %s", a.Name)
	}
	if !strings.Contains(text, "- ${"+mediaRootVar+"}:"+mediaDataDir+"\n") {
		return "", nil, fmt.Errorf("the bundled file of %s does not mount ${%s} as %s", a.Name, mediaRootVar, mediaDataDir)
	}
	out, err := compose.AddMounts(text, []compose.Mount{{Service: a.ID, Target: mediaDataDir, Source: j.Root}})
	if err != nil {
		return "", nil, fmt.Errorf("mount the media folder into %s: %w", a.Name, err)
	}
	env := []deploy.EnvEntry{
		{Name: "PUID", Value: strconv.Itoa(j.UID)},
		{Name: "PGID", Value: strconv.Itoa(j.GID)},
	}
	urlVar, keyVar := a.SABnzbdVars()
	if j.SABnzbdURL != "" && j.SABnzbdKey != "" {
		env = append(env, deploy.EnvEntry{Name: urlVar, Value: j.SABnzbdURL}, deploy.EnvEntry{Name: keyVar, Value: j.SABnzbdKey, Secret: true})
	} else {
		// An empty variable is one Yard's analysis refuses as missing, so the lines go: the app reads them as unset.
		out = withoutEnvLines(out, urlVar, keyVar)
		if strings.Contains(out, urlVar) || strings.Contains(out, keyVar) {
			return "", nil, fmt.Errorf("the bundled file of %s names its SABnzbd variables in a way Yard cannot take out", a.Name)
		}
	}
	return out, env, nil
}

// mediaFilesDisk is the disk of a joining app's files, the media tree: for an installed app the source of its /data
// bind, else the tree the media apps already use, else the Files disk an install would make it on.
func (s *Service) mediaFilesDisk(a App, files *disks.Place) *Disk {
	if _, installed := s.deploy.State(a.ID); installed {
		text, err := s.deploy.ComposeText(a.ID)
		if err != nil {
			return nil
		}
		an := compose.Analyze(context.Background(), text, compose.Options{Slug: a.ID})
		for _, fo := range an.Folders {
			if !fo.InApp && slices.Contains(fo.Targets, mediaDataDir) {
				return s.diskUnder(fo.Path)
			}
		}
		return nil
	}
	if s.opts.Media != nil {
		if root := s.opts.Media.Root(); root != "" {
			return s.diskUnder(root)
		}
	}
	return diskOf(files)
}
