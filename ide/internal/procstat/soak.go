package procstat

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Soak runs a test through many cycles and logs what the process holds, to
// find what grows over a long uptime. Its settings come from the environment:
//
//   - SOAK_CYCLES, how many cycles; the test is skipped without it.
//   - SOAK_EVERY, how many cycles between two samples (100).
//   - SOAK_OUT, a folder for heap and goroutine profiles, written at the
//     second sample and the last.
//   - SOAK_MEMRATE, one allocation sampled in that many bytes for the heap
//     profiles: 1 records every one, for finding a small object that grows.
type Soak struct {
	Cycles, Every int

	t       testing.TB
	out     string
	start   time.Time
	columns []Column
	files   map[string]func(io.Writer) error
}

// Column is one more number a sample logs.
type Column struct {
	Name  string
	Value func() int64
}

// StartSoak reads the settings, skipping t without SOAK_CYCLES.
func StartSoak(t testing.TB, columns ...Column) *Soak {
	t.Helper()
	cycles, _ := strconv.Atoi(os.Getenv("SOAK_CYCLES"))
	if cycles <= 0 {
		t.Skip("SOAK_CYCLES is not set")
	}
	every, _ := strconv.Atoi(os.Getenv("SOAK_EVERY"))
	if every <= 0 {
		every = 100
	}
	if rate, _ := strconv.Atoi(os.Getenv("SOAK_MEMRATE")); rate > 0 {
		runtime.MemProfileRate = rate
	}
	s := &Soak{Cycles: cycles, Every: every, t: t, out: os.Getenv("SOAK_OUT"), start: time.Now(), columns: columns,
		files: map[string]func(io.Writer) error{
			"heap":       pprof.WriteHeapProfile,
			"goroutines": func(w io.Writer) error { return pprof.Lookup("goroutine").WriteTo(w, 1) },
		}}
	names := []string{"cycle", "secs", "heapKB", "heapObjs", "gorout", "handles", "threads"}
	for _, c := range columns {
		names = append(names, c.Name)
	}
	t.Logf("%s", row(names))
	return s
}

// Also writes one more file beside the profiles, name-i.out.
func (s *Soak) Also(name string, write func(io.Writer) error) { s.files[name] = write }

// Sample logs what the process holds after cycle i, if a sample is due, and
// writes the profiles when they are.
func (s *Soak) Sample(i int) {
	s.t.Helper()
	if i%s.Every != 0 && i != s.Cycles {
		return
	}
	p := Now()
	values := []string{strconv.Itoa(i), fmt.Sprintf("%.0f", time.Since(s.start).Seconds()),
		fmt.Sprint(p.HeapKB), fmt.Sprint(p.HeapObjects), strconv.Itoa(p.Goroutines), strconv.Itoa(p.Handles), strconv.Itoa(p.Threads)}
	for _, c := range s.columns {
		values = append(values, strconv.FormatInt(c.Value(), 10))
	}
	s.t.Logf("%s", row(values))
	if s.out == "" || (i != 2*s.Every && i != s.Cycles) {
		return
	}
	for name, write := range s.files {
		if f, err := os.Create(filepath.Join(s.out, fmt.Sprintf("%s-%d.out", name, i))); err == nil {
			_ = write(f)
			f.Close()
		}
	}
}

func row(cells []string) string {
	var b strings.Builder
	for _, c := range cells {
		fmt.Fprintf(&b, "%9s", c)
	}
	return b.String()
}

// Cycle does do in two batches, after a round that starts what later ones
// reuse, and fails t for what the batches leave behind: any goroutine still
// running, with the stacks written out, and handles past slack only when
// both batches leave them. A leak grows with every batch, while the system
// takes its own handles in one-off steps.
//
// Each batch does do twice, which finds a goroutine left behind. CYCLE_ROUNDS
// sets how many times, for a soak that also finds a handle left behind each
// time: with 8, one a time is past a slack of 6.
func Cycle(t testing.TB, what string, slack int, do func()) {
	t.Helper()
	const wait = 20 * time.Second
	cycles, warm, hold := 2, 1, 500*time.Millisecond
	if n := rounds(); n > 0 {
		cycles, warm, hold = n, 3, 2*time.Second
	}
	for range warm {
		do()
	}
	base := steady(hold, wait)
	last, grew := base, true
	for batch := 1; batch <= 2; batch++ {
		for range cycles {
			do()
		}
		n := settled(Counts{Goroutines: base.Goroutines, Handles: last.Handles, Threads: last.Threads}, slack, wait)
		t.Logf("%s, %d times: %d goroutines, %d handles and %d threads; %d, %d and %d before", what, batch*cycles,
			n.Goroutines, n.Handles, n.Threads, base.Goroutines, base.Handles, base.Threads)
		if n.Goroutines > base.Goroutines {
			_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
			t.Errorf("%s: %d goroutines left running", what, n.Goroutines-base.Goroutines)
			return
		}
		if n.HandlesOver(last) <= slack {
			grew = false
		}
		last = n
	}
	if grew {
		t.Errorf("%s: %d handles left open", what, last.HandlesOver(base))
	}
}

// Soaking says CYCLE_ROUNDS asks for a soak, which may also do what is too
// slow to cycle in every run.
func Soaking() bool { return rounds() > 0 }

// rounds is CYCLE_ROUNDS, or 0.
func rounds() int {
	n, _ := strconv.Atoi(os.Getenv("CYCLE_ROUNDS"))
	return max(n, 0)
}
