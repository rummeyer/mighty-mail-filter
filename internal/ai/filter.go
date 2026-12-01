package ai

import (
	"strings"
	"time"

	"mighty-mail-filter/internal/store"
)

// admits says whether a mail is within the plan's fixed fields.
func (p Plan) Admits(m *store.Mail, now time.Time) bool {
	if len(p.Accounts) > 0 && !containsFold(p.Accounts, m.Account) {
		return false
	}
	if len(p.Folders) > 0 && !containsFold(p.Folders, m.Folder) {
		return false
	}
	if d, err := time.ParseInLocation("2006-01-02", p.Since, time.Local); err == nil && m.Date.Before(d) {
		return false
	}
	if d, err := time.ParseInLocation("2006-01-02", p.Before, time.Local); err == nil && !m.Date.Before(d) {
		return false
	}
	if p.From != "" && !strings.Contains(strings.ToLower(m.From+" "+m.FromAddr), strings.ToLower(p.From)) {
		return false
	}
	if p.Subject != "" && !strings.Contains(strings.ToLower(m.Subject), strings.ToLower(p.Subject)) {
		return false
	}
	if len(p.Categories) > 0 && !(m.Classified && containsFold(p.Categories, m.Category)) {
		return false
	}
	switch p.Spam {
	case "yes":
		if !m.IsSpam() {
			return false
		}
	case "no":
		if m.IsSpam() {
			return false
		}
	}
	switch p.Coupon {
	case "yes":
		if !m.Coupon {
			return false
		}
	case "expired":
		if !m.Expired(now) {
			return false
		}
	case "no":
		if m.Coupon {
			return false
		}
	}
	return true
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), s) {
			return true
		}
	}
	return false
}
