// @file alerts.go
// @description The alerts engine: evaluates the built-in rules on a timer and on Docker health events, opens one alert per key, resolves it when the condition clears, and hands openings and resolutions to the notifier.
// Used by: internal/server (wiring); internal/activity through OnChange.
//
// Sources the engine doesn't own (filesystem use and memory, from internal/metrics) come in through small interfaces,
// so the packages build and test independently. A rule whose source is missing or failing is skipped, never taken as
// "all clear": a Docker hiccup must not resolve every container alert.
package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/notify"
)

// Levels: watch needs a look soon, failed needs a person now.
const (
	LevelWatch  = notify.LevelWatch
	LevelFailed = notify.LevelFailed
)

// Notifier sends notifications; *notify.Service implements it.
type Notifier interface {
	Enqueue(notify.Message)
}

// Options configure an Engine. Every source is optional; a rule without its source is not evaluated.
type Options struct {
	Docker      docker.Engine
	Filesystems FilesystemSource
	Memory      MemorySource
	// Health reports SMART findings per disk.
	Health DiskHealthSource
	// Updates reports waiting host updates, a needed restart and a failed Docker update.
	Updates UpdatesSource
	// Waiting lists apps that wait for a disk that is not mounted (waiting.go).
	Waiting WaitingSource
	// Backups lists failed and missed backups (backups.go).
	Backups  BackupSource
	Notifier Notifier
	// OnChange is called after an alert opens (opened true; also when it gets worse) or resolves (false).
	OnChange func(a Alert, opened bool)
	// Now is the clock; tests move it. Default time.Now.
	Now func() time.Time
	// PollEvery is how often rules are evaluated; default 15 s.
	PollEvery time.Duration
}

// Engine evaluates rules and keeps the alerts collection in step.
type Engine struct {
	app  core.App
	opts Options
	now  func() time.Time

	evalMu sync.Mutex // one evaluation at a time, so deduplication holds

	mu         sync.Mutex
	containers map[string]*tracked
	since      map[string]pending // when a disk or memory condition started, by alert key

	engineOld *UpdateIssue // the last answer of the engine version check; kept while the engine does not answer (evalMu)

	wake chan struct{}
}

type pending struct {
	rule string
	at   time.Time
}

// candidate is an alert a rule wants open right now.
type candidate struct {
	rule, key, level, title, detail, link string
	// immediate skips the rule's for-duration (memory nearly exhausted).
	immediate bool
}

// New returns an engine; call Run to evaluate in the background, or Evaluate to evaluate once.
func New(app core.App, opts Options) *Engine {
	e := &Engine{app: app, opts: opts, now: opts.Now, containers: map[string]*tracked{}, since: map[string]pending{}, wake: make(chan struct{}, 1)}
	if e.now == nil {
		e.now = time.Now
	}
	if e.opts.PollEvery <= 0 {
		e.opts.PollEvery = 15 * time.Second
	}
	return e
}

// Poke asks Run to evaluate now, after an event or a rule change.
func (e *Engine) Poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Run re-sends undelivered openings, then evaluates every PollEvery and when poked, until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	e.resendUndelivered()
	if e.opts.Docker != nil {
		go e.watchEvents(ctx)
	}
	t := time.NewTicker(e.opts.PollEvery)
	defer t.Stop()
	for {
		if err := e.Evaluate(ctx); err != nil && ctx.Err() == nil {
			e.app.Logger().Error("alerts: evaluation failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-e.wake:
		}
	}
}

