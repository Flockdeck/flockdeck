package doctor

import (
	"context"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

type stoppedWork []string

func (s stoppedWork) Stopped() []string { return s }

// Background work that stopped for good fails the report, by name; with
// none stopped it passes, and outside the host it says nothing.
func TestTheReportNamesBackgroundWorkThatStopped(t *testing.T) {
	ctx := context.Background()
	got := Background{stoppedWork{"watching files"}}.Run(ctx)
	if len(got) != 1 || got[0].Status != proto.DoctorFail || !strings.Contains(got[0].Detail, "watching files") {
		t.Errorf("stopped: %+v", got)
	}
	if got := (Background{stoppedWork{}}).Run(ctx); len(got) != 1 || got[0].Status != proto.DoctorOK {
		t.Errorf("all running: %+v", got)
	}
	if got := (Background{}).Run(ctx); len(got) != 0 {
		t.Errorf("outside the host: %+v", got)
	}
}
