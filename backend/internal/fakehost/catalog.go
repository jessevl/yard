// @file catalog.go
// @description What runs on the example box: the apps and containers, and the images, volumes and networks around them.
//
// CPU is the share of the whole machine (what the Overview and Apps screens show) and memory is MiB without page
// cache, as `docker stats` prints it. Per-app sums match the example Apps list (Immich 11.4% and 2.6 GiB). The
// Overview says 7.1 GB in all while the rows add up to 6.6 GiB; the box lands at about 7.14 GB (6.65 GiB) in all.
package fakehost

import "time"

// Host facts, as the Overview header shows them: "Ubuntu 24.04.3 LTS · Docker 28.4 · Intel N100, 4 cores · 16 GB · up 23 days".
const (
	hostName      = "orchard"
	hostOS        = "Ubuntu 24.04.3 LTS"
	hostKernel    = "6.8.0-85-generic"
	dockerVersion = "28.4.0"
	dockerAPI     = "1.51"
	hostCPUs      = 4
	hostMemTotal  = 16404975616 // what /proc/meminfo reports for 16 GB with the N100's graphics carve-out
	composeVer    = "2.39.2"
	mib           = 1 << 20
)

// spec is one container on the box.
type spec struct {
	project  string // compose project; "" for a standalone container
	workDir  string // compose working directory
	service  string
	name     string
	image    string
	runImage string // the image ID the container was created from, once it was recreated after a pull or a pin; "" means the first one
	state    string // running, restarting, exited
	health   string // "", healthy, unhealthy
	cpu      float64
	memMiB   float64
	limit    int64 // memory limit in bytes, 0 = none
	network  string
	ports    []port
	mounts   []mnt
	extra    map[string]string // labels beyond the compose ones (yard.files…)
	devices  []string          // host device paths passed through
	logs     string            // key into logTemplates
	tty      bool
	started  time.Time // set when someone started the container; zero keeps the box's own story
	stopped  time.Time // likewise for a stop
}

type port struct {
	private, public uint16
	proto           string
}

// mnt is a mount: a volume when src has no leading slash, a bind otherwise.
type mnt struct{ src, dst string }

func app(slug string, cs ...spec) []spec {
	for i := range cs {
		cs[i].project = slug
		cs[i].workDir = "/srv/yard/apps/" + slug
		if cs[i].name == "" {
			cs[i].name = slug + "-" + cs[i].service + "-1"
		}
		if cs[i].state == "" {
			cs[i].state = "running"
		}
	}
	return cs
}

