// @file logs.go
// @description The example box's container logs: a believable history per service, and a new line every few seconds when following.
//
// Line i of a container was written at its start time plus i spacings, so tail and since cut the same history every
// time. Templates starting with "!" go to stderr; "{n}" becomes a number that varies with the line.
package fakehost

import (
	"context"
	"strconv"
	"strings"
	"time"

	"yard/internal/docker"
)

// maxHistory bounds a log read without tail or since: the fake keeps no more, where a real engine would send weeks.
const maxHistory = 2000

var logTemplates = map[string][]string{
	"drift": {
		"INF request method=GET path=/api/collections/pages/records status=200 duration={n}ms",
		"INF request method=GET path=/api/realtime status=200 duration={n}ms",
		"INF request method=PATCH path=/api/collections/pages/records/k3{n} status=200 duration={n}ms",
		"INF cron job=cleanup_trash removed=0",
		"INF request method=GET path=/api/health status=200 duration=1ms",
	},
	"redis": {
		"1:M {date} * {n} changes in 300 seconds. Saving...",
		"1:M {date} * Background saving started by pid {n}",
		"{n}:C {date} * DB saved on disk",
		"1:M {date} * Background saving terminated with success",
	},
	"immich-server": {
		"[Nest] 7  - {date}     LOG [Api:LoggingInterceptor] GET /api/server/ping 200 {n}ms ::ffff:172.19.0.1",
		"[Nest] 7  - {date}     LOG [Api:LoggingInterceptor] GET /api/timeline/buckets 200 {n}ms ::ffff:172.19.0.1",
		"[Nest] 17  - {date}     LOG [Microservices:MetadataService] Extracted metadata for asset {n}",
		"[Nest] 17  - {date}     LOG [Microservices:JobService] Job thumbnailGeneration completed in {n}ms",
		"![Nest] 17  - {date}    WARN [Microservices:MediaService] Could not extract video duration for asset {n}",
	},
	"immich-ml": {
		"[{date}] INFO [ml.models.base] Loading visual model 'ViT-B-32__openai' to memory",
		"[{date}] INFO [ml.main] Response time {n}ms for clip textual",
		"[{date}] INFO [ml.main] Response time {n}ms for facial-recognition detection",
		"[{date}] INFO [uvicorn.access] 172.19.0.4:{n} - \"POST /predict HTTP/1.1\" 200",
	},
	"postgres": {
		"!{date} UTC [{n}] LOG:  checkpoint starting: time",
		"!{date} UTC [{n}] LOG:  checkpoint complete: wrote {n} buffers (0.4%); 0 WAL file(s) added, 0 removed, 1 recycled",
		"!{date} UTC [{n}] LOG:  automatic vacuum of table \"public.assets\": index scans: 1",
	},
	"jellyfin": {
		"[{date}] [INF] [{n}] Emby.Server.Implementations.ScheduledTasks.TaskManager: Scan Media Library Completed after 0 minute(s) and {n} seconds",
		"[{date}] [INF] [{n}] MediaBrowser.Controller.MediaEncoding.TranscodeManager: VAAPI hardware decoding enabled",
		"[{date}] [INF] [{n}] Jellyfin.Api.Auth.CustomAuthenticationHandler: Session refreshed for user anna",
		"[{date}] [WRN] [{n}] MediaBrowser.Providers.Manager.ProviderManager: Metadata lookup timed out, retrying",
	},
	"homeassistant": {
		"{date} INFO (MainThread) [homeassistant.components.automation.lights_off] Running automation actions",
		"{date} INFO (MainThread) [homeassistant.components.mqtt] Subscribed to zigbee2mqtt/bridge/state",
		"!{date} WARNING (MainThread) [homeassistant.components.sensor] Updating sensor took longer than the scheduled interval",
		"{date} INFO (SyncWorker_{n}) [homeassistant.loader] Loaded hue from homeassistant.components.hue",
	},
	"mosquitto": {
		"{n}: New client connected from 127.0.0.1:{n} as homeassistant (p2, c1, k60).",
		"{n}: Client zigbee2mqtt has exceeded timeout, disconnecting.",
		"{n}: Saving in-memory database to /mosquitto/data/mosquitto.db.",
	},
	"vaultwarden": {
		"[{date}][request][INFO] GET /api/sync",
		"[{date}][response][INFO] (sync) GET /api/sync => 200 OK",
		"[{date}][vaultwarden::api::identity][INFO] User anna@example.net logged in successfully. IP: 192.168.1.{n}",
	},
	"paperless": {
		"[{date}] [INFO] [paperless.management.consumer] Using inotify to watch directory for changes: /usr/src/paperless/consume",
		"[{date}] [INFO] [celery.worker.consumer.connection] Connected to redis://broker:6379//",
		"![{date}] [WARNING] [paperless.parsing] Document is large ({n} pages), OCR may need a lot of memory",
		"![{date}] [ERROR] [gunicorn.error] Worker (pid:{n}) was sent SIGKILL! Perhaps out of memory?",
		"[{date}] [INFO] [paperless.tasks] Retrying consumption of scan_{n}.pdf",
	},
	"gotenberg": {
		"{\"level\":\"info\",\"ts\":{n},\"logger\":\"api\",\"msg\":\"request handled\",\"status\":200,\"latency_human\":\"{n}ms\"}",
		"{\"level\":\"info\",\"ts\":{n},\"logger\":\"chromium\",\"msg\":\"browser restarted\"}",
	},
	"adguard": {
		"{date} [info] dnsproxy: upstream https://dns.quad9.net/dns-query responded in {n}ms",
		"{date} [info] filtering: updated filter list {n}: 41 rules",
		"{date} [info] querylog: flushed {n} entries",
	},
	"uptime-kuma": {
		"{date} [MONITOR] INFO: Monitor #{n} 'Drift': Successful Response: {n} ms | Interval: 60 seconds | Type: http",
		"{date} [MONITOR] WARN: Monitor #4 'Paperless': Failing: connect ECONNREFUSED 172.20.0.2:8000 | Interval: 60 seconds | Type: http",
	},
	"speedtest": {
		"[{date}] production.INFO: Speedtest completed: download {n} Mbps, upload 42 Mbps",
		"[{date}] production.INFO: Scheduler: next run in 6 hours",
	},
	"portainer": {
		"{date} INF github.com/portainer/portainer/api/cmd/portainer/main.go:{n} > starting Portainer | version=2.19.4",
		"!{date} WRN github.com/portainer/portainer/api/http/handler/auth/authenticate.go:{n} > invalid credentials",
	},
	"watchtower": {
		"time=\"{date}\" level=info msg=\"Session done\" Failed=0 Scanned=25 Updated=0 notify=no",
		"time=\"{date}\" level=info msg=\"Scheduling first run: in 24h0m0s\"",
	},
}

