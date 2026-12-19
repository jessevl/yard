// @file rules.go
// @description The built-in alert rules: their stored thresholds, validation of edits, and the disk and memory conditions.
//
// The rules are seeded by migration 006 with the same keys and threshold names. A rule's for-duration is how long its
// condition must hold before the alert opens.
package alerts

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Rule keys.
const (
	RuleContainer = "container_unhealthy"
	RuleDisk      = "disk_usage"
	RuleMemory    = "memory_pressure"
	RuleSmart     = "smart_health"
	RuleUpdates   = "host_updates"
)

// RulesCollection and Collection are the collections migration 006 creates.
const (
	RulesCollection = "alert_rules"
	Collection      = "alerts"
)

// thresholdSpec describes one number a rule accepts.
type thresholdSpec struct {
	name     string
	min, max float64
}

// ruleSpecs lists each rule's name for people and the thresholds it accepts.
var ruleSpecs = map[string]struct {
	name       string
	thresholds []thresholdSpec
}{
	RuleContainer:    {"A container is unhealthy or keeps restarting", nil},
	RuleDisk:         {"A disk is filling up", []thresholdSpec{{"watchPercent", 1, 100}, {"failedPercent", 1, 100}}},
	RuleMemory:       {"Memory is under pressure", []thresholdSpec{{"psiSomePercent", 1, 100}, {"availablePercent", 0, 100}}},
	RuleSmart:        {"A disk reports SMART trouble", nil},
	RuleUpdates:      {"Updates or a restart are waiting", nil},
	RuleWaiting:      {"An app waits for a disk", nil},
	RuleBackupFailed: {"A backup failed", nil},
	RuleBackupMissed: {"A backup did not run on time", nil},
}

// ruleOrder is the order rules are listed in.
var ruleOrder = []string{RuleContainer, RuleDisk, RuleMemory, RuleSmart, RuleUpdates, RuleWaiting, RuleBackupFailed, RuleBackupMissed}

// Rule is one built-in rule with its current settings.
type Rule struct {
	Key        string             `json:"key"`
	Name       string             `json:"name"`
	Enabled    bool               `json:"enabled"`
	Thresholds map[string]float64 `json:"thresholds"`
	ForSeconds int                `json:"forSeconds"`
}

func (r Rule) forDuration() time.Duration { return time.Duration(r.ForSeconds) * time.Second }

func (r Rule) threshold(name string) float64 { return r.Thresholds[name] }

// loadRules reads every rule, keyed by rule key. A rule missing from the database counts as disabled.
func loadRules(app core.App) (map[string]Rule, error) {
	recs, err := app.FindAllRecords(RulesCollection)
	if err != nil {
		return nil, fmt.Errorf("read alert rules: %w", err)
	}
	out := make(map[string]Rule, len(recs))
	for _, rec := range recs {
		key := rec.GetString("key")
		spec, ok := ruleSpecs[key]
		if !ok {
			continue
		}
		r := Rule{Key: key, Name: spec.name, Enabled: rec.GetBool("enabled"), ForSeconds: rec.GetInt("forSeconds"), Thresholds: map[string]float64{}}
		raw, _ := json.Marshal(rec.Get("thresholds"))
		_ = json.Unmarshal(raw, &r.Thresholds)
		out[key] = r
	}
	return out, nil
}

// RuleEdit is one rule in a PUT /api/yard/alert-rules body. Missing fields keep their stored value.
type RuleEdit struct {
	Key        string             `json:"key"`
	Enabled    *bool              `json:"enabled"`
	Thresholds map[string]float64 `json:"thresholds"`
	ForSeconds *int               `json:"forSeconds"`
}

// apply validates the edit against r and returns the edited rule, or a message for the person.
func (e RuleEdit) apply(r Rule) (Rule, string) {
	spec := ruleSpecs[r.Key]
	if e.Enabled != nil {
		r.Enabled = *e.Enabled
	}
	if e.ForSeconds != nil {
		if *e.ForSeconds < 0 || *e.ForSeconds > 86400 {
			return r, fmt.Sprintf("%s: the duration must be 0 to 86400 seconds.", r.Key)
		}
		r.ForSeconds = *e.ForSeconds
	}
	next := make(map[string]float64, len(r.Thresholds))
	for k, v := range r.Thresholds {
		next[k] = v
	}
	for name, v := range e.Thresholds {
		var ts *thresholdSpec
		for i := range spec.thresholds {
			if spec.thresholds[i].name == name {
				ts = &spec.thresholds[i]
			}
		}
		if ts == nil {
			return r, fmt.Sprintf("%s has no threshold %q.", r.Key, name)
		}
		if math.IsNaN(v) || v < ts.min || v > ts.max {
			return r, fmt.Sprintf("%s: %s must be from %g to %g.", r.Key, name, ts.min, ts.max)
		}
		next[name] = v
	}
	if r.Key == RuleDisk && next["watchPercent"] >= next["failedPercent"] {
		return r, "disk_usage: the watch level must be below the failed level."
	}
	r.Thresholds = next
	return r, ""
}

