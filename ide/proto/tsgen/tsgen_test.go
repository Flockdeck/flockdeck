package tsgen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestGeneratedAuditActionsAreCurrent(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("..", "ts", "audit.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(GenerateAudit()) {
		t.Error("ide/proto/ts/audit.ts differs from proto.AuditGroups; run `go generate ./ide/proto`")
	}
}

func TestGeneratedTypeScriptIsCurrent(t *testing.T) {
	want, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "ts", "proto.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("ide/proto/ts/proto.ts differs from the Go types; run `go generate ./ide/proto`")
	}
}

// Every exported struct and string type of proto reaches the TypeScript, and
// every string constant of an enum type is listed in proto.Enums, so a type or
// value added without being wired in fails here.
func TestNothingIsLeftOut(t *testing.T) {
	out, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	ts := string(out)
	notOnTheWire := map[string]bool{"Frame": true, "Method": true, "Event": true}
	files, err := filepath.Glob(filepath.Join("..", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatal("no source found", err)
	}
	checked := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range gd.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					n := s.Name.Name
					if !s.Name.IsExported() || notOnTheWire[n] {
						continue
					}
					checked++
					if !strings.Contains(ts, "export interface "+n+" ") && !strings.Contains(ts, "export type "+n+" =") {
						t.Errorf("%s is not in the TypeScript", n)
					}
				case *ast.ValueSpec:
					typ, ok := s.Type.(*ast.Ident)
					if !ok || gd.Tok != token.CONST || len(s.Values) != 1 {
						continue
					}
					lit, ok := s.Values[0].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					checked++
					if !strings.Contains(enumLine(ts, typ.Name), lit.Value) {
						t.Errorf("%s %s is not listed in proto.Enums", typ.Name, lit.Value)
					}
				}
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d declarations were checked, so the scan is looking in the wrong place", checked)
	}
}

func enumLine(ts, name string) string {
	_, rest, ok := strings.Cut(ts, "export type "+name+" =")
	if !ok {
		return ""
	}
	line, _, _ := strings.Cut(rest, "\n")
	return line
}
