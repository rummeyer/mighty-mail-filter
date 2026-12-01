// Package store keeps what is known of the mail — each mail's header, the beginning of its
// text and how it was sorted — and what was learned: senders and rules, example mails, lists
// left. It tells faked senders from the provider's checks, and keeps the history of moves.
// Everything lives in JSON files beside the settings; nothing here talks to a server.
package store
