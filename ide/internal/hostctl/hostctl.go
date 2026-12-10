// Package hostctl answers the host.* methods: what is running, and its log.
package hostctl

import (
	"context"
	"runtime"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/hostlog"
	"github.com/jmwri/flockdeck/ide/proto"
)

const tail = 500

// readAll is the log's text, replaced by a test.
var readAll = (*hostlog.Log).All

// Register answers host.status, host.logs and host.logsDownload. log is nil
// when the log file could not be opened.
func Register(srv *api.Server, version string, log *hostlog.Log) {
	srv.Handle("host.status", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.HostStatus, error) {
		return proto.HostStatus{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH}, nil
	}))
	missing := api.Errorf(proto.CodeUnavailable, "there is no log file")
	srv.Handle("host.logs", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.LogTail, error) {
		if log == nil {
			return proto.LogTail{}, missing
		}
		lines, err := log.Tail(tail)
		return proto.LogTail{Lines: lines}, err
	}))
	srv.Handle("host.logsDownload", api.Func(func(ctx context.Context, c *api.Conn, _ proto.Empty) (proto.StreamResult, error) {
		if log == nil {
			return proto.StreamResult{}, missing
		}
		// Reserved before the files are read, as files.read does, and again if
		// the log grew in between.
		size := log.Size()
		release, err := c.Reserve(size)
		if err != nil {
			return proto.StreamResult{}, err
		}
		opened := false
		defer func() {
			if !opened {
				release()
			}
		}()
		data, err := readAll(log)
		if err != nil {
			return proto.StreamResult{}, err
		}
		if grown := int64(len(data)) - size; grown > 0 {
			// Refused, the first is released on the way out.
			more, err := c.Reserve(grown)
			if err != nil {
				return proto.StreamResult{}, err
			}
			first := release
			release = func() { first(); more() }
		}
		id, err := c.Stream(ctx, func(st *api.Stream) error {
			_, _ = st.Write(data)
			return nil
		}, release)
		opened = err == nil
		return proto.StreamResult{Stream: id}, err
	}))
}
