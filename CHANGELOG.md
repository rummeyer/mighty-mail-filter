# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [semantic versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.11.0] - 2026-12-21

### Security

- **Built with Go 1.27.5**: fixes in the standard library's web server,
  HTTP/2, JSON and form uploads (GO-2026-7037, -7038, -7049, -7051, -7052).

### Changed

- **New icon**: a friendly mail-sorting machine — in the app, the favicons, the review mails, on
  the website and in the README.

## [1.10.1] - 2026-12-12

### Changed

- **Weekly review and daily overview**: the small icon with the name beside it at the top, as on
  the website, in place of the big logo; the review's picture in the README made anew.

## [1.10.0] - 2026-12-11

### Added

- **Docker**: an image for amd64 and arm64 (a Raspberry Pi too) at
  `ghcr.io/rummeyer/mighty-mail-filter`, everything kept in the volume `/data`; and with each
  release the program built for Linux and macOS, attached to it. See README, *Docker*.

### Fixed

- **Short keep-words as words of their own**: *key* kept every mail with "keys" or "monkey" in
  its text — expired coupons with a "[keys banner image]" stayed on the list and were never
  cleared away. A keep-word of three letters or fewer now counts only as a whole word; longer
  ones inside joined words as before (*Rechnung* in *Handyrechnung*).

### Changed

- **Appointments kept**: *Termin* and *Appointment* among the default keep-words — confirmations
  and reminders, with the link to move or cancel, never cleared away with the automails.
- **Settings › Access as in feed-my-accounting**: beneath the users, *Web interface* with the
  *Address* the page answers on — now to be changed on the page, a restart needed —, *Home
  network only* (ticked by default, unticked what *Reachable from outside too* was) and the
  *Proxy token*; the note short, what 2FA from outside means in the README only.

## [1.9.0] - 2026-12-05

### Added

- **Daily digest**: each morning one mail per mailbox ticked for it. It leads with **who wrote
  to you**: each mail a person wrote, summed up by the AI with what the writer expects of you.
  Then further mails that are no automail (invoices, bookings), then the automails by kind and
  the coupons running out within three days. Only the automails are marked read, unless unticked.
- **Unsubscribe link** in the weekly review and the daily digest, with `List-Unsubscribe` headers
  for a mail program's own button: per mailbox and per mail, signed, no login needed. The link
  asks first; a mail program's one click opts out at once.
- **Weekly backup**, off by default: every mailbox at the day and hour set, with attachments
  unless unticked. It goes on the machine in place of the one before, or into a folder (a NAS
  mounted), named by mailbox and day, the newest of each kept (3 by default) and offered to
  restore from.
- **Verification and one-time codes go an hour after they are read**: to the trash at the next
  run, known by the AI or by a code word with a code beside it. Never a person's mail, a booking,
  a voucher, or a mail flagged or kept.
- **Read reviews go**: of each mailbox's weekly reviews and daily digests only the newest stays;
  the older go to the trash once read. Never one unread or flagged.

### Changed

- **Settings in parts**: one part at a time, picked on the left (*Mailboxes*, *Clean up*,
  *Reviews*, *Backup*, *AI*, *Access*), on a phone in a row above. *Clean up* gathers everything
  the filter does on its own. *Save* stays beneath every part.
- **Reviews go by the mailboxes' ticks**: *Send weekly review* and *Send daily digest* on each
  mailbox, once the sender is set. No switches of their own, no *Send now*; *Preview* shows the
  mailbox of the one logged in.

### Fixed

- A mailbox opted out of the weekly review no longer loses the daily digest too.

## [1.8.0] - 2026-12-02

### Added

- **A mail moved into the junk folder in your mail program leaves its list too**, as *Spam* on
  the page does: in one click where offered, once per sender, unless *Unsubscribe newsletters
  marked as spam* is switched off.
  The README says how moving in the mail program teaches.

## [1.7.0] - 2026-12-02

### Changed

- The login lists no users, at home neither: the email is typed — as in feed-my-accounting.
- Twenty logins failing from outside within 15 minutes, from any addresses, make all logins from
  outside wait 15 minutes; at home they go on — as in feed-my-accounting.

## [1.6.2] - 2026-12-02

### Changed