// catalog lists every container: nine managed apps with 23 containers, then the two unmanaged ones.
func catalog() []spec {
	var all []spec
	for _, a := range [][]spec{
		app("drift",
			spec{service: "drift", image: "ghcr.io/jessevl/drift:2.4.1", health: "healthy", cpu: 1.6, memMiB: 800, network: "yard",
				ports: []port{{8090, 0, "tcp"}}, mounts: []mnt{{"drift_drift-data", "/data"}}, extra: map[string]string{"yard.backup.index": "/data/storage/index", "yard.backup.restore": "/api/suite/restore"}, logs: "drift"},
			spec{service: "redis", image: "docker.io/valkey/valkey:8-bookworm", health: "healthy", cpu: 0.1, memMiB: 20, network: "yard", logs: "redis"},
		),
		app("immich",
			spec{service: "immich-server", image: "ghcr.io/immich-app/immich-server:v1.131.3", health: "healthy", cpu: 3.2, memMiB: 512, network: "immich_default",
				ports: []port{{2283, 2283, "tcp"}}, mounts: []mnt{{"/mnt/photos/library", "/usr/src/app/upload"}, {"/etc/localtime", "/etc/localtime"}},
				devices: []string{"/dev/dri"}, logs: "immich-server"},
			spec{service: "immich-machine-learning", image: "ghcr.io/immich-app/immich-machine-learning:v1.131.3", health: "healthy", cpu: 7.6, memMiB: 1946,
				limit: 8 << 30, network: "immich_default", mounts: []mnt{{"immich_model-cache", "/cache"}}, logs: "immich-ml"},
			spec{service: "redis", image: "docker.io/valkey/valkey:8-bookworm", health: "healthy", cpu: 0.2, memMiB: 14, network: "immich_default", logs: "redis"},
			spec{service: "database", image: "ghcr.io/immich-app/postgres:14-vectorchord0.4.3", health: "healthy", cpu: 0.4, memMiB: 180, network: "immich_default",
				mounts: []mnt{{"immich_pgdata", "/var/lib/postgresql/data"}}, logs: "postgres"},
		),
		app("jellyfin",
			spec{service: "jellyfin", image: "docker.io/jellyfin/jellyfin:10.11.2", health: "healthy", cpu: 0.8, memMiB: 640, network: "yard",
				ports: []port{{8096, 8096, "tcp"}}, mounts: []mnt{{"jellyfin_config", "/config"}, {"jellyfin_cache", "/cache"}, {"/mnt/data2/Media", "/media"}},
				extra:   map[string]string{"yard.files": "/media", "yard.files.owned": "/media/library"},
				devices: []string{"/dev/dri"}, logs: "jellyfin"},
		),
		app("homeassistant",
			spec{service: "homeassistant", image: "ghcr.io/home-assistant/home-assistant:2026.10.2", cpu: 1.4, memMiB: 380, network: "host",
				mounts: []mnt{{"homeassistant_config", "/config"}, {"/run/dbus", "/run/dbus"}}, logs: "homeassistant"},
			spec{service: "mosquitto", image: "docker.io/library/eclipse-mosquitto:2.0.22", cpu: 0.2, memMiB: 30, network: "host",
				mounts: []mnt{{"homeassistant_mosquitto-data", "/mosquitto/data"}}, logs: "mosquitto"},
		),
		app("vaultwarden",
			spec{service: "vaultwarden", image: "docker.io/vaultwarden/server:1.34.3", health: "healthy", cpu: 0.1, memMiB: 38, network: "yard",
				ports: []port{{80, 0, "tcp"}}, mounts: []mnt{{"vaultwarden_data", "/data"}}, logs: "vaultwarden"},
		),
		app("paperless",
			spec{service: "webserver", image: "ghcr.io/paperless-ngx/paperless-ngx:2.18.4", state: "restarting", health: "unhealthy", cpu: 0.9, memMiB: 1500,
				limit: 2 << 30, network: "paperless_default", ports: []port{{8000, 8000, "tcp"}},
				mounts: []mnt{{"paperless_data", "/usr/src/paperless/data"}, {"paperless_media", "/usr/src/paperless/media"}, {"/mnt/data2/Scans/consume", "/usr/src/paperless/consume"}},
				logs:   "paperless"},
			spec{service: "broker", image: "docker.io/library/redis:7.4", cpu: 0.1, memMiB: 24, network: "paperless_default",
				mounts: []mnt{{"paperless_redisdata", "/data"}}, logs: "redis"},
			spec{service: "db", image: "docker.io/library/postgres:16", cpu: 0.2, memMiB: 210, network: "paperless_default",
				mounts: []mnt{{"paperless_pgdata", "/var/lib/postgresql/data"}}, logs: "postgres"},
			spec{service: "gotenberg", image: "docker.io/gotenberg/gotenberg:8.20", cpu: 0.1, memMiB: 160, network: "paperless_default", logs: "gotenberg"},
		),
		app("adguard",
			spec{service: "adguardhome", image: "docker.io/adguard/adguardhome:v0.107.67", cpu: 0.3, memMiB: 96, network: "yard",
				ports: []port{{53, 53, "tcp"}, {53, 53, "udp"}, {3000, 0, "tcp"}}, mounts: []mnt{{"adguard_work", "/opt/adguardhome/work"}, {"adguard_conf", "/opt/adguardhome/conf"}},
				logs: "adguard"},
		),
		app("uptime-kuma",
			spec{service: "uptime-kuma", image: "docker.io/louislam/uptime-kuma:2.0.2", health: "healthy", cpu: 0.4, memMiB: 120, network: "yard",
				ports: []port{{3001, 0, "tcp"}}, mounts: []mnt{{"uptime-kuma_data", "/app/data"}}, logs: "uptime-kuma"},
		),
		app("speedtest",
			spec{service: "speedtest-tracker", image: "lscr.io/linuxserver/speedtest-tracker:1.6.4", state: "exited", network: "yard",
				ports: []port{{80, 0, "tcp"}}, mounts: []mnt{{"/srv/yard/apps/speedtest/config", "/config"}}, logs: "speedtest"},
		),
	} {
		all = append(all, a...)
	}
	return append(all,
		// An old portainer started from a compose file in a home directory: unmanaged, offered for adoption.
		spec{project: "portainer", workDir: "/opt/portainer", service: "portainer", name: "portainer", image: "docker.io/portainer/portainer-ce:2.19.4",
			state: "running", cpu: 0.1, memMiB: 120, network: "bridge", ports: []port{{9443, 9443, "tcp"}, {8000, 0, "tcp"}},
			mounts: []mnt{{"/var/run/docker.sock", "/var/run/docker.sock"}, {"portainer_data", "/data"}}, logs: "portainer"},
		// watchtower from a plain `docker run`: no compose labels at all.
		spec{name: "watchtower", image: "docker.io/containrrr/watchtower:latest", state: "running", health: "healthy", cpu: 0.05, memMiB: 18, network: "bridge",
			mounts: []mnt{{"/var/run/docker.sock", "/var/run/docker.sock"}}, logs: "watchtower"},
	)
}

