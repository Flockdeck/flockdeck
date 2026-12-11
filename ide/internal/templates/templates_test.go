package templates

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestTemplatesAreKeptInTheirFile(t *testing.T) {
	f := File(filepath.Join(t.TempDir(), "templates.json"))
	b, err := Open(f)
	if err != nil || len(b.List().Templates) != 0 {
		t.Fatal(b.List(), err)
	}
	want := []proto.LiveTemplate{{Abbr: "iferr2", Language: "go", Description: "wrap", Body: "if err != nil {\n\treturn fmt.Errorf(\"${1:doing}: %w\", err)\n}"}}
	if err := b.Set(want); err != nil {
		t.Fatal(err)
	}
	again, err := Open(f)
	if err != nil || len(again.List().Templates) != 1 || again.List().Templates[0] != want[0] {
		t.Fatal(again.List(), err)
	}
}

func TestADamagedFileIsSetAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "templates.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	b, err := Open(File(path))
	if err != nil || b.List().Unreadable == "" || len(b.List().Templates) != 0 {
		t.Fatal(b.List(), err)
	}
	if err := b.Set(nil); err != nil || b.List().Unreadable != "" {
		t.Fatal(b.List(), err)
	}
}

func TestTemplatesThatWouldBeRefusedAreNotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "templates.json")
	os.WriteFile(path, []byte(`[{"abbr":"ok","body":"x"},{"abbr":"ok","body":"again"},{"abbr":"a b","body":"x"},{"abbr":"rtl","body":"a\u202eb"},{"abbr":"py","language":"rust","body":"x"}]`), 0o600)
	b, err := Open(File(path))
	if err != nil || len(b.List().Templates) != 1 || b.List().Templates[0].Body != "x" {
		t.Fatal(b.List(), err)
	}
}

type failing struct{}

func (failing) Load() ([]proto.LiveTemplate, string, error) { return nil, "", nil }
func (failing) Save([]proto.LiveTemplate) error             { return errors.New("disk full") }

func TestWhatIsRefused(t *testing.T) {
	b, _ := Open(File(filepath.Join(t.TempDir(), "templates.json")))
	ok := proto.LiveTemplate{Abbr: "x", Body: "x"}
	cases := map[string][]proto.LiveTemplate{
		"an abbreviation with a space": {{Abbr: "a b", Body: "x"}},
		"an abbreviation too long":     {{Abbr: strings.Repeat("a", 31), Body: "x"}},
		"an unknown language":          {{Abbr: "x", Language: "rust", Body: "x"}},
		"an empty body":                {{Abbr: "x", Body: " \n"}},
		"a body too long":              {{Abbr: "x", Body: strings.Repeat("a", proto.MaxTemplateBody+1)}},
		"a control character":          {{Abbr: "x", Body: "a\x1b[2Jb"}},
		"a bidirectional override":     {{Abbr: "x", Body: "a\u202eb"}},
		"a line separator":             {{Abbr: "x", Body: "a\u2028b"}},
		"a new line in a description":  {{Abbr: "x", Body: "x", Description: "a\nb"}},
		"the same abbreviation twice":  {ok, ok},
		"too many":                     make([]proto.LiveTemplate, proto.MaxTemplates+1),
	}
	for name, list := range cases {
		if err := b.Set(list); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
	if err := b.Set([]proto.LiveTemplate{ok, {Abbr: "x", Language: "go", Body: "y"}}); err != nil {
		t.Errorf("one abbreviation for every language and for Go: %v", err)
	}
	broken, _ := Open(failing{})
	if err := broken.Set([]proto.LiveTemplate{ok}); err == nil || len(broken.List().Templates) != 0 {
		t.Errorf("a template the store did not save was kept: %v", err)
	}
}
