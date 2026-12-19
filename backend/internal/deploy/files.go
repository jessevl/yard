// @file files.go
// @description An app's files and secrets: compose.yml, .env (mode 600) and yard.json written through hostfs, the .env built from the person's entries with generated and kept secrets, and secrets sealed in the apps record.
// Used by: create, edit and adopt in this package.
package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/compose"
)

// File names inside an app's directory.
const (
	composeFile = "compose.yml"
	envFile     = ".env"
	metaFile    = "yard.json"
)

// EnvEntry is one variable as the editor sends it. A secret's value is sent only when the person typed it; an
// untouched secret comes back masked, and Yard keeps the value it has.
type EnvEntry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Secret marks the value as one to seal and mask. Names that look like secrets are treated as such regardless.
	Secret bool `json:"secret,omitempty"`
	// Generate asks Yard to make a random value.
	Generate bool `json:"generate,omitempty"`
	// Masked: the entry is what the API returned for a secret, with no value; keep the stored one.
	Masked bool `json:"masked,omitempty"`
}

// envResult is a resolved .env.
type envResult struct {
	vars    []compose.EnvVar
	secret  map[string]bool // names whose values are sealed and masked
	created []string        // names Yard generated
}

// resolveEnv turns the editor's entries into the .env. current is the app's present .env (nil for a new app), so a
// masked secret keeps its value.
func resolveEnv(entries []EnvEntry, current []compose.EnvVar) (envResult, error) {
	have := map[string]string{}
	for _, v := range current {
		have[v.Name] = v.Value
	}
	r := envResult{secret: map[string]bool{}}
	seen := map[string]bool{}
	for _, e := range entries {
		e.Name = strings.TrimSpace(e.Name)
		if !compose.ValidEnvName(e.Name) {
			return r, badf("%q is not a valid variable name (letters, digits and _, not starting with a digit).", e.Name)
		}
		if seen[e.Name] {
			return r, badf("The variable %s is listed twice.", e.Name)
		}
		seen[e.Name] = true
		value := e.Value
		switch {
		case e.Generate:
			v, err := compose.GenerateSecret(32)
			if err != nil {
				return r, err
			}
			value = v
			r.created = append(r.created, e.Name)
		case (e.Masked || (e.Secret && value == "")) && have[e.Name] != "":
			value = have[e.Name]
		}
		if e.Secret || e.Generate || compose.IsSecretName(e.Name) {
			r.secret[e.Name] = true
		}
		if strings.ContainsAny(value, "\x00") {
			return r, badf("The value of %s contains a NUL character.", e.Name)
		}
		r.vars = append(r.vars, compose.EnvVar{Name: e.Name, Value: value})
	}
	return r, nil
}

// sealed returns the secret values sealed for the apps record.
func (s *Service) sealed(r envResult) (map[string]string, error) {
	out := map[string]string{}
	for _, v := range r.vars {
		if !r.secret[v.Name] || v.Value == "" {
			continue
		}
		sv, err := s.box.Seal(v.Value)
		if err != nil {
			return nil, fmt.Errorf("seal %s: %w", v.Name, err)
		}
		out[v.Name] = sv
	}
	return out, nil
}

// secretValues lists the values to mask in logs and error messages.
func secretValues(r envResult) []string {
	var out []string
	for _, v := range r.vars {
		if r.secret[v.Name] && len(v.Value) >= 4 {
			out = append(out, v.Value)
		}
	}
	return out
}

// storedSecrets returns the names of the secrets an app holds and, for editing, which names are secret.
func storedSecretNames(rec *core.Record) map[string]bool {
	out := map[string]bool{}
	var m map[string]string
	if err := rec.UnmarshalJSONField("secrets", &m); err == nil {
		for k := range m {
			out[k] = true
		}
	}
	return out
}

// meta is yard.json: Yard's own notes about an app, beside the compose file.
type meta struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Source  string `json:"source"`
	Project string `json:"project"`
	Icon    string `json:"icon,omitempty"`
}

// writeFiles writes the three files of an app into dir, creating dir. The compose file and yard.json are readable by
// all; .env holds secrets and is mode 600.
func (s *Service) writeFiles(actor, dir string, composeText string, env []compose.EnvVar, m meta) error {
	if _, err := s.fs.MkdirAll(actor, dir, 0o755, nil); err != nil {
		return err
	}
	if err := s.fs.WriteFile(actor, path.Join(dir, composeFile), []byte(ensureNewline(composeText)), 0o644, nil); err != nil {
		return err
	}
	if err := s.writeEnv(actor, dir, env); err != nil {
		return err
	}
	return s.writeMeta(actor, dir, m)
}

func (s *Service) writeEnv(actor, dir string, env []compose.EnvVar) error {
	return s.fs.WriteFile(actor, path.Join(dir, envFile), []byte(compose.FormatEnv(env)), 0o600, nil)
}

func (s *Service) writeMeta(actor, dir string, m meta) error {
	m.Schema = 1
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("write %s: %w", metaFile, err)
	}
	return s.fs.WriteFile(actor, path.Join(dir, metaFile), append(b, '\n'), 0o644, nil)
}

func ensureNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// readEnv reads an app's .env; a missing file is an empty one.
func (s *Service) readEnv(dir string) ([]compose.EnvVar, error) {
	b, err := s.fs.ReadFile(path.Join(dir, envFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return compose.ParseEnv(string(b))
}

// createFolders creates the folders the person chose. Each must be one the analysis found and Yard may create: a
// request cannot name any other path.
func (s *Service) createFolders(actor string, a compose.Analysis, chosen []string) ([]string, error) {
	var made []string
	sort.Strings(chosen)
	for _, p := range chosen {
		var f *compose.Folder
		for i := range a.Folders {
			if a.Folders[i].Path == p {
				f = &a.Folders[i]
			}
		}
		switch {
		case f == nil:
			return made, badf("%s is not a folder this compose file uses.", p)
		case f.Kind != "folder":
			return made, badf("%s is a %s; Yard only creates folders.", p, f.Kind)
		}
		ok, err := s.fs.MkdirAll(actor, p, 0o755, nil)
		if err != nil {
			return made, err
		}
		if ok {
			made = append(made, p)
		}
	}
	return made, nil
}

// mask replaces every secret value in text, so job logs and errors never show one.
func mask(text string, values []string) string {
	for _, v := range values {
		text = strings.ReplaceAll(text, v, "••••••••")
	}
	return text
}
