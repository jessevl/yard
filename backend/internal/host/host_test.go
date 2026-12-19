// @file host_test.go
// @description Opens the example box and checks that its gateways write to the audit log.
package host

import (
	"context"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/config"
	"yard/internal/disks"
	"yard/internal/hostexec"
	"yard/internal/testutil"
)

func TestFakeHostAudits(t *testing.T) {
	app := testutil.NewApp(t)
	h, err := Open(context.Background(), app, config.Config{Host: config.HostFake, DataRoot: t.TempDir()}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if !h.Fake || h.Docker == nil || h.Bus == nil || h.FS == nil {
		t.Fatalf("incomplete fake host: %+v", h)
	}
	if _, err := h.Exec.Run(context.Background(), hostexec.Cmd{Name: "lsblk", Args: disks.LsblkArgs()}); err != nil {
		t.Fatal(err)
	}
	if err := h.Bus.SetHostname(context.Background(), "user:abc", "pear"); err != nil {
		t.Fatal(err)
	}
	for action, actor := range map[string]string{"host.run": "system", "host.hostname": "user:abc"} {
		n, err := app.CountRecords("audit", dbx.HashExp{"action": action, "actor": actor})
		if err != nil || n != 1 {
			t.Errorf("audit %s by %s: %d records, err %v", action, actor, n, err)
		}
	}
}
