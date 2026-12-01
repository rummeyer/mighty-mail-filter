package mailbox

import (
	"strings"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-imap/responses"
)

// How full the mailbox is, as the server says by its QUOTA extension (RFC 2087): the storage
// used and allowed, for the inbox's quota root. A server without it says nothing of it.

// Quota is the storage a mailbox uses and may use, in bytes; Limit 0: none said.
type Quota struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
}

// getQuotaRoot is the GETQUOTAROOT command.
type getQuotaRoot struct{ mailbox string }

func (q getQuotaRoot) Command() *imap.Command {
	return &imap.Command{Name: "GETQUOTAROOT", Arguments: []interface{}{imap.FormatMailboxName(q.mailbox)}}
}

// quotaHandler reads the QUOTA answers: the STORAGE resource of each root, the fullest kept.
type quotaHandler struct{ q *Quota }

func (h quotaHandler) Handle(resp imap.Resp) error {
	data, ok := resp.(*imap.DataResp)
	if !ok || len(data.Fields) == 0 {
		return responses.ErrUnhandled
	}
	name, _ := imap.ParseString(data.Fields[0])
	switch strings.ToUpper(name) {
	case "QUOTAROOT":
		return nil
	case "QUOTA":
	default:
		return responses.ErrUnhandled
	}
	if len(data.Fields) < 3 {
		return nil
	}
	list, _ := data.Fields[2].([]interface{})
	for i := 0; i+2 < len(list); i += 3 {
		res, _ := imap.ParseString(list[i])
		if !strings.EqualFold(res, "STORAGE") {
			continue
		}
		used, err1 := imap.ParseNumber(list[i+1])
		limit, err2 := imap.ParseNumber(list[i+2])
		if err1 != nil || err2 != nil {
			continue
		}
		// In units of 1024 bytes.
		if q := (Quota{Used: int64(used) * 1024, Limit: int64(limit) * 1024}); h.q.Limit == 0 || q.Used*h.q.Limit > h.q.Used*q.Limit {
			*h.q = q
		}
	}
	return nil
}

// quotaOf is how full the mailbox is, nil when the server does not say.
func quotaOf(c *client.Client) *Quota {
	if ok, _ := c.Support("QUOTA"); !ok {
		return nil
	}
	q := &Quota{}
	if st, err := c.Execute(getQuotaRoot{"INBOX"}, quotaHandler{q}); err != nil || st.Err() != nil || q.Limit == 0 {
		return nil
	}
	return q
}
