# Trust & privacy

*Last updated: 14 December 2026*

What Flockdeck collects and what it doesn't. The [privacy
policy](privacy.html) is the full, legal version.

## Nothing to opt out of

- Flockdeck has no analytics, telemetry or crash reporting, with or without
  a subscription. You need no account unless you use Flockdeck Remote.
- Usage figures come from what Claude Code reports on your own machine. They
  reach only your own paired devices, and only if you turn on Flockdeck
  Remote.
- API keys and provider tokens you give Flockdeck are kept on your computer.
  The relay cannot read them.
- Notifications to a paired device have no content. The push service and the
  relay learn when a device was notified, and nothing about why.
- This website sets no cookies, runs no analytics and loads nothing from
  anyone else.
- Downloads keep short-lived access logs. The programs, the installer scripts
  and the update check are served from dl.flockdeck.ai, which keeps standard
  access logs (IP address, path, time, response code and user agent) for 30
  days. They are stored privately, used only for security, abuse and fixing
  problems, never for analytics, marketing or profiling, and not shared except
  as the law requires. None of your code or terminal content is part of a
  download. See the [privacy policy](privacy.html#downloads-and-update-checks).
- Nobody's data is sold, and nothing is used to train a model, anyone else's
  or Flockdeck's own.

Flockdeck's source is available for you to read and check. Claude Code,
which does the work inside it, sends what it reads to Anthropic under the
terms of your own plan or API key, as it does in a terminal. A session you
run on a local model sends its requests to the Ollama or mlx-asm server
Flockdeck runs on your computer, which listens only on 127.0.0.1, and one on another server you add sends them to that
server.

## What the relay sees

Terminal, file and git traffic is encrypted end to end, and the relay passes
it on without a key to it. It sees which of your computers a device connects
to, when, how much is sent and the addresses it comes from, and it keeps what
your account needs, which the [privacy policy](privacy.html) lists.

A device paired from your computer, by its QR code or link, gets in only
after you check that the 40-digit safety code it shows matches the one on
your computer. A phone or browser can also ask for a pairing link by email,
sent to your account's address. It joins as Watch, which can look but not
change anything, and becomes an Owner only once you compare its code at the
computer. Each computer can turn pairing by email off.

## How the browser client is delivered

The browser client you open on a paired device is served from
app.flockdeck.ai, by a server of its own, not by the relay. Its content
security policy lets the page run scripts only from its own origin and connect only to that
origin and the relay, and it loads nothing from anyone else. Every release
publishes the client's build hashes on
[GitHub](https://github.com/Flockdeck/flockdeck/releases).

If your organisation's rules don't allow a third party's server in the path,
see [Enterprise](./#enterprise): a relay you run on your own infrastructure,
not yet generally available.

## The billing service

Flockdeck Remote through the shared relay is a subscription after a 30-day
free trial, sold through our payment provider (see the [FAQ](./#faq) and the
[refund policy](refunds.html)). The billing service tells the relay only an
account's plan and the date it's paid until, never an email address, a name
or a country. That data stays in the billing service alone, kept only as
long as UK tax law requires sale records to be kept, then deleted.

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