// networks are the box's six networks: the engine's three, Yard's shared app network and two compose defaults.
var networks = []struct {
	name, driver, subnet, project string
}{
	{"bridge", "bridge", "172.17.0.0/16", ""},
	{"host", "host", "", ""},
	{"none", "null", "", ""},
	{"yard", "bridge", "172.18.0.0/16", ""},
	{"immich_default", "bridge", "172.19.0.0/16", "immich"},
	{"paperless_default", "bridge", "172.20.0.0/16", "paperless"},
}

// volumeSizes are the box's 16 named volumes and their sizes in MiB; every one is mounted by a container above.
var volumeSizes = []struct {
	name string
	mib  int64
}{
	{"adguard_conf", 1}, {"adguard_work", 180}, {"drift_drift-data", 2300},
	{"homeassistant_config", 860}, {"homeassistant_mosquitto-data", 3}, {"immich_model-cache", 1200}, {"immich_pgdata", 4198},
	{"jellyfin_cache", 2900}, {"jellyfin_config", 640}, {"paperless_data", 700}, {"paperless_media", 9400},
	{"paperless_pgdata", 260}, {"paperless_redisdata", 2}, {"portainer_data", 12}, {"uptime-kuma_data", 95}, {"vaultwarden_data", 18},
}

// extraImages are images no container uses: earlier versions kept after updates, tools pulled once, and dangling
// layers (no tag). With the 18 images the containers use they make the 39 of the example box.
var extraImages = []struct {
	ref     string // "" for a dangling image
	mib     int64
	daysAgo int
}{
	{"ghcr.io/immich-app/immich-server:v1.130.3", 1780, 40},
	{"ghcr.io/immich-app/immich-machine-learning:v1.130.3", 1210, 40},
	{"ghcr.io/jessevl/drift:2.4.0", 96, 30},
	{"ghcr.io/jessevl/drift:2.3.2", 94, 62},
	{"docker.io/jellyfin/jellyfin:10.11.0", 1490, 35},
	{"docker.io/jellyfin/jellyfin:10.10.7", 1460, 120},
	{"ghcr.io/home-assistant/home-assistant:2026.10.1", 1880, 14},
	{"ghcr.io/home-assistant/home-assistant:2026.9.4", 1870, 28},
	{"docker.io/vaultwarden/server:1.34.1", 250, 90},
	{"ghcr.io/paperless-ngx/paperless-ngx:2.17.1", 1310, 60},
	{"docker.io/adguard/adguardhome:v0.107.65", 75, 50},
	{"docker.io/louislam/uptime-kuma:1.23.16", 440, 110},
	{"docker.io/library/postgres:15", 425, 200},
	{"docker.io/library/hello-world:latest", 0, 300},
	{"docker.io/library/alpine:3.20", 8, 150},
	{"docker.io/library/ubuntu:24.04", 78, 150},
	{"docker.io/library/nginx:1.27-alpine", 48, 180},
	{"", 1790, 70},
	{"", 1200, 70},
	{"", 410, 95},
	{"", 1305, 100},
}