func saveRule(app core.App, r Rule) error {
	rec, err := app.FindFirstRecordByData(RulesCollection, "key", r.Key)
	if err != nil {
		return fmt.Errorf("find rule %s: %w", r.Key, err)
	}
	rec.Set("enabled", r.Enabled)
	rec.Set("thresholds", r.Thresholds)
	rec.Set("forSeconds", r.ForSeconds)
	if err := app.Save(rec); err != nil {
		return fmt.Errorf("save rule %s: %w", r.Key, err)
	}
	return nil
}

// FSUsage is one mounted filesystem's size and use in bytes, from internal/metrics.
type FSUsage struct {
	Mount  string
	Device string
	Size   uint64
	Used   uint64
}

// MemSample is the host's memory in bytes and its pressure (PSI "some" avg10, a percentage), from internal/metrics.
type MemSample struct {
	Total     uint64
	Available uint64
	PSISome10 float64
}

// FilesystemSource reports the filesystems to watch. internal/metrics implements it.
type FilesystemSource interface {
	Filesystems() []FSUsage
}

// DiskIssue is one SMART finding about one disk, from internal/disks: Key is stable per disk and finding kind.
type DiskIssue struct {
	Key    string
	Level  string
	Title  string
	Detail string
	// Link is the UI path of the disk itself ("/storage?open=<serial>"), so the alert's button opens its panel; empty means /storage.
	Link string
}

// DiskHealthSource reports the open SMART findings. internal/disks implements it. An error leaves the rule
// unevaluated, so a failed read never counts as all clear.
type DiskHealthSource interface {
	DiskIssues() ([]DiskIssue, error)
}

// UpdateIssue is one open finding of host updates: security updates waiting, a restart needed, an app that did not come
// back after a Docker update. Key is stable per finding. Immediate skips the rule's for-duration.
type UpdateIssue struct {
	Key       string
	Level     string
	Title     string
	Detail    string
	Link      string
	Immediate bool
}

// UpdatesSource reports the open host-update findings. internal/hostupdates implements it. An error leaves the rule
// unevaluated, so a failed read never counts as all clear.
type UpdatesSource interface {
	UpdateIssues() ([]UpdateIssue, error)
}

// MemorySource reports the latest memory sample; a zero Total means no sample yet. internal/metrics implements it.
type MemorySource interface {
	Memory() MemSample
}

// diskCandidates opens an alert per filesystem over the watch or failed level.
func diskCandidates(r Rule, fss []FSUsage) []candidate {
	var out []candidate
	for _, fs := range fss {
		if fs.Size == 0 {
			continue
		}
		pct := float64(fs.Used) / float64(fs.Size) * 100
		level := ""
		switch {
		case pct > r.threshold("failedPercent"):
			level = LevelFailed
		case pct > r.threshold("watchPercent"):
			level = LevelWatch
		default:
			continue
		}
		dev := ""
		if fs.Device != "" {
			dev = " on " + fs.Device
		}
		out = append(out, candidate{
			rule: RuleDisk, key: "disk:" + fs.Mount, level: level, link: "/storage",
			title:  fmt.Sprintf("%s is %d%% full", fs.Mount, int(pct)),
			detail: fmt.Sprintf("%s of %s used%s.", humanBytes(fs.Used), humanBytes(fs.Size), dev),
		})
	}
	return out
}

// memoryCandidate is the memory alert, if the condition holds now (the for-duration is applied by the caller).
func memoryCandidate(r Rule, m MemSample) (candidate, bool) {
	if m.Total == 0 {
		return candidate{}, false
	}
	avail := float64(m.Available) / float64(m.Total) * 100
	c := candidate{rule: RuleMemory, key: "memory", level: LevelWatch, link: "/resources", title: "Memory is under pressure"}
	// Running out of memory is urgent at once; pressure only counts once it has lasted the rule's duration.
	switch {
	case avail < r.threshold("availablePercent"):
		c.detail = fmt.Sprintf("Only %s of %s (%.0f%%) is available.", humanBytes(m.Available), humanBytes(m.Total), avail)
		c.immediate = true
	case m.PSISome10 > r.threshold("psiSomePercent"):
		c.detail = fmt.Sprintf("Tasks waited on memory %.0f%% of the time over the last 10 seconds (PSI).", m.PSISome10)
	default:
		return candidate{}, false
	}
	return c, true
}

// humanBytes writes a size the way the UI does: 1.9 GB, 16 GB, 512 MB (decimal units, as disk makers use).
func humanBytes(n uint64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v >= 10 {
		return fmt.Sprintf("%.0f %cB", v, "kMGTP"[exp])
	}
	return fmt.Sprintf("%.1f %cB", v, "kMGTP"[exp])
}
