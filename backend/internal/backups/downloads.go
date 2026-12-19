// @file downloads.go
// @description Downloads from a restore point that the browser saves itself. The page asks for a download
// (admin, audited); Yard finds the file or folder in the backup and answers with a one-time link that works for two
// minutes. The browser then opens the link as an ordinary download, so the bytes go straight to disk with the
// browser's own progress, and nothing is held in memory: restic streams a file as it is and a folder as a zip.
// Used by: api_downloads.go.
package backups

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"path"
	"sync"
	"time"
)

// DownloadTTL is how long a download link works. It is used once, right away, by the browser that asked for it.
const DownloadTTL = 2 * time.Minute

// DownloadRequest names one file or folder of a restore point: by its path, or with Names by its real name in an
// app's name index.
type DownloadRequest struct {
	Destination string `json:"destination"`
	Snapshot    string `json:"snapshot"`
	Path        string `json:"path"`
	Names       bool   `json:"names"`
	Workspace   string `json:"workspace"`
	Trash       bool   `json:"trash"`
}

// DownloadTicket is the answer: the link to open, the name the file is saved under, its size when it is one file
// (0 for a folder's zip, whose size is known only at the end) and when the link stops working.
type DownloadTicket struct {
	URL     string    `json:"url"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Folder  bool      `json:"folder"`
	Expires time.Time `json:"expires"`
}

type ticket struct {
	req     DownloadRequest
	actor   string
	snap    string
	name    string
	folder  bool
	size    int64
	expires time.Time
}

type ticketBox struct {
	mu sync.Mutex
	m  map[string]*ticket
}

// put stores t under a new random key and drops the links that ran out.
func (b *ticketBox) put(t *ticket, now time.Time) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("download link: %w", err)
	}
	key := base64.RawURLEncoding.EncodeToString(raw)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]*ticket{}
	}
	for k, old := range b.m {
		if now.After(old.expires) {
			delete(b.m, k)
		}
	}
	b.m[key] = t
	return key, nil
}

// take returns the ticket once; a second use, or a use after it ran out, finds nothing.
func (b *ticketBox) take(key string, now time.Time) (*ticket, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.m[key]
	delete(b.m, key)
	if !ok || now.After(t.expires) {
		return nil, false
	}
	return t, true
}

// PrepareDownload finds the file or folder in the restore point and returns a one-time link to it.
func (s *Service) PrepareDownload(ctx context.Context, actor string, req DownloadRequest) (DownloadTicket, error) {
	t := &ticket{req: req, actor: s.actorFor(actor), expires: s.o.Now().Add(DownloadTTL)}
	if req.Names {
		_, rows, err := s.namesRows(ctx, t.actor, req.Destination, req.Snapshot, req.Workspace, req.Path, req.Trash)
		if err != nil {
			return DownloadTicket{}, err
		}
		t.snap, t.name, t.folder = req.Snapshot, path.Base(req.Path)+".zip", true
		for _, row := range rows {
			if row.Path != req.Path {
				continue
			}
			switch row.Kind {
			case IdxNative:
				return DownloadTicket{}, invalid("Pages and task lists come back with a full restore of the app; they are not stored as files.")
			case IdxFile:
				t.name, t.folder, t.size = path.Base(req.Path), false, row.Size
			}
		}
	} else {
		n, snap, err := s.findNode(ctx, t.actor, req.Destination, req.Snapshot, req.Path)
		if err != nil {
			return DownloadTicket{}, err
		}
		t.snap, t.folder = snap, n.Type == "dir"
		t.name, t.size = path.Base(req.Path), n.Size
		if t.folder {
			t.name, t.size = t.name+".zip", 0
		}
	}
	key, err := s.tickets.put(t, s.o.Now())
	if err != nil {
		return DownloadTicket{}, err
	}
	return DownloadTicket{URL: "/api/yard/backups/downloads/" + key, Name: t.name, Size: t.size, Folder: t.folder, Expires: t.expires}, nil
}

// OpenDownload takes a link's ticket. ErrNotFound when it was used already or ran out.
func (s *Service) OpenDownload(key string) (DownloadTicket, *ticket, error) {
	t, ok := s.tickets.take(key, s.o.Now())
	if !ok {
		return DownloadTicket{}, nil, fmt.Errorf("download link used or out of time: %w", ErrNotFound)
	}
	return DownloadTicket{Name: t.name, Size: t.size, Folder: t.folder}, t, nil
}

// StreamDownload writes what the ticket names to w.
func (s *Service) StreamDownload(ctx context.Context, t *ticket, w io.Writer) error {
	if t.req.Names {
		return s.DownloadNames(ctx, t.actor, t.req.Destination, t.snap, t.req.Workspace, t.req.Path, t.req.Trash, func(string, string) io.Writer { return w })
	}
	_, r, err := s.destRepo(ctx, t.req.Destination)
	if err != nil {
		return err
	}
	defer r.Close()
	return s.restic.DumpPath(ctx, r.Repo, t.actor, t.snap, s.hostPath(t.req.Path), t.folder, w)
}

// findNode looks p up in its parent folder of the restore point and returns it with the snapshot's full id.
func (s *Service) findNode(ctx context.Context, actor, destID, snapID, p string) (Node, string, error) {
	if !path.IsAbs(p) || path.Clean(p) != p || badPattern(p) || p == "/" {
		return Node{}, "", invalid("Choose a file or a folder.")
	}
	_, r, err := s.destRepo(ctx, destID)
	if err != nil {
		return Node{}, "", err
	}
	defer r.Close()
	sn, err := s.snapshot(ctx, r, actor, snapID)
	if err != nil {
		return Node{}, "", err
	}
	nodes, err := s.restic.Ls(ctx, r.Repo, actor, sn.ID, s.hostPath(path.Dir(p)))
	if err != nil {
		return Node{}, "", err
	}
	for _, n := range nodes {
		if n.Name != path.Base(p) {
			continue
		}
		if n.Type != "file" && n.Type != "dir" {
			return Node{}, "", invalid("Only files and folders can be downloaded.")
		}
		return n, sn.ID, nil
	}
	return Node{}, "", fmt.Errorf("restore point has no %s: %w", p, ErrNotFound)
}
