// @file filespaths.go
// @description Reads the yard.files label: the container paths of a service that hold bulk files, so Yard can put them on a Files disk. Each path must sit inside one of the service's own volumes, or the file is refused.
// Used by: analyze.go (Service.Files), suite install (placement).
package compose

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
)

// filesPaths parses the label. A bad label adds an error that names the path and returns nothing for the service.
func filesPaths(a *Analysis, s types.ServiceConfig, service string, d *doc) []string {
	raw, ok := s.Labels[LabelFiles]
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	line := d.line("services", service, "labels")
	fail := func(msg string) []string {
		a.Errors = append(a.Errors, Finding{Code: "files-label", Service: service, Message: msg, Line: line})
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !path.IsAbs(p) {
			return fail("The yard.files label of " + service + " names " + p + ", which is not an absolute path inside the container.")
		}
		p = path.Clean(p)
		if slices.Contains(out, p) {
			return fail("The yard.files label of " + service + " names " + p + " twice.")
		}
		if !slices.ContainsFunc(s.Volumes, func(v types.ServiceVolumeConfig) bool { return v.Target != "" && within(v.Target, p) }) {
			return fail("The yard.files path " + p + " of " + service + " is not inside any volume of that service. Mount a volume that holds it, or remove it from the label.")
		}
		out = append(out, p)
	}
	return out
}

// ownedPaths parses the yard.files.owned label: the container paths of a service's own part of a files path that other
// apps use as well (Reel's library inside the media tree). Each must be absolute, listed once and lie inside one of the
// service's yard.files paths; a bad label adds an error and returns nothing.
func ownedPaths(a *Analysis, s types.ServiceConfig, service string, d *doc, files []string) []string {
	raw, ok := s.Labels[LabelOwned]
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	line := d.line("services", service, "labels")
	fail := func(msg string) []string {
		a.Errors = append(a.Errors, Finding{Code: "files-owned-label", Service: service, Message: msg, Line: line})
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !path.IsAbs(p) {
			return fail("The yard.files.owned label of " + service + " names " + p + ", which is not an absolute path inside the container.")
		}
		p = path.Clean(p)
		if slices.Contains(out, p) {
			return fail("The yard.files.owned label of " + service + " names " + p + " twice.")
		}
		if !slices.ContainsFunc(files, func(f string) bool { return within(f, p) }) {
			return fail("The yard.files.owned path " + p + " of " + service + " is not inside a yard.files path of that service. Name the folder that holds it in yard.files, or remove it from the label.")
		}
		out = append(out, p)
	}
	return out
}

// within reports whether p is target or sits below it.
func within(target, p string) bool {
	target = path.Clean(target)
	return p == target || strings.HasPrefix(p, strings.TrimSuffix(target, "/")+"/")
}

// BindPaths lists the absolute host paths of every bind mount of the compose text for the app in dir (a relative
// source is resolved against dir), for the check that every disk they sit on is mounted. A file that cannot be
// read gives none: the engine's own refusal still stands.
func BindPaths(text, dir string) []string {
	a := Analyze(context.Background(), text, Options{Slug: path.Base(dir), AppsDir: path.Dir(dir)})
	out := []string{dir} // the app's own folder: it sits on the Apps disk when /srv/yard/apps is bound from one
	for _, f := range a.Folders {
		out = append(out, f.Path)
	}
	return out
}
