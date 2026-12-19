// @file actions.go
// @description Start, stop, restart and recreate for apps and single containers: endpoints, the job that runs an app-wide action, audit and activity.
// Used by: internal/server (wiring); docs/api/apps.md.
//
// App-wide actions touch several containers and can take a while (a stop waits for each container's grace period), so
// they run as jobs on the lock `app:<slug>`: a deploy or update of the same app queues behind them and the other way
// round. A single container's start, stop and restart answer directly. Recreate always runs `docker compose up
// --force-recreate` through the local runner, and only for apps Yard manages, because anything else has no
// compose file Yard may drive.
package apps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/activity"
	"yard/internal/audit"
	"yard/internal/auth"
	"yard/internal/compose"
	"yard/internal/confirm"
	"yard/internal/diskguard"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/recreate"
)

// Action names, as they appear in routes, job kinds (`app.stop`) and audit actions.
const (
	ActionStart    = "start"
	ActionStop     = "stop"
	ActionRestart  = "restart"
	ActionRecreate = "recreate"
)

var actionNames = []string{ActionStart, ActionStop, ActionRestart, ActionRecreate}

// LabelDependsOn is the compose label listing a container's dependencies: `db:service_started:false,cache:…`.
const LabelDependsOn = "com.docker.compose.depends_on"

// ActionOptions are what the actions need beyond the apps service.
type ActionOptions struct {
	// Local runs the bundled docker CLI (hostexec.NewLocal in production). Required for recreate.
	Local hostexec.Runner
	// Jobs runs app-wide actions in the background. Required.
	Jobs *jobs.Runner
	// Confirm issues and spends the one-time tokens for removing volumes (confirm.ActionVolumeRemove, ActionVolumePrune). nil gets a private store, which suits tests.
	Confirm *confirm.Store
	// Pinned reports whether an app directory holds the updater's rollback pin; nil looks at the file system (compose.HasPin).
	Pinned func(dir string) bool
	// DiskGuard names the unmounted disks that hold the app's bind sources; a recreate answers 409 while any is missing.
	DiskGuard diskguard.Func
	// Intents records a recreate before it runs, so a Yard that is stopped in the middle can finish it. Nil records nothing.
	Intents *recreate.Store
}

// Actions is the write side of the apps API.
type Actions struct {
	svc  *Service
	opts ActionOptions
}

// NewActions returns the action handlers for svc.
func NewActions(svc *Service, opts ActionOptions) *Actions {
	if opts.Confirm == nil {
		opts.Confirm = confirm.New(nil)
	}
	return &Actions{svc: svc, opts: opts}
}

// Routes registers POST /api/yard/apps/{slug}/{action}, POST /api/yard/containers/{id}/{action} and the Docker pages' removal and clean-up endpoints (dockercontainers.go).
func (a *Actions) Routes(rt *router.Router[*core.RequestEvent]) {
	for _, name := range actionNames {
		rt.POST("/api/yard/apps/{slug}/"+name, func(e *core.RequestEvent) error { return a.appAction(e, name) })
		rt.POST("/api/yard/containers/{id}/"+name, func(e *core.RequestEvent) error { return a.containerAction(e, name) })
	}
	a.cleanRoutes(rt)
}

// JobStarted is the answer to an action that runs as a job: follow it on /api/yard/jobs/{id}.
type JobStarted struct {
	JobID    string `json:"jobId"`
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
}

// ContainerDone is the answer to a container action that finished before the response.
type ContainerDone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

// actionError turns an engine failure of an action into the response. The engine's own message is shown: "container
// is running: stop it before removing it" is what the person needs, unlike "Docker did not answer".
func actionError(e *core.RequestEvent, err error) error {
	var apiErr *docker.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusNotFound {
			return e.NotFoundError("That container no longer exists.", nil)
		}
		return e.Error(http.StatusBadGateway, "Docker refused: "+apiErr.Message, err)
	}
	return engineError(e, err)
}

