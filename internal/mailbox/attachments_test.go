package mailbox

import (
	"testing"

	"github.com/emersion/go-imap"
)

func TestAttachmentsAreFilesNotThePicturesOfAnHTMLMail(t *testing.T) {
	text := &imap.BodyStructure{MIMEType: "text", MIMESubType: "plain"}
	html := &imap.BodyStructure{MIMEType: "text", MIMESubType: "html"}
	logo := &imap.BodyStructure{MIMEType: "image", MIMESubType: "png", Id: "<logo@shop.example>", Params: map[string]string{"name": "logo.png"}}
	inline := &imap.BodyStructure{MIMEType: "image", MIMESubType: "jpeg", Disposition: "inline", Id: "<banner@shop.example>", DispositionParams: map[string]string{"filename": "banner.jpg"}}
	applePDF := &imap.BodyStructure{MIMEType: "application", MIMESubType: "pdf", Disposition: "inline", DispositionParams: map[string]string{"filename": "Vertrag.pdf"}}
	invoice := &imap.BodyStructure{MIMEType: "application", MIMESubType: "pdf", Disposition: "attachment", DispositionParams: map[string]string{"filename": "Rechnung.pdf"}}
	named := &imap.BodyStructure{MIMEType: "application", MIMESubType: "zip", Params: map[string]string{"name": "fotos.zip"}}
	forwarded := &imap.BodyStructure{MIMEType: "message", MIMESubType: "rfc822", Disposition: "attachment",
		Parts: []*imap.BodyStructure{{MIMEType: "multipart", MIMESubType: "mixed", Parts: []*imap.BodyStructure{text, invoice}}}}
	csv := &imap.BodyStructure{MIMEType: "text", MIMESubType: "csv", Disposition: "attachment", DispositionParams: map[string]string{"filename": "umsatz.csv"}}
	multi := func(parts ...*imap.BodyStructure) *imap.BodyStructure {
		return &imap.BodyStructure{MIMEType: "multipart", MIMESubType: "mixed", Parts: parts}
	}
	for _, c := range []struct {
		name string
		bs   *imap.BodyStructure
		want int
	}{
		{"plain text alone", text, 0},
		{"a newsletter with its pictures", multi(&imap.BodyStructure{MIMEType: "multipart", MIMESubType: "related", Parts: []*imap.BodyStructure{html, logo, inline}}), 0},
		{"an invoice attached", multi(text, invoice), 1},
		{"a file named, no disposition", multi(text, named), 1},
		{"a mail forwarded with its own attachment: one", multi(text, forwarded), 1},
		{"a CSV attached, text but a file", multi(text, csv, invoice), 2},
		{"a PDF inline, as Apple Mail sends it", multi(text, applePDF), 1},
	} {
		if got := AttachmentsIn(c.bs); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
