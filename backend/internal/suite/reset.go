// @file reset.go
// @description "Reset the admin password" for every suite app: one job that adds the app's reset variables to its compose environment and sealed .env (<APP>_RESET_ADMIN_PASSWORD and <APP>_RESET_ADMIN_EMAIL), recreates the app so it applies the value at start, then takes the variables out again and recreates it once more. The password is entered once, sealed, masked in every log and never returned; it does not stay in the environment, because while it is set every start resets the password. An app older than its ResetSince release would ignore the variables, so Yard refuses with "update first" instead.
// Used by: api.go.
package suite

import (
	"context"
	"fmt"
	"strings"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/jobs"
	"yard/internal/updates"
)

// JobReset is the kind of the reset job.
const JobReset = "suite.reset"

// Default password bounds, for an app that sets none of its own (App.PasswordMin, App.PasswordMax). The maximum is in
// bytes: every suite app hashes with bcrypt, which ignores anything past 72 bytes.
const (
	minResetPassword = 8
	maxResetPassword = 72
)

// passwordBounds is the app's own range, so Yard never sends a password the app would refuse at start (Harbour asks
// for 10 characters and at most 71 bytes): a refused reset would only show in the app's log.
func passwordBounds(a App) (min, max int) {
	min, max = minResetPassword, maxResetPassword
	if a.PasswordMin > 0 {
		min = a.PasswordMin
	}
	if a.PasswordMax > 0 {
		max = a.PasswordMax
	}
	return min, max
}

// ErrNoReset is returned for an app that has no reset variable.
var ErrNoReset = fmt.Errorf("this app cannot be reset from Yard")

// TooOld is returned (409) when the running release predates the app's reset support.
type TooOld struct{ Message string }

// Error implements error.
func (t *TooOld) Error() string { return t.Message }

// ErrNotInstalled is returned when the app was never installed.
var ErrNotInstalled = fmt.Errorf("this app is not installed")

// withEnvLine adds `<name>: ${<name>}` as the first entry of the compose file's environment block, in the block's own
// indentation. A file without an environment block is returned unchanged (the deploy then fails visibly).
func withEnvLine(text, name string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "environment:" || i+1 >= len(lines) {
			continue
		}
		next := lines[i+1]
		indent := next[:len(next)-len(strings.TrimLeft(next, " "))]
		if indent == "" {
			continue
		}
		line := indent + name + ": ${" + name + "}"
		out := append([]string{}, lines[:i+1]...)
		out = append(out, line)
		return strings.Join(append(out, lines[i+1:]...), "\n")
	}
	return text
}

// WithEnvLines adds each variable, replacing any earlier copy, keeping the order of names.
func WithEnvLines(text string, names ...string) string {
	for _, n := range names {
		text = withoutEnvLine(text, n)
	}
	for i := len(names) - 1; i >= 0; i-- {
		text = withEnvLine(text, names[i])
	}
	return text
}

// withoutEnvLines takes the lines WithEnvLines added out again.
func withoutEnvLines(text string, names ...string) string {
	for _, n := range names {
		text = withoutEnvLine(text, n)
	}
	return text
}

// imageTag returns the tag of the first `image: <repo>:<tag>` line of a compose file.
func imageTag(text, repo string) (string, bool) {
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "image:"); ok {
			v = strings.TrimLeft(strings.TrimSpace(v), `"'`)
			rest, ok := strings.CutPrefix(v, repo+":")
			if !ok {
				continue
			}
			rest = strings.TrimSpace(rest)
			if i := strings.IndexAny(rest, "@ #\"'"); i >= 0 {
				rest = rest[:i]
			}
			return rest, rest != ""
		}
	}
	return "", false
}

// checkResetSupport refuses when the release the compose file runs is older than ResetSince. A tag that is not a
// version (latest, a digest) is let through: Yard cannot tell, and the app is the newest it has.
func (s *Service) checkResetSupport(a App) error {
	if a.ResetSince == "" {
		return nil
	}
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return fmt.Errorf("read the version of %s: %w", a.Name, err)
	}
	tag, ok := imageTag(text, s.repo(a))
	if !ok {
		return nil
	}
	have, ok := updates.ParseVersion(tag)
	need, ok2 := updates.ParseVersion(a.ResetSince)
	if !ok || !ok2 || have.Compare(need) >= 0 {
		return nil
	}
	return &TooOld{Message: fmt.Sprintf("Update %s to %s or later first: older versions ignore the reset.", a.Name, a.ResetSince)}
}

