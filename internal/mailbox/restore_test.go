package mailbox

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap"
)

// A backup put back into another mailbox: its folder made, its mails with their flags and the date
// received — and put back again, nothing twice.
func TestRestoreRoundTrip(t *testing.T) {
	from := imapServer(t, mailWithPDF)
	var got []Exported
	if err := ExportAll(from, true, func([]string, int) {}, func(e Exported) error {
		got = append(got, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var bill Exported
	for _, e := range got {
		if e.Subject == "Rechnung 42" {
			bill = e
		}
	}
	if !strings.Contains(string(bill.Raw), "JVBERi0") {
		t.Fatal("with attachments: the PDF missing")
	}

	into := imapServer(t)
	r, err := NewRestorer(into)
	if err != nil {
		t.Fatal(err)
	}
	received := time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC)
	// As a real mail has one: its Message-ID, which a restore knows it again by.
	raw := append([]byte("Message-ID: <bill-42@acme.example>\r\n"), bill.Raw...)
	m := RestoreMail{Folder: "Archiv", Flags: []string{imap.SeenFlag, imap.FlaggedFlag}, Received: received, MessageID: "<bill-42@acme.example>", Raw: raw}
	if added, err := r.Put(m); err != nil || !added {
		t.Fatalf("put: %v %v", added, err)
	}
	if added, err := r.Put(m); err != nil || added {
		t.Fatalf("put again: %v %v", added, err)
	}
	r.Close()

	// A new login, as a second restore would: the mail found there, by its Message-ID.
	r, _ = NewRestorer(into)
	if added, err := r.Put(m); err != nil || added {
		t.Fatalf("restored twice: %v %v", added, err)
	}
	r.Close()

	c, err := Dial(into)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()
	status, err := c.Select("Archiv", true)
	if err != nil || status.Messages != 1 {
		t.Fatalf("Archiv: %v %v", status, err)
	}
	set := new(imap.SeqSet)
	set.AddNum(1)
	ch := make(chan *imap.Message, 1)
	if err := c.Fetch(set, []imap.FetchItem{imap.FetchFlags, imap.FetchInternalDate}, ch); err != nil {
		t.Fatal(err)
	}
	msg := <-ch
	if !msg.InternalDate.Equal(received) || !hasFlag(msg.Flags, imap.SeenFlag) || !hasFlag(msg.Flags, imap.FlaggedFlag) {
		t.Errorf("restored as %v %v", msg.InternalDate, msg.Flags)
	}
}

func hasFlag(flags []string, want string) bool {
	for _, f := range flags {
		if f == want {
			return true
		}
	}
	return false
}
