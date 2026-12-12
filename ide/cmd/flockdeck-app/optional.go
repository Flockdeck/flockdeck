package main

import (
	"context"
	"log"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// startable is a Wails service with a start and an end.
type startable interface {
	ServiceStartup(ctx context.Context, options application.ServiceOptions) error
	ServiceShutdown() error
}

// optionalService is a service the app runs without when it cannot start:
// Wails ends the whole app when a service's start fails, and notifications
// fail to start where the system has none to give, such as a Mac app run
// outside an app bundle, or Linux with no session bus. The window, the tray
// and the badge do not need them.
type optionalService struct {
	name  string
	inner startable
	up    atomic.Bool
}

func (s *optionalService) ServiceName() string { return s.name }

func (s *optionalService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if err := s.inner.ServiceStartup(ctx, options); err != nil {
		log.Printf("%s: %v; carrying on without them", s.name, err)
		return nil
	}
	s.up.Store(true)
	return nil
}

func (s *optionalService) ServiceShutdown() error {
	if !s.up.Load() {
		return nil
	}
	return s.inner.ServiceShutdown()
}

// running reports whether the service started.
func (s *optionalService) running() bool { return s.up.Load() }
