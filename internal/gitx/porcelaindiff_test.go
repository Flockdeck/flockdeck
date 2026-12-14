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
// read of one goes through diff-files or diff-index instead. A package-level
// name declared with such a "diff" (a constant, or a slice of arguments)
// carries the note wherever it is used as well, since the reason lives with
// the caller.
func TestEveryPorcelainDiffSaysItReadsNoWorkingTree(t *testing.T) {
	t.Parallel()
	for _, root := range []string{".", filepath.Join("..", "..", "ide", "internal")} {
		packages := map[string][]string{}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, files := range packages {
			for _, problem := range unnotedDiffs(t, files) {
				t.Error(problem)
			}
		}
	}
}

// unnotedDiffs lists, for one package's files, each "diff" literal and each
// use of a name declared with one that has no note.
func unnotedDiffs(t *testing.T, paths []string) []string {
	t.Helper()
	const note = "reads no working tree:"
	fset := token.NewFileSet()
	var parsed []*ast.File
	noted := map[string]bool{} // "file:line"
	at := func(pos token.Pos) string {
		p := fset.Position(pos)
		return p.Filename + ":" + itoa(p.Line)
	}
	for _, path := range paths {
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
		for _, g := range f.Comments {
			for _, c := range g.List {
				if strings.Contains(c.Text, note) {
					p := fset.Position(c.Pos())
					noted[p.Filename+":"+itoa(p.Line)], noted[p.Filename+":"+itoa(p.Line+1)] = true, true
				}
			}
		}
	}
	var problems []string
	// A name declared with "diff" in its value, or with another such name,
	// is a git diff wherever it is used.
	var specs []*ast.ValueSpec
	for _, f := range parsed {
		for _, decl := range f.Decls {
			if g, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range g.Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						specs = append(specs, v)
					}
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && lit.Value == `"diff"` && !noted[at(lit.Pos())] {
				problems = append(problems, fset.Position(lit.Pos()).String()+": git diff without a note that it reads no working tree")
			}
			return true
		})
	}
	declared := map[string]token.Pos{} // name -> the position of its declaration
	var within []*ast.ValueSpec        // the declarations of those names
	for grew := true; grew; {
		grew = false
		for _, v := range specs {
			if _, done := declared[v.Names[0].Name]; done || !holdsDiff(v, declared) {
				continue
			}
			for _, name := range v.Names {
				declared[name.Name] = name.Pos()
			}
			within, grew = append(within, v), true
		}
	}
	inDeclared := func(pos token.Pos) bool {
		for _, v := range within {
			for _, value := range v.Values {
				if value.Pos() <= pos && pos < value.End() {
					return true
				}
			}
		}
		return false
	}
	for _, f := range parsed {
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if decl, ok := declared[id.Name]; ok && decl != id.Pos() && !inDeclared(id.Pos()) && !noted[at(id.Pos())] {
				problems = append(problems, fset.Position(id.Pos()).String()+": "+id.Name+" (a git diff) used without a note that it reads no working tree")
			}
			return true
		})
	}
	return problems
}

// holdsDiff is whether a declaration's value has the literal "diff" in it,
// or one of the names already found to hold one.
func holdsDiff(v *ast.ValueSpec, declared map[string]token.Pos) bool {
	found := false
	for _, value := range v.Values {
		ast.Inspect(value, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				found = found || n.Value == `"diff"`
			case *ast.Ident:
				_, ok := declared[n.Name]
				found = found || ok
			}
			return !found
		})
	}
	return found
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