- Backing up and restoring run behind the dialog the long actions have — the page greyed out,
  a bar and the mails done — found again after a reload; an upload's bar follows the upload.

### Fixed

- The button *Back up* flickered every few seconds while a backup ran.

## [1.6.1] - 2026-12-02

### Fixed

- Picking a mailbox to show under *Settings › Mailboxes* — or the review's preview, or the
  backup's fields — no longer says the settings are not saved: only a change to save does.

## [1.6.0] - 2026-12-02

### Added

- **Parcels keep only their newest mail**: tied by the tracking or order number (Amazon's too),
  the mails before go to the trash as the next comes — ordered once sent comes, sent once out
  for delivery, that once delivered — at the next run; order steps too, as far as they carry the
  number. Proofs of posting, flagged and important mails never. *Settings › Automails ›
  Parcels & order steps: keep only the newest mail of each*, on by default; off, they come
  ticked in the list as *done with*.
- With that and *Delete old automails* both on, the parcels' list shows no *Done with* — it all
  goes on its own — but a line saying so.
- **Backup and restore** under *Settings › Backup*, in place of *Export as ZIP* on the mailbox
  card: a mailbox backed up as a ZIP — with its attachments unless unticked — and a list of its
  folders, empty ones too, and of each mail its status, date received and Message-ID; restored
  into any mailbox, from a backup kept or a ZIP uploaded: folders made, mails put back with their
  status and date, those there already skipped. An export of 1.5 restores too, without status.

## [1.5.1] - 2026-12-02

### Changed

- *Export as ZIP* mails nothing any more: once done, the card offers *Download ZIP* with its
  size, and an × to remove it from the machine. One ZIP, kept until removed — over a restart
  too — a new export replacing it; no sender for the weekly review needed for it.

## [1.5.0] - 2026-12-02

### Added

- **Export as ZIP** under *Settings › Mailboxes*: every mail but the trash and junk folder,
  without attachments, as `.eml` files in a ZIP, in the background with its progress shown;
  mailed to the mailbox once done, by the weekly review's sender, in parts of 15 MB at most.
- **Reachable from outside**, behind a reverse proxy with HTTPS (*Settings › Users ›
  Reachable from outside too*, `web.outside`): from there only users with 2FA log in, a
  login begun at home without 2FA does not count, nobody without users; the login page
  asks for the name typed, not chosen from the users. A proxy is believed in the home
  network, Caddy in Docker with a token (`web.proxyToken`, in `X-Proxy-Token`).

### Changed

- At home the password is enough: the 2FA code is asked from outside only, as in
  feed-my-accounting.
- The subline under the logo, on the page and the login: *Spam aufräumen und sortieren mit
  KI* (*Clean up spam and sort with AI*).

### Fixed

- The page's icon as files too, `favicon.ico` and `apple-touch-icon.png`, open before the login:
  Safari takes no icon written into the page, and showed another site's.
- From outside the login asks for the *email*: the users are their mail addresses.
- The name typed at the login — from outside, where it is not chosen from a list — counts
  whatever its case and spaces around it: a capital letter was a wrong password.
- Docker's addresses, `172.16–31.…`, no longer count as the home network: a container open
  to the internet — Caddy, say — let all of it in, and all its visitors shared one lockout.

## [1.4.0] - 2026-12-02

### Added

- *Große Mails*: a paperclip (a picture, in the text's colour) beside a mail with files attached, with how many when
  more than one — counted from its MIME structure, not the pictures of an HTML mail;
  read once for the mails already kept.

### Changed

- *Load pictures* above an opened mail is a button, not a link.

### Fixed

- *Papierkorb leeren* sets the number beside the trash folder in the list above to 0.

## [1.3.1] - 2026-12-01

### Changed

- In the settings the users come right after the weekly review, and the
  section for the AI is called *KI* again — the provider is chosen in it. No
  note beneath the users any more.
- The handbook shows each picture beside what it explains: the tabs one by
  one, the settings' parts, the login with its 2FA step, and the weekly review
  mail itself.

## [1.3.0] - 2026-12-01

### Added

- **Two-factor authentication**, as in feed-my-accounting: *Set up 2FA* per user
  under *Settings › Users* — a QR code for an authenticator app, confirmed with
  its first code. Logging in, the code is asked after the password; the browser
  is then trusted for 30 days. Removed or set up anew, those browsers are asked
  again.

### Changed

- The junk folder's picks are just *Spam* and *No spam*.
- The weekly review's *Preview* and *Send now* have a mailbox pick of their own,
  beside them: the preview shows it, *Send now* sends to it alone. The note
  beneath the fields is short: *Sent on its own to:* the addresses ticked.
- In the settings the weekly review comes right after the mailboxes.

### Fixed

- The weekly review's subject ended its week a day before the mail did: both
  say the same span now, to the day it was sent.
- An × removed at once — an example mail under *Learned* forgotten at a click.
  It asks first now: a blinking ?, a second click does it.

## [1.2.0] - 2026-12-01

### Added

- **Faked senders, found without the AI**: each mail's headers are read for
  what the receiving provider found — SPF, DKIM, DMARC — and what the sender's
  name claims. A failed DMARC check, or a mail not truly from its domain that
  names a sender taught as wanted: tagged *faked?* with why and listed as spam.
  "Always wanted" never holds for it. The AI is shown the checks when it sorts
  and has the last word.
- **AI providers**: besides Anthropic's Claude, OpenAI, OpenRouter and Hugging
  Face — chosen under *AI provider*, each keeping its own key, models suggested
  per provider and any typed. A provider that cannot keep to a JSON schema is
  asked in plain JSON mode; OpenRouter's own cost of each answer is counted,
  the others by tokens.
- **Users**: each logs in with a name and a password of their own. Admins see
  and do everything; anyone else only *Spam*, *Automails*, *Clean up* and
  *History*, of the mailbox picked for them — held to it by the server. The one
  page password of before becomes an admin named *Admin*, its logins kept.
- **Clean up**, a tab of its own: the *loudest senders* — a company with all
  its addresses — each with *Delete all*; the *biggest mails*, to delete, or to
  keep without their attachments (*Delete attachments*: written anew, a line in
  place of each attachment, the original in the trash). Signed, encrypted and
  flagged mails are left alone.
- **History**, a tab of its own: every move of the last 60 days — on its own or
  at a press, and why: a rule, a faked sender, the AI — each with *Undo*, found
  again by its Message-ID and moved back, and not taken away again.
- **The weekly review**: each mailbox ticked for it gets a mail of its own week
  in the page's look — what came, what went where, faked senders, the loudest
  senders, the biggest mails, the AI's spending — from an address of its own by
  SMTP (TLS or STARTTLS only), at the day and hour set; *Preview* and
  *Send now* in the settings, a link to the page in its footer.
- **Unsubscribe & delete** in every Automails list, as soon as a mail ticked
  can be left in one click.
- **▶ Process / ■ Stop**: a run under way, or the AI sorting, can be stopped
  between mailboxes and before the AI's next portion.
- **How full a mailbox is**: *Connect* in the settings says so, where the
  server tells it (IMAP QUOTA).
- **The log is kept** through a restart (`mighty-mail-filter.log`, the last 500
  lines), with *Delete* at its bottom.

### Changed

- **Every list shows ten**, ten more at each *show more*.
- **The settings**: the mailboxes one at a time, picked in a list A–Z with
  *+ Add* and *Delete*; the users likewise, a row each; *AI provider* instead of
  *AI*; the weekly review ticked per mailbox.
- **Deleting never unsubscribes**, in the search neither — *Unsubscribe &
  delete* always does; the setting is now *Unsubscribe newsletters marked as
  spam* and is about spam only.
- *Learned* is the second tab; the AI tab's *Sorting & spending* is
  *Processing*, and carries the counts the status line had — which now stays
  on one line.
- Asking *Sure?*, a button keeps its size; a sender under *Learned* asks with a
  blinking ? in place of its mark.
- **The code in packages** under `internal/` — `store`, `config`, `mailbox`,
  `ai`, `filter`, `web` — each using only those before it.
- The handbook in English throughout, with screenshots of today's page.

### Fixed

- A mail read in the mail program after it was fetched counted as unread for
  ever: read or unread is now taken from the server at every run.
- A mailbox renamed in the settings lost what was known of its mails — all read
  again as new, and shown to the AI again. Its mails, their sorting and its
  history now go along with the name.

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
