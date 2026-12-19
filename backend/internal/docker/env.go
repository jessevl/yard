// @file env.go
// @description A container's environment as Yard keeps it: secret-looking values are dropped while the JSON is decoded.
// Used by: internal/docker (ContainerConfig.Env), internal/fakehost, internal/apps (container inspect).
//
// Masking happens in the decoder, not in the handler that shows the variables, so no Yard type ever holds an app's
// secret: nothing re-encoded, logged or cached later can leak it.
package docker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// EnvVar is one environment variable. Masked is true when Value was removed (a secret-looking name) or had a
// password cut out of it (a URL with credentials).
type EnvVar struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Masked bool   `json:"masked,omitempty"`
}

// Env is a container's environment, masked. It decodes from the engine's ["NAME=value", …] list.
type Env []EnvVar

// secretWords mark a variable as secret when its name contains one of them, in any case. PASS also covers PASSWORD
// and PASSWD; over-masking (MONKEY) costs a person a click, under-masking leaks a password onto a screen.
var secretWords = []string{"KEY", "SECRET", "TOKEN", "PASS"}

// SecretName reports whether a variable's name says it holds a secret.
func SecretName(name string) bool {
	up := strings.ToUpper(name)
	for _, w := range secretWords {
		if strings.Contains(up, w) {
			return true
		}
	}
	return false
}

// MaskEnv turns NAME=value pairs into masked variables. A secret-named variable loses its value; any other value
// that is a URL with a password (DATABASE_URL=postgres://u:p@db/x) keeps the URL with the password replaced.
func MaskEnv(raw []string) Env {
	out := make(Env, 0, len(raw))
	for _, kv := range raw {
		name, value, _ := strings.Cut(kv, "=")
		v := EnvVar{Name: name, Value: value}
		switch {
		case SecretName(name):
			v.Value, v.Masked = "", true
		case strings.Contains(value, "://") && strings.Contains(value, "@"):
			if u, err := url.Parse(value); err == nil && u.User != nil {
				if _, has := u.User.Password(); has {
					v.Value, v.Masked = u.Redacted(), true
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// UnmarshalJSON decodes the engine's list and masks it at once. It also reads Yard's own encoding (a list of
// objects, as the API sends it), masking that again so no path into Env skips the mask.
func (e *Env) UnmarshalJSON(b []byte) error {
	var raw []string
	if err := json.Unmarshal(b, &raw); err == nil {
		*e = MaskEnv(raw)
		return nil
	}
	var vars []EnvVar
	if err := json.Unmarshal(b, &vars); err != nil {
		return fmt.Errorf("decode env: %w", err)
	}
	pairs := make([]string, 0, len(vars))
	for _, v := range vars {
		pairs = append(pairs, v.Name+"="+v.Value)
	}
	masked := MaskEnv(pairs)
	for i := range masked {
		masked[i].Masked = masked[i].Masked || vars[i].Masked
	}
	*e = masked
	return nil
}
