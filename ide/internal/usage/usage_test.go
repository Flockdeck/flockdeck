package usage

import (
	"fmt"
	"github.com/jmwri/flockdeck/ide/internal/statefile/statefiletest"
	"os"
	"path/filepath"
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

// A status line reports several times a second while Claude writes. Clients
// hear at most once a second, with the view as it is then, and a cost that
// moves by less than a cent is no change.
func TestReportsAreSentAtMostOnceASecond(t *testing.T) {
	now := time.Now()
	var sent []proto.Usage
	var late func()
	b, err := Open(t.TempDir(), func(_ string, data any) { sent = append(sent, data.(proto.Usage)) })
	if err != nil {
		t.Fatal(err)
	}
	b.now = func() time.Time { return now }
	b.after = func(_ time.Duration, f func()) { late = f }
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	report := func(usd string) {
		if err := b.Report("a", []byte(`{"cost":{"total_cost_usd":`+usd+`}}`)); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(time.Second)
	report("0.501")
	report("0.502")
	if len(sent) != 2 || late != nil {
		t.Fatalf("a change of less than a cent was sent: %+v", sent)
	}
	report("0.61")
	report("0.72")
	if len(sent) != 2 || late == nil {
		t.Fatalf("sent within the second: %+v", sent)
	}
	now = now.Add(time.Second)
	late()
	if len(sent) != 3 || sent[2].Sessions[0].CostUSD != 0.72 {
		t.Fatalf("after the second: %+v", sent)
	}
}

// A session that has ended used to stay in the list for as long as the host
// ran. Its limits are the sign-in's, so they stay until another session
// reports or they reset.
func TestAnEndedSessionIsForgotten(t *testing.T) {
	now := time.Now()
	b, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b.now = func() time.Time { return now }
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	reset := now.Add(time.Hour).Unix()
	r := fmt.Appendf(nil, `{"cost":{"total_cost_usd":1},"rate_limits":{"five_hour":{"used_percentage":40,"resets_at":%d}}}`, reset)
	if err := b.Report("a", r); err != nil {
		t.Fatal(err)
	}
	if err := b.Report("b", []byte(`{"cost":{"total_cost_usd":2}}`)); err != nil {
		t.Fatal(err)
	}
	b.Forget("a")
	u := b.Get()
	if len(u.Sessions) != 1 || u.Sessions[0].ID != "b" {
		t.Fatalf("sessions: %+v", u.Sessions)
	}
	if len(u.Windows) != 1 || u.Windows[0].Percent != 40 {
		t.Fatalf("the sign-in's limits went with the session: %+v", u.Windows)
	}
	// A report sent just before the session ended does not bring it back,
	// nor its model.
	if err := b.Report("a", []byte(`{"cost":{"total_cost_usd":3},"model":{"id":"m"}}`)); err != nil {
		t.Fatal(err)
	}
	if u := b.Get(); len(u.Sessions) != 1 || u.Sessions[0].ID != "b" {
		t.Fatalf("a forgotten session came back: %+v", u.Sessions)
	}
	if _, ok := b.model["a"]; ok {
		t.Fatal("a forgotten session's model was kept")
	}
	now = now.Add(2 * time.Hour)
	if w := b.Get().Windows; len(w) != 0 {
		t.Fatalf("a limit that has reset is still shown: %+v", w)
	}
	b.Forget("nobody")

	// Resumed later, the session has the same id, its conversation's, and is
	// listed again.
	if err := b.Report("a", []byte(`{"cost":{"total_cost_usd":3}}`)); err != nil {
		t.Fatal(err)
	}
	if u := b.Get(); len(u.Sessions) != 2 {
		t.Fatalf("a resumed session was left out: %+v", u.Sessions)
	}
}

// /model in the terminal changes what a session runs on; its status line says
// so, and the host passes it on.
func TestTheModelIsTheOneTheStatusLineNames(t *testing.T) {
	b, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	model := func() string { return b.Get().Sessions[0].Model }
	for _, c := range []struct{ payload, want string }{
		{`{"model":{"id":"claude-opus-5-5","display_name":"Opus 5.5"}}`, "Opus 5.5"},
		{`{"model":{"id":"claude-haiku-5-5"}}`, "claude-haiku-5-5"},
		{`{"cost":{"total_cost_usd":1}}`, "claude-haiku-5-5"}, // a report without one keeps the last
		{`{"model":{"id":"x","display_name":"Sonnet‮"}}`, "x"},
	} {
		if err := b.Report("s", []byte(c.payload)); err != nil {
			t.Fatal(err)
		}
		if got := model(); got != c.want {
			t.Fatalf("%s: model %q, want %q", c.payload, got, c.want)
		}
	}
	if _, err := b.SetStatusLine(false); err != nil || len(b.model) != 0 {
		t.Fatalf("turning off kept the models: %v", err)
	}
}

// A session that ended before its first report was taken in was not
// remembered as ended, so that report put it on the list for good.
func TestAFirstReportAfterTheEndIsIgnored(t *testing.T) {
	b, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetStatusLine(true); err != nil {
		t.Fatal(err)
	}
	b.Forget("late")
	if err := b.Report("late", []byte(`{"cost":{"total_cost_usd":1}}`)); err != nil {
		t.Fatal(err)
	}
	if u := b.Get(); len(u.Sessions) != 0 {
		t.Fatalf("an ended session is listed: %+v", u.Sessions)
	}
}

// A damaged usage.json is moved aside, kept, and reading starts off.
func TestADamagedUsageFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	movedAside := statefiletest.Damage(t, filepath.Join(dir, "usage.json"))
	b, err := Open(dir, nil)
	if err != nil || b.Enabled() {
		t.Fatal(err)
	}
	movedAside()
}
