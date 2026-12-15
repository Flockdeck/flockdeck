package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadConfigReadsTheProjectsAndChangesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c, err := ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := c.Projects(); err != nil || len(list) != 0 {
		t.Fatalf("with no config.json: %v, %v", list, err)
	}
	if err := os.WriteFile(path, []byte(`{"projects":[{"id":"p","name":"api","root":"/src/api"}],"settings":{"updateCheck":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.Projects()
	if err != nil || len(list) != 1 || list[0].Name != "api" {
		t.Fatalf("Projects() = %+v, %v", list, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadConfig(dir); err == nil {
		t.Fatal("a damaged config.json was read")
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Fatal("a damaged config.json was moved or changed")
	}
}
