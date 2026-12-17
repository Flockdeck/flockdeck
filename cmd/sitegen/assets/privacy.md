# Privacy policy

*Last updated: 14 December 2026*

Flockdeck is made by Jim Wright, an individual based in the United Kingdom.
This policy explains what personal data is involved when you use Flockdeck,
the Flockdeck relay at remote.flockdeck.ai, the browser client at
app.flockdeck.ai, and this website, and what your rights are. Jim Wright is
the controller of that data under the UK General Data Protection Regulation
(UK GDPR) and the Data Protection Act 2018.

If you have a question or a request, email **privacy@flockdeck.ai**.

## The short version

- **Flockdeck runs on your computer.** It has no accounts, no analytics, no
  telemetry and no crash reporting. Your code, your terminals and your API
  keys stay on your machine. If you use Flockdeck Remote, your own paired
  devices reach them through the relay, end-to-end encrypted.
- **The relay is optional.** It is used only if you turn on Flockdeck Remote. It
  keeps what it needs to connect your devices to your computers: names, random
  identifiers, timestamps and your account's plan. When a relay
  asks you to confirm an email address before it adds a computer, it also
  keeps the address that confirmed the account, and uses it to find that
  account when the same address is confirmed on another computer. It keeps no
  password, real name or IP address.
- **If you pay for Flockdeck Remote,** a separate billing service keeps the
  email address and country you give Paddle's checkout, your plan and a
  record of each payment, for as long as UK tax records must be kept. The relay
  never receives that address. It keeps an email address of its own only if you
  confirmed one to add a computer, whether or not you pay. Paddle, which takes
  the payment, keeps its own records under its own policy.
- **This website** sets no cookies, runs no analytics, and loads nothing from
  anyone else.
