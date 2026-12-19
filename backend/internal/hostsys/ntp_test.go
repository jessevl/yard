// @file ntp_test.go
// @description The answer to a change of network time shows the new state even when timedated reports it a moment late, as it does on a real box.
package hostsys

import (
	"context"
	"sync/atomic"
	"testing"

	"yard/internal/sysbus"
)

// lagBus reports the old NTP state for the first reads after SetNTP.
type lagBus struct {
	sysbus.Bus
	stale atomic.Int32
}

func (b *lagBus) SetNTP(ctx context.Context, actor string, on bool) error {
	b.stale.Store(3)
	return b.Bus.SetNTP(ctx, actor, on)
}

func (b *lagBus) NTP(ctx context.Context) (sysbus.NTPStatus, error) {
	st, err := b.Bus.NTP(ctx)
	if b.stale.Add(-1) >= 0 {
		st.Enabled = !st.Enabled
	}
	return st, err
}

func TestSwitchingNTPOffAnswersWithTheNewState(t *testing.T) {
	h := newHarness(t)
	h.svc.opts.Bus = &lagBus{Bus: h.bus}
	off := false
	v := decode[SystemView](t, h.do("PUT", "/api/yard/host/system", h.admin, SystemChange{NTP: &off}))
	if v.NTP.Enabled {
		t.Fatalf("the answer still says network time is on: %+v", v.NTP)
	}
}
