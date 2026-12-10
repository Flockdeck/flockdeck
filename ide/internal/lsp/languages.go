package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// language is one language server the host knows how to run.
type language struct {
	name    string
	command string
	args    []string
	install string            // how to get it, said when it is missing
	ids     map[string]string // file extension to LSP language id
	markers []string          // files at the root that mean the language is used
	// configure gives the answers to the server's workspace/configuration
	// for a checkout, by section, or why the server cannot run there.
	configure func(checkout string) (map[string]any, string)
	// formatter formats the language's files in place of its server.
	formatter *language
	// formatOnly is a server only asked to format, whose problems are not
	// shown: they would take the place of the language server's.
	formatOnly bool
}

// ruff formats Python, which basedpyright does not. It reads only its config
// (pyproject.toml, ruff.toml or .ruff.toml) and the files it formats. It is
// told to leave problems to basedpyright, and to format by itself rather than
// through uv, the one program it can be set to run.
var ruff = &language{
	name: "ruff", command: "ruff", args: []string{"server"},
	install:    "pip install ruff",
	ids:        map[string]string{".py": "python", ".pyi": "python"},
	markers:    []string{"pyproject.toml", "ruff.toml", ".ruff.toml"},
	formatOnly: true,
}

var languages = []*language{
	{
		name: "go", command: "gopls",
		install: "go install golang.org/x/tools/gopls@latest",
		ids:     map[string]string{".go": "go"},
		markers: []string{"go.mod", "go.work"},
	},
	{
		name: "typescript", command: "typescript-language-server", args: []string{"--stdio"},
		install: "npm install -g typescript-language-server typescript@5",
		ids: map[string]string{
			".ts": "typescript", ".mts": "typescript", ".cts": "typescript", ".tsx": "typescriptreact",
			".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascriptreact",
		},
		markers: []string{"tsconfig.json", "jsconfig.json", "package.json"},
	},
	{
		name: "python", command: "basedpyright-langserver", args: []string{"--stdio"},
		install:   "pip install basedpyright",
		ids:       map[string]string{".py": "python", ".pyi": "python"},
		markers:   []string{"pyproject.toml", "pyrightconfig.json", "setup.py", "setup.cfg", "requirements.txt"},
		configure: pythonSettings,
		formatter: ruff,
	},
}

// pythonSettings name the Python that basedpyright runs to learn the import
// paths. Left to itself it would run .venv/bin/python or .venv\Scripts\python.exe
// from the checkout, or "python" found from the checkout's folder, before any
// file is shown. A python.pythonPath from the client overrides that and any
// venvPath, venv or pythonPath in pyrightconfig.json or pyproject.toml. A venv
// the project's config names is still read for its site-packages, as folders.
func pythonSettings(checkout string) (map[string]any, string) {
	python, ok := interpreter(checkout)
	if !ok {
		return nil, "Python is not on PATH outside this project. Install Python, then restart the Python server."
	}
	return map[string]any{
		"python": map[string]any{"pythonPath": python},
		// basedpyright checks strictly by default, which marks most lines of
		// a project written without types. A project's own pyrightconfig.json
		// or pyproject.toml still sets its mode.
		"basedpyright": map[string]any{"analysis": map[string]any{"typeCheckingMode": "standard"}},
	}, ""
}

// interpreter is the first Python on PATH outside the checkout.
// basedpyright tries python3 first except on Windows, where python3 may be
// the store's installer.
func interpreter(checkout string) (string, bool) {
	if runtime.GOOS == "windows" {
		return outsideOnPath(checkout, "python")
	}
	return outsideOnPath(checkout, "python3", "python")
}

// outsideOnPath is the first program of names on PATH that is not inside the
// checkout, through any link.
func outsideOnPath(checkout string, names ...string) (string, bool) {
	for _, name := range names {
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) || inside(checkout, dir) {
				continue
			}
			p, err := exec.LookPath(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			if insideThroughLinks(checkout, p) {
				continue
			}
			return p, true
		}
	}
	return "", false
}

func languageOf(path string) *language {
	ext := strings.ToLower(filepath.Ext(path))
	for _, l := range languages {
		if _, ok := l.ids[ext]; ok {
			return l
		}
	}
	return nil
}

func languageNamed(name string) *language {
	for _, l := range languages {
		if l.name == name {
			return l
		}
		if f := l.formatter; f != nil && f.name == name {
			return f
		}
	}
	return nil
}

func (l *language) id(path string) string { return l.ids[strings.ToLower(filepath.Ext(path))] }

// find returns the server's program: from PATH, and for gopls also from Go's
// own bin folder, which is often not on PATH. A program inside the checkout,
// through any link, is refused, so that opening a file never runs one the
// repository brought. For
// the same reason a TypeScript server with no TypeScript of its own is not
// used.
func find(l *language, checkout string) (string, bool) {
	if l == ruff {
		return outsideOnPath(checkout, l.command)
	}
	candidates := []string{}
	if p, err := exec.LookPath(l.command); err == nil {
		candidates = append(candidates, p)
	}
	if l.name == "go" {
		dirs := []string{os.Getenv("GOBIN")}
		for _, p := range filepath.SplitList(os.Getenv("GOPATH")) {
			dirs = append(dirs, filepath.Join(p, "bin"))
		}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, "go", "bin"))
		}
		for _, d := range dirs {
			if !filepath.IsAbs(d) {
				continue
			}
			if p, err := exec.LookPath(filepath.Join(d, l.command)); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, p := range candidates {
		if filepath.IsAbs(p) && !insideThroughLinks(checkout, p) {
			if lib := tsserver(p); l.name == "typescript" && (lib == "" || insideThroughLinks(checkout, lib)) {
				continue
			}
			return p, true
		}
	}
	return "", false
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// insideThroughLinks says whether path is in dir as written or once the links
// in both are followed (on macOS the temporary folders sit behind /var, a
// link to /private/var). A path whose links cannot be followed counts as
// inside.
func insideThroughLinks(dir, path string) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil || inside(dir, path) || inside(dir, real) {
		return true
	}
	realDir, err := filepath.EvalSymlinks(dir)
	return err == nil && (inside(realDir, path) || inside(realDir, real))
}

// tsserver is the TypeScript that was installed beside the language server.
// Without it the server takes the project's own node_modules, which runs code
// the repository brought.
func tsserver(program string) string {
	dir := filepath.Dir(program)
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	for _, p := range []string{
		filepath.Join(dir, "node_modules", "typescript", "lib"),              // npm -g on Windows
		filepath.Join(dir, "..", "lib", "node_modules", "typescript", "lib"), // npm -g elsewhere
		filepath.Join(dir, "..", "typescript", "lib"),                        // node_modules/.bin
		filepath.Join(filepath.Dir(program), "..", "..", "typescript", "lib"),
	} {
		if _, err := os.Stat(filepath.Join(p, "tsserver.js")); err == nil {
			return filepath.Clean(p)
		}
	}
	return ""
}
