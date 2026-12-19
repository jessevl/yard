// @file push.go
// @description Yard's side of the push (docs/api/suite-accounts.md): the loopback calls GET /api/suite/roles, GET /api/suite/people, PUT /api/suite/people/{sub} and DELETE /api/suite/people/{sub}?data=keep|delete, each with `Authorization: Suite <push key hex>` through the same loopback-only client as the setup claim. Pushes run in the background, one app at a time; a push that fails leaves the person "not sent yet" for that app (kept in memory and shown by the matrix) until a later reconcile lands it. An app that answers 404 predates the contract: Yard shows "Update <app> to manage its people from Yard" and does not retry it until the app was deployed again. Reconcile is the full pass: read the app's people, PUT everyone with access, PUT enabled:false for linked people without.
// Used by: matrix.go, api.go, internal/server (hooks, start, retry loop).
package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/jessevl/frameer/go/suitetoken"
)

const (
	maxPeopleResponse = 256 << 10
	// RetryInterval is how often a push that did not land is tried again.
	RetryInterval = 10 * time.Minute
)

// Delivery is what Yard knows about one person in one app.
type Delivery struct {
	// State is "ok", "pending" (not sent yet) or "unsupported" (the app predates the contract).
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// pushState is the in-memory delivery book.
type pushState struct {
	mu          sync.Mutex
	pending     map[string]string // person|app -> why
	unsupported map[string]bool   // app
	roles       map[string]map[string]string
	// The gate's config push (config.go): what each app last accepted, which are waiting, which predate the route.
	configSent        map[string]string
	configPending     map[string]string
	configUnsupported map[string]bool
	appLock           map[string]*sync.Mutex
	wg                sync.WaitGroup
}

func newPushState() *pushState {
	return &pushState{pending: map[string]string{}, unsupported: map[string]bool{}, roles: map[string]map[string]string{},
		configSent: map[string]string{}, configPending: map[string]string{}, configUnsupported: map[string]bool{}, appLock: map[string]*sync.Mutex{}}
}

func (p *pushState) lock(app string) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.appLock[app] == nil {
		p.appLock[app] = &sync.Mutex{}
	}
	return p.appLock[app]
}

func (p *pushState) mark(person, app, why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending[person+"|"+app] = why
}

func (p *pushState) clear(person, app string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pending, person+"|"+app)
}

// DeliveryOf is the state of one person in one app.
func (s *Service) DeliveryOf(person, app string) Delivery {
	p := s.push
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unsupported[app] {
		return Delivery{State: "unsupported", Message: "Update to manage its people from Yard"}
	}
	if why, ok := p.pending[person+"|"+app]; ok {
		return Delivery{State: "pending", Message: why}
	}
	return Delivery{State: "ok"}
}

// Flush waits for the pushes in flight (tests, and a clean shutdown).
func (s *Service) Flush() { s.push.wg.Wait() }

// background runs fn after the request, serialised per app.
func (s *Service) background(app string, fn func(ctx context.Context)) {
	s.push.wg.Add(1)
	go func() {
		defer s.push.wg.Done()
		l := s.push.lock(app)
		l.Lock()
		defer l.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		fn(ctx)
	}()
}

// errUnsupported marks an app that answered 404: it predates the contract (or is standalone).
var errUnsupported = errors.New("the app predates the suite accounts contract")

// call makes one loopback call to the app's suite routes and returns the status and the body.
func (s *Service) call(ctx context.Context, a App, method, path string, body any, limit int64) (int, []byte, error) {
	secret, err := s.deploy.Secret(a.ID, a.suiteSecretVar())
	if err != nil {
		return 0, nil, fmt.Errorf("%s has no suite secret yet", a.Name)
	}
	keys, err := suitetoken.Derive(secret)
	if err != nil {
		return 0, nil, err
	}
	key := keys.Push
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", s.port(a), path), rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Suite "+key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := loopbackClient().Do(req)
	if err != nil {
		// Never wrap the transport error: it carries the address and nothing may carry the key.
		return 0, nil, fmt.Errorf("%s did not answer", a.Name)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, limit))
	if res.StatusCode == http.StatusNotFound {
		return res.StatusCode, raw, errUnsupported
	}
	return res.StatusCode, raw, nil
}

