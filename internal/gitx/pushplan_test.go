package gitx

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPushSettingsRiskSaysWhenAPushWouldSendMore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		set  [][]string
		risk bool
	}{
		{"plain", nil, false},
		{"push.default simple", [][]string{{"push.default", "simple"}}, false},
		{"push.default current", [][]string{{"push.default", "current"}}, false},
		{"push.default matching", [][]string{{"push.default", "matching"}}, true},
		{"push refspec for this branch", [][]string{{"remote.origin.push", "refs/heads/main:refs/heads/main"}}, false},
		{"push refspec for another branch", [][]string{{"remote.origin.push", "refs/heads/other:refs/heads/other"}}, true},
		{"push refspec of everything", [][]string{{"remote.origin.push", "refs/heads/*:refs/heads/*"}}, true},
		{"push refspec of tags", [][]string{{"remote.origin.push", "+refs/tags/*:refs/tags/*"}}, true},
		{"mirror", [][]string{{"remote.origin.mirror", "true"}}, true},
		{"pushRemote elsewhere", [][]string{{"branch.main.pushRemote", "fork"}}, true},
		{"pushDefault elsewhere", [][]string{{"remote.pushDefault", "fork"}}, true},
		{"follow tags", [][]string{{"push.followTags", "true"}}, true},
		{"push option", [][]string{{"push.pushOption", "ci.skip"}}, true},
		{"push option cleared", [][]string{{"push.pushOption", ""}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newRepo(t)
			gitRun(t, repo, "remote", "add", "origin", "https://example.com/t/one.git")
			gitRun(t, repo, "remote", "add", "fork", "https://example.com/t/two.git")
			// With an upstream, so a push goes by git's settings.
			gitRun(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
			gitRun(t, repo, "config", "branch.main.remote", "origin")
			gitRun(t, repo, "config", "branch.main.merge", "refs/heads/main")
			for _, kv := range c.set {
				gitRun(t, repo, "config", "--add", kv[0], kv[1])
			}
			got := PushSettingsRisk(repo)
			if (got != "") != c.risk {
				t.Fatalf("risk = %q, want risk %v", got, c.risk)
			}
			if strings.ContainsAny(got, "\r\n") {
				t.Fatalf("the reason holds a line break: %q", got)
			}
		})
	}
}

// With no upstream the push names its remote and refspec, so push.default, a push
// refspec, pushRemote and pushDefault do not decide anything and are not refused.
func TestPushSettingsRiskSkipsWhatAnExplicitPushIgnores(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", "https://example.com/t/one.git")
	gitRun(t, repo, "remote", "add", "fork", "https://example.com/t/two.git")
	gitRun(t, repo, "config", "push.default", "matching")
	gitRun(t, repo, "config", "remote.origin.push", "refs/heads/other:refs/heads/other")
	gitRun(t, repo, "config", "branch.main.pushRemote", "fork")
	if got := PushSettingsRisk(repo); got != "" {
		t.Fatalf("risk with no upstream = %q, want none", got)
	}
	gitRun(t, repo, "config", "remote.origin.mirror", "true")
	if got := PushSettingsRisk(repo); !strings.Contains(got, "mirror") {
		t.Fatalf("a mirror remote: %q, want the setting named", got)
	}
}

// A setting git fails to read is a risk, not an absence.
func TestPushSettingsRiskFailsClosedWhenAReadFails(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "remote", "add", "origin", "https://example.com/t/one.git")
	if got := PushSettingsRisk(repo); got != "" {
		t.Fatalf("plain: %q", got)
	}
	old := gitHook
	defer func() { gitHook = old }()
	gitHook = func(_ context.Context, args []string) error {
		if len(args) > 0 && args[0] == "config" {
			return errors.New("config is unreadable")
		}
		return nil
	}
	if got := PushSettingsRisk(repo); got == "" {
		t.Fatal("a config read that failed was read as no risk")
	}
}
