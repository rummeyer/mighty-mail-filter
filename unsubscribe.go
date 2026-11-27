package main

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
	"strings"
	"syscall"
	"time"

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
	BodyPartName: imap.BodyPartName{Specifier: imap.HeaderSpecifier, Fields: []string{"List-Unsubscribe", "List-Unsubscribe-Post"}},
	Peek:         true,
}

// oneClick is the link a mail can be unsubscribed from in one click, from its headers; "" if none.
func oneClick(raw []byte) string {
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

// oneClicks reads the one-click links of mails in the folder selected, by UID: those without none.
func oneClicks(c *client.Client, uids []uint32) (map[uint32]string, error) {
	out := map[uint32]string{}
	if len(uids) == 0 {
		return out, nil
	}
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	ch := make(chan *imap.Message, len(uids))
	if err := c.UidFetch(set, []imap.FetchItem{imap.FetchUid, listSection.FetchItem()}, ch); err != nil {
		return nil, err
	}
	for msg := range ch {
		if link := oneClick(listHeader(msg)); link != "" {
			out[msg.Uid] = link
		}
	}
	return out, nil
}

// publicOnly refuses to connect anywhere but the internet: a link in a mail must not reach the
// router, the NAS or this machine.
func publicOnly(_, address string, _ syscall.RawConn) error {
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
var unsubscribeClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

// postOneClick leaves the list: the POST RFC 8058 asks for.
func postOneClick(ctx context.Context, link string) error {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" {
		return errors.New("not an https link")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, link, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "mighty-mail-filter/"+version)
	res, err := unsubscribeClient.Do(req)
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
