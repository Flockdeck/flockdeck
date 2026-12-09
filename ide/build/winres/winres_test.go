package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsVersion(t *testing.T) {
	for tag, want := range map[string]string{
		"ide-v1.2.3":        "1.2.3.0",
		"ide-v0.1.0-rc.1":   "0.1.0.0",
		"ide-v10.20.30":     "10.20.30.0",
		"v1.2.3":            "1.2.3.0",
		"v1.0.0":            "1.0.0.0",
		"v1.0.0-rc.1":       "1.0.0.0",
		"dev":               "0.0.0.0",
		"":                  "0.0.0.0",
		"4132c510":          "0.0.0.0",
		"ide-v1.2.3-4-gabc": "1.2.3.0",
		"ide-v1.2.3-dirty":  "1.2.3.0",
		"ide-v70000.0.0":    "0.0.0.0",
	} {
		if got := windowsVersion(tag); got != want {
			t.Errorf("windowsVersion(%q) = %q, want %q", tag, got, want)
		}
	}
}

// Each program's resource file names the icon that is shipped with the
// installer, and says which program it is.
func TestResourceFiles(t *testing.T) {
	for _, p := range programs {
		b, err := os.ReadFile(filepath.Join("..", "windows", "winres", p.name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var res struct {
			Icon    map[string]map[string]string `json:"RT_GROUP_ICON"`
			Version map[string]map[string]struct {
				Info map[string]map[string]string `json:"info"`
			} `json:"RT_VERSION"`
		}
		if err := json.Unmarshal(b, &res); err != nil {
			t.Fatalf("%s.json: %v", p.name, err)
		}
		icon := res.Icon["APP"]["0000"]
		if _, err := os.Stat(filepath.Join("..", "windows", "winres", icon)); err != nil {
			t.Errorf("%s.json: icon %q: %v", p.name, icon, err)
		}
		if got := res.Version["#1"]["0000"].Info["0409"]["OriginalFilename"]; got != p.name+".exe" {
			t.Errorf("%s.json: OriginalFilename is %q", p.name, got)
		}
		if _, err := os.Stat(filepath.Join("..", "..", "..", p.dir)); err != nil {
			t.Errorf("%s: %v", p.name, err)
		}
	}
}
