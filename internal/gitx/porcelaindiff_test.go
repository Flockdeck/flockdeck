package gitx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Porcelain git diff rewrites the index when it reads a working tree and finds
// stale stat data, taking index.lock under an agent working there, whatever
// --no-optional-locks says. Every "diff" in the host's git calls carries a
// note on its line or the one above saying why it reads no working tree; a
// read of one goes through diff-files or diff-index instead.
func TestEveryPorcelainDiffSaysItReadsNoWorkingTree(t *testing.T) {
	const note = "reads no working tree:"
	for _, root := range []string{".", filepath.Join("..", "..", "ide", "internal")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			noted := map[int]bool{}
			for _, g := range f.Comments {
				for _, c := range g.List {
					if strings.Contains(c.Text, note) {
						line := fset.Position(c.Pos()).Line
						noted[line], noted[line+1] = true, true
					}
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && lit.Value == `"diff"` {
					if at := fset.Position(lit.Pos()); !noted[at.Line] {
						t.Errorf("%s: git diff without a note that it reads no working tree", at)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
