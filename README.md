<h1 align="center"><img src="docs/icon.png" alt="" width="32" height="32" align="absmiddle"> mighty-mail-filter</h1>

<p align="center">
  <img src="docs/logo.png" alt="mighty-mail-filter: mails flowing into a machine with a chip and a shield on it; the good ones pass, the spam, marked with skulls, flies on into a bin" width="640">
</p>

<p align="center">
  <a href="https://github.com/rummeyer/mighty-mail-filter/releases"><img src="https://img.shields.io/github/v/release/rummeyer/mighty-mail-filter?label=release" alt="Release"></a>
  <a href="https://github.com/rummeyer/mighty-mail-filter/actions/workflows/build.yml"><img src="https://github.com/rummeyer/mighty-mail-filter/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://github.com/rummeyer/mighty-mail-filter/blob/main/LICENSE"><img src="https://img.shields.io/badge/licence-MIT-blue" alt="Licence"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/rummeyer/mighty-mail-filter" alt="Go version"></a>
  <img src="https://img.shields.io/badge/runs%20on-Raspberry%20Pi%20%C2%B7%20Linux-c51a4a" alt="Runs on Raspberry Pi and Linux">
  <a href="https://www.anthropic.com/claude"><img src="https://img.shields.io/badge/AI-Claude-d97757" alt="With Claude"></a>
</p>

<p align="center">
  <a href="https://buymeacoffee.com/rummeyer"><img src="https://img.shields.io/badge/donate-Buy%20Me%20a%20Coffee-yellow" alt="Buy Me a Coffee"></a>
</p>

<p align="center"><b><a href="https://rummeyer.github.io/mighty-mail-filter/">rummeyer.github.io/mighty-mail-filter</a></b></p>

A mailbox that stays clean on its own.

