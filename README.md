# mighty-mail-filter

<p align="center">
  <img src="docs/logo.png" alt="mighty-mail-filter: mails flowing into a machine with a chip and a shield on it; the good ones pass, the spam, marked with skulls, flies on into a bin" width="640">
</p>

A mail filter with a web page, in Go, for your own server — a Raspberry Pi will
do. It reads your IMAP mailboxes, lets [Claude](https://www.anthropic.com/claude)
tell spam, coupons, parcels and newsletters apart, learns from every decision
you make, and keeps your inbox clean: spam into the junk folder, old newsletters,
notifications and parcel mails into the trash — never an invoice.

This README is the handbook: what each tab is for, what happens on its own, and
what to set. The page itself speaks German and English; the names below are the
German ones you see first.

![The KI tab: a question in plain words, the matching mails ticked, ready to delete](docs/ki.png)

- [Quick start](#quick-start)
- [The page at a glance](#the-page-at-a-glance)
- [KI — sorting and questions](#ki--sorting-and-questions)
- [Spam](#spam)
- [Automails — coupons, parcels, newsletters](#automails--coupons-parcels-newsletters)
- [Gelernt — what it was taught](#gelernt--what-it-was-taught)
- [Protokoll](#protokoll)
- [Einstellungen](#einstellungen)
- [What happens on its own](#what-happens-on-its-own)
- [How it learns](#how-it-learns)
- [Without the AI](#without-the-ai)
- [The AI: what it sees, what it costs](#the-ai-what-it-sees-what-it-costs)
- [Safety](#safety)
- [Questions](#questions)
- [For developers](#for-developers)
- [License](#license)

## Quick start

```sh
go build -o mighty-mail-filter .
./mighty-mail-filter --config config.yaml
```

Open `http://<host>:8596` from a computer or phone **in your home network**
(e.g. `http://192.168.1.20:8596`; `localhost` only works on the machine itself).
Then, under **Einstellungen**:

1. **Postfächer:** add your mailbox — server, user, password (an *app password*
   where the provider asks for one: iCloud, Gmail, Outlook with two-factor
   login). *Verbinden* checks the login and offers the folders (mail is read only once
   you save);
   tick the inbox and the spam folder.
2. **KI:** paste an Anthropic API key from
   [console.anthropic.com](https://console.anthropic.com) (or set
   `ANTHROPIC_API_KEY`). Without one, see [Without the AI](#without-the-ai).
3. **Speichern.** The first fetch starts at once.
4. On the **KI** tab, press **Sortieren** once to let the AI sort what was read.

As a service on a Raspberry Pi: [mighty-mail-filter.service](mighty-mail-filter.service)
(set `User` and the paths first).

## The page at a glance

Along the top: when mail was processed last and next, **Jetzt verarbeiten** to
run everything now — fetch, sort, move, delete — DE | EN, light and dark.
Below the logo the tabs:

| Tab | For |
|---|---|
| **KI** | The AI's spending, sorting, and questions about your mail in plain words |
| **Spam** | Spam still in the inbox, and the junk folder to look through |
| **Automails** | Coupons, parcel mails, newsletters & notifications — to clear away |
| **Gelernt** | Senders and rules you taught, and example mails |
| **Protokoll** | What the filter did, line by line |
| **Einstellungen** | Mailboxes, AI, processing, automails, password |

The number beside a tab is what is waiting there. Each tab is made of groups
that fold open and shut on their title (▸); the number beside a group's title is
how many mails it holds.

**Lists of mails** work the same everywhere: tick a mail by its box or anywhere
on its row; the arrow on the right opens it whole — HTML mails as they were
written, but nothing loaded from the internet and nothing run. **Bilder laden**
above the mail loads its pictures from the internet, when you want them (the
sender can then tell the mail was opened). *Alle / Keine*
ticks all or none. Every button that acts asks **Sicher?** first, red and
blinking — press again to go ahead. What you act on leaves the list at once;
the mailbox catches up behind.

On a phone the page is the same, one column:

<p align="center"><img src="docs/mobile.png" alt="The Spam tab on a phone" width="320"></p>

## KI — sorting and questions

**Sortieren & Verbrauch** shows what the AI cost this month, of your budget, and
how many mails are not sorted yet — with **Sortieren** and what that will about
cost. Sorting looks at each mail once: spam or not and why, what kind of mail it
is, whether it is a coupon (what for, until when) or about a parcel (and how far
it got).

**Chat:** ask as you would ask someone — *"Newsletter älter als 3 Monate
löschen"*, *"Rechnungen von Amazon dieses Jahr"*, *"Mails von Banken, die nach
Phishing aussehen"*. The AI narrows the question down (mailboxes, folders, dates,
sender, kind), then reads the mails left, a batch at a time; matches appear as
they are found, each with why. Asked to delete or to mark something, the matches
come **ticked** — look through them, untick what should stay, press the button.
Nothing happens before you do.

## Spam

![The Spam tab: spam in the inbox, and the junk folder](docs/spam.png)

**Posteingang** — what the AI takes for spam that is still in your inbox. One
decision for the whole list: the **ticked** go to the junk folder and are learned
as spam; the **unticked** are learned as *not* spam. The button says what will
happen: *3 in den Spam-Ordner, 0 kein Spam*.

**Spam** — everything in the junk folder (when it is read, see Einstellungen).
The AI judges each mail itself, not by the folder: what it takes for no spam
comes ticked, marked *KI: kein Spam*. Pick with **Als Spam erkannte** /
**Als kein Spam erkannte**, then:

- **In den Posteingang** — back to the inbox, learned as not spam, the sender too.
- **Löschen** — to the trash. Nothing learned, no unsubscribing: answering spam,
  even to leave its list, tells the sender the address is read.

The unticked stay where they are. On this tab, a tick counts for **every mail of
the same domain** in the list — untick one mail of a shop and all its mails follow.

## Automails — coupons, parcels, newsletters

![The Automails tab: coupons, parcels and further automails](docs/automails.png)

Automails are what machines send and you read once. They are not spam — but
over the years they bury the mail that matters. Four groups:

**Gutscheine** — vouchers, discount codes, offers, with their expiry date, those
running out first. Ticked: expired ones, and those without a date once older than
the months set. A coupon still valid by its date is never ticked.

**Sendungen** — mails about parcels: announced, on its way, out for delivery,
delivered. Ticked once the parcel arrived. Never ticked: proofs of posting
(*Einlieferungsbeleg*), and trouble with a parcel not arrived yet (to pick up,
customs) — until older than the months set.

**Weitere Automails** — newsletters, shop advertising, social networks,
notifications (a message on a marketplace, a login, a price alert) and every step
of an order (ordered, paid, shipped). Ticked: older than the months set. **Never
an automail:** a mail whose subject names an invoice, receipt, statement,
contract or document (*Rechnung, Quittung, Kontoauszug, Vertrag …* — the words
are a setting). Two buttons: **Löschen** stays subscribed; **Abmelden &
löschen** leaves the newsletter too, where it offers that in one click.

**Abgemeldet** — the newsletters left, and any that failed.

Deleting always means *to the trash* — fetch a mail back from there in your mail
program if you need it.

## Gelernt — what it was taught

![The Gelernt tab: senders, a field to add one, example mails](docs/learned.png)

**Absender** — the senders you taught, spam (✗) and not spam (✓), each A–Z; the
first ten, the rest behind *alle zeigen*. Click one to forget it. These are
**rules**: they work without the AI, at once, for every mail of that sender.

**Absender hinzufügen** — a rule of your own, one of:

| You type | Counts for |
|---|---|
| `news@shop.example` | that address |
| `shop.example` | the domain and its subdomains (`news.shop.example`) — not look-alikes (`shop-login.example`) |
| `Vereinsnews` | every sender whose name contains it |

then **✓ Immer erwünscht** or **✗ Immer Spam**.

**Spam / Kein Spam** — example mails you marked. The AI is shown them to judge
*similar mails from other senders* the same way. Forget one with ✕.

## Protokoll

What the filter did: mails fetched, sorted, moved, deleted, newsletters left,
errors. The first place to look when something surprises you.

## Einstellungen

![The Einstellungen tab](docs/settings.png)

Changes count only after **Speichern**; leaving with unsaved changes is warned
about. *Verwerfen* throws them away.

**Postfächer** — one card per mailbox: server, port, user, password, the folders
to read (comma-separated), and trash and junk folder (found on their own, else
enter them). Read the junk folder too, so that wrongly filed mail can be found.
**Papierkorb leeren** shows how many mails the trash holds and, after *Sicher?*,
erases them **for good** — the only button that does not merely move mail.

**KI** — API key, model, monthly budget in US dollars, and whether new mails are
sorted on their own at every fetch (else only when you press *Sortieren*).
Claude Haiku 5.5 is the default: a fortieth of Opus's price, and enough to sort
and to search.

**Verarbeitung**

| Setting | Means |
|---|---|
| Abruf-Intervall (Minuten) | How often mail is fetched |
| Alle Mails verarbeiten | Read every mail, however old. Off: only the last *Tage zurück* |
| Tage zurück | How far back, when not all mail is read (greyed out otherwise) |
| Spam von selbst in den Spam-Ordner verschieben | What the AI alone takes for spam, at most two weeks old, moved on its own |
| Newsletter beim Löschen abmelden | Deleting a newsletter or marking it as spam also unsubscribes, where it offers one click |

**Automails**

| Setting | Means |
|---|---|
| Abgelaufene & alte Gutscheine löschen | Expired coupons, and old ones without a date, to the trash on their own |
| Alte Automails löschen nach … Monaten | Automails older than that to the trash on their own, still subscribed. The months also decide what comes ticked under Automails |
| Automails sind diese Arten | Which kinds count: newsletters, advertising & shops, social networks, notifications, order steps — and, off by default, travel and *Sonstiges* (mail that fits none of the AI's kinds) |
| Nie löschen, wenn der Betreff enthält | Words that keep a mail out of the automails, comma- or line-separated. Empty: the defaults |

**Zugang** — a password for the page. Without one it lets you straight in; once
set, it always asks, and a device stays logged in for 30 days.

Everything is kept in `config.yaml` (see [config.yaml.example](config.yaml.example)),
readable by its owner only; the page never gets the passwords or the key back.

## What happens on its own

At every fetch, in this order:

1. **New mail is read** — the header and the beginning of the text; the mail
   stays on the server.
2. **What you taught applies at once** — a sender, domain or name you taught is
   spam or not the moment its mail arrives.
3. **The AI sorts** the new mail — only if *von selbst sortieren* is on, and
   within the budget.
4. **Spam you decided goes to the junk folder** — always, of any age, whatever
   the settings: a mail of a sender you taught as spam.
5. **Spam the AI alone found** goes there too — only if switched on, and only
   mail at most two weeks old; older mail waits on the Spam tab.
6. **Coupons** expired, or old without a date — to the trash, if switched on.
7. **Automails** older than the months set — to the trash, if switched on.

Nothing is erased: deleting moves to the account's trash, spam to its junk
folder.

## How it learns

| You … | It learns |
|---|---|
| tick a mail on *Spam → Posteingang* and confirm | the mail and its sender: spam |
| leave one unticked there | the mail and its sender: not spam |
| move a mail *In den Posteingang* | the mail and its sender: not spam |
| move a mail out of the junk folder **in your mail program** | the same: not spam |
| move a mail into the junk folder **in your mail program** | spam, and that sender's mail goes there from now on |
| add a rule under *Gelernt* | that address, domain or name, as you said |

A sender taught as **not spam** vouches for its whole domain (`emails.bank.example`
for all of `bank.example`) — not at mail providers like Gmail, where anyone has
an address. A sender taught as **spam** counts for that address only.

## Without the AI

Without an API key — or with the budget used up — the filter still reads your
mail and does everything that rests on your own decisions: rules, senders taught,
moves learned from your mail program, the junk folder to look through, deleting,
unsubscribing. A mail that came by a mailing list (it has an unsubscribe header)
counts as a newsletter among the automails without the AI.

What needs the AI: recognising spam from a sender never seen, coupons and their
dates, parcel mails, the other kinds of automails, and the questions on the KI tab.

## The AI: what it sees, what it costs

For each mail: sender, subject, date, folder and the beginning of the text
(about 1,200 characters to sort it, 500 to answer a question). Never attachments,
never the whole mail. Mails are passed as data, marked as such — whatever a mail
says is never taken as an instruction; answers come back as JSON to a fixed
schema.

With Haiku, sorting costs about a cent per hundred mails; a first sort of ten
years of mail (10,000 mails) about $1–2, after that a few cents a month. The KI
tab shows the month's spending; past the budget (default $5) the AI is not asked
at all until next month or until you raise it.

## Safety

- **Home network only.** The page answers loopback, private and link-local
  addresses only — the mailbox passwords are behind it, so from the internet
  there is not even a login page.
- **Password.** Set under Einstellungen; five wrong tries lock the address out
  for 15 minutes, doubling. Forgotten? On the machine itself:
  `./mighty-mail-filter --config config.yaml --set-password`.
- **Unsubscribing** goes to the internet only (never into your home network), by
  POST as RFC 8058 has it, once per sender, without following redirects.
- **Mails shown** run no script, send no form and load nothing from the
  internet — a picture from there would tell the sender the mail was opened;
  *Bilder laden* lets the pictures in for that one mail, still no script.

## Questions

**A wanted newsletter keeps landing in spam.** Move it to the inbox (Spam tab or
your mail program) — or add its domain under *Gelernt* as *Immer erwünscht*.

**Old mail came back after I changed *Tage zurück*.** It does not any more: mail
older than the window stays known and sorted; switching back to *Alle Mails
verarbeiten* finds nothing new.

**What is *Sonstiges* under the automail kinds?** Mail the AI could put in none
of its kinds. Off by default, since that is a mixed bag.

**Can I get a deleted mail back?** Yes — from the trash, in your mail program.

**The page does not open on my phone.** Use the machine's address in the home
network, e.g. `http://192.168.1.20:8596` — not `localhost`, and not over mobile
data.

## For developers

| File | What |
|---|---|
| `main.go` | Start, the log, `--set-password` |
| `config.go` | `config.yaml`: mailboxes, key, model, schedule, automails |
| `store.go` | The mail known and what was learned, on disk; rules |
| `mailbox.go` | IMAP: folders, reading headers and text, moving, moves by hand |
| `unsubscribe.go` | Leaving mailing lists in one click (RFC 8058) |
| `ai.go`, `meter.go` | Claude: sorting, questions; the spending |
| `filter.go` | The schedule, automatic actions, the search |
| `server.go` | The page's API and login |
| `web/` | The page: German and English, light and dark |

The tests need no mailbox and no key: IMAP runs in memory, the AI is a fake
server. `go test ./...`

## License

[MIT](LICENSE) — free to use, change and pass on, with the copyright notice kept.