// withoutEnvLine takes the line withEnvLine added out again.
func withoutEnvLine(text, name string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == name+": ${"+name+"}" {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// validPassword checks a recovery password against the app's rules.
func validPassword(a App, p string) *Problem {
	min, max := passwordBounds(a)
	switch {
	case len([]rune(p)) < min:
		return &Problem{fmt.Sprintf("Give %s a password of at least %d characters.", a.Name, min)}
	case len(p) > max:
		return &Problem{fmt.Sprintf("That password is too long for %s: at most %d bytes (fewer with accented letters or emoji).", a.Name, max)}
	case strings.ContainsAny(p, "\x00\r\n"):
		return &Problem{"The password cannot contain a line break."}
	}
	return nil
}

// ResetPassword starts the reset job and returns its id.
func (s *Service) ResetPassword(actor, ip, id, password string) (string, error) {
	a, ok := Find(id)
	if !ok {
		return "", ErrUnknown
	}
	if a.EnvReset == "" {
		return "", ErrNoReset
	}
	if _, exists := s.deploy.State(a.ID); !exists {
		return "", ErrNotInstalled
	}
	if p := validPassword(a, password); p != nil {
		return "", p
	}
	if err := s.checkResetSupport(a); err != nil {
		return "", err
	}
	// The detail names the app only: never the value.
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.reset-password", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID}}); err != nil {
		return "", err
	}
	job, err := s.jobs.Start(actor, JobReset, "app:"+a.ID, s.resetJob(actor, a, password))
	if err != nil {
		return "", fmt.Errorf("queue reset of %s: %w", a.ID, err)
	}
	return job.ID, nil
}

// resetVars are the variables the job sets: the password (secret) and, when the app takes one and Yard knows the
// admin's address, that address as a plain value.
func (s *Service) resetVars(a App, password string) (names []string, set []deploy.EnvEntry) {
	names = []string{a.EnvReset}
	set = []deploy.EnvEntry{{Name: a.EnvReset, Value: password, Secret: true}}
	if a.EnvResetEmail != "" {
		if body, ok := s.claimBody(a.ID); ok && body.Admin.Email != "" {
			names = append(names, a.EnvResetEmail)
			set = append(set, deploy.EnvEntry{Name: a.EnvResetEmail, Value: body.Admin.Email})
		}
	}
	return names, set
}

// resetNames are every variable the job may have added.
func resetNames(a App) []string {
	if a.EnvResetEmail == "" {
		return []string{a.EnvReset}
	}
	return []string{a.EnvReset, a.EnvResetEmail}
}

func (s *Service) resetJob(actor string, a App, password string) jobs.Func {
	names, entries := s.resetVars(a, password)
	return func(ctx context.Context, j *jobs.Job) error {
		j.Progress(10, "Giving "+a.Name+" the new password")
		set := deploy.Change{
			Compose: func(t string) string { return WithEnvLines(t, names...) },
			Set:     entries,
		}
		if err := s.deploy.Reconfigure(ctx, j, actor, a.ID, set); err != nil {
			// Do not leave the value behind after a failed start.
			s.takeOut(ctx, j, actor, a)
			return err
		}
		j.Progress(70, "Taking the password out of the settings again")
		if err := s.takeOutErr(ctx, j, actor, a); err != nil {
			return fmt.Errorf("the password was applied, but it could not be removed from %s's settings: %w", a.Name, err)
		}
		j.Logf("%s has the new password. It is not kept in its settings.", a.Name)
		return nil
	}
}

func (s *Service) takeOutErr(ctx context.Context, j *jobs.Job, actor string, a App) error {
	names := resetNames(a)
	return s.deploy.Reconfigure(ctx, j, actor, a.ID, deploy.Change{
		Compose: func(t string) string { return withoutEnvLines(t, names...) },
		Remove:  names,
	})
}

func (s *Service) takeOut(ctx context.Context, j *jobs.Job, actor string, a App) {
	if err := s.takeOutErr(ctx, j, actor, a); err != nil {
		j.Logf("Could not remove the password from %s's settings: %s", a.Name, err)
	}
}