func messageOf(raw []byte, status int) string {
	var e struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &e)
	m := strings.TrimSpace(e.Message)
	if len(m) > 160 {
		m = m[:160]
	}
	if m == "" {
		return fmt.Sprintf("%s answered %d", "The app", status)
	}
	return m
}

// Roles reads and caches the app's role descriptions; the cache answers when the app does not.
func (s *Service) Roles(ctx context.Context, a App) map[string]string {
	p := s.push
	status, raw, err := s.call(ctx, a, http.MethodGet, "/api/suite/roles", nil, 4<<10)
	if err == nil && status == http.StatusOK {
		var out struct {
			Roles map[string]string `json:"roles"`
		}
		if json.Unmarshal(raw, &out) == nil {
			for k, v := range out.Roles {
				if len(v) > 80 {
					out.Roles[k] = v[:80]
				}
			}
			p.mu.Lock()
			p.roles[a.ID] = out.Roles
			p.mu.Unlock()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.roles[a.ID]
}

// personBody is the PUT body of one person.
// personName is what a person is called to the apps: the name, or the Linux name when none was given (the API allows
// a person without one, and every app needs 1 to 80 characters).
func personName(p *core.Record) string {
	if n := strings.TrimSpace(p.GetString("name")); n != "" {
		return n
	}
	return p.GetString("linuxName")
}

func personBody(p *core.Record, role string) map[string]any {
	return map[string]any{"name": personName(p), "email": p.GetString("email"), "role": role, "enabled": role != ""}
}

// putPerson sends one person. role "" sends enabled:false with the role they had (member when unknown).
func (s *Service) putPerson(ctx context.Context, a App, p *core.Record, role string) error {
	send := role
	if send == "" {
		send = RoleMember
	}
	if p.GetString("email") == "" {
		return errors.New("The person has no e-mail address")
	}
	body := personBody(p, send)
	body["enabled"] = role != ""
	status, raw, err := s.call(ctx, a, http.MethodPut, "/api/suite/people/"+url.PathEscape(p.Id), body, 4<<10)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return errors.New(messageOf(raw, status))
	}
	return nil
}

// settle records the outcome of a push for person in app.
func (s *Service) settle(app, person string, err error) {
	switch {
	case err == nil:
		s.push.clear(person, app)
	case errors.Is(err, errUnsupported):
		s.push.mu.Lock()
		s.push.unsupported[app] = true
		s.push.mu.Unlock()
	default:
		s.push.mark(person, app, err.Error())
		s.app.Logger().Warn("suite push", "app", app, "person", person, "error", err)
	}
}

// pushPerson pushes one person to one app in the background. A person without access is sent as disabled only when
// disable is true (they had access until this change); otherwise nothing is sent.
func (s *Service) pushPerson(a App, personID string, disable bool) {
	s.push.mu.Lock()
	skip := s.push.unsupported[a.ID]
	s.push.mu.Unlock()
	if skip {
		return
	}
	s.push.mark(personID, a.ID, "Not sent yet")
	s.background(a.ID, func(ctx context.Context) {
		p, err := s.app.FindRecordById("users", personID)
		if err != nil {
			s.push.clear(personID, a.ID)
			return
		}
		role := s.RoleOf(p, a.ID)
		if role == "" && !disable {
			s.push.clear(personID, a.ID)
			return
		}
		s.settle(a.ID, personID, s.putPerson(ctx, a, p, role))
	})
}

// PersonChanged pushes a person's changed name or e-mail to every installed app they have.
func (s *Service) PersonChanged(personID string) {
	p, err := s.app.FindRecordById("users", personID)
	if err != nil {
		return
	}
	for _, a := range s.installedApps() {
		if s.RoleOf(p, a.ID) != "" {
			s.pushPerson(a, personID, false)
		}
	}
}

// PersonRemoved removes the person from every installed app; data says per app "keep" or "delete" (default keep).
func (s *Service) PersonRemoved(personID string, data map[string]string) {
	for _, a := range s.installedApps() {
		mode := "keep"
		if data[a.ID] == "delete" {
			mode = "delete"
		}
		s.push.mark(personID, a.ID, "Not sent yet")
		s.background(a.ID, func(ctx context.Context) {
			status, raw, err := s.call(ctx, a, http.MethodDelete, "/api/suite/people/"+url.PathEscape(personID)+"?data="+mode, nil, 4<<10)
			if err == nil && status != http.StatusOK && status != http.StatusNoContent {
				err = errors.New(messageOf(raw, status))
			}
			s.settle(a.ID, personID, err)
			if err == nil || errors.Is(err, errUnsupported) {
				s.push.clear(personID, a.ID)
			}
		})
	}
}

// ReconcileApp is the full pass for one app, in the background: it is what runs after an install or update, at start and
// by the retry loop. An app that was marked unsupported is asked again (it may have been updated).
func (s *Service) ReconcileApp(a App) {
	s.background(a.ID, func(ctx context.Context) { s.reconcile(ctx, a) })
}

func (s *Service) reconcile(ctx context.Context, a App) {
	if st, ok := s.deploy.State(a.ID); !ok || st != "deployed" {
		return
	}
	s.ensureOwnerRows()
	status, raw, err := s.call(ctx, a, http.MethodGet, "/api/suite/people", nil, maxPeopleResponse)
	if errors.Is(err, errUnsupported) {
		s.push.mu.Lock()
		s.push.unsupported[a.ID] = true
		s.push.mu.Unlock()
		return
	}
	if err == nil && status != http.StatusOK {
		err = errors.New(messageOf(raw, status))
	}
	people, perr := s.app.FindRecordsByFilter("users", "", "created", 0, 0)
	if err != nil {
		s.app.Logger().Warn("suite reconcile", "app", a.ID, "error", err)
		s.markConfigPending(a)
		if perr == nil {
			for _, p := range people {
				if s.RoleOf(p, a.ID) != "" {
					s.push.mark(p.Id, a.ID, "Not sent yet")
				}
			}
		}
		return
	}
	s.push.mu.Lock()
	delete(s.push.unsupported, a.ID)
	s.push.mu.Unlock()
	if perr != nil {
		return
	}
	var theirs struct {
		People []struct {
			Sub     *string `json:"sub"`
			Enabled bool    `json:"enabled"`
		} `json:"people"`
	}
	_ = json.Unmarshal(raw, &theirs)
	enabled := map[string]bool{}
	for _, t := range theirs.People {
		if t.Sub != nil {
			enabled[*t.Sub] = t.Enabled
		}
	}
	s.Roles(ctx, a)
	// The gate's config rides along: asked again of an app that predates it, since the app may have been updated.
	s.push.mu.Lock()
	delete(s.push.configUnsupported, a.ID)
	s.push.mu.Unlock()
	s.pushConfigNow(ctx, a)
	for _, p := range people {
		role := s.RoleOf(p, a.ID)
		if role == "" {
			if on, linked := enabled[p.Id]; linked && on {
				s.settle(a.ID, p.Id, s.putPerson(ctx, a, p, ""))
			} else {
				s.push.clear(p.Id, a.ID)
			}
			continue
		}
		s.settle(a.ID, p.Id, s.putPerson(ctx, a, p, role))
	}
}

// ReconcileAll reconciles every installed app (Yard's start).
func (s *Service) ReconcileAll() {
	for _, a := range s.installedApps() {
		s.ReconcileApp(a)
	}
}

// RunRetry reconciles the apps that still have people "not sent yet" every RetryInterval, until ctx ends. Apps marked
// unsupported are left alone: only a new deploy asks them again.
func (s *Service) RunRetry(ctx context.Context) {
	t := time.NewTicker(RetryInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.RetryPending()
		}
	}
}

// RetryPending is one round of the retry loop.
func (s *Service) RetryPending() {
	s.push.mu.Lock()
	apps := map[string]bool{}
	for k := range s.push.pending {
		if i := strings.LastIndex(k, "|"); i >= 0 && !s.push.unsupported[k[i+1:]] {
			apps[k[i+1:]] = true
		}
	}
	for app := range s.push.configPending {
		apps[app] = true
	}
	s.push.mu.Unlock()
	for _, a := range s.installedApps() {
		if apps[a.ID] {
			s.ReconcileApp(a)
		}
	}
}