- **Downloads keep short-lived access logs.** Flockdeck's programs, the
  installer scripts and the update check are served from dl.flockdeck.ai,
  which keeps standard access logs for 30 days, for security and to fix
  problems. They are not used for analytics; see [Downloads and update
  checks](#downloads-and-update-checks).
- **Nobody's data is sold,** and nothing is used for advertising.

## Flockdeck on your computer

Flockdeck runs a host program on your computer, which you use from its window
or a browser. It runs Claude Code, which you install and sign in to yourself.
It keeps what it needs in a folder of its own, `flockdeck-ide`, in your
configuration folder:

- the projects you have opened, your settings and roles, any API keys you
  give it, and the providers you add, with their tokens;
- its list of Claude Code sessions, pictures you attach to a prompt, the
  answers helpers return, the results of checks, usage figures and the host's
  log;
- a record of the running host, with its local address and the token that
  address asks for;
- the devices you have paired, their public keys, the address each one's
  browser gave it for notifications, and an audit log of what paired devices
  did;
- updates it has downloaded and not yet installed;
- if you turn on Flockdeck Remote, the relay's address, the token this computer
  signs in to it with, and this computer's encryption keys.

Usage figures come from what Claude Code reports on your computer: CPU and
memory always, and context, limits and cost only once you turn on "Read
limits from the status line" in Usage. Flockdeck sends them nowhere itself;
if you use Flockdeck Remote, your own paired devices can see them.

Flockdeck makes these network connections of its own.

- **Update checks.** Once a day it asks dl.flockdeck.ai, where Flockdeck's
  releases are published, whether a newer version exists, and downloads one
  only when you say so. If dl.flockdeck.ai can't be reached, it asks GitHub
  instead, which mirrors every release. Nothing identifying is sent either
  way, but whichever it reaches sees your IP address, as it would for any
  download; see [GitHub's privacy
  statement](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement).
  dl.flockdeck.ai keeps access logs, as [Downloads and update
  checks](#downloads-and-update-checks) describes. You can turn update checks
  off in Settings or with `FLOCKDECK_UPDATE=off`.
- **The relay**, only after you turn on Flockdeck Remote. See below.
- **Your git remotes**, when you push, pull or fetch. These are the remotes
  your repository already has.

Claude Code, which Flockdeck starts, makes its own connections to Anthropic
under the terms of your own plan or API key, as it would in a terminal. A
session you run on another provider sends its requests to that provider's
server instead: for a local model, the Ollama or mlx-asm server Flockdeck
runs on your computer, which listens only on 127.0.0.1, so those requests
stay on your computer. Flockdeck also opens its page in a browser already installed on your
computer when there is no window. Flockdeck does not control those programs.

## The relay (Flockdeck Remote)

Flockdeck Remote lets you use Flockdeck on your computer from another device,
such as a phone, tablet or laptop, through the relay. It is off until you turn
it on.

### What is stored

For each account:

- a random account identifier;
- the date it was created;
- when anything on it was last used: a computer connecting, a registration,
  a computer joining it, or a computer being removed;
- its plan (a free trial, a subscription, or lapsed once either has run
  out), and the date the trial or the time paid for runs until;
- the email address that confirmed it, if the relay asked for one when the
  account was made, and a record that the address belongs to the account.

The account has no name or password. The email address is the one you typed
on the relay's confirmation page, never in Flockdeck itself. It is kept for as
long as the account is and deleted with it, and is sent to our email delivery
provider to mail you
the confirmation link, the notices described under [Joining an account by
email](#joining-an-account-by-email) and the notice that the account was
deleted, described under [How long it is kept](#how-long-it-is-kept), as [Who else is
involved](#who-else-is-involved) describes. When you pay, the relay learns only your plan
and its date from the billing service, as [Paying for Flockdeck
Remote](#paying-for-flockdeck-remote) describes, and not the address you give
Paddle.

For each computer you connect:

- a random identifier;
- the name you gave it (by default, your computer's name);
- when it was added and when it last connected;
- how it joined the account: by email, or with a join code, and then which
  computer made the code;
- a credential that proves it is yours, stored only as a one-way hash.

A join code, made on one computer to add another, is kept as a one-way hash
with the computer that made it, until it is used or expires after ten
minutes.

The devices you pair are recorded on your computer, not on the relay. While
your computer is connected, the relay holds in memory a one-way hash of each
paired device's route token, which lets that device's connections reach your
computer, and a hash of an open pairing link until it is used or expires,
after ten minutes at most.

While a computer's email confirmation is waiting, the relay keeps the address
typed for it, with hashes of the codes involved, until the account is made or
joined, five wrong match codes cancel it, or it expires (30 minutes by default).

### What passes through

Your devices and your computer reach the relay over encrypted connections
(TLS). Inside those, a paired device and your computer talk over a channel
that is **end-to-end encrypted** between them: terminal, file and git
traffic, and everything else they send each other, passes through the relay
without the relay holding a key to it. The relay does not record, store or log
that traffic. It sees which of your computers a device connects to, when, how
much is sent, and the addresses the connections come from.

A device is paired with a one-time link or QR code made on your computer. The
device shows a 40-digit safety code, and it is let in only once you have
checked that your computer shows the same one.

A phone or browser can also ask the relay to email a pairing link to your
account's confirmed address. The link works once, for 10 minutes, and only on
the device that asked for it. Each of your computers that allows pairing by
email, the default, adds the device as Watch, which can look but not change
anything; the relay tells the computer the device's key, and the computer
admits only that key. The device becomes an Owner only at the computer, once
its safety code is compared. Turning "Allow pairing by email" off on a
computer stops the relay adding devices to it.

**The browser client** you open on a paired device is served from
app.flockdeck.ai, by a server of its own, not by the relay. It loads nothing
from anyone else and sets no cookies. It keeps this device's keys and
settings in the browser's own storage (IndexedDB and local storage). Its
private keys never leave the device.

**Notifications.** If you turn on notifications for a device, its browser
gives it a push address, which your computer keeps. When something needs you,
your computer asks the relay to send a push with no content to that address.
The relay signs it, posts it to the device's push service and stores nothing
about it. The device then shows a fixed notification, "Something needs you".
Nothing about a project, command or session is in it.

### IP addresses and logs

- **Rate limiting.** The relay holds IP addresses in memory, for a little over
  an hour at most, to limit repeated sign-up, pairing and connection attempts.
  It does not write them to its database.
- **Relay logs.** The relay's own logs record events such as "computer
  connected" against the random identifiers above, not names or addresses.
- **Front-end server logs.** The load balancer in front of the relay and
  this website may keep standard access logs, which include IP addresses,
  temporarily, for security and troubleshooting. The web server behind it
  that serves this website keeps no access logs.

### Joining an account by email

On a relay that asks you to confirm an email address, one address belongs to one
account. If you confirm an address that already has an account, the new
computer is added to that account, and no second account is made. It does not
start a second trial or a second subscription, and the account's plan and
other computers are untouched.

Because the address is how the relay finds the account, anyone who can read that
mailbox can add a computer of theirs to the account. Two things limit that. The
computer prints a match code that is never emailed, and
the page the emailed link opens asks for it before anything is confirmed. The
relay never stores the match code in readable form, only a one-way hash, and
cancels the registration after five wrong codes. And an email to the
confirmed address says that a computer joined, with the name that computer
was given, how many computers the account now has and, on a relay that has
plans, its plan. When an account is first made, it says that an account was
made with the address and by which computer. Neither email has a link in it.
If the email cannot be sent, the join still goes ahead.

### How long it is kept

- **A computer** is kept until it is removed from the account. Turning
  Flockdeck Remote off on it keeps it. A computer that enrolled and never
  connected is removed after seven days, and only that computer. One that has
  connected is not removed for being quiet. The one exception is a computer
  that joins an account already at its limit of computers: it takes the place
  of the one that has been quiet longest, if that one has been quiet for 30
  days or more. Removing a computer, the last one included, removes only that
  computer. It never deletes the account.
- **An account** is kept while it is paid for, or while anything on it has been
  used in the last 90 days. Paid for means its plan is a subscription, or a
  subscription ended less than the grace period ago (90 days). Used means a
  computer connecting, a registration, a computer joining, or a computer being
  removed. Otherwise the account is deleted, with its computers and the
  confirmed email address, and we do not warn you by email first: the
  confirmed address is told once the account has been deleted. Taking the
  last computer off an account starts those 90 days from that day. A free
  trial that has ended is not paid for, so an account that never subscribed is
  deleted once nothing on it has been used for 90 days.
- **An account whose free trial has ended, or whose subscription has
  lapsed,** can no longer be used for Flockdeck Remote. A lapsed subscription
  keeps the account as it was for 90 days, so that subscribing restores it.
  After that it is kept only for as long as it is in use, as the previous
  bullet says.
- **Pairing links and join codes** expire after ten minutes.

To remove a computer from your account, use Remove beside it in Flockdeck's
Settings, under Remote and account, Desktops on the account, or run `flockdeck remote remove`
on any computer on the account, naming the computer, or with no name to remove
the one you run it on. Removing the last computer starts the 90 days after
which an unused, unpaid account is deleted. To delete the account and
everything the relay holds about you at once, use Delete account in the same
Settings page, or run `flockdeck remote delete-account`, on a computer on the
account. You can also email **privacy@flockdeck.ai** from the confirmed
address, or say which computer is on the account. Deleting the account erases
it, its computers and the confirmed email address. It does not
cancel a subscription, so cancel that first in Paddle's customer portal
(Billing, in the same Settings page). Turning Flockdeck Remote off
(`flockdeck remote disable`) keeps the computer enrolled and the account as it
is.

However an account is deleted, by you, by us at your request or because it
was not in use, the relay then emails its confirmed address once. The email
says that the account was deleted and why, names the computers removed with
it, says that phones and browsers paired with them no longer connect, and
says that turning Flockdeck Remote on again makes a new account. It has no
link in it. The relay reads the address just before it deletes the account,
hands it to our email delivery provider with the message, and keeps no copy
afterwards. If the email cannot be sent, the deletion stands.

### Cookies

The relay sets no cookies. Its only web pages are the two that confirm an
email address, at remote.flockdeck.ai/verify and /auth/verify, and they store
nothing in your browser. The billing service sets no cookies either; Paddle's
checkout and customer portal are on Paddle's own site, under Paddle's
policy.

## Paying for Flockdeck Remote

Flockdeck Remote through the shared relay comes with a free trial, and after it
is a subscription. Nothing below applies until you subscribe: an account on
its free trial is known only to the relay, as described above.

### Who takes the payment

The subscription is sold by **Paddle**, as the merchant of record: you buy it
from Paddle, which takes the payment, charges and pays the sales tax, sends
your receipts and handles refunds. Paddle collects what its checkout asks for,
such as your email address, your country and your payment details, and is a
separate controller of that data under [its own privacy
policy](https://www.paddle.com/legal/privacy). We never see or keep your
payment card details.

To connect a payment to your relay account, the checkout is opened with your
relay account's random identifier attached, and Paddle holds it with the
subscription.

### What the billing service keeps

A small billing service, separate from the relay, keeps for each paying
account:

- the relay account identifier the subscription pays for;
- Paddle's identifiers for you and your subscription;
- the email address and billing country you gave Paddle;
- the plan: its price, its status, and the dates it started, renews and is
  paid until, and any cancellation you have asked for;
- a record of each payment and refund: its amount, tax, fee, currency,
  country and invoice number, and the reason given for a refund.

It keeps nothing about your computers, your devices or what you do with them.
It tells the relay only your account's plan and the date it runs until.

Your email address is used for receipts and notices about your subscription,
and to recover a subscription if you lose every computer on the account: on request,
the subscription is moved to a new account. It is not a way to sign in, it is
not used for marketing, and it is never shared except with Paddle, which
already has it.

### How long it is kept

UK law asks a sole trader to keep business records for at least five years
after the 31 January Self Assessment deadline for the tax year they fall in.
So each payment and refund is kept until then, and deleted after it. Your
subscription and your email address are kept while the subscription runs,
and afterwards as long as a record of one of your payments is kept. After
that, nothing about you remains in the billing service.

## This website

flockdeck.ai sets no cookies, runs no analytics and loads nothing from third
parties; its fonts are served from the site itself. Its web server keeps no
access logs, though the load balancer in front of it may, as described
above. Downloads from dl.flockdeck.ai
may get its content delivery network's security cookie, as
[Who else is involved](#who-else-is-involved) describes.

## Downloads and update checks

Flockdeck's programs, the installer scripts and the update check
(`latest.json`) are all served from dl.flockdeck.ai. It is object storage
behind a content delivery network, and it keeps standard access logs. Each entry
records the address the request came from (its IP address), the path
requested, the time, the response code and the user agent.

- **How long.** Entries are kept for 30 days, and then deleted.
- **Where.** They are stored privately, and are not published.
- **What for.** Only to investigate security problems and abuse, and to find
  and fix problems with downloads. They are not used for analytics, marketing
  or profiling, and we do not analyse them to see how the app is used.
- **Who sees them.** Nobody else. They are not shared, except where the law
  requires it.

The basis is our legitimate interest in running a secure and reliable
service. The content delivery network handles each request on its way, as
[Who else is involved](#who-else-is-involved) describes. Flockdeck itself
still has no analytics: it sends nothing to dl.flockdeck.ai beyond the
request for a file or for `latest.json`, and none of your code or terminal
content is ever part of it.

## Sponsoring

If you sponsor Flockdeck, you do it through GitHub Sponsors, which handles
the payment under its own terms and [privacy
statement](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement).
We see what GitHub shows a maintainer about a sponsor. This website names a
sponsor only if they ask to be named, and takes the name off when they ask.
Sponsoring buys no features, support or priority.

## Why this data is used (lawful basis)

- **To provide Flockdeck Remote,** which you asked for: the account and
  computer records, and the pushes sent to a device you turned notifications
  on for. The basis is performance of a
  contract (the relay's [terms](terms.html)).
- **To confirm an email address when a relay asks for one:** the address you
  type on the confirmation page, which is sent to our email delivery provider
  to mail you a link and
  then kept on the account it confirmed. The purposes are to check that whoever
  enrols a computer can read that address before an account is made, to find the
  account again when the same address is confirmed on another computer, and to
  mail you a notice when a computer joins or an account is made or deleted.
  The basis is performance of a contract.
- **To tell you when a computer joins your account, or the account is
  deleted:** the notices emailed to the confirmed address, described under
  [Joining an account by email](#joining-an-account-by-email) and [How long it
  is kept](#how-long-it-is-kept). The basis is our legitimate interest in
  keeping your account secure.
- **To delete accounts that are not in use:** the last-used time kept on each
  account, which decides when an unpaid, unused account is deleted, as [How long
  it is kept](#how-long-it-is-kept) describes. The basis is our legitimate
  interest in not keeping data we no longer need.
- **To provide a subscription you have bought:** your plan, the identifiers
  that connect it to your relay account, and your email address for receipts,
  notices and recovery. The basis is performance of a contract.
- **To keep tax records:** the record of each payment and refund, for as long
  as the law requires. The basis is legal obligation.
- **To keep the relay and the downloads secure and working:** rate limiting,
  logs and access logs, including dl.flockdeck.ai's. The basis is our legitimate interest in running a secure and reliable
  service.

## Who else is involved

The relay and this website are hosted by a cloud hosting provider, in the
United Kingdom. It provides the servers, the database and DNS, and serves
releases and update downloads from dl.flockdeck.ai through a content delivery
network, which answers from locations around the world. The hosting provider
also keeps dl.flockdeck.ai's access logs for us, as [Downloads and update
checks](#downloads-and-update-checks) describes, and the network sees each
request's address as it passes. The network sets a short-lived security
cookie on downloads from dl.flockdeck.ai to tell people from bots.
It is strictly necessary, it is set by the network rather than by Flockdeck,
and Flockdeck's update checks send no cookies. GitHub mirrors every release.
TLS certificates come from a certificate authority, which receives no personal
data about you. These providers process data on our behalf or as independent
services, under their own terms.

If you turn on notifications on a device, each notification goes through the
push service that device's browser uses: Google's for Chrome and most
Android browsers, Apple's for Safari, Mozilla's for Firefox, and Microsoft's
for Edge on Windows. It receives a push with no content, the device's push
address, and when it was sent. You
chose that service when you chose your browser, and it works under its own
terms.

When a relay asks you to confirm an email address, the address goes to an
email delivery provider once for each confirmation email and once for each
notice that a computer joined or an account was made or deleted, so that it can send you
the message. The provider sees the address and the message. It works under its
own terms.

The billing service is hosted by the same cloud hosting provider, in the United
Kingdom too. Paddle sells the subscription as the merchant of record and is a
separate controller of what its checkout collects, as [Who takes the
payment](#who-takes-the-payment) describes.

The cloud hosting provider, the content delivery network, the email delivery
provider and GitHub are United States companies. Where your data is
handled outside the UK, it is protected by the safeguards UK law requires,
such as the UK International Data Transfer Addendum or the UK–US data bridge.

No personal data is sold, rented or shared for advertising.

## Your rights

Under UK data protection law you have the right to:

- ask for a copy of your data;
- have it corrected;
- have it deleted;
- object to its use, or ask for its use to be restricted;
- take it elsewhere.

Your paired devices are kept on your computer, and you can rename or revoke
them in Flockdeck yourself. For anything the relay or the billing service
holds, email **privacy@flockdeck.ai**. For an account with a confirmed email
address, we may ask you to confirm that address again. For one without, we may
ask you to prove a computer is yours, for example from the computer itself. Records of payments
cannot be deleted before the law allows, but everything else about a
subscription can be. For what Paddle holds, ask Paddle.

If you're unhappy with how your data is handled, you can complain to the
Information Commissioner's Office at [ico.org.uk](https://ico.org.uk). We'd
appreciate the chance to put it right first.

## Children

Flockdeck is a developer tool and isn't aimed at children under 13.

## Changes

If this policy changes, the new version will be posted here with a new date.
Material changes will also be noted in the release notes.
