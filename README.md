# mighty-mail-filter

<p align="center">
  <img src="docs/logo.png" alt="mighty-mail-filter: mails flowing into a machine with a chip and a shield on it; the good ones pass, the spam, marked with skulls, flies on into a bin" width="640">
</p>

An intelligent mail filter with a web page, in Go. It reads your IMAP mailboxes,
lets [Claude](https://www.anthropic.com/claude) tell spam, coupons and kinds of
mail apart, learns from what you mark as spam, and answers questions about your
mail in plain words — *"delete all shop newsletters older than three months"* —
with a list to check before anything happens.

![Search](docs/search.png)

## What it does

- **Several mailboxes, several folders.** Any IMAP account — iCloud, Gmail,
  Outlook, your own server — each with the folders you choose. Read every few
  minutes, so many days back. Only the header and the beginning of each mail's
  text are kept, in a file beside the settings.
- **Sorted by AI, when asked.** On the *KI* tab, the mails not sorted yet are
  shown to Claude once, at a press of the button with what it will about cost:
  spam or not and why, what kind of mail it is (newsletter, order, finance,
  travel …), whether it is a coupon — what for and until when — and whether it
  tells of a parcel, and how far it got. Every new mail on its own only if the
  settings say so.
- **Parcels.** The carriers' and shops' mails about a parcel — announced, on
  its way, out for delivery, delivered — ticked, to be deleted at once. Proofs
  of posting are never ticked, nor trouble with a parcel not arrived yet (to be
  picked up, customs) — until it is older than two months (or as set). Old
  coupons without a date come ticked too; one still valid never.
- **A budget.** The AI is only asked on the *KI* tab, which shows what it cost
  this month. Past the month's budget (5 $ unless set otherwise) it is not
  asked at all.
- **Search in words**, on the *KI* tab. Ask as you would ask someone. The AI first narrows the
  question down (accounts, folders, dates, sender, kind), then reads the
  remaining mails a batch at a time; the matches show up as they are found, each
  with why. Asked to delete or to mark as spam, the matches come ticked — you
  look through them, untick what should stay, and press the button.
- **Spam that learns.** Mark a mail as spam: it goes to the junk folder, the
  mail becomes an example the AI is shown from then on, and its sender is spam
  from now on. *Not spam* works the same way round, and moves a mail out of the
  junk folder back to the inbox. Under *Learned* you see — and can forget —
  everything it was taught. Moving a mail between the junk folder and the
  others in your mail program teaches the same — out of it is not spam, into
  it is. A sender taught as spam is moved to the junk folder always, of
  whatever age, whatever the settings; only what the AI alone takes for spam
  waits for them. Under *Learned* you can also add rules: an address, a domain (its
  subdomains too, never a look-alike — a fake "Hostly" invoice from another
  domain stays spam) or a name found in the sender's name, always wanted or
  always spam.
- **Newsletters left, not only deleted.** Delete a newsletter, or mark it as
  spam, and its list is left too: in one click, as the mail offers it
  (RFC 8058) — a POST to the link in its `List-Unsubscribe` header, which bulk
  senders have to offer since 2024 and which is made for a program to use. Each
  sender once, to the internet only, never into the home network. A mail that
  only offers a link to open, or a mail to send, is moved and nothing else:
  opening a link in spam tells its sender the address is read. Such mails show
  *abmeldbar*; under *Learned* the lists left, and any that failed. It can be
  switched off in the settings — for a clean-up of old issues of a newsletter
  still wanted.
- **Automails**, one tab with three lists — coupons, parcels and the rest:
  what machines send and one reads once — newsletters,
  advertising, notifications (a message on eBay, a login), every step of an
  order. Never an invoice, a receipt, a statement, a contract or a document. Those older than the cleanup
  months come ticked; a tick counts for the whole domain. *Delete* stays
  subscribed, *Unsubscribe & delete* leaves the list too. Or deleted on their
  own once that old, still subscribed — a setting.
- **Coupons.** Vouchers, discount codes, limited-time deals, with their expiry
  date, those running out soonest first. Delete the expired ones at once, or
  let it happen on its own.
- **Mails as written.** Opened, a mail shows whole, read from the mailbox:
  as HTML if it is one, in a frame that runs no script, sends no form and
  loads nothing from the internet — a picture from there would tell the sender
  it was opened. Links open in a new tab.
- **Nothing is erased.** Deleting moves a mail to the account's trash; spam goes
  to its junk folder. Both are found on their own (by the server's marks or
  their usual names) or set per account.

| Spam | Coupons |
|---|---|
| ![Spam](docs/spam.png) | ![Coupons](docs/coupons.png) |

## Setup

```sh
go build -o mighty-mail-filter .
./mighty-mail-filter --config config.yaml
```

Then open `http://<host>:8596` and fill in **Settings**:

![Settings](docs/settings.png)

- **Mailboxes:** server, user and password — an *app password* where the
  provider asks for one (iCloud, Gmail, Outlook with two-factor login).
  *Connect & load folders* checks the login and lets you tick the folders.
- **AI:** an Anthropic API key from
  [console.anthropic.com](https://console.anthropic.com), or the environment
  variable `ANTHROPIC_API_KEY`. The model is Claude Haiku 5.5 by default — a
  fortieth of Opus 5.5's price, and enough to sort and search; Sonnet 5.5 and
  Opus 5.5 are there to choose. Without a key the mail is
  only read and listed.
- **Fetching & automatic:** how often and how far back; whether spam is moved
  and expired coupons deleted on their own, or only listed. Spam is moved on
  its own only when at most two weeks old; older mail, read in later, waits
  under *Spam* to be looked through.
- **Automails:** which kinds count (newsletters, advertising, social networks,
  notifications, order steps, travel, other) and the words that keep a mail
  out of them when in its subject (by default invoices, receipts, statements,
  contracts, documents and the like); in `config.yaml` as `bulk.kinds` and
  `bulk.keep`.
- **Access:** the page answers the home network only — loopback, private and
  link-local addresses, also behind a reverse proxy on the same machine: the
  mailbox passwords are behind it, so from outside there is not even a login.
  Without a password it lets you straight in; set one under *Settings* and it
  always asks for it from then on — changed there, not removed. Forgotten?
  `--set-password` sets it anew on the machine itself. Five wrong tries lock
  the address out for 15 minutes, doubling.

Everything is kept in `config.yaml` (see [config.yaml.example](config.yaml.example)),
readable by its owner only; the page never gets the passwords or the key back.
Beside it: `mighty-mail-filter-index.json`, the mail known, and
`mighty-mail-filter-learned.json`, what was taught.

On a Raspberry Pi as a service: [mighty-mail-filter.service](mighty-mail-filter.service).

## What goes to the AI

For each mail: the sender, subject, date, folder and the beginning of the text
(about 1,200 characters to sort it, 500 to answer a question). Never
attachments, never the whole mail. The mails are passed as data, marked as such:
whatever a mail says is never taken as an instruction. Answers come back as JSON
to a fixed schema, so a mail cannot make the filter do something else.

Sorting runs once per mail, 20 at a time, at low effort; a question reads at
most the newest 1,500 mails left after narrowing down, 80 at a time. With Opus,
a refusal by the API's safety checks falls back to another model rather than
failing the batch.

## Project structure

| File | What |
|---|---|
| `main.go` | Start, the log |
| `config.go` | `config.yaml`: mailboxes, key, model, schedule |
| `store.go` | The mail known and what was learned, on disk |
| `mailbox.go` | IMAP: folders, reading headers and text, moving |
| `ai.go` | Claude: sorting, narrowing a question down, matching |
| `filter.go` | The schedule, automatic actions, the search |
| `server.go` | The page's API and login |
| `web/` | The page: German and English, light and dark |

The tests need no mailbox and no key: IMAP runs in memory, the AI is a fake
server. `go test ./...`

## License

MIT — see [LICENSE](LICENSE).
