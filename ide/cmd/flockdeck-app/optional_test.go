package main

import (
	"context"
	"errors"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type fakeService struct {
	startErr error
	ended    bool
}

func (f *fakeService) ServiceStartup(context.Context, application.ServiceOptions) error {
	return f.startErr
}
func (f *fakeService) ServiceShutdown() error { f.ended = true; return nil }

// A service that cannot start does not stop the app, says it is not
// running, and is not ended; one that starts runs and is ended.
func TestAnOptionalServiceThatFailsLeavesTheAppRunning(t *testing.T) {
	failing := &fakeService{startErr: errors.New("notifications require a valid bundle identifier")}
	s := &optionalService{name: "notifications", inner: failing}
	if err := s.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("the failure reached Wails: %v", err)
	}
	if s.running() {
		t.Error("a service that failed is running")
	}
	if _ = s.ServiceShutdown(); failing.ended {
		t.Error("a service that never started was ended")
	}
	ok := &fakeService{}
	s = &optionalService{name: "badge", inner: ok}
	_ = s.ServiceStartup(context.Background(), application.ServiceOptions{})
	if !s.running() {
		t.Error("a service that started is not running")
	}
	if _ = s.ServiceShutdown(); !ok.ended {
		t.Error("a service that started was not ended")
	}
}
