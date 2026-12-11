package files

import (
	"context"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// todoComment is where a comment starts, in the languages a checkout is
// likely to hold: //, /*, a * line inside one, #, -- and <!--.
const todoComment = `(?://|/\*|^\s*\*|#|--|<!--)`

// TodoQuery finds the comments that hold one of words, a TODO item each: a
// word in its own letter case, after a comment's start on the line. A hit's
// column is the word's.
func TodoQuery(words []string) Query {
	return Query{
		Text:          todoComment + `.*?\b(` + strings.Join(words, "|") + `)\b`,
		Regex:         true,
		CaseSensitive: true,
		Group:         1,
	}
}

// RegisterTodos answers files.todos: the TODO items of a checkout, found with
// the words words gives, which the settings keep.
func RegisterTodos(srv *api.Server, p *Projects, words func() []string) {
	srv.Handle("files.todos", api.Func(func(ctx context.Context, c *api.Conn, q proto.CheckoutParams) (proto.StreamResult, error) {
		dir, err := p.Checkout(q)
		if err != nil {
			return proto.StreamResult{}, err
		}
		return streamSearch(ctx, c, dir, TodoQuery(words()))
	}))
}
