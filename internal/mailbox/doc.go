// Package mailbox speaks IMAP: it reads folders and new mail into the store, moves mail,
// empties the trash, says how full a mailbox is, and writes a mail anew without its
// attachments. It also leaves mailing lists in one click (RFC 8058).
package mailbox
