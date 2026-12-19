// @file recreate.go
// @description Builds the create body for the new Yard container from the old container's inspect output: identical flags, mounts, labels and network, the new image.
// Used by: helper.go.
//
// An inspected container's Config also carries everything it inherited from its image (command, environment, labels,
// health check). Copying that verbatim would pin the new container to the old image's defaults, so every field that
// still equals the old image's own value is dropped and the new image supplies its own. What the person chose when
// installing (privileged, pid mode, binds, restart policy, extra environment) is untouched, because it differs from
// the image or lives in HostConfig, which is passed through as the engine reported it.
package selfupdate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// inherited are the Config fields an image can set and a container inherits.
var inherited = []string{"Cmd", "Entrypoint", "Healthcheck", "WorkingDir", "User", "StopSignal", "ExposedPorts", "Volumes", "Shell", "OnBuild"}

// imageRefLabel is the label install.sh stores the image reference in, so a repair recreates the same image.
const imageRefLabel = "yard.run.image"

// createBody returns the POST /containers/create body that recreates the container described by oldInspect (GET
// /containers/{id}/json) on newImage. oldImage is GET /images/{id}/json of the image the old container was made from.
// refLabel is what the yard.run.image label gets: newImage, except when newImage is an image ID (the rollback path).
func createBody(oldInspect, oldImage []byte, newImage, refLabel string) ([]byte, error) {
	var ins struct {
		ID              string         `json:"Id"`
		Config          map[string]any `json:"Config"`
		HostConfig      map[string]any `json:"HostConfig"`
		NetworkSettings struct {
			Networks map[string]struct {
				Aliases []string `json:"Aliases"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(oldInspect, &ins); err != nil {
		return nil, fmt.Errorf("read the container definition: %w", err)
	}
	if ins.Config == nil || ins.HostConfig == nil {
		return nil, fmt.Errorf("the container definition has no Config or HostConfig")
	}
	var img struct {
		Config map[string]any `json:"Config"`
	}
	if err := json.Unmarshal(oldImage, &img); err != nil {
		return nil, fmt.Errorf("read the old image definition: %w", err)
	}

	cfg := ins.Config
	for _, k := range inherited {
		if v, ok := cfg[k]; ok && reflect.DeepEqual(v, img.Config[k]) {
			delete(cfg, k)
		}
	}
	cfg["Env"] = withoutInherited(cfg["Env"], img.Config["Env"])
	if m, ok := cfg["Labels"].(map[string]any); ok {
		imgLabels, _ := img.Config["Labels"].(map[string]any)
		for k, v := range m {
			if iv, found := imgLabels[k]; found && reflect.DeepEqual(iv, v) {
				delete(m, k)
			}
		}
		if _, ok := m[imageRefLabel]; ok {
			m[imageRefLabel] = refLabel
		}
	}
	cfg["Image"] = newImage
	// The old container's host name is its short ID; the new container gets its own. (With the host network it is the
	// host's name and stays.)
	if h, _ := cfg["Hostname"].(string); h != "" && strings.HasPrefix(ins.ID, h) {
		delete(cfg, "Hostname")
	}
	delete(cfg, "MacAddress")
	cfg["HostConfig"] = ins.HostConfig
	carryOverRslave(cfg, ins.HostConfig)

	if mode, _ := ins.HostConfig["NetworkMode"].(string); userDefinedNetwork(mode) {
		eps := map[string]any{}
		for name, n := range ins.NetworkSettings.Networks {
			var aliases []string
			for _, a := range n.Aliases {
				if !strings.HasPrefix(ins.ID, a) { // the short ID alias belongs to the old container
					aliases = append(aliases, a)
				}
			}
			eps[name] = map[string]any{"Aliases": aliases}
		}
		cfg["NetworkingConfig"] = map[string]any{"EndpointsConfig": eps}
	}
	return json.Marshal(cfg)
}

const (
	plainDataBind  = "/srv/yard:/srv/yard"
	rslaveDataBind = "/srv/yard:/srv/yard:rslave"
	runBindsLabel  = "yard.run.binds"
)

// carryOverRslave moves an install made before the Apps disk to the bind it needs: an Apps disk is bound onto
// /srv/yard/apps on the host after Yard started, and a plain bind of /srv/yard would never show it inside the container. It
// rewrites exactly the plain "/srv/yard:/srv/yard" (no options) in HostConfig.Binds and in the yard.run.binds label; every other
// bind, and a /srv/yard bind that already has options, is left as it is.
func carryOverRslave(cfg, hostConfig map[string]any) {
	if binds, ok := hostConfig["Binds"].([]any); ok {
		for i, b := range binds {
			if s, _ := b.(string); s == plainDataBind {
				binds[i] = rslaveDataBind
			}
		}
	}
	if labels, ok := cfg["Labels"].(map[string]any); ok {
		if s, _ := labels[runBindsLabel].(string); s != "" {
			parts := strings.Split(s, ",")
			for i, p := range parts {
				if p == plainDataBind {
					parts[i] = rslaveDataBind
				}
			}
			labels[runBindsLabel] = strings.Join(parts, ",")
		}
	}
}

// userDefinedNetwork reports whether mode names a network the container must be attached to when it is created.
func userDefinedNetwork(mode string) bool {
	switch mode {
	case "", "default", "bridge", "host", "none":
		return false
	}
	return !strings.HasPrefix(mode, "container:")
}

// withoutInherited drops the environment entries the old image set itself ("KEY=value" equal on both sides).
func withoutInherited(env, imageEnv any) []any {
	have := map[string]bool{}
	for _, e := range asSlice(imageEnv) {
		have[fmt.Sprint(e)] = true
	}
	var out []any
	for _, e := range asSlice(env) {
		if !have[fmt.Sprint(e)] {
			out = append(out, e)
		}
	}
	return out
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}
