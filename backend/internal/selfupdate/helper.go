// @file helper.go
// @description The one-shot helper (`yard self-update --from <container>`): replaces the running Yard container with one on a new image, waits for /api/health, and puts the old one back if it does not come up.
// Used by: cmd/yard (the self-update subcommand), service.go (starts it in a container made from the new image).
//
// Order matters, and every step is recorded in the outcome and the job log:
//  1. inspect the old container and both images (the new image must already be on the box: the helper pulls nothing);
//  2. create the new container under a temporary name, while the old one still runs, so a bad definition fails before anything is stopped;
//  3. stop the old container, rename it to <name>-previous, rename the new one to <name>, start it;
//  4. wait up to HealthTimeout for GET /api/health; a container that exits counts as failed at once;
//  5. healthy: remove the old container. Not healthy: remove the new one, rename the old one back and start it.
//
// The helper never opens Yard's database. It only talks to the Docker Engine through internal/docker.
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"yard/internal/docker"
)

// Defaults for a real update.
const (
	DefaultHealthTimeout = 2 * time.Minute
	DefaultPollEvery     = 2 * time.Second
	DefaultStopGrace     = 30 * time.Second
	// HelperName is the container the helper runs in.
	HelperName = "yard-updater"
)

// HealthFunc asks Yard at url whether it is up. Tests replace it.
type HealthFunc func(ctx context.Context, url string) error

// Helper replaces one container.
type Helper struct {
	Engine docker.Raw
	// From is the container to replace (an ID or its name), Image the reference to run instead.
	From, Image string
	JobID       string
	// LogPath is the job log the steps are appended to; empty means no log file.
	LogPath     string
	OutcomePath string
	HealthURL   string
	// RollbackImage names the running image under a temporary tag (yard:rollback-<time>) that Yard made when the image had
	// lost its own tag. The old image is read and, if needed, recreated from it; the tag is removed when the helper is done.
	RollbackImage string
	Health        HealthFunc

	HealthTimeout time.Duration
	PollEvery     time.Duration
	StopGrace     time.Duration
	// Out gets a copy of every step line (the helper container's own log).
	Out io.Writer
	Now func() time.Time

	outcome Outcome
}

// ErrNoHealth is returned by a HealthFunc when Yard answered but is not ready.
var ErrNoHealth = errors.New("yard is not healthy")

