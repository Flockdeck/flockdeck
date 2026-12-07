package usage

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestOffByDefaultAndKept(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b.Enabled() {
		t.Fatal("reading is on before anyone turned it on")
	}
	if err := b.Report("a", []byte(`{"cost":{"total_cost_usd":1}}`)); err != nil || len(b.Get().Sessions) != 0 {
		t.Fatalf("a report while off was kept: %v %+v", err, b.Get())
	}
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	if b, err = Open(dir, nil); err != nil || !b.Enabled() {
		t.Fatalf("the switch was not kept: %v", err)
	}
}

func TestReports(t *testing.T) {
	var sent []proto.Usage
	b, err := Open(t.TempDir(), func(_ string, data any) { sent = append(sent, data.(proto.Usage)) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	reset := time.Now().Add(time.Hour).Unix()
	sub := fmt.Appendf(nil, `{"session_id":"c1","cost":{"total_cost_usd":0.84},
		"context_window":{"used_percentage":31.4},
		"rate_limits":{"seven_day":{"used_percentage":61,"resets_at":%[1]d},"five_hour":{"used_percentage":38,"resets_at":%[1]d}}}`, reset)
	if err := b.Report("sub", sub); err != nil {
		t.Fatal(err)
	}
	before := len(sent)
	if err := b.Report("sub", sub); err != nil || len(sent) != before {
		t.Fatalf("an unchanged report was sent again: %v", err)
	}
	u := b.Get()
	if len(u.Windows) != 2 || u.Windows[0].Name != "five_hour" || u.Windows[0].Percent != 38 || u.Windows[1].Percent != 61 {
		t.Fatalf("windows: %+v", u.Windows)
	}
	if s := u.Sessions[0]; s.CostUSD != 0.84 || s.ContextPercent == nil || *s.ContextPercent != 31 {
		t.Fatalf("session: %+v", s)
	}

	// An API key sign-in reports a cost and no limits.
	if _, err := b.SetStatusLine(false); err != nil || len(b.Get().Windows) != 0 {
		t.Fatalf("turning off kept readings: %v", err)
	}
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	if err := b.Report("key", []byte(`{"cost":{"total_cost_usd":0.2}}`)); err != nil {
		t.Fatal(err)
	}
	u = b.Get()
	if len(u.Windows) != 0 || u.Sessions[0].CostUSD != 0.2 || u.Sessions[0].ContextPercent != nil {
		t.Fatalf("api key: %+v", u)
	}
}
