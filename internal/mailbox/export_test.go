package mailbox

import (
	"strings"
	"testing"
)

const mailWithPDF = `From: Acme <billing@acme.example>
To: me@example.com
Subject: Rechnung 42
Date: Mon, 01 Dec 2026 10:00:00 +0100
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="b"

--b
Content-Type: text/plain; charset=utf-8

Anbei die Rechnung.
--b
Content-Type: application/pdf; name="rechnung.pdf"
Content-Disposition: attachment; filename="rechnung.pdf"
Content-Transfer-Encoding: base64

JVBERi0xLjQKJcfsj6IKMSAwIG9iago8PC9UeXBlL0NhdGFsb2c+PgplbmRvYmoKdHJhaWxlcgo8PC9Sb290IDEgMCBSPj4KJSVFT0YK
--b--
`

// Every mail of the mailbox but the trash, without its attachments: a line in place of each.
func TestExportAllReadsEveryMailWithoutAttachments(t *testing.T) {
	a := imapServer(t, mailWithPDF)
	total := -1
	var got []Exported
	var folders []string
	err := ExportAll(a, false, func(f []string, n int) { folders, total = f, n }, func(e Exported) error {
		got = append(got, e)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(got) != 2 || len(folders) != 1 || folders[0] != "INBOX" {
		t.Fatalf("total %d, read %d, folders %v (not the trash)", total, len(got), folders)
	}
	var bill *Exported
	for i := range got {
		if got[i].Subject == "Rechnung 42" {
			bill = &got[i]
		}
		if got[i].Folder != "INBOX" {
			t.Errorf("from %s", got[i].Folder)
		}
	}
	if bill == nil {
		t.Fatalf("the bill not read: %+v", got)
	}
	raw := string(bill.Raw)
	if strings.Contains(raw, "JVBERi0") || !strings.Contains(raw, "Anhang entfernt") || !strings.Contains(raw, "rechnung.pdf") || !strings.Contains(raw, "Anbei die Rechnung") {
		t.Errorf("the attachment not taken out, or the text gone:\n%s", raw)
	}
	if bill.Date.Day() != 1 || bill.UID == 0 {
		t.Errorf("date %v, uid %d", bill.Date, bill.UID)
	}
}
