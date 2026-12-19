// @file join.go
// @description The media stack as the suite apps that join it see it (suite.MediaStack: Reel). Join makes sure of what a media app gets at setup, in the same way: the yardshare account, the media-stack folder (the one in use, else made on the Files disk) and the yard-media network; and hands over SABnzbd's address on that network and its key, opened from the seal, when Yard installed SABnzbd. Nothing is changed inside SABnzbd: the joining app holds the key (reel.go hands it over when the joining app came first).
// Used by: internal/suite (through suite.MediaStack), internal/server (wiring).
package media

import (
	"context"
	"errors"
	"fmt"

	"yard/internal/catalogue"
	"yard/internal/suite"
)

// treeUsers are the apps whose /data bind is the media tree: the media apps, then the suite apps that join them.
func treeUsers() []string {
	out := append([]string{}, catalogue.MediaIDs...)
	for _, a := range suite.Apps {
		if a.Media {
			out = append(out, a.ID)
		}
	}
	return out
}

// Root implements suite.MediaStack: the media-stack folder in use, or "".
func (s *Service) Root() string { return s.existingBase() }

// Join implements suite.MediaStack.
func (s *Service) Join(ctx context.Context, actor, filesDisk string) (suite.MediaJoin, error) {
	owner, err := s.ensureOwner(ctx, actor)
	if err != nil {
		return suite.MediaJoin{}, err
	}
	base, _, err := s.tree(actor, filesDisk, owner)
	if err != nil {
		var p *Problem
		if errors.As(err, &p) {
			return suite.MediaJoin{}, &suite.Problem{Message: p.Message}
		}
		return suite.MediaJoin{}, err
	}
	if err := s.ensureNetwork(ctx); err != nil {
		return suite.MediaJoin{}, err
	}
	j := suite.MediaJoin{Root: base, UID: owner.UID, GID: owner.GID}
	if s.installed("sabnzbd") {
		// Without a key Yard holds (an install that failed before it was made) the app asks in its own settings.
		if key, err := s.key("sabnzbd"); err == nil && key != "" {
			j.SABnzbdURL = fmt.Sprintf("http://sabnzbd:%d", catalogue.InternalPort("sabnzbd"))
			j.SABnzbdKey = key
		}
	}
	return j, nil
}