// logSpacing is how often a container writes a line, between 15 s and 75 s depending on the container.
func logSpacing(s spec) time.Duration { return time.Duration(15+seed(s.name)%61) * time.Second }

// logLine is line i of a container, written at time at.
func logLine(s spec, i int, at time.Time) docker.LogLine {
	tpls := logTemplates[s.logs]
	if len(tpls) == 0 {
		tpls = []string{"started"}
	}
	t := tpls[(i*7+int(seed(s.name)%5))%len(tpls)]
	line := docker.LogLine{Stream: docker.Stdout, Time: at.UTC()}
	if rest, ok := strings.CutPrefix(t, "!"); ok {
		line.Stream, t = docker.Stderr, rest
	}
	n := strconv.Itoa(3 + (i*37+int(seed(s.name)%91))%400)
	t = strings.ReplaceAll(t, "{n}", n)
	line.Text = strings.ReplaceAll(t, "{date}", at.UTC().Format("2006-01-02 15:04:05"))
	return line
}

// Logs implements docker.Engine.
func (d *Docker) Logs(ctx context.Context, id string, o docker.LogOptions, fn func(docker.LogLine) error) error {
	s, err := d.find(id)
	if err != nil {
		return err
	}
	out := func(l docker.LogLine) error {
		if !o.Timestamps {
			l.Time = time.Time{}
		}
		return fn(l)
	}
	start, sp := d.startedAt(s), logSpacing(s)
	end := d.now()
	if s.down() {
		end = d.stoppedFor(s)
	}
	last := int(end.Sub(start) / sp) // index of the newest line
	first := 0
	if !o.Since.IsZero() && o.Since.After(start) {
		first = int((o.Since.Sub(start) + sp - 1) / sp)
	}
	if o.Tail > 0 && last-o.Tail+1 > first {
		first = last - o.Tail + 1
	}
	if o.Tail <= 0 && o.Since.IsZero() && last-maxHistory+1 > first {
		first = last - maxHistory + 1
	}
	for i := first; i <= last; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := out(logLine(s, i, start.Add(time.Duration(i)*sp))); err != nil {
			return err
		}
	}
	if !o.Follow || s.down() {
		return nil // the engine ends a follow at once for a container that is not running
	}
	tick := time.NewTicker(orDefault(d.LogEvery, 3*time.Second))
	defer tick.Stop()
	for i := last + 1; ; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if err := out(logLine(s, i, d.now())); err != nil {
			return err
		}
	}
}