// Evaluate checks every rule once and opens, updates or resolves alerts to match.
func (e *Engine) Evaluate(ctx context.Context) error {
	e.evalMu.Lock()
	defer e.evalMu.Unlock()
	rules, err := loadRules(e.app)
	if err != nil {
		return err
	}
	now := e.now()
	var cands []candidate
	evaluated := map[string]bool{}

	if r := rules[RuleContainer]; !r.Enabled {
		evaluated[RuleContainer] = true
	} else if e.opts.Docker != nil {
		list, err := e.opts.Docker.Containers(ctx)
		if err != nil {
			e.app.Logger().Warn("alerts: cannot list containers", "error", err)
		} else {
			e.observe(list, now)
			cands = append(cands, e.containerCandidates(r, now)...)
			evaluated[RuleContainer] = true
		}
	}
	if r := rules[RuleDisk]; !r.Enabled {
		evaluated[RuleDisk] = true
	} else if e.opts.Filesystems != nil {
		cands = append(cands, e.held(r, diskCandidates(r, e.opts.Filesystems.Filesystems()), now)...)
		evaluated[RuleDisk] = true
	}
	if r := rules[RuleMemory]; !r.Enabled {
		evaluated[RuleMemory] = true
	} else if e.opts.Memory != nil {
		var mem []candidate
		if c, ok := memoryCandidate(r, e.opts.Memory.Memory()); ok {
			mem = append(mem, c)
		}
		cands = append(cands, e.held(r, mem, now)...)
		evaluated[RuleMemory] = true
	}
	if r := rules[RuleSmart]; !r.Enabled {
		evaluated[RuleSmart] = true
	} else if e.opts.Health != nil {
		if issues, err := e.opts.Health.DiskIssues(); err != nil {
			e.app.Logger().Warn("alerts: cannot read disk health", "error", err)
		} else {
			for _, is := range issues {
				cands = append(cands, candidate{rule: RuleSmart, key: is.Key, level: is.Level, link: diskLink(is.Link), title: is.Title, detail: is.Detail})
			}
			evaluated[RuleSmart] = true
		}
	}
	if r := rules[RuleUpdates]; !r.Enabled {
		evaluated[RuleUpdates] = true
	} else if e.opts.Updates != nil || e.opts.Docker != nil {
		var issues []UpdateIssue
		var err error
		if e.opts.Updates != nil {
			issues, err = e.opts.Updates.UpdateIssues()
		}
		if err != nil {
			e.app.Logger().Warn("alerts: cannot read host updates", "error", err)
		} else {
			if is, ok := e.engineIssue(ctx); ok {
				issues = append(issues, is)
			}
			var upd []candidate
			for _, is := range issues {
				upd = append(upd, candidate{rule: RuleUpdates, key: is.Key, level: is.Level, link: is.Link, title: is.Title, detail: is.Detail, immediate: is.Immediate})
			}
			cands = append(cands, e.held(r, upd, now)...)
			evaluated[RuleUpdates] = true
		}
	}
	if r := rules[RuleWaiting]; !r.Enabled {
		evaluated[RuleWaiting] = true
	} else if e.opts.Waiting != nil {
		if apps, err := e.opts.Waiting.WaitingApps(ctx); err != nil {
			e.app.Logger().Warn("alerts: cannot read waiting apps", "error", err)
		} else {
			w := waitingCandidates(apps)
			// A waiting app whose restart policy keeps trying would also open "keeps restarting": one cause, one alert.
			cands = slices.DeleteFunc(cands, func(c candidate) bool {
				return c.rule == RuleContainer && slices.ContainsFunc(w, func(o candidate) bool { return o.link == c.link })
			})
			cands = append(cands, w...)
			evaluated[RuleWaiting] = true
		}
	}
	failed, missed := rules[RuleBackupFailed], rules[RuleBackupMissed]
	switch {
	case !failed.Enabled && !missed.Enabled:
		evaluated[RuleBackupFailed], evaluated[RuleBackupMissed] = true, true
	case e.opts.Backups != nil:
		if issues, err := e.opts.Backups.BackupIssues(ctx); err != nil {
			e.app.Logger().Warn("alerts: cannot read backups", "error", err)
		} else {
			cands = append(cands, backupCandidates(failed, missed, issues, now)...)
			evaluated[RuleBackupFailed], evaluated[RuleBackupMissed] = true, true
		}
	}
	return e.reconcile(cands, evaluated, now)
}