func (a *Actions) appAction(e *core.RequestEvent, action string) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	g, err := a.svc.find(ctx, e.Request.PathValue("slug"))
	if errors.Is(err, ErrNoApp) {
		return e.NotFoundError("There is no such app.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	if action == ActionRecreate {
		if err := a.recreatable(e, g); err != nil {
			return err
		}
		if err := a.opts.DiskGuard.Check(a.bindPaths(g)); err != nil {
			return e.JSON(http.StatusConflict, map[string]any{"status": http.StatusConflict, "message": err.Error()})
		}
	}
	actor := audit.UserActor(e.Auth)
	if err := audit.Log(a.svc.app, audit.Entry{Actor: actor, Action: "app." + action, Target: "app:" + g.slug, IP: e.RealIP(),
		Detail: map[string]any{"containers": len(g.containers)}}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	name := displayName(g)
	resource := "app:" + g.slug
	kind := "app." + action
	j, err := a.opts.Jobs.Start(actor, kind, resource, func(ctx context.Context, j *jobs.Job) error {
		err := a.runApp(ctx, j, g, action, actor)
		a.record(actor, action, name, g.slug, err)
		return err
	})
	if err != nil {
		return e.InternalServerError("Could not start the job.", err)
	}
	return e.JSON(http.StatusAccepted, JobStarted{JobID: j.ID, Kind: kind, Resource: resource})
}

// recreatable refuses recreate for anything but a compose project in Yard's apps directory.
func (a *Actions) recreatable(e *core.RequestEvent, g *group) error {
	if !g.managed || g.project == "" || a.opts.Local == nil {
		return e.Error(http.StatusConflict, "Only apps that Yard manages can be recreated. Adopt this one first.", nil)
	}
	return nil
}

// bindPaths are the host paths the app's compose files bind, for the missing-disk check.
func (a *Actions) bindPaths(g *group) []string {
	var out []string
	for _, f := range g.configFiles {
		if b, err := os.ReadFile(f); err == nil {
			out = append(out, compose.BindPaths(string(b), filepath.Dir(f))...)
		}
	}
	for _, c := range g.containers {
		for _, m := range c.Mounts {
			if m.Type == "bind" {
				out = append(out, m.Source)
			}
		}
	}
	return out
}

// runApp does an app-wide action inside its job.
func (a *Actions) runApp(ctx context.Context, j *jobs.Job, g *group, action, actor string) error {
	if action == ActionRecreate {
		return a.compose(ctx, j, g, "", actor)
	}
	order := startOrder(g.containers)
	if action == ActionStop {
		slices.Reverse(order)
	}
	var errs []error
	for i, c := range order {
		if err := ctx.Err(); err != nil {
			return err
		}
		j.Progress(float64(i)/float64(len(order))*100, fmt.Sprintf("%s %s", verb(action), c.Name()))
		j.Logf("%s %s", verb(action), c.Name())
		if err := a.container(ctx, action, c.ID); err != nil && !errors.Is(err, docker.ErrNotFound) {
			j.Logf("%s: %v", c.Name(), err)
			errs = append(errs, fmt.Errorf("%s: %w", c.Name(), err))
		}
	}
	return errors.Join(errs...)
}

func verb(action string) string {
	switch action {
	case ActionStart:
		return "Starting"
	case ActionStop:
		return "Stopping"
	case ActionRestart:
		return "Restarting"
	}
	return "Recreating"
}

func (a *Actions) container(ctx context.Context, action, id string) error {
	switch action {
	case ActionStart:
		return a.explainPort(ctx, a.svc.engine.StartContainer(ctx, id), "")
	case ActionStop:
		return a.svc.engine.StopContainer(ctx, id, 0)
	case ActionRestart:
		return a.explainPort(ctx, a.svc.engine.RestartContainer(ctx, id, 0), "")
	}
	return fmt.Errorf("unknown action %q", action)
}

// explainPort turns a failed start whose published port is taken into the sentence deploy gives ("Port 8080 is in use by
// Immich."), for Docker's engine error and for compose's stderr alike; any other error, and nil, pass through. The engine
// error keeps its status, so a missing container is still a missing container.
func (a *Actions) explainPort(ctx context.Context, err error, project string) error {
	if err == nil {
		return nil
	}
	var apiErr *docker.APIError
	var ee *hostexec.ExitError
	text := ""
	switch {
	case errors.As(err, &apiErr):
		text = apiErr.Message
	case errors.As(err, &ee):
		text = ee.Stderr
	default:
		return err
	}
	pc, ok := ParsePortConflict(text)
	if !ok {
		return err
	}
	msg := PortMessage(pc, PortOwner(ctx, a.svc.engine, a.svc.app, pc, project))
	if apiErr != nil {
		return &docker.APIError{Status: apiErr.Status, Message: msg}
	}
	return errors.New(msg)
}

// compose recreates the whole project, or only service when it is set, with the bundled compose plugin.
func (a *Actions) compose(ctx context.Context, j *jobs.Job, g *group, service, actor string) error {
	// A move's switch recreates through RecreateApp without a note: the move keeps its own record and follower.
	end := a.opts.Intents.Begin(recreate.Intent{Slug: g.slug, Project: g.project, Dir: g.workDir, Files: g.configFiles, Op: recreate.OpRecreate,
		WasRunning: a.opts.Intents.Running(ctx, g.project), Actor: actor})
	defer end()
	return a.composeUp(ctx, g, service, actor, j.Logf)
}

// composeUp is compose with a log function instead of a job, so a caller without a job (a move's switch) can recreate an app too.
func (a *Actions) composeUp(ctx context.Context, g *group, service, actor string, logf func(format string, args ...any)) error {
	args := []string{"compose", "-p", g.project, "--project-directory", g.workDir}
	// A rollback pin next to the app must apply to this recreate too, or it would run the tags again.
	pinned := a.opts.Pinned
	if pinned == nil {
		pinned = compose.HasPin
	}
	for _, f := range compose.WithPin(g.workDir, g.configFiles, pinned(g.workDir)) {
		args = append(args, "-f", f)
	}
	args = append(args, "up", "-d", "--force-recreate")
	if service != "" {
		args = append(args, service)
	}
	logf("$ docker %s", strings.Join(args, " "))
	res, err := a.opts.Local.Run(ctx, hostexec.Cmd{Name: "docker", Args: args, Actor: actor})
	// Compose reports progress on stderr.
	for _, out := range [][]byte{res.Stdout, res.Stderr} {
		for line := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
			if line != "" {
				logf("%s", line)
			}
		}
	}
	if err != nil {
		if explained := a.explainPort(ctx, err, g.project); explained != err {
			return explained
		}
		return fmt.Errorf("docker compose up: %w", err)
	}
	return nil
}

