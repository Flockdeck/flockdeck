package main

import (
	"regexp"
	"strings"
	"testing"
)

// The site describes the current release only. The product before 1.0 and
// its features (other agents, panes, TypeSafe status detection, the lens
// helper) are gone from every page, with its names, its licences section and
// the docs page about moving off it. "Desktop app" alone is fine: from
// v1.0.14 it is the current native app. The policy must not go back to saying
// the app runs entirely on your computer when it reaches the relay and git
// remotes.
func TestNoPageDescribesTheOldDesktopApp(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	for name, page := range pages {
		text := strings.Join(strings.Fields(page), " ")
		for _, gone := range []string{
			"0.9", "TypeSafe", "lens helper", "Codex", "Gemini", "other agents", "entirely on your computer",
			"earlier desktop app", "old desktop app", "desktop app v0", "from the desktop app",
			"#upgrading", "#classic", "updating.html",
		} {
			if strings.Contains(text, gone) {
				t.Errorf("%s still has %q", name, gone)
			}
		}
	}
	policy := strings.Join(strings.Fields(pages["privacy.html"]), " ")
	for _, want := range []string{
		"It runs Claude Code, which you install and sign in to yourself",
		"<strong>end-to-end encrypted</strong> between them",
		"40-digit safety code",
		"push with no content",
		"app.flockdeck.ai",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
}

// The site sets no cookies, so it needs no banner: the privacy policy's
// section on cookies is its cookie notice, and has to be there to be linked
// to.
func TestThePrivacyPolicyCarriesTheCookieNotice(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	if !strings.Contains(pages["privacy.html"], `id="cookies"`) {
		t.Error("privacy.html has no #cookies to link the cookie notice to")
	}
	for name, page := range pages {
		if strings.Contains(page, "document.cookie") {
			t.Errorf("%s sets a cookie, which the privacy policy says the site never does", name)
		}
	}
}

// Private relays, a relay Flockdeck would run for one paying account, were
// dropped for Enterprise: a licence for companies to run the relay
// themselves. The site announces that as coming, for companies. No page
// announces private relays any more.
func TestEnterpriseIsAnnouncedForCompanies(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := pages["index.html"]
	from := strings.Index(page, `id="enterprise"`)
	if from < 0 {
		t.Fatal("the landing page has no #enterprise card")
	}
	end := strings.Index(page[from:], "</div>")
	if end < 0 {
		t.Fatal("the #enterprise card is not closed")
	}
	// The template wraps its text, so a sentence is looked for with its line
	// breaks put back to spaces.
	card := strings.Join(strings.Fields(page[from:from+end]), " ")
	for _, want := range []string{
		"coming soon", "for companies", "<h3>Enterprise</h3>",
		"a licensed, supported relay you run on your own infrastructure",
		"with single sign-on", "not yet generally available",
	} {
		if !strings.Contains(card, want) {
			t.Errorf("the #enterprise card does not have %q", want)
		}
	}
	if !strings.Contains(page, `<a href="#enterprise">`) {
		t.Error("the FAQ does not lead to the #enterprise card")
	}
	if !strings.Contains(pages["terms.html"], "A licence for companies to run the relay on their own infrastructure") {
		t.Error("the terms do not say a licence for companies is coming")
	}
	for name, p := range pages {
		if strings.Contains(strings.ToLower(p), "private relay") {
			t.Errorf("%s still announces private relays", name)
		}
	}
}

// What the shared relay, and remote access through it, will cost is not
// settled, so no page may promise that it stays free: the FAQ, the Enterprise
// card, the Settings screenshot's alt text and the terms each did. That the
// app stays free, with its source available, is the PolyForm Noncommercial
// licence's promise, and is kept.
func TestNoPagePromisesTheSharedRelayStaysFree(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	for name, p := range pages {
		for _, s := range promisesTheRelayStaysFree(p) {
			t.Errorf("%s promises what the shared relay will cost: %q", name, s)
		}
	}
	if !strings.Contains(pages["index.html"], "The app stays free, with its source available.") {
		t.Error("the FAQ no longer says the app stays free and its source available")
	}
}

// promisesTheRelayStaysFree returns each sentence of text that speaks of the
// relay or remote access and promises it a price from now on. A sentence
// about the app alone is left be. Markup ends a sentence too, so a promise in
// an attribute, such as an image's alt text, is found as well as one in prose.
func promisesTheRelayStaysFree(text string) []string {
	var found []string
	for _, s := range regexp.MustCompile(`[.!?<>]`).Split(strings.Join(strings.Fields(text), " "), -1) {
		l := strings.ToLower(s)
		if !strings.Contains(l, "relay") && !strings.Contains(l, "remote") {
			continue
		}
		for _, p := range pricePromises {
			if strings.Contains(l, p) {
				found = append(found, strings.TrimSpace(s))
				break
			}
		}
	}
	return found
}

// dl.flockdeck.ai keeps access logs. The policy has to say what they hold, for
// how long and what they are not used for, and must not go back to saying the
// server keeps none.
func TestThePrivacyPolicyDisclosesDownloadAccessLogs(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	policy := strings.Join(strings.Fields(pages["privacy.html"]), " ")
	for _, want := range []string{
		"Downloads and update checks", "latest.json", "standard access logs",
		"Entries are kept for 30 days", "user agent", "analytics, marketing or profiling",
		"except where the law requires it",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
	if strings.Contains(policy, "keeps no access logs. You can turn") {
		t.Error("privacy.html still says dl.flockdeck.ai keeps no access logs")
	}
	if !strings.Contains(pages["trust.html"], "access logs") {
		t.Error("trust.html does not mention the download access logs")
	}
}

// A relay that asks for a verified email keeps the address on the account and
// sends it to an email delivery provider. The policy used to say the relay
// keeps no email address at all, and that an account is not linked to one, so a
// test fails if either comes back or the disclosure goes.
func TestThePrivacyPolicyDisclosesTheVerifiedEmail(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	policy := strings.Join(strings.Fields(pages["privacy.html"]), " ")
	for _, want := range []string{
		"it also keeps the address that confirmed the account",
		"the email address that confirmed it",
		"the address goes to an email delivery provider",
		"the email delivery provider and GitHub are United States companies",
		"To confirm an email address when a relay asks for one",
		"For an account with a confirmed email address",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
	for _, gone := range []string{
		"It keeps no email address",
		"the relay keeps none even for those who do",
		"The account is not linked to an email address",
		"Because relay accounts carry no email address",
		"Most relay accounts carry no email address",
	} {
		if strings.Contains(policy, gone) {
			t.Errorf("privacy.html still says %q, which is false for an account made with a verified email", gone)
		}
	}
}

// The relay keeps an account while it is paid for or used, deletes it
// otherwise, and no longer deletes one with its last desktop or sweeps quiet
// desktops after 30 days. The policy once said all three, so a test fails if
// the old statements come back or the new ones go. The wording is checked
// against what flockdeck-relay v0.2.55 does: internal/store DeleteUnused and
// Protected, the 7-day SweepHosts, DeleteAccount and the join notices.
func TestThePrivacyPolicyStatesTheRelaysRetention(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	policy := strings.Join(strings.Fields(pages["privacy.html"]), " ")
	for _, want := range []string{
		"An account</strong> is kept while it is paid for, or while anything on it has been used in the last 90 days",
		"a computer connecting, a registration, a computer joining, or a computer being removed",
		"Otherwise the account is deleted, with its computers and the confirmed email address, and we do not warn you by email first",
		"A computer that enrolled and never connected is removed after seven days, and only that computer",
		"One that has connected is not removed for being quiet",
		"Removing a computer, the last one included, removes only that computer. It never deletes the account",
		"an account that never subscribed is deleted once nothing on it has been used for 90 days",
		"It does not cancel a subscription, so cancel that first in Paddle's customer portal",
		"keeps the computer enrolled and the account as it is",
		"The relay never stores the match code in readable form, only a one-way hash",
		"If you confirm an address that already has an account, the new computer is added to that account",
		"once for each notice that a computer joined or an account was made or deleted",
		"However an account is deleted, by you, by us at your request or because it was not in use, the relay then emails its confirmed address once",
		"keeps no copy afterwards",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
	for _, gone := range []string{
		"and one not heard from for 30 days is removed",
		"except the last desktop of an account that is subscribed",
		"When the last desktop in an account is removed",
		"the account and all its devices go with it",
		"remove each of your desktops from the account",
		"after that, the account, its desktops, its devices and its codes are deleted",
	} {
		if strings.Contains(policy, gone) {
			t.Errorf("privacy.html still says %q, which the relay no longer does", gone)
		}
	}
	terms := strings.Join(strings.Fields(pages["terms.html"]), " ")
	for _, want := range []string{
		"An account is kept while anything on it has been used in the last 90 days",
		"deleted then if nothing on it has been used in the last 90 days",
	} {
		if !strings.Contains(terms, want) {
			t.Errorf("terms.html does not say %q", want)
		}
	}
	for _, gone := range []string{"After 90 days they are deleted", "and then everything is"} {
		if strings.Contains(terms, gone) {
			t.Errorf("terms.html still says %q, which is false for an account in use", gone)
		}
	}
}

// The site describes Flockdeck Remote as opening your own Flockdeck window
// from a paired device through the relay. A payment reviewer reading the home
// page, or a visitor reading the terms, must not find it described as a
// tunnel, a proxy or a VPN, so those words stay out of the pages. The terms
// say once what the relay is not, and are the only page allowed to.
func TestRemoteIsDescribedAsAnAddOnNotATunnel(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	banned := []string{"from anywhere", "remote access", "no ports", "no port ", "vpn", "tunnel", "terminal traffic", "reaches only flockdeck", "no remote control", "no shell access",
		"remote desktop", "remote support", "remote assistance", "remote-assistance", "bypass"}
	for _, name := range []string{"index.html", "how-it-works.html", "trust.html", "security.html", "privacy.html", "refunds.html", "terms.html"} {
		l := strings.ToLower(strings.Join(strings.Fields(pages[name]), " "))
		if name == "terms.html" {
			// The one negating sentence.
			l = strings.Replace(l, "work as a vpn or proxy", "", 1)
			l = strings.Replace(l, "flockdeck is software, not a support or remote-assistance service", "", 1)
		}
		for _, b := range banned {
			if strings.Contains(l, b) {
				t.Errorf("%s contains %q", name, b)
			}
		}
		if strings.Contains(l, "proxy") {
			t.Errorf("%s contains \"proxy\"", name)
		}
	}
	terms := strings.Join(strings.Fields(pages["terms.html"]), " ")
	for _, want := range []string{
		"open your own Flockdeck window from a paired phone, tablet or browser, through Flockdeck's relay",
		"Flockdeck is software, not a support or remote-assistance service",
		"the relay does not route anyone's general internet traffic, hide IP addresses, or work as a VPN or proxy",
	} {
		if !strings.Contains(terms, want) {
			t.Errorf("the terms no longer say %q", want)
		}
	}
	if !strings.Contains(strings.Join(strings.Fields(pages["refunds.html"]), " "), "the Flockdeck Remote subscription") {
		t.Error("the refund policy does not name the Flockdeck Remote subscription")
	}
}

// The relay sets no cookies and keeps no device or public key, and a computer
// is removed from the account in Flockdeck itself. The policy used to describe
// a sign-in cookie on the relay's own pages, and sent every removal to email.
func TestThePrivacyPolicyDescribesTheRelayAsItIs(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	policy := strings.Join(strings.Fields(pages["privacy.html"]), " ")
	for _, want := range []string{
		"The relay sets no cookies.",
		"<code>flockdeck remote remove</code>",
		"Remote and account, Desktops on the account",
		"join code",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("privacy.html does not say %q", want)
		}
	}
	for _, gone := range []string{"__Host-fdr", "sign-in cookie", "timestamps, public keys"} {
		if strings.Contains(policy, gone) {
			t.Errorf("privacy.html still says %q", gone)
		}
	}
	if !strings.Contains(pages["terms.html"], "<code>flockdeck remote remove</code>") {
		t.Error("terms.html does not say a computer can be removed with flockdeck remote remove")
	}
}

// How it works walks the workflow in order, one heading a step, naming what
// you press, and every page links to it from its header and its footer.
func TestHowItWorksWalksTheWorkflowAndEveryPageLinksIt(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := strings.Join(strings.Fields(pages["how-it-works.html"]), " ")
	at := 0
	for _, step := range []string{
		"Open a folder of repositories",
		"Start sessions in their own worktrees",
		"Follow them in Sessions and Needs you",
		"Answer a prompt from the desktop or your phone",
		"Review the branch",
		"Merge, then tidy up",
		"Pair your phone by QR code or email",
	} {
		i := strings.Index(page[at:], ">"+step+"</h2>")
		if i < 0 {
			t.Errorf("how-it-works.html has no step %q after the one before", step)
			continue
		}
		at += i
	}
	for _, name := range []string{"Choose folder...", "New worktree", "Next waiting", "Allow", "Deny", "Review its branch", "Ask for changes...", "End session...", "Remove worktree...", "Pair a device", "Compare codes, then make Owner..."} {
		if !strings.Contains(page, "<strong>"+name+"</strong>") {
			t.Errorf("how-it-works.html does not name %q", name)
		}
	}
	if strings.Contains(page, "<img") {
		t.Error("how-it-works.html has a picture; it has no current screenshots to show")
	}
	for name, html := range pages {
		if !strings.HasSuffix(name, ".html") {
			continue
		}
		if n := strings.Count(html, `href="how-it-works.html"`); n < 2 {
			t.Errorf("%s links How it works %d times, want the header and the footer", name, n)
		}
	}
}

// The security page covers each part of how Flockdeck keeps work safe, and
// every page links it from its footer, where teams weighing Flockdeck look.
func TestSecurityPageCoversEachPartAndEveryPageLinksIt(t *testing.T) {
	t.Parallel()
	_, pages := generate(t)
	page := strings.Join(strings.Fields(pages["security.html"]), " ")
	for _, section := range []string{
		"Sessions run on your computer",
		"Pairing a phone or browser",
		"Keys that stay in the browser",
		"Owner and Watch",
		"What the relay carries",
		"Signed updates",
		"Source available",
	} {
		if !strings.Contains(page, ">"+section+"</h2>") {
			t.Errorf("security.html has no section %q", section)
		}
	}
	for name, html := range pages {
		if strings.HasSuffix(name, ".html") && !strings.Contains(html, `href="security.html"`) {
			t.Errorf("%s does not link the security page", name)
		}
	}
}
