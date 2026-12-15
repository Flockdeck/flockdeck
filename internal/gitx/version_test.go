package gitx

import (
	"context"
	"testing"
)

func TestVersionIsTheNumberGitGives(t *testing.T) {
	t.Parallel()
	v, err := Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v == "" || v[0] < '0' || v[0] > '9' {
		t.Fatalf("Version() = %q, want git's version number", v)
	}
}
