package mailbox

import (
	"testing"

	"github.com/emersion/go-imap"
)

func TestQuotaHandler(t *testing.T) {
	q := &Quota{}
	h := quotaHandler{q}
	if err := h.Handle(&imap.DataResp{Fields: []interface{}{"QUOTAROOT", "INBOX", ""}}); err != nil {
		t.Fatal(err)
	}
	if err := h.Handle(&imap.DataResp{Fields: []interface{}{"QUOTA", "", []interface{}{"MESSAGE", "12", "1000", "STORAGE", "3355443", "10485760"}}}); err != nil {
		t.Fatal(err)
	}
	if q.Used != 3355443*1024 || q.Limit != 10485760*1024 {
		t.Errorf("%+v", *q)
	}
	if err := h.Handle(&imap.DataResp{Fields: []interface{}{"EXISTS"}}); err == nil {
		t.Error("other answers taken")
	}
}
