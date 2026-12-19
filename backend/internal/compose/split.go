// @file split.go
// @description Finds an installed app whose bulk files still sit inside another bind (one ./data, files in ./data/storage) and writes the split: the files mount through AddMounts and the yard.files label through the Settings writer, so the file ends up as a fresh install's would.
// Used by: internal/suite (SplitsOf), internal/moves (the switch of an app-files move).
//
// Pure like mounts.go. Detection is on the analysed file: a path the catalogue knows holds files (Mount.Target of a
// service) that no volume mounts exactly, but that lies inside a folder bind of the same service.
package compose

import (
	"fmt"
	"path"
	"strings"
)

// FilesSplit is one files path that is not split yet: Source is the host folder it maps to through the bind that holds it.
type FilesSplit struct {
	Service string
	// Target is the container path of the files (/app/pb_data/storage).
	Target string
	// Source is the host folder behind Target today (<app dir>/data/storage).
	Source string
}

// FindSplits says which of the wanted files paths are inside a bind of their service without a bind of their own.
// A read-only bind and a bind that is not a folder never hold files.
func FindSplits(an Analysis, want []Mount) []FilesSplit {
	var out []FilesSplit
	for _, w := range want {
		target := path.Clean(w.Target)
		var holder *Folder
		var holderTarget string
		exact := false
		for i := range an.Folders {
			f := &an.Folders[i]
			for j, svc := range f.Services {
				if svc != w.Service || j >= len(f.Targets) {
					continue
				}
				t := path.Clean(f.Targets[j])
				switch {
				case t == target:
					exact = true
				case f.Kind == "folder" && !f.ReadOnly && within(t, target) && len(t) > len(holderTarget):
					holder, holderTarget = f, t
				}
			}
		}
		if exact || holder == nil {
			continue
		}
		out = append(out, FilesSplit{Service: w.Service, Target: target, Source: path.Join(holder.Path, strings.TrimPrefix(target, holderTarget))})
	}
	return out
}

// SplitFiles writes the split into the compose text: a long-syntax bind from source to each target with
// create_host_path false, and the target named in the service's yard.files label (kept if it is there already). The
// folder behind the old bind stays mounted: Docker puts the nested target over it.
func SplitFiles(text string, mounts []Mount) (string, error) {
	out, err := AddMounts(text, mounts)
	if err != nil {
		return "", err
	}
	byService := map[string][]string{}
	var order []string
	for _, m := range mounts {
		if _, ok := byService[m.Service]; !ok {
			order = append(order, m.Service)
		}
		byService[m.Service] = append(byService[m.Service], path.Clean(m.Target))
	}
	settings, err := ReadSettings(out)
	if err != nil {
		return "", err
	}
	var changes []Change
	for _, name := range order {
		for _, s := range settings {
			if s.Name != name {
				continue
			}
			labels, changed := withFilesLabel(s.Labels, byService[name])
			if changed {
				changes = append(changes, Change{Service: name, Labels: &labels})
			}
		}
	}
	if len(changes) == 0 {
		return out, nil
	}
	res, err := ApplySettings(out, changes)
	if err != nil {
		return "", fmt.Errorf("write the yard.files label: %w", err)
	}
	return res.Compose, nil
}

// withFilesLabel adds the paths to the yard.files value in a service's labels; changed is false when all are named already.
func withFilesLabel(labels []LabelSetting, paths []string) (out []LabelSetting, changed bool) {
	out = append(out, labels...)
	for i, l := range out {
		if l.Key != LabelFiles {
			continue
		}
		have := map[string]bool{}
		for _, p := range strings.Split(l.Value, ",") {
			have[path.Clean(strings.TrimSpace(p))] = true
		}
		val := strings.TrimSpace(l.Value)
		for _, p := range paths {
			if !have[p] {
				if val != "" {
					val += ","
				}
				val += p
				changed = true
			}
		}
		out[i].Value = val
		return out, changed
	}
	return append(out, LabelSetting{Key: LabelFiles, Value: strings.Join(paths, ",")}), true
}
