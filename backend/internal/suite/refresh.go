// @file refresh.go
// @description "Get a new setup link": while the app's claim is open, the claim call can be repeated with the same body and answers a fresh link. Yard keeps the sealed setup token for this, and the body in memory; after a restart the body is read back from the install's audit entry (names and an address, never a secret). The first 409 from the app marks the claim spent and Yard stops asking.
// Used by: api.go, install.go.
package suite

import (
	"encoding/json"
	"errors"
	"fmt"

	"yard/internal/audit"
	"yard/internal/deploy"
)

// ErrSpent is returned when the app already reported the claim spent.
var ErrSpent = errors.New("the setup of this app is finished")

// claimBody returns the body of the first claim: from memory, else from the install's audit entry.
func (s *Service) claimBody(id string) (claimRequest, bool) {
	s.mu.Lock()
	b, ok := s.bodies[id]
	s.mu.Unlock()
	if ok {
		return b, true
	}
	page, err := audit.List(s.app, audit.Query{Limit: 1, Action: "suite.install", Target: "app:" + id})
	if err != nil || len(page.Items) == 0 {
		return claimRequest{}, false
	}
	raw, err := json.Marshal(page.Items[0].Get("detail"))
	if err != nil {
		return claimRequest{}, false
	}
	var body claimRequest
	if json.Unmarshal(raw, &body) != nil || body.Admin.Email == "" {
		return claimRequest{}, false
	}
	return body, true
}

// RefreshClaim queues the claim job again and returns its id.
func (s *Service) RefreshClaim(actor, ip, id string) (string, error) {
	a, ok := Find(id)
	if !ok {
		return "", ErrUnknown
	}
	if state, exists := s.deploy.State(a.ID); !exists || state != deploy.StateDeployed {
		return "", ErrNotInstalled
	}
	s.mu.Lock()
	c := s.claims[a.ID]
	s.mu.Unlock()
	if c != nil && c.status == "spent" {
		return "", ErrSpent
	}
	body, ok := s.claimBody(a.ID)
	if !ok {
		return "", ErrNotInstalled
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.refresh", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID}}); err != nil {
		return "", err
	}
	s.setClaim(a.ID, &claimState{status: "pending"})
	job, err := s.jobs.Start(actor, JobClaim, "app:"+a.ID, s.claimJob(a, body, ""))
	if err != nil {
		s.setClaim(a.ID, &claimState{status: "failed"})
		return "", fmt.Errorf("queue claim of %s: %w", a.ID, err)
	}
	return job.ID, nil
}