// record puts the outcome of an app-wide action in the activity feed. Container events already report each container;
// this line says who asked and that the whole action finished or failed.
func (a *Actions) record(actor, action, name, slug string, err error) {
	ev := activity.Event{Kind: "app." + action, Level: activity.Info, Actor: actor, Link: "/apps/" + slug}
	switch {
	case err != nil:
		ev.Level, ev.Title, ev.Detail = activity.Failed, fmt.Sprintf("%s could not be %s", name, past(action)), err.Error()
	default:
		ev.Title = fmt.Sprintf("%s %s", name, past(action))
	}
	if _, rerr := activity.Record(a.svc.app, ev); rerr != nil {
		a.svc.app.Logger().Warn("record app action", "app", slug, "error", rerr)
	}
}

func past(action string) string {
	switch action {
	case ActionStart:
		return "started"
	case ActionStop:
		return "stopped"
	case ActionRestart:
		return "restarted"
	}
	return "recreated"
}

// findContainer resolves an ID, ID prefix (12+ characters) or name to a container and the app group around it.
func (a *Actions) findContainer(ctx context.Context, ref string) (docker.Container, *group, error) {
	cs, err := a.svc.engine.Containers(ctx)
	if err != nil {
		return docker.Container{}, nil, fmt.Errorf("list containers: %w", err)
	}
	ref = strings.TrimPrefix(ref, "/")
	for _, c := range cs {
		if c.ID != ref && c.Name() != ref && (len(ref) < 12 || !strings.HasPrefix(c.ID, ref)) {
			continue
		}
		if IsSystem(c) {
			return c, nil, nil
		}
		groups, _ := a.svc.split(cs)
		for _, g := range groups {
			if slices.ContainsFunc(g.containers, func(o docker.Container) bool { return o.ID == c.ID }) {
				return c, g, nil
			}
		}
		return c, nil, nil
	}
	return docker.Container{}, nil, docker.ErrNotFound
}

