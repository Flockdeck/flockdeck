package claude

// detailLimit is the most of Claude Code's own words about a failed turn a
// notice repeats. Its terminal has the rest.
const detailLimit = 200

// failedTurnNotice is what a session says after Claude Code ended its turn on
// an error that is not a limit to wait out: what happened, what to do, and
// what Claude Code said. The hook names the error
// (code.claude.com/docs/en/hooks, StopFailure). onAnthropic is whether the
// session runs on Anthropic rather than another provider.
func failedTurnNotice(e Event, onAnthropic bool) string {
	var said string
	switch e.Error {
	case "authentication_failed":
		if onAnthropic {
			said = "This turn stopped because Anthropic refused Claude Code's sign-in. Sign in again under Settings > Claude and API keys, then tell it to carry on."
		} else {
			said = "This turn stopped because the provider refused its key. Check the key under Settings > Providers, then tell it to carry on."
		}
	case "billing_error":
		said = "This turn stopped because the provider refused the account's billing. Check the account with the provider, then tell it to carry on."
	case "invalid_request":
		said = "This turn stopped because the API refused the request, as it does a model name it does not know. Check the model with /model, then tell it to carry on."
	case "server_error":
		said = "This turn stopped on an error at the API's end. Tell it to carry on in a moment."
	case "rate_limit":
		said = "This turn stopped because the API had too many requests. Tell it to carry on in a moment."
	case "max_output_tokens":
		said = "This turn stopped because the reply ran past the most Claude Code can write at once. Tell it to carry on."
	default:
		said = "This turn stopped on an error. Its terminal shows what Claude Code said."
	}
	if d := []rune(oneLine(e.ErrorDetails)); len(d) > 0 {
		if len(d) > detailLimit {
			d = append(d[:detailLimit], '\u2026')
		}
		said += " Claude Code said: " + string(d)
	}
	return said
}
