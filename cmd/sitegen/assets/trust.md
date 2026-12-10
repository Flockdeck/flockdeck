# Trust & privacy

*Last updated: 10 December 2026*

This is the plain-language version of Flockdeck's privacy story: what's
collected, what isn't, and how that compares to what else is on the market.
The [privacy policy](privacy.html) has the exhaustive, legal version; this
page is the short one, for skimming or for linking to.

## Nothing to opt out of

Privacy in Flockdeck is structural. There is no "privacy mode" to turn on,
because there is nothing to turn off:

- **No analytics, no telemetry and no crash reporting** in Flockdeck, on the
  free tier or any other. You need no account unless you use Flockdeck Remote.
- **Usage figures stay with you.** They come from what Claude Code reports on
  your own machine, and reach only your own paired devices, and only if you
  turn on Flockdeck Remote.
- **API keys you give Flockdeck are kept on your computer.** The relay cannot
  read them. Any program running as you on that computer, Claude included,
  can.
- **Notifications to a paired device have no content.** The push service and
  the relay learn when a device was notified, and nothing about why.
- **This website** sets no cookies, runs no analytics and loads nothing from
  anyone else.
- **One optional feature sends content to a third party, TypeSafe AI**, and it
  is only in the desktop app v0.9, if you turn it on there: status detection
  sends the last lines of a quiet pane's terminal output. Version 1.0 does not
  have it. It is described in full in the [privacy
  policy](privacy.html#the-desktop-app).
- **Downloads keep short-lived access logs.** The programs, the installer
  scripts and the update check are served from dl.flockdeck.ai (as is the lens
  helper app that v0.9 can install), which keeps standard access logs (IP
  address, path, time, response code and user agent) for 30 days, stored
  privately and used only for security, abuse and fixing problems: not for
  analytics, marketing or profiling, and not shared except as the law
  requires. None of your code or terminal content is part of a download. See
  the [privacy policy](privacy.html#downloads-and-update-checks).
- **Nobody's data is sold**, and nothing is used to train a model, anyone
  else's or Flockdeck's own, and there is no model here to train.

None of that is a paid feature. It's what the free tier does, because it's
what the app does.

## Where that differs from what's on the market

As of April 2026, GitHub changed Copilot's policy: Free, Pro and Pro+ plans
now train on your prompts and code **by default** (opt-out, not opt-in). Only
Business and Enterprise plans are exempt automatically. Several other coding
assistants offer a "zero data retention" mode you can turn on, sometimes only
on a paid or team plan.

Flockdeck itself collects nothing to begin with, on the free tier as on any
other, so there is no default to opt out of, and its source is available, so
you can read it and check. Claude Code, which does the work inside it, sends
what it reads to Anthropic under the terms of your own plan or API key.
Flockdeck does not change that.

## What the relay can and cannot see

Terminal, file and git traffic is encrypted end to end. This page's code comes
from our web server, so whoever controls that server could change it.

"This page" is the browser client you open on a paired device. The relay
passes your traffic on without holding a key to it. It can see which of your
computers a device connects to, when, how much is sent, and the addresses it
comes from, and it keeps what your account needs, which the [privacy
policy](privacy.html) lists. It can also delay or drop a connection.

A new device gets in only after you compare the 40-digit safety code it shows
with the one on your computer. That catches someone else pairing with your
link. It does not protect against a changed browser client, which could show
you whatever code it liked. The encryption has had internal review only, and
nobody outside has audited it.

Devices paired with the desktop app v0.9 work differently, and the [privacy
policy](privacy.html#what-passes-through) describes them. If your
organisation's rules don't allow a third party's server in the path at all,
Flockdeck Enterprise, coming soon, will let you run the relay on your own
infrastructure: see [Enterprise](./#enterprise).

## The billing service

Flockdeck Remote through the shared relay is a subscription after a 30-day free
trial, sold through Paddle (see the [FAQ](./#faq)). The relay learns only an
account's plan and the date it's paid until, through the billing service's own
connection to it, never an email address, a name or a country. That data
stays in the billing service alone, kept only as long as UK tax law requires
sale records to be kept, then deleted.

## Read more

- [Privacy policy](privacy.html): what's kept, why, for how long, and your
  rights over it.
- [Terms of service](terms.html)
- [Licences](licences.html): every third-party component, with its licence
  in full.
- Flockdeck's source is available for noncommercial use under the
  PolyForm Noncommercial licence:
  [github.com/Flockdeck/flockdeck](https://github.com/Flockdeck/flockdeck).

Questions, or a security report: **privacy@flockdeck.ai**.