// engineIssue refuses a Docker engine older than Docker 25 (docker.CheckVersion): Yard speaks API 1.44. It is a visible
// alert, not a crash: Yard keeps running and says what to do. An engine that does not answer keeps the last answer.
func (e *Engine) engineIssue(ctx context.Context) (UpdateIssue, bool) {
	if e.opts.Docker == nil {
		return UpdateIssue{}, false
	}
	if v, err := e.opts.Docker.Version(ctx); err == nil {
		e.engineOld = nil
		if cerr := docker.CheckVersion(v); cerr != nil {
			e.engineOld = &UpdateIssue{Key: "docker:version", Level: LevelFailed, Link: "/host", Immediate: true,
				Title: "The Docker engine is too old", Detail: cerr.Error() + ". Update Docker on the server."}
		}
	}
	if e.engineOld == nil {
		return UpdateIssue{}, false
	}
	return *e.engineOld, true
}

// held keeps the candidates whose condition has lasted the rule's duration, and forgets conditions that cleared.
func (e *Engine) held(r Rule, cands []candidate, now time.Time) []candidate {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[string]bool{}
	var out []candidate
	for _, c := range cands {
		seen[c.key] = true
		p, ok := e.since[c.key]
		if !ok {
			p = pending{rule: r.Key, at: now}
			e.since[c.key] = p
		}
		if c.immediate || now.Sub(p.at) >= r.forDuration() {
			out = append(out, c)
		}
	}
	for key, p := range e.since {
		if p.rule == r.Key && !seen[key] {
			delete(e.since, key)
		}
	}
	return out
}

func (e *Engine) openRecords() (map[string]*core.Record, error) {
	var recs []*core.Record
	if err := e.app.RecordQuery(Collection).AndWhere(dbx.HashExp{"resolved": ""}).All(&recs); err != nil {
		return nil, fmt.Errorf("read open alerts: %w", err)
	}
	out := make(map[string]*core.Record, len(recs))
	for _, r := range recs {
		out[r.GetString("key")] = r
	}
	return out, nil
}

// reconcile opens what is wanted and not open, changes the level of what got better or worse, and resolves open
// alerts of evaluated rules that are no longer wanted.
func (e *Engine) reconcile(cands []candidate, evaluated map[string]bool, now time.Time) error {
	open, err := e.openRecords()
	if err != nil {
		return err
	}
	col, err := e.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return fmt.Errorf("alerts collection: %w", err)
	}
	var errs []error
	for _, c := range cands {
		rec, ok := open[c.key]
		if ok {
			delete(open, c.key)
			if rec.GetString("level") == c.level {
				continue
			}
			worse := c.level == LevelFailed
			rec.Set("level", c.level)
			rec.Set("title", c.title)
			rec.Set("detail", c.detail)
			if worse {
				// It needs a person again, so it returns to the attention strip.
				rec.Set("acked", "")
				rec.Set("ackedBy", "")
			}
			if err := e.app.Save(rec); err != nil {
				errs = append(errs, fmt.Errorf("update alert %s: %w", c.key, err))
				continue
			}
			e.changed(rec, "updated", worse)
			continue
		}
		rec = core.NewRecord(col)
		rec.Set("rule", c.rule)
		rec.Set("key", c.key)
		rec.Set("level", c.level)
		rec.Set("title", c.title)
		rec.Set("detail", c.detail)
		rec.Set("link", c.link)
		rec.Set("opened", now)
		if err := e.app.Save(rec); err != nil {
			errs = append(errs, fmt.Errorf("open alert %s: %w", c.key, err))
			continue
		}
		e.changed(rec, "opened", true)
	}
	for key, rec := range open {
		if !evaluated[rec.GetString("rule")] {
			continue
		}
		rec.Set("resolved", now)
		if err := e.app.Save(rec); err != nil {
			errs = append(errs, fmt.Errorf("resolve alert %s: %w", key, err))
			continue
		}
		e.changed(rec, "resolved", false)
	}
	return errors.Join(errs...)
}

