package gitx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestARemoteWantingALoginSaysHowToGiveIt: there is no terminal to type a
// password into, and git said only that it "could not read Username ...
// terminal prompts disabled".
func TestARemoteWantingALoginSaysHowToGiveIt(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	repo := newRepo(t)
	// No credential helper, so that none on the machine running the test
	// answers for the server or opens a window asking for a login.
	gitRun(t, repo, "config", "credential.helper", "")
	gitRun(t, repo, "remote", "add", "origin", srv.URL+"/x.git")

	for name, op := range map[string]func(string) (string, error){"push": func(d string) (string, error) { return Push(d, PushOptions{}) }, "fetch": Fetch} {
		_, err := op(repo)
		if err == nil || !strings.Contains(err.Error(), "Sign in once from a terminal") ||
			!strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), "terminal prompts disabled") {
			t.Errorf("%s: err = %v, want it to say how to give the login", name, err)
		}
	}
}

// A token in a remote's address, as the user or as user and password, is
// not said back: git names the address with its user when it cannot ask for
// the password, and a token is often given as the user.
func TestATokenInARemotesAddressIsNotSaidBack(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, user := range []string{"ghp_s3cretTokenAsUser", "me:s3cretTokenAsPassword"} {
		repo := newRepo(t)
		gitRun(t, repo, "config", "credential.helper", "")
		gitRun(t, repo, "remote", "add", "origin", "http://"+user+"@"+host+"/x.git")
		for name, op := range map[string]func(string) (string, error){"push": func(d string) (string, error) { return Push(d, PushOptions{}) }, "fetch": Fetch} {
			_, err := op(repo)
			if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), host) {
				t.Errorf("%s with %s: err = %v", name, user, err)
			}
		}
	}
}

// Any git command's message loses the logins of the addresses it names, not
// push, pull and fetch alone: an LFS filter in a checkout, a submodule or a
// hook can name one too. A revision git cannot find is said back as given.
func TestAnyGitMessageLosesTheLoginsOfTheAddressesItNames(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	_, err := run(repo, "show", "https://ghp_s3cretToken@example.com/x.git")
	var ce *commandError
	if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "https://example.com/x.git") ||
		!errors.As(err, &ce) || strings.Contains(ce.full, "s3cret") {
		t.Errorf("err = %v", err)
	}
}
