// @file nvidiasmi_test.go
// @description nvidia-smi may only read: anything else is refused, and the readings that work stay out of the audit log.
package hostexec

import (
	"context"
	"testing"
)

func TestNvidiaSmiOnlyReadsACard(t *testing.T) {
	audited := 0
	f := NewFake(Options{Audit: func(AuditRecord) { audited++ }})
	f.Chain(func(Cmd) (Answer, bool) { return Answer{Stdout: "0, 1, 6138, 45, 7.5, 70\n"}, true })
	if _, err := f.Run(context.Background(), Cmd{Name: "nvidia-smi", Args: CardReading("0000:01:00.0")}); err != nil || audited != 0 {
		t.Fatalf("a reading: %v, %d records", err, audited)
	}
	for _, args := range [][]string{nil, {"-pl", "40"}, {"--gpu-reset"}, CardReading("0"), append(CardReading("0000:01:00.0"), "-pm", "0")} {
		if _, err := f.Run(context.Background(), Cmd{Name: "nvidia-smi", Args: args}); err == nil {
			t.Errorf("%v ran", args)
		}
	}
}
