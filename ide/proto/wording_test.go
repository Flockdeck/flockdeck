package proto

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The host's words for the person follow the window's glossary
// (ide/web/src/app/glossary.md): the computer Flockdeck runs on is the
// machine, and the program on it is Flockdeck, never "this computer", "the
// host" or "the Flockdeck host". Every string the host and its commands write is read, but for log
// lines, which are for whoever reads the log, and the test helpers.
func TestHostWordsFollowTheGlossary(t *testing.T) {
	// Flockdeck's name is written with its capital: "flockdeck host proof" is a protocol label, not words for the person.
	wrong := regexp.MustCompile(`(?i:\b(this computer|the computer|computer's|the host|host's)\b)|\bFlockdeck('s)? host\b`)
	fset := token.NewFileSet()
	var found []string
	// cmd holds the flockdeck-app module too, whose window says why Flockdeck did not start.
	for _, dir := range []string{filepath.Join("..", "internal"), filepath.Join("..", "cmd")} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "testdata") || strings.Contains(path, "apitest") {
				return err
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			logged := map[*ast.BasicLit]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || !isLogCall(call) {
					return true
				}
				ast.Inspect(call, func(m ast.Node) bool {
					if lit, ok := m.(*ast.BasicLit); ok {
						logged[lit] = true
					}
					return true
				})
				return true
			})
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || logged[lit] {
					return true
				}
				if s, err := strconv.Unquote(lit.Value); err == nil && wrong.MatchString(s) {
					found = append(found, fset.Position(lit.Pos()).String()+": "+s)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range found {
		t.Error(f)
	}
}

// isLogCall says whether call writes a log line: Printf, Print or Println
// of a logger, which the person does not read.
func isLogCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch sel.Sel.Name {
	case "Printf", "Print", "Println":
	default:
		return false
	}
	var recv strings.Builder
	ast.Inspect(sel.X, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			recv.WriteString(id.Name + ".")
		}
		return true
	})
	return strings.Contains(strings.ToLower(recv.String()), "log")
}
