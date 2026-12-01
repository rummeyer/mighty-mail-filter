# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [semantic versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Users**: each logs in with a name and a password of their own — the login
  page asks who. Admins see and do everything; anyone else only *Spam*,
  *Automails* and *Aufräumen*, of the mailbox picked for them, held to it by the
  server. The one page password of before becomes an admin named *Admin*, its
  logins kept.
- **Abmelden & löschen** in every Automails list, as soon as a mail ticked can
  be left in one click. *Löschen* never leaves a list, in the search neither;
  the setting is now *Newsletter bei Spam abmelden* and is about spam only.

- **Faked senders found without the AI**: each mail's headers are read for what
  the receiving provider found — SPF, DKIM, DMARC — and what the sender's name
  claims. A failed DMARC check, a name naming another company's domain
  (*paypal.de* before an address elsewhere), or a name taught as always wanted
  coming unsigned from another domain: tagged *gefälscht?* with why, and listed
  as spam until sorted. "Always wanted" never holds for such a mail — a fake
  invoice of one's hosting provider is not let in by its name.
- **The AI is shown the checks** and has the last word: a mail sorted before
  its headers were read, found suspicious, is sorted again at the next
  *Sortieren*.
- **Aufräumen**, a tab of its own: the *loudest senders* — a company with all
  its addresses — with one button for all their mails (delete, always
  spam); the *biggest mails*; and the *history*: every move of
  the last 60 days, on its own or at a press, each to be undone — found again
  by its Message-ID and moved back, and not taken away again.
- **Anhänge löschen** among the biggest mails: each mail ticked is written anew
  without its attachments — a line in place of each, saying what it was — and
  the one with them goes to the trash, to be brought back from the history
  until the trash is emptied. Text, HTML and headers stay byte for byte; signed
  or encrypted mails and flagged ones are left as they are.
- **Every list shows ten**, ten more at each *weitere anzeigen* — mails,
  senders taught, examples, the lists left, the history.
- **The mailboxes in the settings one at a time**: picked in a list, with
  *+ Hinzufügen* and *Löschen* beside it, as in Appliance Monitor's settings.
- **The weekly review ticked per mailbox**: each mailbox says whether it gets
  it — open only once a sender address for the review is entered.
- **▶ Verarbeiten / ■ Anhalten**: a run under way, or the AI sorting on the KI
  tab, can be stopped — between mailboxes, before the AI's next portion.
- Asking *Sicher?*, a button keeps its size.
- **The log is kept** through a restart (`mighty-mail-filter.log`, the last
  500 lines), and *Löschen* at its bottom empties it.
- **AI providers**: besides Anthropic's Claude, OpenAI, OpenRouter and Hugging
  Face — chosen under *KI-Provider*, each keeping its own key, models suggested
  per provider and any typed. A provider that cannot keep to a JSON schema is
  asked in plain JSON mode; OpenRouter's own cost of each answer is counted,
  the others by tokens.
- **How full the mailbox is**: *Verbinden* in the settings says how much of
  the mailbox is used, of how much — where the server tells it (IMAP QUOTA).
- **The weekly review**: each mailbox a mail of its own week, in the page's
  look — what came, what went where, faked senders, the loudest senders, the
  biggest mails, the AI's spending — from an address of its own by SMTP (TLS or
  STARTTLS only), at the day and hour set; *Vorschau* and *Jetzt senden* in the
  settings. Tried once a week only, so a refused password is not tried again
  and again.
- Each mail's Message-ID and size are read too.

### Changed

- **The code in packages** under `internal/`: `store`, `config`, `mailbox`, `ai`,
  `filter`, `web` — each using only those before it; the page's files in
  `internal/web/static/`.
- *Gelernt* is the second tab, beside *KI*; *Sortieren & Verbrauch* is
  *Verarbeitung*.

### Fixed

- A mail read in the mail program after it was fetched counted as unread for
  ever: read or unread is now taken from the server at every run.
- A mailbox renamed in the settings lost what was known of its mails: all
  read again as new, and shown to the AI again. Its mails, their sorting and
  its history now go along with the name.

## [1.1.0] - 2026-11-29

What is to be kept stays kept: flagged mail, bookings, licences, invoices —
by your flag, by keep-words, by the AI's word. And the page follows the mailbox.

### Added

- **Flagged mails are kept**: a mail flagged in the mail program is never moved
  to the trash or the junk folder — the server asked right before every move —
  never pre-ticked, and shown with ⚑ in the lists.
- **The AI says what is too important to delete** — a booking, ticket, licence,
  invoice, contract … — in the same request that sorts a mail; such a mail is no
  automail, tagged *wichtig* with why. Automails sorted before are asked again
  once, and only while less than 80 % of the month's budget is spent.