// changed tells the UI (realtime), the activity feed (OnChange) and, for openings, escalations and resolutions, the
// notifier.
func (e *Engine) changed(rec *core.Record, action string, notifyOpened bool) {
	a := alertOf(rec)
	e.broadcast(action, a)
	resolved := action == "resolved"
	if (notifyOpened || resolved) && e.opts.OnChange != nil {
		e.opts.OnChange(a, !resolved)
	}
	if (notifyOpened || resolved) && e.opts.Notifier != nil {
		e.opts.Notifier.Enqueue(e.message(a, resolved))
	}
}

func (e *Engine) message(a Alert, resolved bool) notify.Message {
	m := notify.Message{Group: a.ID, Resolved: resolved, Level: a.Level, Title: a.Title, Detail: a.Detail, Link: a.Link}
	if !resolved {
		id := a.ID
		m.Delivered = func(at time.Time) { e.markNotified(id, at) }
	}
	return m
}

// markNotified records the first delivery of an alert's opening.
func (e *Engine) markNotified(id string, at time.Time) {
	rec, err := e.app.FindRecordById(Collection, id)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			e.app.Logger().Error("alerts: cannot mark notified", "alert", id, "error", err)
		}
		return
	}
	if !rec.GetDateTime("notified").IsZero() {
		return
	}
	rec.Set("notified", at)
	if err := e.app.Save(rec); err != nil {
		e.app.Logger().Error("alerts: cannot mark notified", "alert", id, "error", err)
		return
	}
	e.broadcast("updated", alertOf(rec))
}

// resendUndelivered queues the opening of every open alert no channel has delivered yet: the notify queue lives in
// memory, so a restart during a quiet time or a retry would otherwise lose it.
func (e *Engine) resendUndelivered() {
	if e.opts.Notifier == nil {
		return
	}
	var recs []*core.Record
	err := e.app.RecordQuery(Collection).AndWhere(dbx.HashExp{"resolved": "", "notified": ""}).OrderBy("opened ASC").All(&recs)
	if err != nil {
		e.app.Logger().Error("alerts: cannot read undelivered alerts", "error", err)
		return
	}
	for _, rec := range recs {
		e.opts.Notifier.Enqueue(e.message(alertOf(rec), false))
	}
}

// Alert is one alert as the API and OnChange see it. Zero times are unset.
type Alert struct {
	ID       string
	Rule     string
	Key      string
	Level    string
	Title    string
	Detail   string
	Link     string
	Opened   time.Time
	Resolved time.Time
	Notified time.Time
	Acked    time.Time
	AckedBy  string
}

func alertOf(rec *core.Record) Alert {
	return Alert{
		ID: rec.Id, Rule: rec.GetString("rule"), Key: rec.GetString("key"), Level: rec.GetString("level"),
		Title: rec.GetString("title"), Detail: rec.GetString("detail"), Link: rec.GetString("link"),
		Opened: rec.GetDateTime("opened").Time(), Resolved: rec.GetDateTime("resolved").Time(),
		Notified: rec.GetDateTime("notified").Time(), Acked: rec.GetDateTime("acked").Time(), AckedBy: rec.GetString("ackedBy"),
	}
}

// MarshalJSON writes times as RFC 3339 in UTC, and "" for unset ones (as the jobs API does).
func (a Alert) MarshalJSON() ([]byte, error) {
	ts := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	return json.Marshal(struct {
		ID       string `json:"id"`
		Rule     string `json:"rule"`
		Key      string `json:"key"`
		Level    string `json:"level"`
		Title    string `json:"title"`
		Detail   string `json:"detail"`
		Link     string `json:"link"`
		Opened   string `json:"opened"`
		Resolved string `json:"resolved"`
		Notified string `json:"notified"`
		Acked    string `json:"acked"`
		AckedBy  string `json:"ackedBy"`
	}{a.ID, a.Rule, a.Key, a.Level, a.Title, a.Detail, a.Link, ts(a.Opened), ts(a.Resolved), ts(a.Notified), ts(a.Acked), a.AckedBy})
}

func diskLink(l string) string {
	if l == "" {
		return "/storage"
	}
	return l
}
