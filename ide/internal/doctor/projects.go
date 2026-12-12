package doctor

import (
	"context"
	"fmt"

	"github.com/jmwri/flockdeck/ide/proto"
)

// ProjectFolder is what is at a project's root.
type ProjectFolder struct {
	Exists bool
	NotDir bool
	// Repos are the git repositories found, by path below the root with
	// forward slashes. One with an empty path is the root itself.
	Repos []string
}

// LanguageServer is one language a project uses and its server. Missing
// says why the server cannot start, and what to do, and is empty when it can.
type LanguageServer struct {
	Language, Program, Missing string
}

// Workspace reads the project list and looks at the folders.
type Workspace interface {
	Projects() ([]proto.Project, error)
	Folder(ctx context.Context, root string) ProjectFolder
	// Servers are the language servers the project at root needs, looking
	// at the root and at each repository in repos.
	Servers(root string, repos []string) []LanguageServer
	// KeySaved says a key Claude Code signs in with is saved in Flockdeck
	// for the project.
	KeySaved(projectID string) bool
}

// Projects checks each project's folder, a key saved for it, and the
// language servers for the languages it uses.
type Projects struct{ Workspace Workspace }

func (Projects) Name() string { return "Projects" }

func (p Projects) Run(ctx context.Context) []proto.DoctorCheck {
	list, err := p.Workspace.Projects()
	if err != nil {
		return []proto.DoctorCheck{fail(p.Name(), "the project list could not be read: "+reason(err), "Open Flockdeck to set the project list up again.")}
	}
	if len(list) == 0 {
		return []proto.DoctorCheck{ok(p.Name(), "none open")}
	}
	var lines []proto.DoctorCheck
	for _, pr := range list {
		folder := p.Workspace.Folder(ctx, pr.Root)
		// Once time is up the report has gone without this check, and a
		// folder cut short would be misread anyway.
		if ctx.Err() != nil {
			break
		}
		lines = append(lines, folderLine(pr, folder))
		if p.Workspace.KeySaved(pr.ID) {
			lines = append(lines, ok("Claude sign-in in "+pr.Name, "an API key is set for this project"))
		}
		if !folder.Exists || folder.NotDir {
			continue
		}
		lines = append(lines, serverLines(pr.Name, p.Workspace.Servers(pr.Root, folder.Repos))...)
	}
	return lines
}

func folderLine(pr proto.Project, f ProjectFolder) proto.DoctorCheck {
	name := "Project " + pr.Name
	switch {
	case !f.Exists:
		return fail(name, pr.Root+" is not there", "Put the folder back, or remove the project from the project list.")
	case f.NotDir:
		return fail(name, pr.Root+" is a file, not a folder", "Remove the project from the project list and open its folder again.")
	case len(f.Repos) == 1 && f.Repos[0] == "":
		return ok(name, pr.Root+", a git repository")
	case len(f.Repos) == 1:
		return ok(name, pr.Root+", a folder of 1 git repository")
	case len(f.Repos) > 1:
		return ok(name, fmt.Sprintf("%s, a folder of %d git repositories", pr.Root, len(f.Repos)))
	}
	return warn(name, pr.Root+" holds no git repository", "Run git init in it, or clone a repository into it, to use changes, review and worktrees.")
}

func serverLines(project string, servers []LanguageServer) []proto.DoctorCheck {
	var lines []proto.DoctorCheck
	for _, s := range servers {
		name := fmt.Sprintf("Language server for %s in %s", s.Language, project)
		if s.Missing == "" {
			lines = append(lines, ok(name, s.Program))
		} else {
			lines = append(lines, warn(name, s.Program+" cannot start", s.Missing))
		}
	}
	return lines
}
