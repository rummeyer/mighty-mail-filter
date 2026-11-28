# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [semantic versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Mailboxes by IMAP, several, each with the folders chosen; read every few
  minutes, so many days back. Only the header and the beginning of the text
  are kept.
- Claude sorts each new mail: spam or not and why, its kind, and whether it is
  a coupon, what for and until when.
- **Search** in words: the AI narrows the question down, then reads mail by
  mail; the matches appear as they are found, ticked when the question was to
  delete or to mark them. Nothing happens before a button is pressed.
- **Spam**: marking a mail as spam moves it to the junk folder and teaches the
  AI — the mail as an example, its sender as always spam; "Not spam" the same
  the other way round, back to the inbox from the junk folder.
- **Coupons** with their expiry date, those running out first; expired ones
  deleted at once, or on their own.
- **Newsletters unsubscribed from** when deleted or marked as spam: in one
  click (RFC 8058), where the mail offers it, to the internet only; such mails
  marked *abmeldbar*, the lists left listed under Learned. Can be switched off.
- Buttons that act ask "Sicher?" first, red and blinking, as in
  feed-my-accounting.
- A mail opened shows whole: as HTML, if it is, in a frame that runs no
  script and loads nothing from the internet; else as its text.
- **Parcels**: announcements, tracking and deliveries ticked, to be
  deleted at once; proofs of posting never, nor trouble with a parcel not
  arrived yet — until older than two months (as set). Coupons older than that
  without a date ticked too, a valid one never.
- The AI only asked on the **KI** tab — a question, or sorting the mails not
  sorted yet at a press of a button — unless set to sort on its own; its
  spending counted, and refused past the month's budget. Claude Haiku 5.5 by
  default.
- With more than one mailbox, a pick under the tabs: Spam and Automails
  show its mails only, and a question on the KI tab reads only its mail.
- The junk folder read too: the AI judges its mails by themselves, never by the
  folder, and those it takes for no spam are listed under Spam, ticked, to go
  back to the inbox.
- Rules under Learned: an address, a domain (its subdomains too, never a
  look-alike) or a name in the sender's name, always wanted or always spam —
  every mail known that fits marked at once, those sorted before as well.
  What is taught while sorting counts from the next batch on.
- Mails moved by hand in a mail program between the junk folder and the
  others are learned from: out of it not spam, into it spam, the sender too.
  Senders taught as spam are moved to the junk folder always; a new mail of a
  taught sender is marked the moment it is read, before the AI.
- The junk folder as one list on the Spam tab: picks for all taken for spam
  and all taken for no spam; the ticked go to the inbox, learned as not spam.
- Spam moved on its own only when at most two weeks old: old mail, read later,
  is listed instead. The junk folder's mails taken for spam listed under Spam,
  to be looked through.
- **Automails** tab, with coupons and parcels as sections of it: newsletters,
  advertising, notifications, order steps —
  never invoices, receipts or documents; old
  ones ticked, or deleted on their own once older than the cleanup months,
  staying subscribed.
- A mail that came by a mailing list (List-Unsubscribe or List-Id) counts as a
  newsletter among the automails without the AI; once sorted, the AI's word.
- Coupons deleted on their own: past their date, and those without one once
  older than the cleanup months — as they come ticked; one valid by its date
  never.
- **Papierkorb leeren** per mailbox under Settings, its count on the button:
  the one action that erases for good.
- **Bilder laden** above an opened mail: its pictures from the internet, when
  asked for; scripts and forms stay out.
- A mail the filter moves itself keeps how it was sorted when read in its new
  folder: not shown to the AI, and paid for, a second time.
- Learned only what is ticked or unticked by hand: a list pressed as it came,
  pre-ticked by the AI, is done and marked, not taught back to the AI.
- One's own domains, from the mailboxes read, always wanted — when the
  provider found the mail signed by them (DKIM), never a faked one.
- The KI chat also explains the filter from its own data, and takes rules and
  folder changes in words — proposed first, done after "Ausführen" and
  "Sicher?"; inbox, trash and junk folder never deleted, a full folder never.
- Deleting is moving to the trash, never erasing.
- The page in German and English, light and dark, as feed-my-accounting's.
  It answers the home network only; once a password is set under Settings, it
  always asks for it. `--set-password` sets it anew on the machine itself.
