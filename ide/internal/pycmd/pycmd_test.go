package pycmd

import (
	"reflect"
	"testing"
)

func TestPytestCommands(t *testing.T) {
	for _, bad := range []string{"python main.py", "pytest; rm -rf /", "python -m unittest", "npx vitest"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	c, err := Parse("python3 -m pytest -x -k slow --junitxml out.xml -o junit_family=legacy -o cache_dir=.c -kfast tests/unit")
	if err != nil {
		t.Fatal(err)
	}
	if c.Program != "python3" || !reflect.DeepEqual(c.Files, []string{"tests/unit"}) {
		t.Errorf("read %+v", c)
	}
	whole := []string{"-m", "pytest", "-x", "-k", "slow", "-o", "cache_dir=.c", "-kfast", "--junitxml=r.xml", "-o", "junit_family=xunit1", "tests/unit"}
	if got := Args(c, "r.xml", nil); !reflect.DeepEqual(got, whole) {
		t.Errorf("ran %q", got)
	}
	picked := []string{"-m", "pytest", "-x", "-o", "cache_dir=.c", "--junitxml=r.xml", "-o", "junit_family=xunit1", "tests/a.py::T::test_b"}
	if got := Args(c, "r.xml", []string{"tests/a.py::T::test_b"}); !reflect.DeepEqual(got, picked) {
		t.Errorf("picked %q", got)
	}
	p, _ := Parse("pytest --junit-xml=x.xml --override-ini=junit_logging=all")
	if got := Args(p, "r.xml", nil); !reflect.DeepEqual(got, []string{"--junitxml=r.xml", "-o", "junit_family=xunit1"}) || p.Program != "pytest" {
		t.Errorf("ran %q", got)
	}
}
