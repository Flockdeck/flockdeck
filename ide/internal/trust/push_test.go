package trust

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestRevokeDeletesThePushSubscription(t *testing.T) {
	f := setup(t)
	f.added("phone", proto.RoleWatch, Shell, Shell)
	sub := &PushSub{Endpoint: "https://push.example/phone-endpoint", Kinds: proto.PushKinds{Waiting: true}}
	if err := f.s.SetPush("phone", sub); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(filepath.Join(f.s.o.Dir, listFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(read(), "phone-endpoint") || len(f.s.PushDevices()) != 1 {
		t.Fatal("not stored")
	}
	if _, err := f.s.Revoke(context.Background(), "phone", Shell); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(), "phone-endpoint") || len(f.s.PushDevices()) != 0 {
		t.Fatal("kept after the revoke")
	}
	if err := f.s.SetPush("phone", sub); err != ErrNoDevice {
		t.Fatalf("a revoked device subscribed: %v", err)
	}
}
