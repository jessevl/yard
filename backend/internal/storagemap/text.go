// @file text.go
// @description The plain sentences of the storage map: "If this disk failed" per disk and the one summary line. Pure functions of the parts and the time, with golden tests.
// Used by: map.go (Build).
package storagemap

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// IfLost says in one short paragraph what happens if the disk holding these parts is lost: what comes back from a
// backup (and from when), what is gone, and what is gone by the person's choice. A part with a backup that has run
// comes back even when the backup is stale or failing, from its newest success; one with no run yet is lost.
func IfLost(parts []Part, now time.Time) string {
	// Group by the time the person reads, keeping the disk's order within and between groups.
	byTime := make(map[string][]Part)
	var times []string
	var lost, chosen []Part
	for _, p := range parts {
		switch {
		case p.Kind == KindOther:
		case p.Backup.State == StateSkipped:
			chosen = append(chosen, p)
		case p.Backup.Last != nil && p.Backup.State != StateUncovered:
			when := backupWhen(*p.Backup.Last, now)
			if _, seen := byTime[when]; !seen {
				times = append(times, when)
			}
			byTime[when] = append(byTime[when], p)
		default:
			lost = append(lost, p)
		}
	}
	if len(times)+len(lost)+len(chosen) == 0 {
		return "Nothing Yard manages is on this disk."
	}
	var s []string
	for _, when := range times {
		back := byTime[when]
		s = append(s, fmt.Sprintf("%s %s from %s.", list(back, true), verb(back, "comes back", "come back"), when))
	}
	if len(lost) > 0 {
		s = append(s, fmt.Sprintf("%s %s lost.", list(lost, true), verb(lost, "is", "are")))
	}
	if len(chosen) > 0 {
		s = append(s, fmt.Sprintf("%s %s lost by your choice.", list(chosen, true), verb(chosen, "is", "are")))
	}
	return strings.Join(s, " ")
}

// backupWhen names the restore point: "last night's backup" for a run in the last 18 hours that started at night (22:00 to 06:00),
// otherwise "today's backup", "yesterday's backup" or "the backup from 3 days ago".
func backupWhen(last, now time.Time) string {
	last = last.In(now.Location())
	if h := last.Hour(); now.Sub(last) <= 18*time.Hour && (h >= 22 || h < 6) {
		return "last night's backup"
	}
	switch d := dayDiff(last, now); d {
	case 0:
		return "today's backup"
	case 1:
		return "yesterday's backup"
	default:
		return fmt.Sprintf("the backup from %d days ago", d)
	}
}

func dayDiff(a, b time.Time) int {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	da := time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC)
	db := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC)
	return int(db.Sub(da).Hours() / 24)
}

func verb(ps []Part, one, many string) string {
	if len(ps) == 1 && !ps[0].plural {
		return one
	}
	return many
}

// list joins the names: "A", "A and B", "A, B and C". The first letter is capitalised when asked.
func list(ps []Part, capital bool) string {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.who
	}
	return joinNames(names, capital)
}

func joinNames(names []string, capital bool) string {
	var s string
	switch len(names) {
	case 0:
		return ""
	case 1:
		s = names[0]
	default:
		s = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	if capital && s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}

var rank = map[string]int{StateCovered: 0, StateStale: 1, StateFailing: 2, StateUncovered: 3}

// summarize writes the one sentence and finds the worst state across every disk. A part that sits on two disks (an
// app with files on both) is named once.
func summarize(all []Part, now time.Time) Summary {
	worst := StateCovered
	seen := map[string]bool{}
	var bad, skipped []Part
	for _, p := range all {
		if p.Kind == KindOther {
			continue
		}
		key := p.Kind + ":" + p.Ref
		if seen[key] {
			continue
		}
		seen[key] = true
		if p.Backup.State == StateSkipped {
			skipped = append(skipped, p)
			continue
		}
		if r := rank[p.Backup.State]; r > 0 {
			bad = append(bad, p)
			if r > rank[worst] {
				worst = p.Backup.State
			}
		}
	}
	if len(bad) == 0 {
		s := "Everything that matters is backed up."
		if len(skipped) > 0 {
			s += fmt.Sprintf(" %s %s not, by your choice.", list(skipped, true), verb(skipped, "is", "are"))
		}
		return Summary{Sentence: s, Worst: worst}
	}
	var worse []Part
	for _, p := range bad {
		if p.Backup.State == worst {
			worse = append(worse, p)
		}
	}
	sort.SliceStable(worse, func(i, j int) bool { return size(worse[i]) > size(worse[j]) })
	return Summary{Sentence: problem(worst, worse, now), Worst: worst}
}

func problem(state string, ps []Part, now time.Time) string {
	if state == StateFailing {
		seen := map[string]bool{}
		var jobs []string
		for _, p := range ps {
			for _, j := range p.Backup.failing {
				if !seen[j] {
					seen[j] = true
					jobs = append(jobs, j)
				}
			}
		}
		sort.Strings(jobs)
		if len(jobs) == 1 {
			return fmt.Sprintf("The %s backup is failing.", jobs[0])
		}
		extra := ""
		if len(jobs) > 2 {
			extra = fmt.Sprintf(" and %d more", len(jobs)-2)
			jobs = jobs[:2]
		}
		return fmt.Sprintf("The %s backups%s are failing.", strings.Join(jobs, " and "), extra)
	}
	top := ps
	names := list(top, true)
	if len(ps) > 2 {
		top = ps[:2]
		names = joinCommaMore(top, len(ps)-2)
	}
	plural := len(ps) > 1 || ps[0].plural
	if state == StateUncovered {
		return fmt.Sprintf("%s %s not backed up.", names, pick(plural, "are", "is"))
	}
	// Stale: say how long since the oldest of the named parts was backed up.
	var oldest *time.Time
	for _, p := range top {
		if p.Backup.Last == nil {
			oldest = nil
			break
		}
		if oldest == nil || p.Backup.Last.Before(*oldest) {
			t := *p.Backup.Last
			oldest = &t
		}
	}
	have := pick(plural, "have", "has")
	if oldest == nil {
		return fmt.Sprintf("%s %s not been backed up yet.", names, have)
	}
	days := int(now.Sub(*oldest).Hours() / 24)
	if days < 1 {
		days = 1
	}
	return fmt.Sprintf("%s %s not been backed up for %d %s.", names, have, days, pick(days == 1, "day", "days"))
}

func joinCommaMore(top []Part, more int) string {
	return strings.ToUpper(top[0].who[:1]) + top[0].who[1:] + ", " + top[1].who + " and " + fmt.Sprint(more) + " more"
}

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