// appNames are the names the example box shows where they differ from the prettified slug; the compose files carry them as
// the yard.name label.
var appNames = map[string]string{
	"homeassistant": "Home Assistant",
	"paperless":     "Paperless-ngx",
	"adguard":       "AdGuard Home",
	"speedtest":     "Speedtest Tracker",
}

// baseEnv is what every image sets; envs adds each container's own variables, secrets included, so the inspect view
// has something to mask.
var baseEnv = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "TZ=Europe/Amsterdam"}

var envs = map[string][]string{
	"immich-immich-server-1":        {"DB_HOSTNAME=database", "DB_USERNAME=postgres", "DB_PASSWORD=do-not-leak", "REDIS_HOSTNAME=redis"},
	"immich-database-1":             {"POSTGRES_USER=postgres", "POSTGRES_PASSWORD=do-not-leak", "POSTGRES_DB=immich"},
	"paperless-webserver-1":         {"PAPERLESS_REDIS=redis://broker:6379", "PAPERLESS_DBHOST=db", "PAPERLESS_DBPASS=do-not-leak", "PAPERLESS_SECRET_KEY=do-not-leak", "PAPERLESS_URL=https://docs.local"},
	"paperless-db-1":                {"POSTGRES_DB=paperless", "POSTGRES_USER=paperless", "POSTGRES_PASSWORD=do-not-leak"},
	"vaultwarden-vaultwarden-1":     {"DOMAIN=https://vault.example.net", "ADMIN_TOKEN=do-not-leak", "SIGNUPS_ALLOWED=false"},
	"drift-drift-1":                 {"DRIFT_URL=https://drift.local", "DRIFT_SMTP_PASSWORD=do-not-leak"},
	"homeassistant-homeassistant-1": {"DISABLE_JEMALLOC=true"},
}

// strayVolumes are volumes no container mounts, as an old install or a removed container leaves behind: they give the
// Volumes page's clean-up something to show. One is anonymous (a 64-character name), one belonged to an app that was
// never adopted and one to a project Yard no longer manages. Their sizes are in MiB.
var strayVolumes = []struct {
	name string
	mib  int64
}{
	{hexID("anonymous-volume", "1"), 14}, {"nextcloud_data", 8200},
}

// strayNetwork is a compose default network left behind by a project that was taken down.
var strayNetwork = struct{ name, driver, subnet, project string }{"nextcloud_default", "bridge", "172.21.0.0/16", "nextcloud"}

// buildCache is the box's build cache records (Docker builds Jelle did by hand): one is in use by a running build.
var buildCache = []struct {
	id, desc string
	mib      int64
	inUse    bool
}{
	{"vk3p1x9", "[builder 3/6] RUN npm ci", 740, false},
	{"m8r2c4d", "[builder 2/6] COPY package*.json ./", 12, false},
	{"q7w5e1z", "docker-image://docker.io/library/node:22-alpine", 168, false},
	{"b2n6t0y", "[builder 5/6] RUN npm run build", 420, true},
}

func init() { networks = append(networks, strayNetwork) }