- **Wanted mail leaves the junk folder on its own**: a mail, sender or rule you
  decided is wanted goes to the inbox, whatever put it into the junk folder — as
  spam you decided always goes the other way.
- **Lists show 40 rows at a time**, those of the Automails tab 20, the rest behind
  *weitere anzeigen*.
- **Flaps stay as you left them**: open or closed, remembered in the browser.
- **Own domains are never taught**: no rule for them on the page or in the chat,
  and a tick or a move marks such a mail without learning its sender — they are
  wanted by their signature.
- **Lists follow the mailbox on their own** while the page is open: a look every
  15 seconds, and the tab in view read anew when something it shows changed —
  not while ticks changed by hand wait, an action runs or a mail is open.

### Changed

- The junk folder's pick *Nur sichere* is gone: *Als kein Spam erkannte* is enough.
- **What is to be kept is kept in every list**: a mail the AI took to be
  important, or with a keep-word, comes ticked neither as a parcel's mail nor as a
  coupon, and an expired coupon like that is not deleted on its own.
- *Sendungen*: a parcel's mails are ticked once older than the months set, like
  every automail — no longer as soon as the parcel arrived.
- A list's own pick that would tick all or none is not shown — *Alle* and *Keine* say it.
- **More words that keep a mail** out of the automails by default: bookings and
  trips (Buchung, Booking, Reservierung, Ticket …), reminders to pay, access
  data, licences.
- **Keep-words count in the text too**, not only the subject — any case.
- *Gelernt*: the example lists say they are the newest 40, behind *mehr zeigen*.
- *Abgemeldet*: a failure shows as *fehlgeschlagen* with a short why, the whole
  message on a tap, instead of the error's long link squeezing the row.

## [1.0.0] - 2026-11-28

The first release: a mail filter with a web page for your own machine, a
Raspberry Pi will do.

### Added

- **Mailboxes by IMAP**, several, each with the folders chosen — the junk folder
  too — every mail however old, or so many days back. Only the header and the
  beginning of the text are kept; a mail older than the window stays known and
  sorted. *Verbinden* checks a login and lists the folders with their counts.
- **Sorting by Claude** — Haiku 5.5 by default — at a press on the *KI* tab, or
  on its own if set: spam or not and why, the kind of mail, a coupon and until
  when, a parcel and how far it got. Spending counted by the month; past the
  budget the AI is not asked. A mail the filter moves keeps its sorting.
- **Spam tab**: the AI's spam still in the inbox — one decision for the list,
  the ticked to the junk folder, the rest marked not spam — and the junk folder
  to look through, what the AI takes for no spam ticked, a sender taught against
  the AI's word said so; picks *Als Spam erkannte*, *Als kein Spam erkannte*,
  *Nur sichere*; *In den Posteingang* and *Löschen*.
- **Automails tab**: coupons (expired, or old without a date), parcel mails
  (arrived; proofs of posting never), and further automails — newsletters,
  advertising, social networks, notifications, order steps, which kinds as set —
  never a mail whose subject or text names an invoice, receipt, booking or
  licence (the words as set, any case). Ticked once older than the months set, or deleted on their own.
  A mail that came by a mailing list is a newsletter without the AI. The lists
  left are listed.
- **Learning only from you**: the mails you tick or untick by hand, moves you
  make in your mail program (into the junk folder or out), and rules under
  *Gelernt* — an address, a domain (its subdomains, never look-alikes) or a
  name, always wanted or always spam. Confirming the AI's own pre-selection
  teaches nothing. A sender taught as not spam vouches for its domain, not at a
  mail provider. Spam you decided goes to the junk folder always.
- **Own domains** — those of the mailboxes read — always wanted, but only for a
  mail its provider found signed by them (DKIM), never a faked "from yourself".
- **Unsubscribing** in one click (RFC 8058) when a newsletter is deleted or
  marked as spam, to the internet only, once per sender; can be switched off.
- **The KI chat**: questions in plain words — finding mails to delete or mark,
  explaining the filter's own doing from its data, and changes in words: a rule,
  or a folder on the mail server emptied and deleted. Each change is proposed
  first and made only after *Ausführen* and *Sicher?*; the inbox, trash and
  junk folder are never deleted, a folder with mail never as it is.
- **Long actions** — thousands of mails — moved 500 at a time, run on their own
  behind one dialog with a progress bar until the lists are read anew.
- **Lists** show 200 rows at a time, picks and buttons counting for all; the
  pre-selection shown pressed; groups that fold; a mail opened whole, its
  pictures from the internet only on *Bilder laden*.
- **Settings** on the page: mailboxes, AI and budget, processing, automails,
  password; *Papierkorb leeren* per mailbox, with its count, erasing for good.
- **Safety**: the page answers the home network only; a password, logins kept
  30 days, lockout after five tries; nothing erased but on request.
- German and English, light and dark; a handbook with screenshots.
