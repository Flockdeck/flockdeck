package review

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register adds the review methods. checkout resolves a checkout to its
// folder, refusing one that is not the project's, and broadcast tells every
// device that a checkout's drafts changed.
func Register(srv *api.Server, d *Drafts, checkout func(proto.CheckoutParams) (string, error), broadcast func(event string, data any)) {
	// changed answers with the drafts after a change and tells the other devices.
	changed := func(at proto.CheckoutParams, dir string, list proto.ReviewCommentList, err error) (proto.ReviewCommentList, error) {
		if err == nil {
			broadcast("review.changed", proto.CheckoutParams{ProjectID: at.ProjectID, Checkout: dir})
		}
		return list, err
	}
	srv.Handle("review.comments", api.Func(func(_ context.Context, _ *api.Conn, p proto.CheckoutParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		return d.List(dir), nil
	}))
	srv.Handle("review.addComment", api.Func(func(_ context.Context, _ *api.Conn, p proto.AddCommentParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p.CheckoutParams)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		list, err := d.Add(dir, p.LineRange, p.Body)
		return changed(p.CheckoutParams, dir, list, err)
	}))
	srv.Handle("review.editComment", api.Func(func(_ context.Context, _ *api.Conn, p proto.EditCommentParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p.CheckoutParams)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		list, err := d.Edit(dir, p.ID, p.Body)
		return changed(p.CheckoutParams, dir, list, err)
	}))
	srv.Handle("review.deleteComments", api.Func(func(_ context.Context, _ *api.Conn, p proto.DeleteCommentsParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p.CheckoutParams)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		list, err := d.Delete(dir, p.IDs)
		return changed(p.CheckoutParams, dir, list, err)
	}))
	srv.Handle("review.markSent", api.Func(func(_ context.Context, _ *api.Conn, p proto.MarkSentParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p.CheckoutParams)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		list, err := d.MarkSent(dir, p.IDs, p.To)
		return changed(p.CheckoutParams, dir, list, err)
	}))
	srv.Handle("review.resolveComments", api.Func(func(_ context.Context, _ *api.Conn, p proto.ResolveCommentsParams) (proto.ReviewCommentList, error) {
		dir, err := checkout(p.CheckoutParams)
		if err != nil {
			return proto.ReviewCommentList{}, err
		}
		list, err := d.Resolve(dir, p.IDs, p.Resolved)
		return changed(p.CheckoutParams, dir, list, err)
	}))
}
