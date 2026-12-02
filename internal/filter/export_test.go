package filter

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"

	"mighty-mail-filter/internal/mailbox"
)

// Where a mail goes in the ZIP: its folder, then date, subject and UID — once only.
func TestEntryName(t *testing.T) {
	taken := map[string]bool{}
	m := mailbox.Exported{Folder: "INBOX/Rechnungen", UID: 7, Subject: "Rechnung: März?", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	if got := entryName(m, taken); got != "INBOX/Rechnungen/2026-03-01 Rechnung-März 7.eml" {
		t.Errorf("name: %q", got)
	}
	if got := entryName(m, taken); got != "INBOX/Rechnungen/2026-03-01 Rechnung-März 7-2.eml" {
		t.Errorf("the same again: %q", got)
	}
	if got := entryName(mailbox.Exported{Folder: "INBOX", UID: 1}, taken); got != "INBOX/undatiert mail 1.eml" {
		t.Errorf("no date, no subject: %q", got)
	}
}

// What a ZIP holds to restore: by its manifest; one of before without, every .eml in its folder.
func TestRestoreList(t *testing.T) {
	zipOf := func(files map[string]string) *zip.Reader {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for name, body := range files {
			f, _ := w.Create(name)
			f.Write([]byte(body))
		}
		w.Close()
		r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	manifest := `{"version":1,"folders":["INBOX","Leer"],"mails":[{"file":"INBOX/a.eml","folder":"INBOX","flags":["\\Seen"],"messageId":"<a@x>"}]}`
	mails, folders, err := restoreList(zipOf(map[string]string{"INBOX/a.eml": "Subject: a", ManifestName: manifest}))
	if err != nil || len(mails) != 1 || mails[0].Flags[0] != `\Seen` || len(folders) != 2 || folders[1] != "Leer" {
		t.Errorf("by the manifest: %+v %v %v", mails, folders, err)
	}
	mails, folders, err = restoreList(zipOf(map[string]string{"INBOX/a.eml": "x", "INBOX/Rechnungen/b.eml": "y", "readme.txt": "z"}))
	if err != nil || len(mails) != 2 || len(folders) != 2 {
		t.Errorf("without: %+v %v %v", mails, folders, err)
	}
}
