package lsp

import (
	"context"
	"encoding/json"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// hierarchyItem is a CallHierarchyItem or TypeHierarchyItem. The server's
// own item is sent back as it gave it, to ask for the next level; the window
// never sees it.
type hierarchyItem struct {
	Name      string         `json:"name"`
	Kind      int            `json:"kind"`
	Detail    string         `json:"detail"`
	URI       string         `json:"uri"`
	Selection proto.LSPRange `json:"selectionRange"`
}

// The LSP methods of each kind: where it starts, and the level asked.
var hierarchies = map[string]struct {
	prepare, level string
	calls          bool
}{
	proto.LSPCallers:    {"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", true},
	proto.LSPCallees:    {"textDocument/prepareCallHierarchy", "callHierarchy/outgoingCalls", true},
	proto.LSPSupertypes: {"textDocument/prepareTypeHierarchy", "typeHierarchy/supertypes", false},
	proto.LSPSubtypes:   {"textDocument/prepareTypeHierarchy", "typeHierarchy/subtypes", false},
}

// Hierarchy is one level of a call or type hierarchy at a place.
func (m *Manager) Hierarchy(ctx context.Context, q proto.LSPHierarchyParams) (proto.LSPHierarchy, error) {
	res := proto.LSPHierarchy{Items: []proto.LSPHierarchyItem{}}
	h, ok := hierarchies[q.Kind]
	if !ok {
		return res, api.Errorf(proto.CodeInvalid, "a hierarchy is callers, callees, supertypes or subtypes")
	}
	s, p, err := m.document(q.PathParams)
	if err != nil || s == nil {
		return res, err
	}
	err = m.ask(ctx, s, func(ctx context.Context, c *rpc) error {
		offers := m.offered(s)
		calls := h.calls
		if calls && !offers.callHierarchy {
			return api.Errorf(proto.CodeUnavailable, "%s does not show call hierarchies", s.lang.command)
		}
		if !calls && !offers.typeHierarchy {
			return api.Errorf(proto.CodeUnavailable, "%s does not show type hierarchies", s.lang.command)
		}
		var roots []json.RawMessage
		if err := c.call(ctx, h.prepare, s.at(p, "position", q.LSPPosition), &roots); err != nil || len(roots) == 0 {
			return err
		}
		v := m.previews(s)
		var root hierarchyItem
		if json.Unmarshal(roots[0], &root) != nil {
			return nil
		}
		top := itemOf(v, root)
		res.Item = &top
		var level []json.RawMessage
		if err := c.call(ctx, h.level, map[string]any{"item": roots[0]}, &level); err != nil {
			return err
		}
		size := 0
		for _, raw := range level {
			var it hierarchyItem
			if calls {
				var call struct{ From, To hierarchyItem }
				if json.Unmarshal(raw, &call) != nil {
					continue
				}
				it = call.From
				if q.Kind == proto.LSPCallees {
					it = call.To
				}
			} else if json.Unmarshal(raw, &it) != nil {
				continue
			}
			if it.Name == "" {
				continue
			}
			x := itemOf(v, it)
			size += len(x.Name) + len(x.Detail) + len(x.Location.Path) + len(x.Location.Preview) + 150
			if len(res.Items) == maxLocations || size > maxResult {
				res.Truncated = true
				break
			}
			res.Items = append(res.Items, x)
		}
		return nil
	})
	return res, err
}

func itemOf(v *previews, it hierarchyItem) proto.LSPHierarchyItem {
	return proto.LSPHierarchyItem{Name: cut(it.Name, 200), Kind: kindName(it.Kind), Detail: cut(it.Detail, 200), Location: v.location(it.URI, it.Selection)}
}
