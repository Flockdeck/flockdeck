package vcs

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/gittest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// boundaryServer serves every git method on a folder of repositories, in
// project p only.
func boundaryServer(t *testing.T) (root string, c *apitest.Client) {
	t.Helper()
	root = gittest.MultiRepo(t)
	srv := api.New(api.Options{})
	resolve := func(p proto.CheckoutParams) (string, error) {
		if p.ProjectID != "p" {
			return "", api.Errorf(proto.CodeNotFound, "no such project")
		}
		dir, err := files.RepoDir(root, p.Repo)
		if err != nil || p.Checkout == "" {
			return dir, err
		}
		return p.Checkout, nil
	}
	Register(srv, resolve, noHistory{}, nil, nil)
	RegisterShelf(srv, resolve, noHistory{}, OpenShelves(t.TempDir()))
	RegisterWorktrees(srv, resolve, nil, &Removals{}, nil)
	return root, apitest.Connect(t, srv, ctx, proto.RoleOwner)
}

var boundaryGood = map[string]any{
	"projectId": "p", "repo": "api", "path": "README.md", "paths": []string{"README.md"},
	"message": "m", "branch": "main", "ref": "HEAD", "commit": "HEAD", "name": "x",
}

// sweepAll, when set, has the sweep send every git method its boundary
// params. It takes minutes, so it runs once per release (release.yml); a
// normal run sends them to one method of each params shape.
const sweepAll = "FLOCKDECK_BOUNDARY_VCS"

// gitMethods is every git method there is, or, for a smoke run, the first of
// each params shape.
func gitMethods(smoke bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range proto.Methods {
		shape := apitest.Shape(m.Params)
		if !strings.HasPrefix(m.Name, "vcs.") || smoke && seen[shape] {
			continue
		}
		seen[shape] = true
		out = append(out, m.Name)
	}
	return out
}

// Every git method, sent params a broken or hostile client could send,
// answers without an internal error, and a git option where a name goes is
// never taken as one. Each method has its own repositories, so that one
// method's changes cannot fail another's.
func TestGitMethodsSurviveBoundaryParams(t *testing.T) {
	t.Parallel()
	smoke := os.Getenv(sweepAll) != "1"
	// Git reads every spelling of a path outside the checkout the same way;
	// the others are kept.
	same := []string{": absolute path", ": drive path", ": share path", ": only whitespace"}
	for _, method := range gitMethods(smoke) {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			root, c := boundaryServer(t)
			var bs []apitest.Boundary
			for _, b := range apitest.Boundaries(t, method, boundaryGood) {
				if !containsAny(b.Name, same) {
					bs = append(bs, b)
				}
			}
			c.Survives(method, bs, nil)
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err == nil && d.Name() == apitest.Pwned {
					t.Errorf("git ran %q: %s was made", apitest.Option, path)
					_ = os.Remove(path)
				}
				return nil
			})
		})
	}
}

// Params refused as they are decoded, or for a project there is not, run no
// git. Git's trace is read from the environment, so this test is not
// parallel.
func TestRefusedGitParamsRunNoGit(t *testing.T) {
	_, c := boundaryServer(t)
	for _, method := range gitMethods(false) {
		for _, b := range apitest.Boundaries(t, method, boundaryGood) {
			if !b.Early && !strings.HasPrefix(b.Name, "projectId:") {
				continue
			}
			var e *proto.Error
			runs := gittest.Runs(t, func() { e = c.Call(method, b.Params, nil) })
			if e != nil && len(runs) > 0 {
				t.Errorf("%s, %s: refused with %v, after running git %q", method, b.Name, e, runs)
			}
		}
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
