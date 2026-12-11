package term

import "github.com/jmwri/flockdeck/ide/proto"

// Runner runs commands for run configurations in a project's shells.
type Runner struct{ M *Manager }

// Run starts the user's shell in dir as a shell of the project, titled title,
// and types command into it with Enter. The shell stays when the command
// ends, so its output can be read and the command run again.
func (r Runner) Run(project, dir, title, command string, cols, rows int) (proto.Terminal, error) {
	t, err := r.M.Start(Spec{Dir: dir, Cols: cols, Rows: rows, Project: project, Title: title})
	if err != nil {
		return proto.Terminal{}, err
	}
	if err := t.Input([]byte(command + "\r")); err != nil {
		t.Close()
		return proto.Terminal{}, err
	}
	return t.Info(), nil
}

// Close ends a shell of the project. A terminal that is gone, or is not one
// of the project's shells, such as a session's, is left.
func (r Runner) Close(project, id string) {
	if t, err := r.M.Get(id); err == nil && t.project == project {
		t.Close()
	}
}
