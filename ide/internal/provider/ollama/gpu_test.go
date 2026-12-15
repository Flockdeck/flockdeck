package ollama

import "testing"

func TestGPUMemoryIsReadFromWhatOllamaSaysAtStart(t *testing.T) {
	write := func(lines ...string) *gpuLog {
		g := &gpuLog{}
		for _, l := range lines {
			// In pieces, as a pipe hands it over.
			g.Write([]byte(l[:10]))
			g.Write([]byte(l[10:] + "\n"))
		}
		return g
	}
	cuda := `time=2026-12-15T10:00:00.000Z level=INFO source=types.go:130 msg="inference compute" id=GPU-1 library=cuda variant=v12 compute=8.9 driver=12.4 name="NVIDIA GeForce RTX 4090" total="24.0 GiB" available="22.5 GiB"`
	cpu := `time=2026-12-15T10:00:00.000Z level=INFO source=types.go:130 msg="inference compute" id=0 library=cpu variant="" compute="" driver=0.0 name="" total="31.9 GiB" available="20.1 GiB"`
	if total, found := write("time=... msg=\"server config\" env=map[]", cuda, cuda).memory(); !found || total != 48<<30 {
		t.Errorf("two GPUs: %d, %v", total, found)
	}
	if total, found := write(cpu).memory(); !found || total != 0 {
		t.Errorf("no GPU: %d, %v", total, found)
	}
	if _, found := write("time=... msg=\"Listening on 127.0.0.1:11435\"").memory(); found {
		t.Error("nothing said is nothing known")
	}
}
