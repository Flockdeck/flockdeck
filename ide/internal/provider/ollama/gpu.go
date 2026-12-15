package ollama

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// gpuLog keeps the lines where `ollama serve` says which compute it found,
// one per GPU, or one for the CPU when it found none: what a download is
// weighed against before it is made.
type gpuLog struct {
	mu      sync.Mutex
	partial []byte
	lines   []string
}

// maxGPULines bounds what gpuLog keeps, as a line it keeps is a GPU's.
const maxGPULines = 16

func (g *gpuLog) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.partial = append(g.partial, p...)
	for {
		end := bytes.IndexByte(g.partial, '\n')
		if end < 0 {
			break
		}
		line := string(g.partial[:end])
		g.partial = g.partial[end+1:]
		if strings.Contains(line, `msg="inference compute"`) && len(g.lines) < maxGPULines {
			g.lines = append(g.lines, line)
		}
	}
	// A line longer than any Ollama writes is not kept whole.
	if len(g.partial) > 64<<10 {
		g.partial = g.partial[:0]
	}
	return len(p), nil
}

var (
	libraryField = regexp.MustCompile(`\blibrary=(\S+)`)
	totalField   = regexp.MustCompile(`\btotal="([0-9.]+) (GiB|MiB|KiB|B)"`)
)

// memory is the GPU memory Ollama found, in bytes, and whether it said
// what it found at all: found with none is a computer with no GPU it uses.
func (g *gpuLog) memory() (total uint64, found bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, line := range g.lines {
		found = true
		if lib := libraryField.FindStringSubmatch(line); lib != nil && strings.Trim(lib[1], `"`) == "cpu" {
			continue
		}
		m := totalField.FindStringSubmatch(line)
		if m == nil {
			// A GPU whose size it did not say: nothing is weighed.
			return 0, false
		}
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, false
		}
		unit := map[string]float64{"GiB": 1 << 30, "MiB": 1 << 20, "KiB": 1 << 10, "B": 1}[m[2]]
		total += uint64(n * unit)
	}
	return total, found
}
