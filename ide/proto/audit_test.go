package proto

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every action the host writes to the audit log is in AuditActions, which the
// audit log page offers as its filters: one written without being listed
// could not be filtered for. Each Record or record call and each audit Entry
// is read, its action a string, a constant, or a variable given strings in
// the same function.
func TestEveryAuditActionIsListed(t *testing.T) {
	fset := token.NewFileSet()
	var files []*ast.File
	for _, dir := range []string{filepath.Join("..", "internal"), filepath.Join("..", "cmd")} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "testdata") {
				return err
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err == nil {
				files = append(files, f)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// String constants by name, for actions written as one.
	consts := map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if v, ok := n.(*ast.ValueSpec); ok {
				for i, name := range v.Names {
					if i < len(v.Values) {
						if s, ok := stringOf(v.Values[i]); ok {
							consts[name.Name] = s
						}
					}
				}
			}
			return true
		})
	}
	found := 0
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				var action ast.Expr
				switch n := n.(type) {
				case *ast.CallExpr:
					// The audit's Record takes the caller's context first; the file history's has no context.
					if name := calledName(n.Fun); (name == "Record" || name == "record") && len(n.Args) == 3 && keyName(n.Args[0]) == "ctx" {
						action = n.Args[1]
					}
				case *ast.CompositeLit:
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "Entry" {
						for _, e := range n.Elts {
							// An entry copied from another, as a counted one is, holds an action read where that was made.
							if kv, ok := e.(*ast.KeyValueExpr); ok && keyName(kv.Key) == "Action" {
								if _, copied := kv.Value.(*ast.SelectorExpr); !copied {
									action = kv.Value
								}
							}
						}
					}
				}
				if action == nil {
					return true
				}
				at := fset.Position(action.Pos())
				values, ok := actionValues(action, fn, consts)
				if !ok {
					// A parameter passes on what its caller gave, which is read where it is called.
					if id, isIdent := action.(*ast.Ident); isIdent && isParam(fn, id.Name) {
						return true
					}
					t.Errorf("%s: an audit action this test cannot read; write it as a string or a constant", at)
					return true
				}
				for _, v := range values {
					found++
					if !slices.Contains(AuditActions, v) {
						t.Errorf("%s: the audit action %q is not in proto.AuditActions", at, v)
					}
				}
				return true
			})
		}
	}
	if found < len(AuditActions) {
		t.Errorf("read %d audit actions written, fewer than the %d listed: is one listed that nothing writes?", found, len(AuditActions))
	}
}

func stringOf(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func calledName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func keyName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// actionValues is what an action can be: a string, a constant, or the strings
// a variable is given in the function.
func actionValues(e ast.Expr, fn *ast.FuncDecl, consts map[string]string) ([]string, bool) {
	if s, ok := stringOf(e); ok {
		return []string{s}, true
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return nil, false
	}
	var values []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != len(a.Rhs) {
			return true
		}
		for i, l := range a.Lhs {
			if lid, ok := l.(*ast.Ident); ok && lid.Name == id.Name {
				if s, ok := stringOf(a.Rhs[i]); ok {
					values = append(values, s)
				}
			}
		}
		return true
	})
	if len(values) > 0 {
		return values, true
	}
	if s, ok := consts[id.Name]; ok {
		return []string{s}, true
	}
	return nil, false
}

func isParam(fn *ast.FuncDecl, name string) bool {
	for _, f := range fn.Type.Params.List {
		for _, n := range f.Names {
			if n.Name == name {
				return true
			}
		}
	}
	return false
}
