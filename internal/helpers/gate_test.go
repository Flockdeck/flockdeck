package helpers

import (
	"errors"
	"testing"
)

func TestInstallPlanGateStopsBeforeAnythingIsReplaced(t *testing.T) {
	f := newFixture(t)
	f.publish("0.3.0")
	plan, err := f.in.PlanVersion(t.Context(), "lens", "0.3.0", false)
	if err != nil {
		t.Fatal(err)
	}
	no := errors.New("no longer allowed")
	if _, err := f.in.InstallPlan(t.Context(), plan, func() error { return no }); !errors.Is(err, no) {
		t.Fatalf("err = %v", err)
	}
	if cur, ok := f.store.Current("lens"); ok {
		t.Fatalf("installed anyway: %s", cur)
	}
}
