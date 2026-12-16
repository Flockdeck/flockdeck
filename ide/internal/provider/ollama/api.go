package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// api talks to one Ollama server's HTTP API.
type api struct {
	base   string
	client *http.Client
}

// loaded is one entry of /api/ps.
type loaded struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Size     uint64 `json:"size"`
	SizeVRAM uint64 `json:"size_vram"`
}

// PullProgress is one line of a model download's progress. Total and
// Completed are in bytes and are zero for steps that have no size.
type PullProgress struct {
	Status    string
	Total     int64
	Completed int64
}

// maxReply bounds what is read of a reply that is not a stream.
const maxReply = 1 << 20

func (a api) version(ctx context.Context) error {
	return a.call(ctx, http.MethodGet, "/api/version", nil, nil)
}

func (a api) running(ctx context.Context) ([]loaded, error) {
	var reply struct {
		Models []loaded `json:"models"`
	}
	err := a.call(ctx, http.MethodGet, "/api/ps", nil, &reply)
	return reply.Models, err
}

func (a api) has(ctx context.Context, model string) (bool, error) {
	var reply struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := a.call(ctx, http.MethodGet, "/api/tags", nil, &reply); err != nil {
		return false, err
	}
	for _, m := range reply.Models {
		if sameModel(m.Name, model) || sameModel(m.Model, model) {
			return true, nil
		}
	}
	return false, nil
}

// load asks the server to load model, with an empty prompt so nothing is
// generated.
func (a api) load(ctx context.Context, model string) error {
	return a.call(ctx, http.MethodPost, "/api/generate", map[string]any{"model": model}, nil)
}

func (a api) unload(ctx context.Context, model string) error {
	return a.call(ctx, http.MethodPost, "/api/generate", map[string]any{"model": model, "keep_alive": 0}, nil)
}

// pull downloads model, passing each line of progress on as it comes.
func (a api) pull(ctx context.Context, model string, progress func(PullProgress)) error {
	resp, err := a.send(ctx, http.MethodPost, "/api/pull", map[string]any{"model": model, "stream": true})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 0, 64<<10), maxReply)
	// Ollama ends a download it finished with success; a stream that just
	// stops is a server that stopped, mid-download.
	done := false
	for lines.Scan() {
		var line struct {
			Status    string `json:"status"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Error     string `json:"error"`
		}
		if err := json.Unmarshal(lines.Bytes(), &line); err != nil {
			return fmt.Errorf("Ollama sent a progress line that is not JSON: %w", err)
		}
		if line.Error != "" {
			return fmt.Errorf("Ollama could not download %s: %s", model, line.Error)
		}
		done = line.Status == "success"
		if progress != nil {
			progress(PullProgress{Status: line.Status, Total: line.Total, Completed: line.Completed})
		}
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("the download of %s stopped: %w", model, err)
	}
	if !done {
		return fmt.Errorf("Ollama stopped before the download of %s finished", model)
	}
	return nil
}

func (a api) call(ctx context.Context, method, path string, body, reply any) error {
	resp, err := a.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if reply == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReply))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(reply); err != nil {
		return fmt.Errorf("Ollama's reply to %s is not what was expected: %w", path, err)
	}
	return nil
}

// send makes the request and returns the response when its status is 2xx.
func (a api) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	var failure struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(&failure)
	if failure.Error == "" {
		failure.Error = resp.Status
	}
	return nil, &apiError{path: path, status: resp.StatusCode, msg: failure.Error}
}

type apiError struct {
	path   string
	status int
	msg    string
}

func (e *apiError) Error() string { return fmt.Sprintf("Ollama refused %s: %s", e.path, e.msg) }

func isNotFound(err error) bool {
	var e *apiError
	return errors.As(err, &e) && e.status == http.StatusNotFound
}

// sameModel compares Ollama model names, where a name with no tag means the
// "latest" tag.
func sameModel(a, b string) bool {
	return withTag(a) == withTag(b)
}

func withTag(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if i := strings.LastIndex(name, ":"); i < 0 || strings.Contains(name[i:], "/") {
		return name + ":latest"
	}
	return name
}
