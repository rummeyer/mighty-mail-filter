package mailbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
)

// Leaving a mailing list, as the mail offers it: in one click (RFC 8058) — a POST to the https
// link in List-Unsubscribe, where List-Unsubscribe-Post says One-Click. Bulk senders have to offer
// it since 2024, and it is made for a program to use: nothing is opened, no page shown, nothing
// confirmed but the leaving. A mail offering only a link to open, or a mail to send, is left
// alone: opening a link in spam tells its sender the address is read.

// listSection is the part of a mail read for it: the two headers only.
var listSection = &imap.BodySectionName{
	BodyPartName: imap.BodyPartName{Specifier: imap.HeaderSpecifier, Fields: []string{"List-Unsubscribe", "List-Unsubscribe-Post", "List-Id", "Authentication-Results", "Message-ID"}},
	Peek:         true,
}

// oneClick is the link a mail can be unsubscribed from in one click, from its headers; "" if none.
func OneClick(raw []byte) string {
	msg, err := mail.ReadMessage(io.MultiReader(bytes.NewReader(raw), strings.NewReader("\r\n\r\n")))
	if err != nil {
		return ""
	}
	if !strings.Contains(strings.ToLower(msg.Header.Get("List-Unsubscribe-Post")), "list-unsubscribe=one-click") {
		return ""
	}
	for _, part := range strings.Split(msg.Header.Get("List-Unsubscribe"), ",") {
		link := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(part), "<"), ">")
		if u, err := url.Parse(link); err == nil && u.Scheme == "https" && u.Host != "" {
			return link
		}
	}
	return ""
}

// listed says from its headers whether a mail came by a mailing list: it names one, or how to
// leave it, in whatever way.
func Listed(raw []byte) bool {
	msg, err := mail.ReadMessage(io.MultiReader(bytes.NewReader(raw), strings.NewReader("\r\n\r\n")))
	if err != nil {
		return false
	}
	return strings.TrimSpace(msg.Header.Get("List-Unsubscribe")) != "" || strings.TrimSpace(msg.Header.Get("List-Id")) != ""
}

// listInfo is what a mail's headers read here say: its one-click link, whether it came by a
// list, and the domains its provider found it signed by.
type listInfo struct {
	Link   string
	listed bool
	signed []string
	head   store.HeadInfo
	size   uint32
}

// dkimPass finds "dkim=pass … header.d=domain" in a result.
var dkimPass = regexp.MustCompile(`(?i)dkim=pass[^;]*?header\.d="?([a-z0-9.-]+)`)

// signedBy are the domains the provider found the mail signed by: from the topmost
// Authentication-Results only — the one the receiving provider added; any below came with the
// mail and could be made up.
func signedBy(raw []byte) []string {
	msg, err := mail.ReadMessage(io.MultiReader(bytes.NewReader(raw), strings.NewReader("\r\n\r\n")))
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range dkimPass.FindAllStringSubmatch(msg.Header.Get("Authentication-Results"), -1) {
		if d := strings.ToLower(m[1]); !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// headOf is what else the headers say: the Message-ID, and the provider's SPF and DMARC results.
func headOf(raw []byte) store.HeadInfo {
	msg, err := mail.ReadMessage(io.MultiReader(bytes.NewReader(raw), strings.NewReader("\r\n\r\n")))
	if err != nil {
		return store.HeadInfo{}
	}
	results := msg.Header.Get("Authentication-Results")
	return store.HeadInfo{
		MessageID: strings.TrimSpace(msg.Header.Get("Message-ID")),
		Spf:       store.AuthResult(results, store.ReSPF),
		Dmarc:     store.AuthResult(results, store.ReDMARC),
	}
}

// listHeader is the headers' text in a fetched message, if it has them.
func listHeader(msg *imap.Message) []byte {
	for section, lit := range msg.Body {
		if section == nil || lit == nil || section.Specifier != imap.HeaderSpecifier {
			continue
		}
		raw, _ := io.ReadAll(lit)
		return raw
	}
	return nil
}

// oneClicks reads the list headers of mails in the folder selected, by UID.
func OneClicks(c *client.Client, uids []uint32) (map[uint32]listInfo, error) {
	out := map[uint32]listInfo{}
	if len(uids) == 0 {
		return out, nil
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	ch := make(chan *imap.Message, len(uids))
	if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, imap.FetchRFC822Size, listSection.FetchItem()}, ch); err != nil {
		return nil, err
	}
	for msg := range ch {
		raw := listHeader(msg)
		out[msg.Uid] = listInfo{Link: OneClick(raw), listed: Listed(raw), signed: signedBy(raw), head: headOf(raw), size: msg.Size}
	}
	return out, nil
}

// publicOnly refuses to connect anywhere but the internet: a link in a mail must not reach the
// router, the NAS or this machine.
func PublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("%s is not on the internet", host)
	}
	return nil
}

// unsubscribeClient posts the one clicks: to the internet only, not following redirects.
var UnsubscribeClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, Control: PublicOnly}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

// postOneClick leaves the list: the POST RFC 8058 asks for.
func PostOneClick(ctx context.Context, link string) error {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" {
		return errors.New("not an https link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, link, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "mighty-mail-filter/"+config.Version)
	res, err := UnsubscribeClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return nil
}
