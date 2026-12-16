// Package redact takes secrets out of text before Flockdeck writes it where
// someone else may read it: the host's log and its copy on stderr, which a
// Linux service keeps in the journal, the audit log and the doctor's report,
// which is sent to support. It is the one place that knows what a secret
// looks like, so a shape added here is hidden everywhere.
package redact

import (
	"io"
	"regexp"
	"strings"
)

// Hidden is what a secret is replaced with.
const Hidden = "[hidden]"

// shape is a pattern for a secret. With keep, its first group, the name of
// what is hidden, stays in the text. With, if set, is the replacement.
type shape struct {
	re   *regexp.Regexp
	keep bool
	with string
}

var shapes = []shape{
	{re: regexp.MustCompile(`(?s)-----BEGIN [^-]*PRIVATE KEY-----.*?(-----END [^-]*-----|\z)`)},
	// The user and password of a URL, as git prints a remote that holds them:
	// https://user:token@host, or a token alone as the user.
	{re: regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^\s/@]+@`), with: "${1}" + Hidden + "@"},
	{re: regexp.MustCompile(`\b(sk|ghp|gho|ghu|ghs|ghr|github_pat|glpat|xox[abpr])[-_][A-Za-z0-9_-]{8,}`)},
	{re: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	// A JSON web token: a header, a payload and a signature.
	{re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*`)},
	// A value named for a secret, ANTHROPIC_AUTH_TOKEN=... or "api_key": "..."
	// say. A count, input_tokens=12, is no secret, nor named as one.
	{re: regexp.MustCompile(`(?i)\b([a-z0-9_]*(token|secret|password|passwd|passphrase|passkey|api[-_]?key|_key|credentials?|authorization)["']?\s*[=:]\s*["']?(bearer\s+|basic\s+)?)[^\s"'&,]+`), keep: true},
	{re: regexp.MustCompile(`(?i)(#[a-z]+=|\bbearer\s+|\bbasic\s+)[A-Za-z0-9._~+/=-]{8,}`), keep: true},
	// A join code or an invite, as the command that takes it names it.
	{re: regexp.MustCompile(`(?i)((?:^|\s)--?(?:join|invite)(?:\s+|=)|\bjoin code\s+)[^\s"']+`), keep: true},
	{re: regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)},
	// An OAuth or pairing code has a letter or a %, or is long; "exit code: 1"
	// and "code=404" are neither.
	{re: regexp.MustCompile(`(?i)\b(code["']?\s*[=:]\s*["']?)([A-Za-z0-9._~+/=%-]*[A-Za-z%][A-Za-z0-9._~+/=%-]*|[0-9._~+/=-]{6,})`), keep: true},
}

var long = regexp.MustCompile(`[A-Za-z0-9_+=-]{40,}`)

// Text is s with what looks like a secret replaced by Hidden.
func Text(s string) string {
	for _, sh := range shapes {
		with := Hidden
		switch {
		case sh.with != "":
			with = sh.with
		case sh.keep:
			with = "${1}" + Hidden
		}
		s = sh.re.ReplaceAllString(s, with)
	}
	// A long run of mixed case and digits is a key; a long file name is not.
	return long.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") && m != strings.ToLower(m) && m != strings.ToUpper(m) {
			return Hidden
		}
		return m
	})
}

// Writer redacts each write to w. A write must be a whole message, as a
// log.Logger's is: a secret split across two writes is not seen.
func Writer(w io.Writer) io.Writer { return writer{w} }

type writer struct{ w io.Writer }

// Write reports all of p written once w took its redacted text.
func (r writer) Write(p []byte) (int, error) {
	if _, err := io.WriteString(r.w, Text(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
