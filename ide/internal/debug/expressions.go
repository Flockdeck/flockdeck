package debug

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The rule for what the debugger is asked to read, in watches, conditions and
// log messages: values only. Delve runs a function in the program for an
// expression that starts with call, and takes its own commands after dlv.

// watchable refuses an expression that is empty, too long, or starts with the
// word call or dlv, in any case.
func watchable(expr string) error {
	switch {
	case expr == "":
		return api.Errorf(proto.CodeInvalid, "type an expression")
	case len(expr) > proto.MaxDebugExpression:
		return api.Errorf(proto.CodeTooLarge, "an expression is at most %d bytes", proto.MaxDebugExpression)
	}
	lower := strings.ToLower(expr)
	for _, word := range []string{"call", "dlv"} {
		rest, ok := strings.CutPrefix(lower, word)
		if ok && (rest == "" || !identifier(rune(rest[0]))) {
			return api.Errorf(proto.CodeInvalid, "an expression here reads values; it cannot call a function or run a debugger command")
		}
	}
	return nil
}

func identifier(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// hitCount is what Delve takes as a hit condition: a count, or one with a
// comparison, or % for every nth hit.
var hitCount = regexp.MustCompile(`^(==|!=|>=|<=|>|<|%)?\s*[0-9]{1,9}$`)

// checked is a breakpoint as kept: its condition, hit count and log message
// trimmed, and each held to the rule.
func checked(b proto.DebugBreakpoint) (proto.DebugBreakpoint, error) {
	if b.Line < 1 {
		return b, api.Errorf(proto.CodeInvalid, "a line is counted from 1")
	}
	b.Condition, b.Hits, b.Log = strings.TrimSpace(b.Condition), strings.TrimSpace(b.Hits), strings.TrimSpace(b.Log)
	if b.Condition != "" {
		if err := watchable(b.Condition); err != nil {
			return b, err
		}
	}
	if b.Hits != "" && !hitCount.MatchString(b.Hits) {
		return b, api.Errorf(proto.CodeInvalid, "a hit count is a number, or one after ==, !=, >, >=, <, <= or %%, such as >= 5")
	}
	if len(b.Log) > proto.MaxDebugExpression {
		return b, api.Errorf(proto.CodeTooLarge, "a log message is at most %d bytes", proto.MaxDebugExpression)
	}
	parts, err := logParts(b.Log)
	if err != nil {
		return b, err
	}
	for _, p := range parts {
		if err := watchable(strings.TrimSpace(p)); err != nil {
			return b, err
		}
	}
	return b, nil
}

// logParts is the {expression} parts of a log message.
func logParts(msg string) ([]string, error) {
	var parts []string
	for {
		open := strings.IndexByte(msg, '{')
		if open < 0 {
			if strings.IndexByte(msg, '}') >= 0 {
				return nil, api.Errorf(proto.CodeInvalid, "a } in the log message has no { before it")
			}
			return parts, nil
		}
		end := strings.IndexByte(msg[open:], '}')
		if end < 0 || strings.IndexByte(msg[:open], '}') >= 0 {
			return nil, api.Errorf(proto.CodeInvalid, "each { in the log message needs a } after it")
		}
		parts = append(parts, msg[open+1:open+end])
		msg = msg[open+end+1:]
	}
}