func (a *Actions) containerAction(e *core.RequestEvent, action string) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	c, g, err := a.findContainer(ctx, e.Request.PathValue("id"))
	if errors.Is(err, docker.ErrNotFound) {
		return e.NotFoundError("There is no such container.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	if IsSystem(c) {
		return e.ForbiddenError("This is one of Yard's own containers; it is not changed from here.", nil)
	}
	if action == ActionRecreate {
		if g == nil || c.Labels[docker.LabelService] == "" {
			return e.Error(http.StatusConflict, "Only containers of apps that Yard manages can be recreated.", nil)
		}
		if err := a.recreatable(e, g); err != nil {
			return err
		}
	}
	actor := audit.UserActor(e.Auth)
	if err := audit.Log(a.svc.app, audit.Entry{Actor: actor, Action: "container." + action, Target: "container:" + c.Name(), IP: e.RealIP(),
		Detail: map[string]any{"id": c.ID}}); err != nil {
		return e.InternalServerError("Could not record the change, so it was not made.", err)
	}
	if action == ActionRecreate {
		return a.recreateContainer(e, g, c, actor)
	}
	if err := a.container(ctx, action, c.ID); err != nil {
		return actionError(e, err)
	}
	return e.JSON(http.StatusOK, ContainerDone{ID: c.ID, Name: c.Name(), Action: action})
}

func (a *Actions) recreateContainer(e *core.RequestEvent, g *group, c docker.Container, actor string) error {
	service := c.Labels[docker.LabelService]
	kind, resource := "container.recreate", "app:"+g.slug
	j, err := a.opts.Jobs.Start(actor, kind, resource, func(ctx context.Context, j *jobs.Job) error {
		err := a.compose(ctx, j, g, service, actor)
		a.record(actor, ActionRecreate, displayName(g)+" ("+service+")", g.slug, err)
		return err
	})
	if err != nil {
		return e.InternalServerError("Could not start the job.", err)
	}
	return e.JSON(http.StatusAccepted, JobStarted{JobID: j.ID, Kind: kind, Resource: resource})
}

// startOrder sorts containers so each comes after the services it depends on (compose's depends_on label), keeping
// the given order otherwise. Cycles and unknown services are ignored rather than failing the action.
func startOrder(cs []docker.Container) []docker.Container {
	byService := map[string][]int{}
	for i, c := range cs {
		byService[c.Labels[docker.LabelService]] = append(byService[c.Labels[docker.LabelService]], i)
	}
	deps := func(c docker.Container) []string {
		var out []string
		for part := range strings.SplitSeq(c.Labels[LabelDependsOn], ",") {
			if name, _, _ := strings.Cut(part, ":"); name != "" {
				out = append(out, name)
			}
		}
		return out
	}
	done := make([]bool, len(cs))
	visiting := make([]bool, len(cs))
	var out []docker.Container
	var visit func(i int)
	visit = func(i int) {
		if done[i] || visiting[i] {
			return
		}
		visiting[i] = true
		for _, d := range deps(cs[i]) {
			for _, k := range byService[d] {
				visit(k)
			}
		}
		visiting[i] = false
		done[i] = true
		out = append(out, cs[i])
	}
	for i := range cs {
		visit(i)
	}
	return out
}

// RunApp starts or stops a whole app and returns when it is done, in dependency order inside the app (a stop runs it
// in reverse). Host updates use it to take apps down and bring them back around a restart or an engine upgrade; no
// job and no activity entry is made here, the caller reports. Errors from several containers are joined.
func (a *Actions) RunApp(ctx context.Context, slug, action string) error {
	if action != ActionStart && action != ActionStop {
		return fmt.Errorf("run app: unsupported action %q", action)
	}
	g, err := a.svc.find(ctx, slug)
	if err != nil {
		return fmt.Errorf("find app %s: %w", slug, err)
	}
	order := startOrder(g.containers)
	if action == ActionStop {
		slices.Reverse(order)
	}
	var errs []error
	for _, c := range order {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.container(ctx, action, c.ID); err != nil && !errors.Is(err, docker.ErrNotFound) {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name(), err))
		}
	}
	return errors.Join(errs...)
}
