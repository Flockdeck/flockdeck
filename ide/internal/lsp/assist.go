package lsp

// Requests that help while typing and before a rename: what a rename would
// rename, the signature of the call being typed, and inlay hints. None of
// them changes a file.

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf16"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

const maxSignatureDoc = 2000 // bytes of a signature's documentation passed on

// PrepareRename is the name a rename at a place would change. A server that
// cannot say is taken at its word when the rename is asked for; the client
// then starts from the word at the place.
func (m *Manager) PrepareRename(ctx context.Context, q proto.LSPPositionParams) (proto.LSPPrepareRename, error) {
	var res proto.LSPPrepareRename
	s, p, err := m.document(q.PathParams)
	if err != nil {
		return res, err
	}
	if s == nil {
		return res, api.Errorf(proto.CodeInvalid, "no language server reads this file")
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).prepareRename {
			res.Range = proto.LSPRange{Start: q.LSPPosition, End: q.LSPPosition}
			return nil
		}
		var raw json.RawMessage
		if err := c.call(ctx, "textDocument/prepareRename", s.at(p, "position", q.LSPPosition), &raw); err != nil {
			return err
		}
		// A range, a range with a placeholder, or {defaultBehavior}; null is no.
		var out struct {
			proto.LSPRange
			Range           *proto.LSPRange `json:"range"`
			Placeholder     string          `json:"placeholder"`
			DefaultBehavior bool            `json:"defaultBehavior"`
		}
		if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &out) != nil {
			return api.Errorf(proto.CodeNotFound, "there is nothing here to rename")
		}
		res.Range = out.LSPRange
		if out.Range != nil {
			res.Range = *out.Range
		}
		if out.DefaultBehavior {
			res.Range = proto.LSPRange{Start: q.LSPPosition, End: q.LSPPosition}
		}
		res.Placeholder = cut(out.Placeholder, 200)
		return nil
	})
	return res, err
}

type signatureInformation struct {
	Label         string          `json:"label"`
	Documentation json.RawMessage `json:"documentation"`
	Parameters    []struct {
		Label json.RawMessage `json:"label"` // a string in Label, or UTF-16 offsets
	} `json:"parameters"`
	ActiveParameter *int `json:"activeParameter"`
}

// SignatureHelp is the signatures of the call being typed at a place, or none.
func (m *Manager) SignatureHelp(ctx context.Context, q proto.LSPPositionParams) (proto.LSPSignatureHelp, error) {
	res := proto.LSPSignatureHelp{Signatures: []proto.LSPSignature{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).signatureHelp {
			return nil
		}
		var out *struct {
			Signatures      []signatureInformation `json:"signatures"`
			ActiveSignature int                    `json:"activeSignature"`
			ActiveParameter int                    `json:"activeParameter"`
		}
		if err := c.call(ctx, "textDocument/signatureHelp", s.at(p, "position", q.LSPPosition), &out); err != nil || out == nil {
			return err
		}
		for i, sig := range out.Signatures {
			if i == proto.MaxSignatures {
				break
			}
			label := cut(sig.Label, 1000)
			one := proto.LSPSignature{Label: label, Doc: cut(hoverText(sig.Documentation), maxSignatureDoc), Params: []proto.LSPSpan{}}
			for _, param := range sig.Parameters {
				if span, ok := paramSpan(label, param.Label); ok {
					one.Params = append(one.Params, span)
				}
			}
			res.Signatures = append(res.Signatures, one)
			if i == out.ActiveSignature && sig.ActiveParameter != nil {
				res.Parameter = *sig.ActiveParameter
			}
		}
		if out.ActiveSignature >= 0 && out.ActiveSignature < len(res.Signatures) {
			res.Active = out.ActiveSignature
		}
		if res.Parameter == 0 {
			res.Parameter = out.ActiveParameter
		}
		return nil
	})
	return res, err
}

// paramSpan is where a parameter is in its signature's label, as UTF-16
// offsets: the server gives the offsets, or the parameter's own text.
func paramSpan(label string, raw json.RawMessage) (proto.LSPSpan, bool) {
	n := len(utf16.Encode([]rune(label)))
	var at [2]int
	if json.Unmarshal(raw, &at) == nil {
		return proto.LSPSpan{Start: at[0], End: at[1]}, 0 <= at[0] && at[0] <= at[1] && at[1] <= n
	}
	var text string
	if json.Unmarshal(raw, &text) != nil || text == "" {
		return proto.LSPSpan{}, false
	}
	i := strings.Index(label, text)
	if i < 0 {
		return proto.LSPSpan{}, false
	}
	start := len(utf16.Encode([]rune(label[:i])))
	return proto.LSPSpan{Start: start, End: start + len(utf16.Encode([]rune(text)))}, true
}

type inlayHint struct {
	Position     proto.LSPPosition `json:"position"`
	Label        json.RawMessage   `json:"label"` // a string or parts with values
	Kind         int               `json:"kind"`
	PaddingLeft  bool              `json:"paddingLeft"`
	PaddingRight bool              `json:"paddingRight"`
}

// InlayHints are the server's notes for a range of a file, such as the types
// of variables and the names of arguments.
func (m *Manager) InlayHints(ctx context.Context, q proto.LSPRangeParams) (proto.LSPInlayHints, error) {
	res := proto.LSPInlayHints{Hints: []proto.LSPInlayHint{}}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		if !m.offered(s).inlayHints {
			return nil
		}
		var out []inlayHint
		if err := c.call(ctx, "textDocument/inlayHint", s.at(p, "range", q.Range), &out); err != nil {
			return err
		}
		size := 0
		for _, h := range out {
			label := cut(hintLabel(h.Label), 200)
			if label == "" || strings.ContainsAny(label, "\r\n") {
				continue
			}
			if size += len(label) + 80; size > maxResult || len(res.Hints) == proto.MaxInlayHints {
				break
			}
			res.Hints = append(res.Hints, proto.LSPInlayHint{Position: h.Position, Label: label, Kind: hintKinds[h.Kind], PadLeft: h.PaddingLeft, PadRight: h.PaddingRight})
		}
		return nil
	})
	return res, err
}

var hintKinds = map[int]string{1: "type", 2: "parameter"}

// hintLabel is a hint's text: a string, or the values of its parts.
func hintLabel(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		b.WriteString(part.Value)
	}
	return b.String()
}