// HTTPHealth is the real HealthFunc: 200 with {"status":"ok"}.
func HTTPHealth(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var body struct {
		Status string `json:"status"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body) != nil || body.Status != "ok" {
		return fmt.Errorf("%w: %s", ErrNoHealth, resp.Status)
	}
	return nil
}

func (h *Helper) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Helper) step(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	h.outcome.Steps = append(h.outcome.Steps, Step{At: h.now().UTC(), Text: text})
	if h.Out != nil {
		fmt.Fprintf(h.Out, "%s\n", text)
	}
	if h.LogPath != "" {
		if f, err := os.OpenFile(h.LogPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
			fmt.Fprintf(f, "%s %s\n", h.now().UTC().Format("2006-01-02T15:04:05Z"), text)
			_ = f.Close()
		}
	}
}

// finish stores the outcome and returns it.
func (h *Helper) finish(status, message string) *Outcome {
	if status == StatusSucceeded {
		h.dropRollbackTag()
	}
	h.outcome.Status = status
	h.outcome.Message = message
	h.outcome.FinishedAt = h.now().UTC()
	h.step("%s", message)
	if h.OutcomePath != "" {
		if err := WriteOutcome(h.OutcomePath, &h.outcome); err != nil && h.Out != nil {
			fmt.Fprintf(h.Out, "could not store the outcome: %v\n", err)
		}
	}
	return &h.outcome
}

// Run does the update. It always returns an outcome (it has been stored when OutcomePath is set); the process exit
// code is non-zero unless the status is succeeded.
func (h *Helper) Run(ctx context.Context) *Outcome {
	h.outcome = Outcome{JobID: h.JobID, ToImage: h.Image, StartedAt: h.now().UTC()}
	if h.HealthTimeout <= 0 {
		h.HealthTimeout = DefaultHealthTimeout
	}
	if h.PollEvery <= 0 {
		h.PollEvery = DefaultPollEvery
	}
	if h.StopGrace <= 0 {
		h.StopGrace = DefaultStopGrace
	}
	if h.Health == nil {
		h.Health = HTTPHealth
	}

	// 1. Read everything first.
	h.step("Reading the definition of container %s", h.From)
	oldRaw, err := h.Engine.InspectRaw(ctx, h.From)
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: %v", err))
	}
	var old struct {
		ID, Name, Image string
		Config          struct {
			Image  string
			Labels map[string]string
		}
	}
	if err := json.Unmarshal(oldRaw, &old); err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: read its definition: %v", err))
	}
	name := strings.TrimPrefix(old.Name, "/")
	if name == "" {
		return h.finish(StatusFailed, "Update not started, the old container is untouched: it has no name")
	}
	previous, next := name+"-previous", name+"-next"
	h.outcome.FromImage = old.Config.Image
	oldImgRef := old.Image
	if h.RollbackImage != "" {
		oldImgRef = h.RollbackImage
	}
	oldImg, err := h.Engine.InspectImageRaw(ctx, oldImgRef)
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: %v", err))
	}
	newImg, err := h.Engine.InspectImageRaw(ctx, h.Image)
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: the new image %s is not on this box: %v", h.Image, err))
	}
	h.outcome.FromVersion = imageVersion(oldImg)
	h.outcome.ToVersion = imageVersion(newImg)
	body, err := createBody(oldRaw, oldImg, h.Image, h.Image)
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: %v", err))
	}

	// 2. Create the new container beside the old one. Leftovers of an earlier attempt would collide with the names.
	for _, stale := range []string{next, previous} {
		if err := h.Engine.RemoveContainer(ctx, stale, docker.RemoveOptions{Force: true}); err == nil {
			h.step("Removed the leftover container %s of an earlier update", stale)
		} else if !errors.Is(err, docker.ErrNotFound) {
			return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: remove %s: %v", stale, err))
		}
	}
	h.step("Creating the new container from %s", h.Image)
	newID, err := h.Engine.CreateRaw(ctx, next, body)
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("Update not started, the old container is untouched: %v", err))
	}

	// 3. Swap.
	h.step("Stopping the old container %s", name)
	if err := h.Engine.StopContainer(ctx, old.ID, h.StopGrace); err != nil {
		_ = h.Engine.RemoveContainer(ctx, newID, docker.RemoveOptions{Force: true})
		return h.finish(StatusFailed, fmt.Sprintf("Could not stop the old container, update cancelled: %v", err))
	}
	// From here the old Yard is down: any failure must put it back.
	if err := h.Engine.RenameContainer(ctx, old.ID, previous); err != nil {
		return h.rollback(ctx, old.ID, name, previous, newID, oldRaw, oldImg, fmt.Sprintf("rename the old container: %v", err))
	}
	if err := h.Engine.RenameContainer(ctx, newID, name); err != nil {
		return h.rollback(ctx, old.ID, name, previous, newID, oldRaw, oldImg, fmt.Sprintf("rename the new container: %v", err))
	}
	h.step("Starting the new container")
	if err := h.Engine.StartContainer(ctx, newID); err != nil {
		return h.rollback(ctx, old.ID, name, previous, newID, oldRaw, oldImg, fmt.Sprintf("start the new container: %v", err))
	}

	// 4. Wait for it.
	h.step("Waiting up to %s for %s", h.HealthTimeout, h.HealthURL)
	if err := h.waitHealthy(ctx, newID); err != nil {
		return h.rollback(ctx, old.ID, name, previous, newID, oldRaw, oldImg, err.Error())
	}

	// 5. Done. The old container goes only now; its removal failing is not worth failing the update over.
	h.step("The new version is healthy")
	if err := h.Engine.RemoveContainer(ctx, old.ID, docker.RemoveOptions{Force: true}); err != nil {
		h.step("Could not remove the old container %s: %v (remove it by hand)", previous, err)
	} else {
		h.step("Removed the old container")
	}
	return h.finish(StatusSucceeded, fmt.Sprintf("Updated to %s", versionOrImage(h.outcome.ToVersion, h.Image)))
}

// waitHealthy polls until Yard answers, the container dies, or the time is up.
func (h *Helper) waitHealthy(ctx context.Context, id string) error {
	deadline := time.NewTimer(h.HealthTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(h.PollEvery)
	defer tick.Stop()
	var last error
	for {
		raw, err := h.Engine.InspectRaw(ctx, id)
		if err != nil {
			return fmt.Errorf("the new container disappeared: %w", err)
		}
		var st struct{ State struct{ Running bool } }
		if json.Unmarshal(raw, &st) == nil && !st.State.Running {
			return errors.New("the new container stopped before it was healthy")
		}
		if last = h.Health(ctx, h.HealthURL); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("the new version was not healthy after %s (last answer: %v)", h.HealthTimeout, last)
		case <-tick.C:
		}
	}
}

// rollback removes the new container and starts the old one again. If the old container cannot be started, it is
// recreated from the definition read at the start, on the image it ran with (by ID: the tag may have moved).
func (h *Helper) rollback(ctx context.Context, oldID, name, previous, newID string, oldRaw, oldImg []byte, reason string) *Outcome {
	h.step("Rolling back: %s", reason)
	// The rollback must finish even if the helper is being stopped.
	ctx = context.WithoutCancel(ctx)
	if err := h.Engine.RemoveContainer(ctx, newID, docker.RemoveOptions{Force: true}); err != nil && !errors.Is(err, docker.ErrNotFound) {
		h.step("Could not remove the new container: %v", err)
	}
	if err := h.Engine.RenameContainer(ctx, oldID, name); err != nil {
		h.step("Could not rename %s back to %s: %v", previous, name, err)
	}
	live := oldID
	err := h.Engine.StartContainer(ctx, oldID)
	if err != nil {
		h.step("Could not start the old container: %v; recreating it from its saved definition", err)
		live, err = h.recreateOld(ctx, name, oldID, oldRaw, oldImg)
	}
	if err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("The update failed (%s) and the old version could not be started again: %v. The old container is kept as %s; run install.sh to repair", reason, err, previous))
	}
	h.step("Waiting up to %s for the old version at %s", h.HealthTimeout, h.HealthURL)
	if err := h.waitHealthy(ctx, live); err != nil {
		return h.finish(StatusFailed, fmt.Sprintf("The update failed (%s). The old version was started again but is not healthy: %v", reason, err))
	}
	return h.finish(StatusRolledBack, fmt.Sprintf("Rolled back to %s: %s", versionOrImage(h.outcome.FromVersion, h.outcome.FromImage), reason))
}

// recreateOld replaces a stopped old container that will not start with a fresh one from the same definition.
func (h *Helper) recreateOld(ctx context.Context, name, oldID string, oldRaw, oldImg []byte) (string, error) {
	var ins struct{ Image string }
	if err := json.Unmarshal(oldRaw, &ins); err != nil {
		return "", err
	}
	image := ins.Image
	if h.RollbackImage != "" {
		image = h.RollbackImage
	}
	body, err := createBody(oldRaw, oldImg, image, h.outcome.FromImage)
	if err != nil {
		return "", err
	}
	_ = h.Engine.RemoveContainer(ctx, oldID, docker.RemoveOptions{Force: true})
	id, err := h.Engine.CreateRaw(ctx, name, body)
	if err != nil {
		return "", err
	}
	return id, h.Engine.StartContainer(ctx, id)
}

// dropRollbackTag removes the temporary tag after a good update, when no container uses the old image any more. After a
// rollback or a failure the tag stays: the old Yard runs on that image and the engine would refuse to remove its last name.
// A failure here is only noted.
func (h *Helper) dropRollbackTag() {
	if h.RollbackImage == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := h.Engine.RemoveImage(ctx, h.RollbackImage); err != nil && !errors.Is(err, docker.ErrNotFound) {
		h.step("Could not remove the temporary tag %s: %v", h.RollbackImage, err)
		return
	}
	h.step("Removed the temporary tag %s", h.RollbackImage)
	h.RollbackImage = ""
}

// imageVersion reads the version label of an image's inspect output.
func imageVersion(img []byte) string {
	var v struct {
		Config struct{ Labels map[string]string }
	}
	if json.Unmarshal(img, &v) != nil {
		return ""
	}
	return v.Config.Labels["org.opencontainers.image.version"]
}

func versionOrImage(version, image string) string {
	if version != "" && version != "dev" {
		return "version " + version
	}
	return image
}
