package provider

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Projects keeps each project's default provider.
type Projects interface {
	SetProvider(id, provider string) (proto.Project, error)
}

// Register adds the providers methods and settings.setProvider. record writes
// a change to the audit log, by the provider's name only. Each change is
// sent to the Owner windows as providers.changed, so every view shows the
// same list.
func Register(srv *api.Server, s *Service, projects Projects, record func(ctx context.Context, action, target string)) {
	srv.Handle("providers.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.ProviderList, error) {
		return s.List(), nil
	}))
	srv.Handle("providers.set", api.Func(func(ctx context.Context, _ *api.Conn, p proto.ProviderSetParams) (proto.ProviderList, error) {
		kept, err := s.Set(p)
		if err != nil {
			return proto.ProviderList{}, err
		}
		record(ctx, "provider_set", kept.Name)
		list := s.List()
		srv.Broadcast("providers.changed", list)
		return list, nil
	}))
	srv.Handle("providers.remove", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.ProviderList, error) {
		gone, err := s.Remove(p.ID)
		if err != nil {
			return proto.ProviderList{}, err
		}
		record(ctx, "provider_remove", gone.Name)
		list := s.List()
		srv.Broadcast("providers.changed", list)
		return list, nil
	}))
	srv.Handle("providers.test", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		return proto.Empty{}, s.Test(ctx, p.ID)
	}))
	srv.Handle("providers.models", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.ProviderModels, error) {
		models, err := s.Models(ctx, p.ID)
		return proto.ProviderModels{Models: models}, err
	}))
	srv.Handle("providers.status", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.ProviderStatus, error) {
		return s.Status(p.ID)
	}))
	srv.Handle("providers.pull", api.Func(func(ctx context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		if err := s.Download(p.ID); err != nil {
			return proto.Empty{}, err
		}
		found, _ := s.Find(p.ID)
		record(ctx, "provider_pull", found.Name)
		return proto.Empty{}, nil
	}))
	srv.Handle("providers.cancelPull", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		return proto.Empty{}, s.CancelDownload(p.ID)
	}))
	srv.Handle("settings.setProvider", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProviderParams) (proto.Project, error) {
		if _, err := s.Find(p.Provider); err != nil {
			return proto.Project{}, err
		}
		id := p.Provider
		if IsDefaultID(id) {
			id = ""
		}
		return projects.SetProvider(p.ProjectID, id)
	}))
}
