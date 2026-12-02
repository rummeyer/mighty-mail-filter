package filter

import (
	"archive/zip"
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/mailbox"
)

// A ZIP bigger than its part's size goes on in another part; each a ZIP of its own.
func TestZipPartsSplit(t *testing.T) {
	z := &zipParts{dir: t.TempDir(), max: 2000}
	taken := map[string]bool{}
	text := strings.Repeat("Hallo, eine Mail mit etwas Text, der sich kaum packen lässt: ", 10)
	for i := range 40 {
		m := mailbox.Exported{Folder: "INBOX/Rechnungen", UID: uint32(i + 1), Subject: "Rechnung: März?", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
			Raw: []byte(text + strings.Repeat(string(rune('a'+i%26)), 400) + time.Duration(i).String())}
		if err := z.add(entryName(m, taken), m.Date, m.Raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.close(); err != nil {
		t.Fatal(err)
	}
	if len(z.files) < 2 {
		t.Fatalf("one part only: %v", z.files)
	}
	seen := 0
	for _, f := range z.files {
		r, err := zip.OpenReader(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, e := range r.File {
			if !strings.HasPrefix(e.Name, "INBOX/Rechnungen/2026-03-01 Rechnung-März ") || !strings.HasSuffix(e.Name, ".eml") {
				t.Errorf("entry %q", e.Name)
			}
			seen++
		}
		r.Close()
	}
	if seen != 40 {
		t.Errorf("%d mails in the parts", seen)
	}
}

// The mail a part goes in: the ZIP attached, the part said in the subject.
func TestExportMessage(t *testing.T) {
	msg := string(exportMessage("filter@example.com", "me@example.com", "Privat", "privat-teil-2-von-3.zip", 2, 3, 1234, []byte("PK zip"), time.Now()))
	for _, want := range []string{"To: <me@example.com>", "Teil 2 von 3", `filename="privat-teil-2-von-3.zip"`, "Content-Type: application/zip", "1234 Mails"} {
		if !strings.Contains(msg, want) {
			t.Errorf("no %q in:\n%s", want, msg)
		}
	}
}
