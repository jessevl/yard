// @file composefiles.go
// @description The compose files of the example box's managed apps, built from the same catalog the containers come from, so the Compose and Settings tabs show the real editor for Immich, Drift, Jellyfin and the others instead of "compose file is missing". Secrets in the catalog's environment become ${NAME} variables with a made-up value in the app's .env, so Settings' variables card has something to show.
// Used by: internal/server (fakeapps.go writes them into the box's file system when the apps records are seeded).
package fakehost

import (
	"fmt"
	"sort"
	"strings"
)

// ExampleFile is the compose.yml and .env of one example app.
type ExampleFile struct {
	Slug, Compose, Env string
	// Dir is where the box keeps the project when it is not one of Yard's apps (the compose project Adopt brings in); empty for a managed app.
	Dir string
}

// UnmanagedFiles returns the compose files of the box's projects Yard does not manage yet (Portainer), written where the
// containers' labels say they live, so Adopt on the example box reads a real file.
func UnmanagedFiles() []ExampleFile {
	bySlug := map[string][]spec{}
	var order []string
	for _, s := range catalog() {
		if s.project == "" || s.workDir == "" || strings.HasPrefix(s.workDir, "/srv/yard/apps/") {
			continue
		}
		if _, ok := bySlug[s.project]; !ok {
			order = append(order, s.project)
		}
		bySlug[s.project] = append(bySlug[s.project], s)
	}
	out := make([]ExampleFile, 0, len(order))
	for _, slug := range order {
		compose, env := composeText(slug, bySlug[slug])
		out = append(out, ExampleFile{Slug: slug, Compose: compose, Env: env, Dir: bySlug[slug][0].workDir})
	}
	return out
}

// ImageID is the ID the example box gives an image reference, for a History record that names an older image the box still has.
func ImageID(ref string) string { return "sha256:" + hexID("image", ref) }

// ImageDigest is the repo digest the example box gives an image reference.
func ImageDigest(ref string) string { return "sha256:" + hexID("digest", ref) }

// ExampleFiles returns one compose file per managed app, in a stable order.
func ExampleFiles() []ExampleFile {
	bySlug := map[string][]spec{}
	var order []string
	for _, s := range catalog() {
		if s.project == "" || !strings.HasPrefix(s.workDir, "/srv/yard/apps/") {
			continue
		}
		if _, ok := bySlug[s.project]; !ok {
			order = append(order, s.project)
		}
		bySlug[s.project] = append(bySlug[s.project], s)
	}
	out := make([]ExampleFile, 0, len(order))
	for _, slug := range order {
		compose, env := composeText(slug, bySlug[slug])
		out = append(out, ExampleFile{Slug: slug, Compose: compose, Env: env})
	}
	return out
}

func composeText(slug string, specs []spec) (compose, env string) {
	var b, e strings.Builder
	volumes := map[string]bool{}
	fmt.Fprintf(&b, "# %s on the example box.\nservices:\n", slug)
	for _, s := range specs {
		fmt.Fprintf(&b, "  %s:\n    image: %s\n    restart: unless-stopped\n", s.service, s.image)
		if s.network == "host" {
			b.WriteString("    network_mode: host\n")
		}
		if len(s.ports) > 0 {
			b.WriteString("    ports:\n")
			for _, p := range s.ports {
				host := p.public
				if host == 0 {
					host = p.private
				}
				suffix := ""
				if p.proto == "udp" {
					suffix = "/udp"
				}
				fmt.Fprintf(&b, "      - \"%d:%d%s\"\n", host, p.private, suffix)
			}
		}
		if vars := envs[s.name]; len(vars) > 0 {
			b.WriteString("    environment:\n")
			for _, kv := range vars {
				k, v, _ := strings.Cut(kv, "=")
				if v == "do-not-leak" {
					fmt.Fprintf(&b, "      %s: ${%s}\n", k, k)
					fmt.Fprintf(&e, "%s=example-%s\n", k, strings.ToLower(strings.ReplaceAll(k, "_", "-")))
					continue
				}
				fmt.Fprintf(&b, "      %s: %s\n", k, v)
			}
		}
		if len(s.mounts) > 0 {
			b.WriteString("    volumes:\n")
			for _, m := range s.mounts {
				src := m.src
				if !strings.HasPrefix(src, "/") {
					src = strings.TrimPrefix(src, slug+"_")
					volumes[src] = true
				}
				fmt.Fprintf(&b, "      - %s:%s\n", src, m.dst)
			}
		}
		if len(s.devices) > 0 {
			b.WriteString("    devices:\n")
			for _, d := range s.devices {
				fmt.Fprintf(&b, "      - %s:%s\n", d, d)
			}
		}
		if s.limit > 0 {
			fmt.Fprintf(&b, "    mem_limit: %dg\n", s.limit>>30)
		}
		labels := map[string]string{}
		if n := appNames[slug]; n != "" && s.service == specs[0].service {
			labels["yard.name"] = n
		}
		for k, v := range s.extra {
			labels[k] = v
		}
		if len(labels) > 0 {
			keys := make([]string, 0, len(labels))
			for k := range labels {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString("    labels:\n")
			for _, k := range keys {
				fmt.Fprintf(&b, "      %s: %q\n", k, labels[k])
			}
		}
	}
	if len(volumes) > 0 {
		names := make([]string, 0, len(volumes))
		for v := range volumes {
			names = append(names, v)
		}
		sort.Strings(names)
		b.WriteString("\nvolumes:\n")
		for _, v := range names {
			fmt.Fprintf(&b, "  %s:\n", v)
		}
	}
	return b.String(), e.String()
}