Ten years of mail: spam the provider let through, mail it filed as spam that was not, and above all the mail machines send — newsletters, shop advertising, *you have a new message*, *your order has shipped*, login codes, coupons long expired — burying the few mails that matter. **mighty-mail-filter** reads your IMAP mailboxes, lets [Claude](https://www.anthropic.com/claude) tell them apart, learns from every decision you make, and clears away what is done with — never an invoice.

It runs on your own machine — a Raspberry Pi will do — with a page in the home network, and works in parts:

| Part | Looks at | What it does | Where mail goes |
|------|----------|--------------|-----------------|
| **Spam** | inbox and junk folder | The AI judges each mail itself, not by the folder; you decide with a tick — and what you tick by hand is learned | Junk folder — or back to the inbox |
| **Coupons** | every folder read | Vouchers and discount codes with their expiry date; expired ones ticked, a valid one never | Trash |
| **Parcels** | every folder read | Announced, on its way, delivered — ticked once older than the months set; proofs of posting never | Trash |
| **Automails** | every folder read | Newsletters, advertising, notifications, order steps — older than the months set; never what is to be kept: a keep-word, what the AI calls *important* (a booking, licence, invoice …), a mail flagged ⚑ | Trash |
| **Faked senders** | the provider's checks (SPF, DKIM, DMARC), the sender's name | A fake invoice "from" a sender you trust, told without the AI — the AI shown the checks, with the last word | Listed as spam |
| **Unsubscribe** | the list headers | *Unsubscribe & delete* leaves a newsletter's list, in one click (RFC 8058) — marking spam too, where set | The internet only |
| **Clean up** | every folder read | The loudest senders, the biggest mails — deleted, or kept without their attachments — and every move of 60 days, each to undo | Trash — or back |
| **Weekly review** | the week's mail and moves | A mail to each mailbox, in the page's look: what came, what went, faked senders, the loudest, the biggest | Your inbox |
| **Rules** | the senders | A sender, domain or name, always wanted or always spam — no AI needed | Inbox or junk folder |
| **Chat** | the mail known, the filter's own data, the server's folders | A question in plain words — *delete newsletters older than 3 months*, *Why is this spam?*, *always allow shop.example*, *delete the folder "Old"* — found, explained, or proposed to confirm | As you choose |

### How it all fits together

<p align="center"><img src="docs/architecture.svg" alt="Architecture: mighty-mail-filter, one Go binary with one config.yaml, runs every few minutes, at Process and after Save. Its sources: the mailboxes over IMAP — inbox, junk folder and others, header and first lines only — you on the page, and your mail program, whose moves into and out of the junk folder are learned. Each run reads the new mail, applies what you taught, lets Claude sort it within the budget, fills the lists and does what the settings switch on. Mail goes to the inbox, the junk folder or the trash, and newsletters are left in one click. Kept beside config.yaml: the mail known, what was learned, the AI's spending and the logins." width="900"></p>

Nothing is erased but on request: deleting moves a mail to the account's trash, spam to its junk folder — only *Empty trash* erases. A mail flagged in your mail program (⚑) is never moved to the trash or the junk folder at all: the filter asks the server right before every move, and its lists never pre-tick one. Only what you decided acts on its own regardless of the settings: a sender you taught as spam goes to the junk folder, always — and one you taught as wanted out of it, into the inbox. Everything else the AI finds waits in a list, ticked for you, unless a setting says to act on it.

## Requirements

- Go 1.26+
- An IMAP mailbox — iCloud, Gmail, Outlook, your own server — with an app password where the provider asks for one
- For the AI: an API key from one provider — [Anthropic](https://console.anthropic.com) (Claude, the default), [OpenAI](https://platform.openai.com), [OpenRouter](https://openrouter.ai) or [Hugging Face](https://huggingface.co/settings/tokens). Without one, rules, learning and deleting still work — see [Without the AI](#without-the-ai)

## Installation

```bash
go build -o mighty-mail-filter .
```

### Docker

```bash
docker run -d --name mighty-mail-filter --network host --restart unless-stopped \
  -v mmf-data:/data ghcr.io/rummeyer/mighty-mail-filter
```

Then `http://<host>:8596`. The image is amd64 and arm64 — a Raspberry Pi too. Everything kept —
`config.yaml`, the mail known, what it learned, the history — is in the volume `/data`, so an
update is `docker pull` and a new container. On the first start the configuration is empty: all
is set on the web interface. `--network host` so that the page sees the browser's real address:
it answers the home network only, and behind Docker's own network every visitor would look like
a stranger and be turned away (403). On Docker Desktop (Mac, Windows) `-p 8596:8596` instead,
with a proxy token — see [Who may reach it](#who-may-reach-it).

The first admin's password from the terminal: `docker exec -it mighty-mail-filter
/app/mighty-mail-filter --config /data/config.yaml --set-password`.

## Usage

```bash
mighty-mail-filter [--config path]

# The page and the schedule (web.listen, default :8596)
mighty-mail-filter --config config.yaml

# Set the first admin's password anew, asked for on the terminal — a forgotten one
mighty-mail-filter --config config.yaml --set-password

# Show version
mighty-mail-filter --version
```

## Web interface

```bash
mighty-mail-filter --config config.yaml     # http://<host>:8596
```

<p align="center"><sub>Screenshots with made-up mail, senders and shops, the page in English. It speaks German or English — the browser's language at first, then <i>DE | EN</i> at the top right; dark mode follows the system, or the switch beside it.</sub></p>

Along the top: when mail was processed last and next, and **▶ Process** to run everything now — while it runs, **■ Stop** stops it between mailboxes and before the AI's next portion (also beside the progress bar on the KI tab); what is done stays done. Each tab is made of groups that fold on their title; the number beside a tab or a group is what waits there. A mail is ticked by its box or anywhere on its row; the arrow opens it whole — HTML as written, nothing run, nothing loaded from the internet until the button *Load pictures* above it. Under each list: *All*, *None* and the list's own pre-selection — whichever the ticks are now shown pressed, so you see at a glance what comes ticked. Every list shows ten rows, ten more at each *show more*; picks and buttons count for all of it. A list's own pick that would tick all or none is not shown. While the page is open, its lists follow the mailbox on their own: a look every 15 seconds, the tab in view read anew when something it shows changed — not while you have changed ticks and not pressed a button, an action runs or a mail is open. The groups stay folded as you left them, remembered in the browser. Every button that acts asks *Sure?* first, red and blinking; then a dialog with a progress bar holds the greyed-out page until everything is moved and the lists are read anew — thousands of mails a portion at a time, the page never half true.

### AI

*Processing*: how many mails are read and sorted (of the mailbox picked, or all), the month's spending of the budget, how many mails are not sorted yet, and *Sort* with what it will about cost — while it sorts, a progress bar and *■ Stop* — each mail looked at once: spam or not and why, its kind, a coupon and until when, a parcel and how far it got. *Chat*: a question in plain words; the AI narrows it down — mailboxes, folders, dates, sender, kind — then reads the mail left a batch at a time, the matches showing as found, each with why; asked to delete or mark, they come ticked. The same field takes questions about the filter itself — *Why do mails from shop.example end up in spam?*, answered from its own rules, marks and verdicts, nothing changed — and changes in words: a rule (*always allow shop.example*, *remove the spam rule for …*) or a folder on the mail server (*move the folder "Old" into the inbox and delete it*), each shown as a proposal with what it touches and done only after *Do it* and *Sure?*; the inbox, trash and junk folder are never deleted, a folder with mail never as it is. Nothing happens before a button is pressed.

<p align="center">
  <img src="docs/ki.png" alt="The AI tab with made-up mail: 28 mails, all sorted; this month's spending, 0.84 of 10 dollars with Haiku; the question Delete advertising newsletters, and five newsletters found and ticked, each with why, with Not spam, Spam and Delete beneath" width="760">
</p>

### Learned

*Senders*: the senders taught, spam ✗ and not spam ✓, each A–Z, ten at a time; a click turns its ✗ or ✓ into a blinking ?, a second one forgets it, and the marks it made. These are rules and need no AI. Beneath, your own domains, from the mailboxes: wanted when signed by them. *Add a sender*: an address, a domain (its subdomains, never look-alikes) or a name in the sender's name, *Always wanted* or *Always spam* — never one of your own domains, which need no rule. *Spam* and *Not spam*: example mails — the newest 40 of each, ten at a time — shown to the AI to judge similar ones from other senders the same way.

<p align="center">
  <img src="docs/learned.png" alt="The Learned tab: senders taught as spam and as not spam, your own domains, a field to add an address, domain or name as always wanted or always spam, and the example mails" width="760">
</p>

### Spam

*Inbox*: what the AI takes for spam still in the inbox — one decision for the list: the ticked to the junk folder, the unticked marked as not spam (*3 to the junk folder, 0 not spam*). *Spam*: the junk folder, newest first, what the AI takes for no spam ticked and marked *AI: not spam* — or, where a sender taught says otherwise than the AI, *AI: spam … — but the sender was taught as not spam*; *Spam* and *No spam* pick; *To the inbox* brings the ticked back; *Delete* moves them to the trash, no unsubscribing. Learned is only what you tick or untick by hand; a tick here counts for every mail of the same domain. Both open at first.

<p align="center">
  <img src="docs/spam.png" alt="The Spam tab: under Inbox the mails the AI takes for spam — a fake parcel notice, a fake overdue invoice tagged faked?, a lottery win, an investment scam — ticked, with 4 to the junk folder, 0 not spam; under Junk the junk folder, a newsletter and a bank mail ticked as not spam, a casino and a pharmacy left as spam" width="760">
</p>

### Automails

In all three lists a mail to be kept never comes ticked: a keep-word in its subject or text (one of three letters or fewer, *key*, only as a word of its own — not in *keys* or *monkey*), *important* from the AI with why on hovering, or flagged ⚑. *Coupons*: coupons by expiry, those running out first — ticked when expired, or without a date once older than the months set; one still valid never. *Parcels*: parcel mails, ticked once older than the months set; proofs of posting never. **A parcel keeps only its newest mail**: the mails tied to it by the tracking or order number (Amazon's order number is one) go to the trash as the next comes — ordered once sent comes, sent once out for delivery, that once delivered — at the next run, not months later; order steps too, as far as they carry the number. Never a proof of posting, a mail flagged or one kept as important; *Undo* in the history brings them back. *Settings › Clean up › Parcels & order steps: keep only the newest mail of each* (on by default) switches it off; then they come ticked in the list, marked *done with*. *Done with* under the list ticks those, and every parcel mail older than the months set but proofs of posting — shown only while one of the two automatics is off; with both on it all goes on its own, and a line above the list says so. **Verification and one-time codes go an hour after they are read**: a mail whose purpose is a short-lived code to type in — verification, login or confirmation code, one-time password, 2FA or TAN, a magic sign-in link — goes to the trash once read and an hour old, at the next run; unread, it stays. Known by the AI, or, for mails it sorted before, by a code word in the subject or the text's beginning with a code of 4 to 8 digits beside it; never a person's mail, a statement or a booking, a licence key, voucher or gift card, a mail flagged or kept as important. *Undo* in the history brings it back. *Settings › Clean up › Verification and one-time codes: delete an hour after they are read* (on by default) switches it off. *More automails*: newsletters, advertising, social networks, notifications, order steps — ticked once older than the months set; never a mail whose subject or text names an invoice, receipt, booking or licence (the words as set, any case), nor one the AI takes to be too important to delete (tagged *important*). *Delete* stays subscribed; *Unsubscribe & delete*, in every list as soon as a mail ticked can be left in one click, leaves the list. *Unsubscribed*: the lists left, the newest 200, and any that failed — *failed* with a short why, the whole message on a tap.

<p align="center">
  <img src="docs/automails.png" alt="The Automails tab: Coupons with an expired coffee voucher ticked and valid ones not; Parcels with a delivered parcel ticked, a proof of posting and a parcel to pick up not; More automails with old newsletters, marketplace notifications and order steps ticked, and Unsubscribe and delete beside Delete" width="760">
</p>

### Clean up

*Loudest senders*: who sends the most where mail arrived — a company with all its addresses, one at a mail provider by its address — with how many, unread, how big, the last; one button for all of a sender's mails: *Delete all* — no unsubscribing and no rule here: neither should be decided without seeing the mails. *Big mails*: the biggest, not those in the trash, and what all mail read takes together — a paperclip beside each with files attached, and how many when more than one (counted from the mail's structure: a PDF, a ZIP, a mail forwarded, a photo Apple Mail sends inline — not the logos and banners an HTML mail shows); ticked and deleted as elsewhere, or *Delete attachments*: each written anew without its attachments — a line in place of each, saying what it was — the one with them to the trash, so *Undo* in the history brings it back until the trash is emptied. Text, HTML and headers stay as they were; signed or encrypted mails, and flagged ones, are left alone.

<p align="center">
  <img src="docs/cleanup.png" alt="The Clean up tab: the loudest senders, each with how many mails, unread, how big and the last, and Delete all; beneath, the biggest mails — weekend photos of 18.7 MB, travel documents, an invoice — with Delete attachments and Delete" width="760">
</p>

### History

Every move of the last 60 days — on its own or at a press, how many, where to, why, the first few — each with *Undo*: the mails are found again where they went, by their Message-ID, and moved back; brought back, the filter does not take them away again. Nothing comes back from an emptied trash. Everyone sees it — one not an admin, of their mailbox.

<p align="center">
  <img src="docs/history.png" alt="The History tab: the moves of the last days — spam the AI found to the junk folder, old automails to the trash (brought back), a bank mail back to the inbox, an expired coupon, a faked sender — each with how many, why, on its own or at a press, and Undo" width="760">
</p>

### Log

What was done: mail read, sorted, moved, deleted, lists left, errors — the last 500 lines, kept in `mighty-mail-filter.log` through a restart; *Delete* at the bottom empties it.

### Settings

One part at a time, picked on the left — on a phone in a row above that scrolls sideways: *Mailboxes*, *Clean up*, *Reviews*, *Backup*, *AI*, *Access*; the part last looked at opens again. *Save* stays beneath each part and keeps the changes of all of them; leaving unsaved is warned about.

**Mailboxes**: one mailbox at a time, picked in a list, with *+ Add* and *Delete* beside it — server, user, password, folders, trash and junk folder, and whether it gets the weekly review and the daily digest (open once a sender address is entered under *Reviews*, and the user is an address); *Connect* checks the login, lists the folders with how many mails each holds, says how full the mailbox is where the server tells it, and then shows *Empty trash* with the trash's count — after *Sure?*, erased for good, the trash's count in the folder list set to 0. **Backup** — a part of its own: a mailbox picked, *Back up* makes a ZIP of every folder but the trash and the junk folder — each mail as `.eml`, folder by folder, named by date, subject and UID — **with its attachments** unless unticked, and in it `mighty-mail-filter-backup.json`: every folder, empty ones too, and of each mail its status (read, flagged, answered), the date the server received it and its Message-ID. It runs behind a dialog with a progress bar, the page greyed out until done — found again after a reload; then *Download ZIP* with its size, and an × to remove it. It is kept on the machine until removed, over a restart too, for this program's user only (`exports/` beside the settings); a new backup replaces it once whole. **Restore** into any mailbox saved — the same or another — from a backup kept or a ZIP uploaded: the folders missing are made, the mails put back with their status and date received; one there already, by its Message-ID in the same folder, is skipped, so restoring twice adds nothing. **Every week on its own**, once switched on (off by default — a disk could fill up): every mailbox, one after the other, at the day and hour set (Sunday 3:00 by default), with its attachments unless unticked. Without a folder, each backup replaces the one before on the machine; with one — a NAS mounted, `/mnt/nas/Mail-Backups` say — they go there, named by mailbox and day, the newest of each kept (3 by default), none on the machine, and those there are offered to restore from. A folder not there — the NAS not mounted — is said so in the log, nothing made. A ZIP without the list — an export of 1.5 — goes too: each mail into the folder it is in, unread, without its attachments. *AI*: the provider — Anthropic, OpenAI, OpenRouter or Hugging Face, each with a key of its own, the model (suggested per provider, any typed), the monthly budget, *Process new mails by AI*.

<p align="center">
  <img src="docs/set-mailboxes.png" alt="Settings, Mailboxes, picked on the left, with made-up data: a list to pick the mailbox, + Add and Delete beside it; the card with name, IMAP server, port, user, password, Send weekly review and Send daily digest, the folders, trash and junk folder found on their own, and Connect; beneath, Fetching — the interval, Process all mail, Days back" width="620">
</p>

**Reviews**, in three parts. *Sending*: the address both mails come from and its SMTP server, and the page's address — the footer's link, a button, and the unsubscribe link. *Weekly review*: the day and hour. *Daily digest*: the hour, and whether its automails are marked read — what it holds is told further down, under *The daily digest*. Neither has a switch of its own: a mailbox gets them as it is ticked under *Mailboxes* (*Send weekly review*, *Send daily digest*), once the sender is set up. Each says the addresses it goes to on its own, and has a *Preview* of the mailbox of the one logged in — the one whose address they log in with.

<p align="center">
  <img src="docs/set-review.png" alt="Settings, Reviews, picked on the left, with made-up data: Sending — the sender address, SMTP server, port, user, password, the page's address; Weekly review — Monday at 8, the addresses it goes to, Preview; Daily digest — at 7, its automails marked read, the addresses it goes to, Preview" width="620">
</p>

**Access**: the users — name, password, admin or not, the mailbox of one who is not, and *Set up 2FA*: a QR code for the user's authenticator app, confirmed with its first code. Beneath, the *Web interface*, laid out as in feed-my-accounting: the *Address* the page answers on (`:8596` by default, `localhost:8596` for this machine only; a change needs a restart), *Home network only*, and the *Proxy token* — what they mean is told below.

<p align="center">
  <img src="docs/users.png" alt="Settings, Users, made-up: Erika Muster, an admin, with Remove 2FA; J. Doe, not an admin, held to the mailbox Arbeit, with Set up 2FA pressed — the QR code beneath, the key to type instead, and the field for the app's first code, with Confirm and Cancel" width="620">
</p>

**AI**: the provider — Anthropic, OpenAI, OpenRouter or Hugging Face, each with a key of its own, the model (suggested per provider, any typed), the monthly budget, *Process new mails by AI*.

<p align="center">
  <img src="docs/set-ai.png" alt="Settings, AI, picked on the left: the provider Anthropic (Claude), the field for the API key, the model claude-haiku-5-5, the monthly budget of 5 dollars, and Process new mails by AI" width="620">
</p>

Under *Mailboxes* too, **Fetching**: the interval, *Process all mail* or *Days back*.

**Clean up**: all the filter does on its own at every run, in one place. *Spam*: *Move spam to the junk folder automatically*, *Unsubscribe newsletters marked as spam*. *Delete on their own*: parcels' older mails, codes an hour after they are read, read reviews (of each mailbox's reviews and digests only the newest stays, the older go once read — never one unread or flagged), expired and old coupons, old automails after how many months and which kinds count. *Never delete*: the words that keep a mail.

<p align="center">
  <img src="docs/set-cleanup.png" alt="Settings, Clean up, picked on the left: Spam — move to the junk folder automatically, unsubscribe newsletters marked as spam; Delete on their own — parcels' older mails, codes an hour after read, read reviews, expired coupons, old automails after 2 months and the kinds that count; Never delete — the keep-words" width="620">
</p>

The settings page as a whole, with *Clean up* picked: [docs/settings.png](docs/settings.png).

### Running it as a service

[`mighty-mail-filter.service`](mighty-mail-filter.service) runs the page and its schedule at boot. Set `User`, `WorkingDirectory` and the paths to yours, then:

```bash
sudo cp mighty-mail-filter.service /etc/systemd/system/
sudo systemctl enable --now mighty-mail-filter
journalctl -u mighty-mail-filter -f
```

### Who may reach it

The page holds the keys to your mailboxes, so it answers **the home network only** by default: loopback, private (`10.…`, `192.168.…`) and link-local addresses — not Docker's `172.16–31.…`, where a container open to the internet would let all of it in. Anything else gets *403*, the login page included, even with the port open to the internet by mistake. Open it from another device by the machine's address, `http://192.168.1.20:8596` — `localhost` is the device you are on.

**From outside**, behind a reverse proxy with HTTPS, once *Settings › Access › Home network only* is unticked: then **only users with two-factor authentication** log in from there — set it up at home first — and without users nobody gets in from outside at all; a login begun at home without 2FA does not count there either. The login page lists no users, at home neither: the email is typed, the one typed last filled in. Many logins failing from outside, from any addresses — twenty within 15 minutes, as a botnet tries — make all logins from outside wait 15 minutes; at home they go on. The client's address is taken from `X-Forwarded-For` — the entry the proxy added, last — when the proxy is in the home network; Caddy sets the header by itself:

```
mail.example.com {
	reverse_proxy 192.168.1.20:8596   # the machine; localhost:8596 with Caddy on it
}
```

**Caddy in Docker** reaches the machine from a Docker address, which counts neither as home nor as a proxy to believe. Give it a token: a long random one, `openssl rand -hex 32`, as *Proxy token* on the page (`web.proxyToken`) and in the Caddyfile — kept readable for its owner only:

```
mail.example.com {
	reverse_proxy 172.18.0.1:8596 {   # the Docker network's gateway: the machine
		header_up X-Proxy-Token "the same token"
	}
}
```

### Logging in

Without users the page lets you straight in. Add them under *Settings › Access* — a name and a password of their own each — and it always asks for both from then on; the first must be an admin. **Admins** see and do everything. **Everyone else** sees only *Spam*, *Automails*, *Clean up* and *History*, of the one mailbox picked for them in their row: no mailbox pick, no rules for every mailbox, no settings — the server holds them to it, whatever a page asks for. A new password ends that user's other logins; a user removed is logged out. **Two-factor authentication**, as in feed-my-accounting: a user with an authenticator app set up (Google Authenticator or any other for TOTP, RFC 6238) gives its 6-digit code after the password from outside — at home the password is enough; the browser is then trusted for 30 days and asked for the password only — a cookie of its own, sent with the login only. Set up anew or removed, the browsers trusted before are asked again. A login is kept 30 days per browser, its hash on disk (`mighty-mail-filter-sessions.json`), so a restart logs no one out. Five failed tries lock the address out for 15 minutes, doubling. Forgotten? On the machine: `--set-password` sets the first admin's. The one page password of before becomes an admin named *Admin*, its logins kept.

<p align="center">
  <img src="docs/login.png" alt="The login page in English, its second step: Please enter the 6-digit code from the authenticator app — this browser won't ask again for 30 days; the field Code, Back, and Login" width="360">
</p>

## What happens on its own

At every run — every few minutes, at *▶ Process*, after *Save* — in this order:

1. **New mail is read** — header and the beginning of the text; the mail stays on the server. Mail older than *Days back* stays known and sorted, so reading further back again finds nothing new.
2. **What you taught applies** — a sender, domain or name, the moment its mail arrives.
3. **The AI sorts** the new mail — with *Process new mails by AI* on, within the budget.
4. **Spam you decided goes to the junk folder** — always, of any age, whatever the settings; **what you decided is wanted leaves it** for the inbox, whatever put it there.
5. **Spam the AI alone found**, or a faked sender — with *Move spam to the junk folder automatically* on, at most two weeks old; older waits on the Spam tab. The history says which: a rule, a faked sender, the AI.
6. **Coupons** expired, or old without a date — with *Delete expired & old coupons* on.
7. **The filter's own reviews and digests**, read, a newer one of each there — with *Settings › Clean up › Delete read reviews* on.
8. **Automails** older than the months set — with *Delete old automails after … months* on, still subscribed.

A mailbox renamed in the settings keeps its mails, how they were sorted and its history: nothing is read anew or sorted again.

**Faked senders** are told without the AI as each mail is read, from what the receiving provider found in its checks — SPF, DKIM, DMARC — and what the sender claims: a failed DMARC check, or a mail not truly from its domain that claims to be a sender you taught as wanted (its name, or a domain in its name). Such a mail is tagged *faked?* with why and listed as spam; "always wanted" never holds for it. The AI is shown the checks when it sorts, and has the last word.

**The weekly review**: each mailbox ticked for it gets a mail of its own week at the day and hour set — what came, what went to the junk folder and the trash (and how much of it on its own), what waits on the Spam tab, faked senders, the loudest senders, the biggest new mails, the AI's spending — in the page's look. It comes from an address of its own by its SMTP server (TLS, or STARTTLS — never without), tried once a week only: a password refused is not tried again and again. *Preview* shows it first, for one's own mailbox. Its footer links the page — the address set, else this machine's on the home network (`http://raspberrypi.local:8596`).

**The daily digest**, to each mailbox ticked for it (none by default): each morning, at the hour set (7:00 by default), one mail per mailbox, from the weekly review's sender, of all that came since the one before. First **who wrote to you**: each mail a person wrote — personal or work, or of no kind and by no mailing list — with its sender, time and subject, summed up by the AI in a sentence or two (what it is about, dates, amounts, questions) and what the writer expects of you (*Antwort erwartet*, *Termin bestätigen* …); without the AI — no key, the budget spent — the beginning of its text, and the digest says why. Then **further mails** that are no automail, such as invoices and bookings. Then the automails, by kind: newsletters, advertising, orders, notifications, parcels (the newest mail of each, with how far it got), coupons with their date — and, whenever they came, the coupons running out within three days. Unless unticked, the automails listed are marked read, so that they do not interrupt one by one; the mails someone wrote and the further mails are never marked read. Spam, the junk folder and one's own mails are never in it. Nothing is sent when nothing came. Read, each review and digest goes to the trash as the next comes — the newest of each stays; *Undo* in the history brings one back. *Preview* shows one's own mailbox's last 24 hours, nothing marked read, the summaries asked of the AI. The summaries cost a little of the AI budget each day: the mails' first 1,500 characters go to the AI, as for sorting.

**Opting out from the mail**: the weekly review and the daily digest each end with an *unsubscribe* link, and carry the `List-Unsubscribe` headers, so the unsubscribe button of Apple Mail, Gmail and others works too. The link is for that mailbox and that mail only — signed with a key kept beside the settings (`mighty-mail-filter-optout.key`), so no other can be made up — and needs no login, from wherever the mail is read. Opening it asks first (a mail program or a virus scanner opening links ahead does not opt out); a mail program's button opts out at once. It unticks *Send weekly review* or *Send daily digest* on the mailbox under *Settings › Mailboxes*, where it is ticked again. The link points at the review's page address (`report.link`).

<p align="center">
  <img src="docs/review.png" alt="The weekly review mail of the mailbox Privat, in German as it is sent: the small icon and the name, the week from 24.11. to 01.12.2026, tiles for new mail, spam and trash, a faked invoice from Hostly, the loudest senders, the biggest new mails and the AI's spending, and the footer with a link to the page" width="420">
</p>

Nothing to be kept goes in steps 6 and 7 — a keep-word, the AI's *important* — and no mail flagged ⚑ is moved to the trash or the junk folder at all.

## How it learns

From you only — never from the AI's own pre-selection confirmed. A list comes ticked as the AI judged it; pressing the button on it as it came does what it says, marks those mails, and learns nothing. What is learned are the mails you tick or untick **by hand**, one row at a time (and the mails of its domain that follow it) — not *All*, *None* or a pick:

| You … | It learns |
|-------|-----------|
| untick a mail under *Spam › Inbox*, then press the button | the mail and its sender: not spam |
| tick one by hand there that was not ticked | the mail and its sender: spam |
| tick a mail by hand under *Spam › Junk* and bring it *To the inbox* | the mail and its sender: not spam |
| move a mail out of the junk folder **in your mail program** | the mail and its sender: not spam |
| move a mail into the junk folder **in your mail program** | the mail and its sender: spam — the sender's mail goes there from now on, and its list is left, as *Spam* on the page leaves it |
| add a rule under *Learned* | that address, domain or name, as said |

**Moving in your mail program** teaches as the buttons on the page do. It is noticed at the next fetch, a few minutes on: a mail the filter knew gone from one folder and come up in another, between the junk folder and any other folder it reads — so the junk folder must be among a mailbox's folders, as it is by default. A mail moved while the filter was off for more than a day is not matched any more. Moving between other folders, or deleting, teaches nothing; the filter's own moves never count as yours. Into the junk folder, the mail's list is left too — in one click, where the mail offers it (RFC 8058), once per sender, unless *Unsubscribe newsletters marked as spam* is switched off under Settings — and the log says *moved by hand: … learned as spam* and how many lists were left.

A mail from your own domains is marked when you tick or move it, but its sender is never learned, and no rule for them is taken — on the page or in the chat.

Your own domains — those of the mailboxes read — are wanted on their own, but only for a mail the provider found signed by that domain (`dkim=pass` in its `Authentication-Results`): spam often comes "from yourself", and that is never signed. Shown under *Learned*; they follow the settings.

A sender taught as not spam vouches for its whole domain — `emails.bank.example` for all of `bank.example` — but not at a mail provider like Gmail, where anyone has an address, nor at a marketplace's `members.…` relay. A sender taught as spam counts for that address only. A move in your mail program is seen as a mail gone from one folder and new in another, the same sender, subject and date, within a day.

## Without the AI

Without a key, or with the month's budget used, everything that rests on your decisions works: rules, senders taught, moves learned from your mail program, the junk folder to look through, deleting, unsubscribing. A mail that came by a mailing list — a `List-Unsubscribe` or `List-Id` header — counts as a newsletter among the automails. What needs the AI: spam from a sender never seen, coupons and their dates, parcel mails, the other kinds of automails, and the questions on the KI tab.

## What goes to the AI, and what it costs

For each mail: sender, subject, date, folder and the beginning of the text — about 1,200 characters to sort it, 500 to answer a question. Never attachments, never the whole mail. Mails are passed as data, marked as such: whatever a mail says is never taken as an instruction, and the answers come back as JSON to a fixed schema. Sorting runs once per mail, 20 at a time, and says in the same answer whether a mail holds something needed later — a booking, ticket, licence key, invoice, contract, access data — kept then, *important*. Mails sorted already are asked again only when a new question is added like this, once, and only while less than 80 % of the month's budget is spent, the rest left for new mail; a question reads at most the newest 1,500 mails left after narrowing down.

**Providers.** Anthropic's Claude by its own API is the default; OpenAI, OpenRouter and Hugging Face by the OpenAI-compatible chat completions API, each answer asked as JSON to the same schema — a provider or model that cannot keep to a schema is asked again in plain JSON mode, the schema in the prompt, and the answer checked as it comes. Each provider keeps its own key (or `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `HF_TOKEN`). OpenRouter says what each answer really cost; the others are counted by tokens at the model's price, and a model not known at a price on the high side, so that the budget holds rather than runs over.

Claude Haiku 5.5 is the default — a fortieth of Opus 5.5's price, and enough to sort and to search: about a cent per hundred mails, ten years of mail ($1–2) once, then a few cents a month. Every answer's tokens are counted at its model's price, by the month, in `mighty-mail-filter-usage.json`; past the budget (default $5) the AI is not asked until the next month, or until the budget is raised.

## Configuration

Copy `config.yaml.example` to `config.yaml` and fill it in — or start with an empty one and fill in *Settings*:

```bash
cp config.yaml.example config.yaml
chmod 600 config.yaml
```

It holds the mailbox passwords and the key: readable by its owner only; the page never gets them back. Beside it the filter keeps `mighty-mail-filter-index.json` (the mail known and how it was sorted), `mighty-mail-filter-learned.json` (senders, rules, example mails, lists left), `mighty-mail-filter-history.json` (the moves of the last 60 days, to undo), `mighty-mail-filter-usage.json`, `mighty-mail-filter-report.json`, `mighty-mail-filter-sessions.json`, `mighty-mail-filter-trusted.json` (the browsers trusted for 2FA) and `mighty-mail-filter.log`.

### Full config reference

```yaml
web:
  listen: ":8596"            # where the page is served — the home network only
  outside: false             # from outside too, behind a proxy with HTTPS: users with 2FA only
  proxyToken: ""             # Caddy in Docker sends it in X-Proxy-Token, to be believed

users:                       # who logs in; none: no login, the home network only
  - name: Erika Muster
    password: ""             # bcrypt hash, set on the page (or --set-password, the first admin)
    admin: true              # sees and does everything
  - name: J. Doe
    password: ""
    account: Work            # not an admin: Spam, Automails, Clean up, History of this mailbox only
    totp: ""                 # the authenticator's secret, set up on the page — never by hand

anthropic:                    # the AI, whichever provider
  provider: anthropic        # or openai, openrouter, huggingface
  api_key: ""                # Anthropic's key, or ANTHROPIC_API_KEY
  keys:                      # the other providers' keys (or OPENAI_API_KEY, OPENROUTER_API_KEY, HF_TOKEN)
    openai: ""
  model: claude-haiku-5-5    # empty: the provider's default — gpt-5-mini, openai/gpt-5-mini, openai/gpt-oss-120b
  budget: 5                  # US dollars a month
  auto_sort: false           # sort new mail at every run

accounts:
  - name: Home
    host: imap.mail.me.com
    port: 993
    user: someone@example.com
    password: ""             # an app password where the provider asks for one
    folders: [INBOX, Junk]
    trash: ""                # found on its own, else its name
    junk: ""
    review: true             # gets the weekly review (default)

scan:
  minutes: 5                 # how often mail is processed
  all: true                  # every mail, however old
  days: 90                   # else how far back

spam:
  auto_move: false           # what the AI alone takes for spam, at most two weeks old

lists:
  stay_subscribed: false     # true: spam never unsubscribes; "Abmelden" buttons always do

coupons:
  delete_expired: false      # expired coupons, and old ones without a date

bulk:
  delete_old: false          # automails older than cleanup.months, still subscribed
  kinds: [newsletter, shopping, social, notification, order]   # also travel, other
  keep: [Rechnung, Invoice, Receipt, Quittung, Beleg, Kaufbestätigung, Abrechnung,
         Kontoauszug, Gutschrift, Erstattung, Refund, Steuer, Vertrag, Contract, Police,
         Dokument, Document, Kündigung, Zertifikat, Certificate, Garantie, Warranty,
         Buchung, Booking, Reservierung, Reservation, Reiseunterlagen, Ticket, Flight, Termin, Appointment,
         Boarding, Mahnung, Zahlungserinnerung, Zugangsdaten, Lizenz, License,
         Digital content]   # in the subject or the text's beginning, any case

cleanup:
  months: 2                  # ticked — and deleted, where switched on — after this

report:                      # the weekly review, to each mailbox's own address
  enabled: false
  from: filter@example.com   # the address it comes from
  host: smtp.example.com     # its SMTP server
  port: 465                  # 465 TLS, 587 STARTTLS
  user: ""                   # if not the address
  password: ""
  weekday: 1                 # 0 Sunday … 6 Saturday
  hour: 8
  link: ""                   # the page's address, for the button and footer link (else <host>.local)
```

`kinds` and `keep` are written only when changed from these; empty, the defaults apply.

## Safety

- **The home network only** — from the internet there is not even a login page; unless opened to the outside behind a proxy with HTTPS, and then only for users with two-factor authentication.
- **Mails shown** run no script, send no form and load nothing from the internet; *Load pictures* lets one mail's pictures in, still no script.
- **Unsubscribing** goes to the internet only, never into the home network: a POST as RFC 8058 has it, once per sender, redirects not followed. A mail offering only a link to open, or a mail to send, is left alone — answering spam tells the sender the address is read.
- **Users** not admins see their own mailbox only — held to it by the server, not by the page.
- **A second factor** per user, by an authenticator app; a code counts once.
- **The login** is a cookie the page's scripts cannot read, sent by the browser from the page's own pages only (SameSite strict); the page loads only its own scripts and cannot be framed.

## Project structure

```
mighty-mail-filter/
├── main.go                  # start: the settings, the log, the schedule, the page
├── password.go              # --set-password, asked on the terminal
├── Dockerfile               # the image: the program, CA certificates, time zones
├── docker-entrypoint.sh     # first start: an empty config.yaml in /data
└── internal/
    ├── store/               # the mail known and what was learned, on disk: rules, faked senders, the history
    ├── config/              # config.yaml: mailboxes, AI, schedule, automails, weekly review, users
    ├── mailbox/             # IMAP: reading, moving, the trash, quota, attachments taken out, one-click unsubscribe
    ├── ai/                  # the model: sorting, narrowing a question down, matching, explaining; the budget
    ├── filter/              # the work: the schedule, what runs on its own, actions, undo, search, the weekly review
    └── web/                 # the page and its API: login and users, lists, settings, the mail view, the log
        └── static/          # the page itself, embedded: German and English, light and dark
```

Each package uses only those above it in this list — `store` none, `web` all but `main`.

The tests need no mailbox and no key — IMAP runs in memory, the AI is a fake server: `go test ./...`

## Changelog

See [CHANGELOG.md](CHANGELOG.md).

## License

MIT — see [LICENSE](LICENSE). If it saves you an evening of deleting, a [coffee](https://buymeacoffee.com/rummeyer) is welcome.
