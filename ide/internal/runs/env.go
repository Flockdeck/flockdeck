package runs

// The environment a run configuration sets: its env file, read when it runs,
// then its own variables over it.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// envName is a variable name a shell can set.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// checkEnv refuses variables a shell could not hold, and an env file that is
// not a path inside a checkout.
func checkEnv(r proto.RunConfig) error {
	if len(r.Env) > proto.MaxRunEnv {
		return api.Errorf(proto.CodeTooLarge, "a run configuration sets at most %d variables", proto.MaxRunEnv)
	}
	seen := map[string]bool{}
	for _, v := range r.Env {
		switch {
		case !envName.MatchString(v.Name):
			return api.Errorf(proto.CodeInvalid, "%q is not a variable name: use letters, digits and _, not starting with a digit", v.Name)
		case seen[v.Name]:
			return api.Errorf(proto.CodeInvalid, "%s is set twice", v.Name)
		case len(v.Value) > proto.MaxRunEnvValue:
			return api.Errorf(proto.CodeTooLarge, "the value of %s is at most %d bytes", v.Name, proto.MaxRunEnvValue)
		case strings.ContainsRune(v.Value, 0) || !plain(strings.ReplaceAll(v.Value, "\t", " ")):
			return api.Errorf(proto.CodeInvalid, "the value of %s is one line without control characters", v.Name)
		}
		seen[v.Name] = true
	}
	if r.EnvFile != "" {
		if _, err := files.Clean(r.EnvFile); err != nil {
			return err
		}
	}
	return nil
}

// Environ is Environ, for those that find configurations through the Book.
func (b *Book) Environ(dir string, r proto.RunConfig) ([]string, error) { return Environ(dir, r) }

// Environ is what r adds to the environment it runs in, in the checkout at
// dir, as NAME=value: the env file's variables, then r's own, which win.
func Environ(dir string, r proto.RunConfig) ([]string, error) {
	var out []string
	if r.EnvFile != "" {
		data, _, err := files.Read(dir, r.EnvFile)
		if err != nil {
			return nil, api.Errorf(proto.CodeInvalid, "could not read the env file %s: %s", r.EnvFile, errText(err))
		}
		if len(data) > proto.MaxEnvFile {
			return nil, api.Errorf(proto.CodeTooLarge, "the env file %s is over %d KB", r.EnvFile, proto.MaxEnvFile>>10)
		}
		vars, err := ParseEnvFile(string(data))
		if err != nil {
			return nil, api.Errorf(proto.CodeInvalid, "the env file %s: %s", r.EnvFile, err.Error())
		}
		for _, v := range vars {
			out = append(out, v.Name+"="+v.Value)
		}
	}
	for _, v := range r.Env {
		out = append(out, v.Name+"="+v.Value)
	}
	return out, nil
}

func errText(err error) string {
	if e, ok := err.(*proto.Error); ok {
		return e.Message
	}
	return err.Error()
}

// ParseEnvFile reads lines of NAME=value, as a .env file has them: blank
// lines and # comments are passed over, a line may start with export, and a
// value may be in single quotes, as it is, or double quotes, with \n, \t, \"
// and \\ read as escapes. An unquoted value ends at " #".
func ParseEnvFile(text string) ([]proto.EnvVar, error) {
	var vars []proto.EnvVar
	// Windows PowerShell 5.1 and older Notepad start UTF-8 with a byte order
	// mark, which is no part of the first name.
	text = strings.TrimPrefix(text, "\uFEFF")
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || !envName.MatchString(name) {
			return nil, fmt.Errorf("line %d is not NAME=value", i+1)
		}
		value, err := envValue(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("line %d: %s", i+1, err.Error())
		}
		vars = append(vars, proto.EnvVar{Name: name, Value: value})
	}
	return vars, nil
}

func envValue(v string) (string, error) {
	switch {
	case strings.HasPrefix(v, "'"):
		end := strings.Index(v[1:], "'")
		if end < 0 {
			return "", fmt.Errorf("a quote is not closed")
		}
		return v[1 : end+1], nil
	case strings.HasPrefix(v, `"`):
		var b strings.Builder
		for i := 1; i < len(v); i++ {
			switch c := v[i]; {
			case c == '"':
				return b.String(), nil
			case c == '\\' && i+1 < len(v):
				i++
				if s, err := strconv.Unquote(`"\` + string(v[i]) + `"`); err == nil {
					b.WriteString(s)
				} else {
					b.WriteByte('\\')
					b.WriteByte(v[i])
				}
			default:
				b.WriteByte(c)
			}
		}
		return "", fmt.Errorf("a quote is not closed")
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return v, nil
}
