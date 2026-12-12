package term

import "github.com/jmwri/flockdeck/ide/proto"

// Runner runs commands for run configurations in a project's shells.
type Runner struct{ M *Manager }

// Run starts the user's shell in dir as a shell of the project, with env
// added to the host's environment, titled title, and types command into it
// with Enter. The shell stays when the command ends, so its output can be
// read and the command run again.
func (r Runner) Run(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, error) {
	t, _, err := r.Launch(project, dir, title, command, env, cols, rows)
	return t, err
}

// Launch is Run, and also gives the shell's process id, under which the
// command's processes run.
func (r Runner) Launch(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, int, error) {
	spec := Spec{Dir: dir, Cols: cols, Rows: rows, Project: project, Title: title}
	if len(env) > 0 {
		spec.Env = append(hostEnv(), env...)
	}
	t, err := r.M.Start(spec)
	if err != nil {
		return proto.Terminal{}, 0, err
	}
	if err := t.Input([]byte(command + "\r")); err != nil {
		t.Close()
		return proto.Terminal{}, 0, err
	}
	return t.Info(), t.PID(), nil
}

// Print shows text in a shell of the project, as its output. A terminal that
// is gone, or is not one of the project's, is left.
func (r Runner) Print(project, id, text string) {
	if t, err := r.M.Get(id); err == nil && t.project == project {
		t.Print(text)
	}
}

// Close ends a shell of the project. A terminal that is gone, or is not one
// of the project's shells, such as a session's, is left.
func (r Runner) Close(project, id string) {
	if t, err := r.M.Get(id); err == nil && t.project == project {
		t.Close()
	}
}

// EndCommand ends what runs in a shell of the project, leaving the shell. A
// terminal that is gone, or is not one of the project's shells, is left.
func (r Runner) EndCommand(project, id string) {
	if t, err := r.M.Get(id); err == nil && t.project == project {
		t.EndCommand()
	}
}
