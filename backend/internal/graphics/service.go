// @file service.go
// @description Package graphics looks after the server's NVIDIA graphics card: it says whether apps can use the card and, on request, installs Ubuntu's signed NVIDIA driver and the NVIDIA Container Toolkit as one audited job (docs/api/graphics.md). It never restarts the server or Docker, never replaces a driver somebody else installed and never touches Docker's daemon.json. This file holds the service and its collaborators.
// Used by: internal/server (wiring).
package graphics

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/metrics"
	"yard/internal/sysbus"
)

// JobSetup is the setup's job kind; it runs on Lane with the other package installs.
const (
	JobSetup = "graphics.setup"
	Lane     = "host:apt"
)

// Options are the service's collaborators; all but Fetch and Now are required.
type Options struct {
	App  core.App
	Exec hostexec.Runner
	Bus  sysbus.Bus
	FS   *hostfs.FS
	Jobs *jobs.Runner
	// Proc and Sys are the host's /proc and /sys.
	Proc, Sys fs.FS
	// Fetch downloads the toolkit repository's key; nil uses an HTTPS client with a timeout.
	Fetch func(ctx context.Context, url string) ([]byte, error)
	Now   func() time.Time
}

// Service looks after the card.
type Service struct {
	o Options

	// starting lets one SetUp look and start at a time.
	starting sync.Mutex
	mu       sync.Mutex
	// refusedAt is when Docker last refused to hand over the card (Refused). It is kept in memory: a Docker restart
	// restarts Yard, and after Yard's own restart one more refused start sets it again.
	refusedAt time.Time
	// usage is the card's last reading (Watch) and usageAt when it was taken.
	usage   *metrics.GraphicsUse
	usageAt time.Time
	// names caches the cards' names from pci.ids, by device id.
	names map[string]string
}

// New returns the service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Fetch == nil {
		o.Fetch = fetchHTTPS
	}
	return &Service{o: o, names: map[string]string{}}
}

func fetchHTTPS(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}
