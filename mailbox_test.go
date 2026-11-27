package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPlainText(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte("Hallo Welt, dein Gutschein über 20 € gilt bis 31.12."))
	// Cut mid-way, as a partial fetch does: what decodes is kept.
	cutB64 := b64[:len(b64)-3]
	if got := plainText([]byte(cutB64), textPart{encoding: "base64"}); !strings.HasPrefix(got, "Hallo Welt, dein Gutschein") {
		t.Errorf("base64: %q", got)
	}
	qp := "Gr=C3=BC=C3=9Fe aus K=C3=B6ln=\r\n und mehr"
	if got := plainText([]byte(qp), textPart{encoding: "quoted-printable"}); got != "Grüße aus Köln und mehr" {
		t.Errorf("quoted-printable: %q", got)
	}
	latin := []byte("Gr\xfc\xdfe")
	if got := plainText(latin, textPart{charset: "iso-8859-1"}); got != "Grüße" {
		t.Errorf("latin-1: %q", got)
	}
	html := `<html><head><style>p{color:red}</style></head><body><p>Hallo&nbsp;<b>Oliver</b></p><div>20&#37; Rabatt</div><script>x()</script></body></html>`
	if got := plainText([]byte(html), textPart{html: true}); got != "Hallo Oliver\n20% Rabatt" {
		t.Errorf("html: %q", got)
	}
}

func TestDecodeHeader(t *testing.T) {
	if got := decodeHeader("=?UTF-8?B?R3V0c2NoZWluIPCfjoE=?="); got != "Gutschein 🎁" {
		t.Errorf("got %q", got)
	}
	if got := decodeHeader("=?iso-8859-1?Q?Gr=FC=DFe?="); got != "Grüße" {
		t.Errorf("got %q", got)
	}
}

func TestSpecial(t *testing.T) {
	folders := []FolderInfo{{Name: "INBOX"}, {Name: "Deleted Messages", Trash: true}, {Name: "Junk"}}
	if got, _ := special(Account{}, folders, false); got != "Deleted Messages" {
		t.Errorf("trash by mark: %q", got)
	}
	if got, _ := special(Account{}, folders, true); got != "Junk" {
		t.Errorf("junk by name: %q", got)
	}
	if got, _ := special(Account{Junk: "Werbung"}, folders, true); got != "Werbung" {
		t.Errorf("junk as set: %q", got)
	}
	if _, err := special(Account{Name: "x"}, []FolderInfo{{Name: "INBOX"}}, false); err == nil {
		t.Error("no trash: want an error")
	}
}
