package proto

// Run configurations: named commands a project runs in a terminal.

const (
	// MaxRuns is how many run configurations one project keeps.
	MaxRuns = 50
	// MaxRunName and MaxRunCommand bound a configuration's name and command,
	// in bytes.
	MaxRunName    = 100
	MaxRunCommand = 2000
	// MaxRunEnv is how many environment variables a configuration sets, and
	// MaxRunEnvValue the longest value, in bytes.
	MaxRunEnv      = 100
	MaxRunEnvValue = 4000
	// MaxEnvFile is the largest env file a configuration reads, in bytes.
	MaxEnvFile = 64 << 10
)

// EnvVar is an environment variable a run configuration sets.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// RunConfig is a named command, typed into a new terminal in Folder of the
// checkout. ID is the host's; a new one is saved without it.
type RunConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	// Folder is where it runs, relative to the checkout; empty is its top.
	Folder string `json:"folder,omitempty"`
	// EnvFile is a file of NAME=value lines, relative to the checkout, read
	// each time the configuration runs; Env is set over it.
	EnvFile string   `json:"envFile,omitempty"`
	Env     []EnvVar `json:"env,omitempty"`
}

// RunList is a project's run configurations, in the order they were made. A
// Watch connection gets them without their commands or environment values,
// which can hold a secret.
type RunList struct {
	Runs []RunConfig `json:"runs"`
	// Unreadable is set, for an Owner, when the host could not read the
	// configurations it kept: they start empty, and the file was moved here.
	// runs.told forgets it.
	Unreadable string `json:"unreadable,omitempty"`
}

// RunSaveParams adds a run configuration to a project, or replaces the one
// with its ID.
type RunSaveParams struct {
	ProjectID string    `json:"projectId"`
	Run       RunConfig `json:"run"`
}

// RunParams names a project's run configuration.
type RunParams struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}

// RunStartParams runs a configuration in a checkout. Command is the command as
// the person was shown it: one that has changed since is refused with
// conflict, so a rerun never types a command nobody saw. Replace names a
// terminal of the project to close first, the one an earlier run of it opened.
type RunStartParams struct {
	CheckoutParams
	ID      string `json:"id"`
	Command string `json:"command"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	Replace string `json:"replace,omitempty"`
}
