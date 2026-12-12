package doctor

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register answers host.doctor, which only an owner may ask.
func Register(srv *api.Server, version string, s Sources) {
	srv.Handle("host.doctor", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.DoctorReport, error) {
		return Examine(ctx, version, s), nil
	}))
}
