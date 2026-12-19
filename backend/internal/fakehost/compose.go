// @file compose.go
// @description The example box's `docker compose up` and `down` for projects it has no story for: reads the project's compose.yml and .env the way deploy wrote them and creates, replaces or removes the project's containers to match.
// Used by: local.go (the fake local runner).
//
// Small on purpose. Services become running containers with the compose labels, the file's image and ports; a changed
// image replaces the container; with --remove-orphans a service gone from the file loses its container. Volumes are not
// tracked, so `--volumes` is accepted and does nothing. A project whose file the box cannot read keeps the older
// behaviour (start what is there), which is what the example apps rely on.
package fakehost

import (
	"context"
	"fmt"
	"path"
	"slices"

	"go.yaml.in/yaml/v3"

	"yard/internal/compose"
	"yard/internal/docker"
)

// FileReader reads a file of the box's file system (hostfs in development), by host path.
type FileReader func(path string) ([]byte, error)

// UseFiles tells the box where compose files live, so `docker compose up` can read what deploy wrote.
func (b *Box) UseFiles(read FileReader) {
	b.Docker.files = read
	b.Disks.files = read
}

// composeInput is what the fake needs from `docker compose …` argv.
type composeInput struct {
	project, dir string
	files        []string
}

func parseCompose(args []string) composeInput {
	in := composeInput{project: argAfter(args, "-p"), dir: argAfter(args, "--project-directory")}
	for i, a := range args {
		if a == "-f" && i+1 < len(args) {
			in.files = append(in.files, args[i+1])
		}
	}
	return in
}

// readProject returns the compose file and .env of a project directory, ok false when there is no readable file.
func (d *Docker) readProject(in composeInput) (text string, env []compose.EnvVar, ok bool) {
	if d.files == nil || in.dir == "" {
		return "", nil, false
	}
	file := path.Join(in.dir, "compose.yml")
	if len(in.files) > 0 {
		file = in.files[0]
		if !path.IsAbs(file) {
			file = path.Join(in.dir, file)
		}
	}
	b, err := d.files(file)
	if err != nil {
		return "", nil, false
	}
	if eb, err := d.files(path.Join(in.dir, ".env")); err == nil {
		env, _ = compose.ParseEnv(string(eb))
	}
	return string(b), env, true
}

// composeProjectUp reconciles a project with its file. handled is false when the box has no file for it.
func (d *Docker) composeProjectUp(ctx context.Context, in composeInput, orphans, recreate bool) (stderr string, code int, handled bool) {
	text, env, ok := d.readProject(in)
	if !ok {
		return "", 0, false
	}
	a := compose.Analyze(ctx, text, compose.Options{Slug: in.project, Env: env})
	if !a.Valid {
		msg := "invalid compose file"
		if len(a.Errors) > 0 {
			msg = a.Errors[0].Message
		}
		return msg + "\n", 1, true
	}
	want := map[string]bool{}
	pins, pinRefs := d.overrides(in)
	for _, svc := range a.Services {
		want[svc.Name] = true
		var ports []port
		for _, p := range a.Ports {
			if p.Service == svc.Name {
				ports = append(ports, port{private: uint16(p.Container), public: uint16(p.Published), proto: p.Proto})
			}
		}
		image := svc.Image
		var ref string
		if p := pins[svc.Name]; p != "" {
			image = p
			ref = pinRefs[svc.Name]
		}
		// network_mode: host shares the host's network: no address and nothing published, as with
		// Docker, so the proxy dials it on 127.0.0.1.
		network := in.project + "_default"
		if svc.HostNetwork {
			network, ports = "host", nil
		}
		name := fmt.Sprintf("%s-%s-1", in.project, svc.Name)
		wantID := d.currentID(image)
		d.mu.Lock()
		i := slices.IndexFunc(d.specs, func(s spec) bool { return s.project == in.project && s.service == svc.Name })
		switch {
		case i < 0:
			d.specs = append(d.specs, spec{project: in.project, workDir: in.dir, service: svc.Name, name: name, image: image,
				state: "running", network: network, ports: ports, logs: "generic", started: d.now()})
		case d.specs[i].image != image || recreate || d.specs[i].down() || d.specs[i].network != network || d.specs[i].runID() != wantID:
			d.specs[i].image, d.specs[i].ports, d.specs[i].network, d.specs[i].runImage = image, ports, network, wantID
			d.specs[i].extra = withRef(d.specs[i].extra, ref)
			d.up(&d.specs[i])
		}
		d.mu.Unlock()
	}
	if orphans {
		d.mu.Lock()
		d.specs = slices.DeleteFunc(d.specs, func(s spec) bool { return s.project == in.project && !want[s.service] })
		d.mu.Unlock()
	}
	return " Container started\n", 0, true
}

// composeDown removes every container of a project. Networks and volumes are not tracked.
func (d *Docker) composeDown(project string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.specs = slices.DeleteFunc(d.specs, func(s spec) bool { return s.project == project })
}

// overrides reads the `image:` of every service in the later -f files (the updater's rollback pin), which win over
// the base file as with the real CLI. Unreadable or odd files are ignored.
func (d *Docker) overrides(in composeInput) (images, refs map[string]string) {
	images, refs = map[string]string{}, map[string]string{}
	for _, f := range in.files[min(1, len(in.files)):] {
		if !path.IsAbs(f) {
			f = path.Join(in.dir, f)
		}
		b, err := d.files(f)
		if err != nil {
			continue
		}
		var doc struct {
			Services map[string]struct {
				Image  string            `yaml:"image"`
				Labels map[string]string `yaml:"labels"`
			} `yaml:"services"`
		}
		if yaml.Unmarshal(b, &doc) == nil {
			for name, s := range doc.Services {
				if s.Image != "" {
					images[name] = s.Image
					if ref := s.Labels[docker.LabelImageRef]; ref != "" {
						refs[name] = ref
					}
				}
			}
		}
	}
	return images, refs
}

// withRef sets (or clears) the label a rollback pin leaves for the image's tag, keeping the other labels.
func withRef(labels map[string]string, ref string) map[string]string {
	out := map[string]string{}
	for k, v := range labels {
		out[k] = v
	}
	if ref != "" {
		out[docker.LabelImageRef] = ref
	} else {
		delete(out, docker.LabelImageRef)
	}
	return out
}
