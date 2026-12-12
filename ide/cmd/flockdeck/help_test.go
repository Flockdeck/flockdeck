package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut strings.Builder
	code = run(context.Background(), args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestHelpGroupsTheCommandsAndSaysTheExitCodes(t *testing.T) {
	for _, ask := range []string{"-h", "--help", "help"} {
		code, out, errOut := runCLI(ask)
		if code != 0 || errOut != "" {
			t.Fatalf("%s: exit %d, stderr %q", ask, code, errOut)
		}
		for _, line := range []string{
			"Open and run:", "Check and update:", "Remote access:", "Used by Claude Code:",
			"update [--check] [--version <tag>]",
			"Run flockdeck <command> -h for a command's flags.",
			"Exit codes: 0 done, 1 failed, 2 the command was not understood.",
			"doctor exits 1 when a check fails. serve exits 3 when a host is already",
		} {
			if !strings.Contains(out, line) {
				t.Errorf("%s: help has no %q:\n%s", ask, line, out)
			}
		}
		// The groups come in this order, and each command once.
		if i, j := strings.Index(out, "Open and run:"), strings.Index(out, "Used by Claude Code:"); i > j {
			t.Errorf("groups out of order:\n%s", out)
		}
	}
}

// Each command's help is asked for, so it goes to stdout and exits 0, and
// names the command and the exit codes.
func TestEachCommandsHelpGoesToStdout(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"serve", "-h"}, []string{"usage: flockdeck serve [--addr <address>]", "--addr address", "It exits 3"}},
		{[]string{"doctor", "--help"}, []string{"usage: flockdeck doctor [--json]", "--json", "It exits 1 when a check fails."}},
		{[]string{"update", "-h"}, []string{"usage: flockdeck update [--check] [--version <tag>]", "--check", "--version tag", "update it in Settings"}},
		{[]string{"autostart", "-h"}, []string{"usage: flockdeck autostart on|off|status", "status   say whether it starts at sign-in"}},
		{[]string{"remote", "-h"}, []string{"Remote access:", "Devices:", "Account:", "role <device> owner|watch", "revoke <device>", "remove [<desktop>]", "delete-account"}},
		{[]string{"remote", "help"}, []string{"usage: flockdeck remote <command>"}},
		{[]string{"remote", "enable", "-h"}, []string{"usage: flockdeck remote enable", "--relay url", "--client-origin url"}},
		{[]string{"remote", "revoke", "--help"}, []string{"usage: flockdeck remote <command>"}},
	} {
		code, out, errOut := runCLI(c.args...)
		if code != 0 || errOut != "" {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, errOut)
			continue
		}
		for _, w := range append(c.want, exitCodesText) {
			if !strings.Contains(out, w) {
				t.Errorf("%v: help has no %q:\n%s", c.args, w, out)
			}
		}
	}
}

// A usage mistake exits 2, on stderr, saying what was wrong and where the
// help is, and runs nothing.
func TestUsageErrorsSayWhatWasWrongAndWhereTheHelpIs(t *testing.T) {
	unmarked(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"nope"}, `there is no command "nope". Run flockdeck -h for the list.`},
		{[]string{"autostart", "maybe"}, "autostart takes one of on, off or status. Run flockdeck autostart -h"},
		{[]string{"doctor", "now"}, `doctor takes no argument "now". Run flockdeck doctor -h`},
		{[]string{"update", "v1.0.14"}, "to pick a release, use --version <tag>. Run flockdeck update -h"},
		{[]string{"serve", "extra"}, `serve takes no argument "extra". Run flockdeck serve -h`},
		{[]string{"remote", "nope"}, `there is no remote command "nope". Run flockdeck remote -h for the list.`},
		{[]string{"remote", "role", "phone"}, "role takes a device and a role: flockdeck remote role <device> owner|watch. Run flockdeck remote -h"},
		{[]string{"remote", "status", "extra"}, `status takes no argument "extra". Run flockdeck remote -h`},
	} {
		code, out, errOut := runCLI(c.args...)
		if code != 2 || out != "" || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2 and %q", c.args, code, out, errOut, c.want)
		}
	}
}

func TestErrorsAreOneSentenceStyle(t *testing.T) {
	var b strings.Builder
	if code := sayError(&b, errors.New("the host did not answer")); code != 1 || b.String() != "flockdeck: the host did not answer.\n" {
		t.Errorf("exit %d, %q", code, b.String())
	}
	b.Reset()
	sayError(&b, errors.New("it is off. Turn it on."))
	if b.String() != "flockdeck: it is off. Turn it on.\n" {
		t.Errorf("a full stop was doubled: %q", b.String())
	}
}

func TestHelpIsAWordOnlyInFirstPlace(t *testing.T) {
	if !wantsHelp([]string{"help"}) || !wantsHelp([]string{"phone", "-h"}) {
		t.Error("help was not seen")
	}
	if wantsHelp([]string{"phone", "help"}) || wantsHelp([]string{"--", "-h"}) {
		t.Error("a device named help, or an argument after --, was taken for help")
	}
}
