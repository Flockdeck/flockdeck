// Command fakeollama stands in for `ollama serve` in the ollama package's
// tests. It serves the few endpoints Flockdeck calls, with models and sizes
// read from a JSON file the test writes, and records its environment and the
// requests it gets.
//
// It never starts a process, and it refuses to run unless the test that built
// it asked for it (FLOCKDECK_FAKE_OLLAMA=1) and fewer than maxStarts copies
// have started in this test run.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxStarts = 50

type config struct {
	Models    []string `json:"models"`
	Size      uint64   `json:"size"`
	VRAM      uint64   `json:"vram"`
	Exit      string   `json:"exit"`
	PullError string   `json:"pullError"`
	Log       string   `json:"log"`
	Env       string   `json:"env"`
	Starts    string   `json:"starts"`
	// Says is printed at the start, as Ollama says which GPUs it found.
	Says []string `json:"says"`
	// PullTotal is the size the download says, 100 when 0.
	PullTotal int64 `json:"pullTotal"`
	// PullHold keeps a download at its first part until it is ended.
	PullHold bool `json:"pullHold"`
	// PullCrash ends the server at the download's first part.
	PullCrash bool `json:"pullCrash"`
	// PullCut ends the download at its first part, with no error and no
	// success, as a server shutting down does.
	PullCut bool `json:"pullCut"`
}

func main() {
	if os.Getenv("FLOCKDECK_FAKE_OLLAMA") != "1" {
		fmt.Fprintln(os.Stderr, "fakeollama: not started by its test")
		os.Exit(3)
	}
	if len(os.Args) != 2 || os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "fakeollama: only serve is faked")
		os.Exit(2)
	}
	b, err := os.ReadFile(os.Getenv("FAKE_OLLAMA_CONFIG"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeollama:", err)
		os.Exit(2)
	}
	var cfg config
	if err := json.Unmarshal(b, &cfg); err != nil {
		fmt.Fprintln(os.Stderr, "fakeollama:", err)
		os.Exit(2)
	}
	if !countStart(cfg.Starts) {
		fmt.Fprintln(os.Stderr, "fakeollama: started too many times")
		os.Exit(4)
	}
	recordEnv(cfg.Env)
	for _, line := range cfg.Says {
		fmt.Fprintln(os.Stderr, line)
	}
	if cfg.Exit != "" {
		fmt.Fprintln(os.Stderr, "starting")
		fmt.Fprintln(os.Stderr, cfg.Exit)
		os.Exit(1)
	}
	f := &fake{cfg: cfg, present: map[string]bool{}}
	for _, m := range cfg.Models {
		f.present[m] = true
	}
	host := os.Getenv("OLLAMA_HOST")
	if err := http.ListenAndServe(host, f); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// countStart claims the next free start file in dir, and reports false once
// maxStarts are taken.
func countStart(dir string) bool {
	for i := 0; i < maxStarts; i++ {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("start-%d", i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return true
		}
	}
	return false
}

func recordEnv(path string) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if name, value, _ := strings.Cut(kv, "="); strings.HasPrefix(strings.ToUpper(name), "OLLAMA_") {
			env[name] = value
		}
	}
	b, _ := json.Marshal(env)
	_ = os.WriteFile(path, b, 0o600)
}

type fake struct {
	cfg     config
	mu      sync.Mutex
	present map[string]bool
	loaded  string
}

func (f *fake) log(line string) {
	file, err := os.OpenFile(f.cfg.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	fmt.Fprintln(file, line)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model     string `json:"model"`
		KeepAlive *int   `json:"keep_alive"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	line := r.Method + " " + r.URL.Path
	if body.Model != "" {
		line += " model=" + body.Model
	}
	if body.KeepAlive != nil {
		line += fmt.Sprintf(" keep_alive=%d", *body.KeepAlive)
	}
	f.log(line)

	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/api/version":
		fmt.Fprint(w, `{"version":"0.14.0"}`)
	case "/api/tags":
		var models []map[string]string
		for m := range f.present {
			models = append(models, map[string]string{"name": m, "model": m})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": models})
	case "/api/ps":
		models := []map[string]any{}
		if f.loaded != "" {
			models = append(models, map[string]any{"name": f.loaded, "model": f.loaded, "size": f.cfg.Size, "size_vram": f.cfg.VRAM})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": models})
	case "/api/generate":
		if !f.present[body.Model] {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, `{"error":"model %q not found"}`, body.Model)
			return
		}
		if body.KeepAlive != nil && *body.KeepAlive == 0 {
			f.loaded = ""
		} else {
			f.loaded = body.Model
		}
		fmt.Fprintf(w, `{"model":%q,"response":"","done":true}`, body.Model)
	case "/api/pull":
		if f.cfg.PullError != "" {
			fmt.Fprintf(w, "{\"status\":\"pulling manifest\"}\n{\"error\":%q}\n", f.cfg.PullError)
			return
		}
		total := f.cfg.PullTotal
		if total == 0 {
			total = 100
		}
		fmt.Fprint(w, "{\"status\":\"pulling manifest\"}\n")
		fmt.Fprintf(w, "{\"status\":\"pulling abc\",\"total\":%d,\"completed\":%d}\n", total, total*2/5)
		if f.cfg.PullCrash {
			w.(http.Flusher).Flush()
			fmt.Fprintln(os.Stderr, "panic: runtime error: invalid memory address")
			os.Exit(2)
		}
		if f.cfg.PullCut {
			return
		}
		if f.cfg.PullHold {
			w.(http.Flusher).Flush()
			// Held without the lock, so that the server still answers.
			f.mu.Unlock()
			<-r.Context().Done()
			f.mu.Lock()
			return
		}
		fmt.Fprintf(w, "{\"status\":\"pulling abc\",\"total\":%d,\"completed\":%d}\n", total, total)
		fmt.Fprint(w, "{\"status\":\"success\"}\n")
		f.present[body.Model] = true
	case "/v1/messages":
		fmt.Fprint(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"hi"}]}`)
	default:
		http.NotFound(w, r)
	}
}
