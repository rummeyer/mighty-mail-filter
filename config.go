package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// The settings: the mailboxes, the AI's key and model, how often and how far back the mail is
// read, and what happens on its own. Kept in config.yaml beside the binary, readable by its owner
// only: it holds the mailboxes' passwords and the API key. The page never gets them back.

// defaultModel is the Claude model asked unless the settings name another.
const defaultModel = "claude-haiku-5-5"

// Config is config.yaml.
type Config struct {
	Web       WebConfig     `yaml:"web"`
	Users     []User        `yaml:"users,omitempty"`
	Anthropic AIConfig      `yaml:"anthropic"`
	Accounts  []Account     `yaml:"accounts"`
	Scan      ScanConfig    `yaml:"scan"`
	Spam      SpamConfig    `yaml:"spam"`
	Coupons   CouponConfig  `yaml:"coupons"`
	Bulk      BulkConfig    `yaml:"bulk"`
	Lists     ListConfig    `yaml:"lists"`
	Cleanup   CleanupConfig `yaml:"cleanup"`
	Report    ReportConfig  `yaml:"report,omitempty"`
}

// WebConfig is where the page is served, and its password's bcrypt hash: without one, the page
// answers the home network only.
type WebConfig struct {
	Listen string `yaml:"listen"`
	// Password is the one page password of before users: read, and made an admin's.
	Password string `yaml:"password,omitempty"`
}

// AIConfig is the Anthropic API: the key, from console.anthropic.com, and the model.
type AIConfig struct {
	APIKey string `yaml:"api_key,omitempty"`
	Model  string `yaml:"model,omitempty"`
	// Budget is the most the AI may cost in a month, in US dollars; 0 is defaultBudget.
	Budget float64 `yaml:"budget,omitempty"`
	// AutoSort has every new mail shown to the AI as it is read; else only when asked, on the KI tab.
	AutoSort bool `yaml:"auto_sort,omitempty"`
}

// Account is one mailbox by IMAP, and the folders read in it.
type Account struct {
	Name     string   `yaml:"name"`
	Host     string   `yaml:"host"`
	Port     int      `yaml:"port,omitempty"`
	User     string   `yaml:"user"`
	Password string   `yaml:"password,omitempty"`
	Folders  []string `yaml:"folders,omitempty"`
	// Trash and Junk: where deleted mail and spam go; found by the server's own marks if empty.
	Trash string `yaml:"trash,omitempty"`
	Junk  string `yaml:"junk,omitempty"`
	// Review: whether the mailbox gets the weekly review; not set, it does.
	Review *bool `yaml:"review,omitempty"`
}

// reviewed says whether the mailbox gets the weekly review.
func (a Account) reviewed() bool { return a.Review == nil || *a.Review }

// ScanConfig is how often the mailboxes are read, and how many days back.
type ScanConfig struct {
	Minutes int `yaml:"minutes,omitempty"`
	Days    int `yaml:"days,omitempty"`
	// All reads every mail, however old: no days back at all.
	All bool `yaml:"all,omitempty"`
}

// since is from when the mail is read; zero, all of it.
func (c *Config) since(now time.Time) time.Time {
	if c.Scan.All {
		return time.Time{}
	}
	return now.AddDate(0, 0, -c.days())
}

// SpamConfig: spam recognised is moved to the junk folder on its own, or only listed.
type SpamConfig struct {
	AutoMove bool `yaml:"auto_move,omitempty"`
}

// CleanupConfig: parcel and coupon mails older than so many months come ticked, to be deleted
// with the rest; 0 is defaultCleanupMonths.
type CleanupConfig struct {
	Months int `yaml:"months,omitempty"`
}

// defaultCleanupMonths is after how many months parcel and coupon mails come ticked.
const defaultCleanupMonths = 2

func (c *Config) cleanupMonths() int {
	if c.Cleanup.Months <= 0 {
		return defaultCleanupMonths
	}
	return c.Cleanup.Months
}

// ListConfig: whether a newsletter deleted or marked as spam by hand is unsubscribed from too —
// in one click, where it offers that — or only moved.
type ListConfig struct {
	StaySubscribed bool `yaml:"stay_subscribed,omitempty"`
}

// CouponConfig: coupons past their date are deleted on their own, or only listed.
type CouponConfig struct {
	DeleteExpired bool `yaml:"delete_expired,omitempty"`
}

// BulkConfig: automails (newsletters, advertising, notifications, order steps) older than the cleanup months deleted on
// their own — still subscribed — or only ticked.
type BulkConfig struct {
	DeleteOld bool     `yaml:"delete_old,omitempty"`
	Kinds     []string `yaml:"kinds,omitempty"` // the AI's categories that are automails; default bulkKinds
	Keep      []string `yaml:"keep,omitempty"`  // words in a subject or text that keep a mail out; default keepWords
}

// bulkKinds are the kinds of mail that are automails, unless the settings say others; those that
// may be chosen are bulkChoices.
var (
	bulkKinds   = []string{"newsletter", "shopping", "social", "notification", "order"}
	bulkChoices = []string{"newsletter", "shopping", "social", "notification", "order", "travel", "other"}
)

// keepWords are what in a subject marks a mail to keep, unless the settings say others: invoices,
// receipts, statements, contracts, documents — for the tax, the warranty, the files — bookings,
// reminders to pay, licences.
var keepWords = []string{
	"Rechnung", "Invoice", "Receipt", "Quittung", "Beleg", "Kaufbestätigung", "Abrechnung", "Kontoauszug",
	"Gutschrift", "Erstattung", "Refund", "Steuer", "Vertrag", "Contract", "Police", "Dokument", "Document",
	"Kündigung", "Zertifikat", "Certificate", "Garantie", "Warranty",
	// bookings and trips — confirmations needed months later, on the day
	"Buchung", "Booking", "Reservierung", "Reservation", "Reiseunterlagen", "Ticket", "Flight", "Boarding",
	// reminders to pay, access, licences bought
	"Mahnung", "Zahlungserinnerung", "Zugangsdaten", "Lizenz", "License", "Digital content",
}

func (c *Config) bulkKinds() []string {
	if len(c.Bulk.Kinds) == 0 {
		return bulkKinds
	}
	return c.Bulk.Kinds
}

func (c *Config) keepWords() []string {
	if len(c.Bulk.Keep) == 0 {
		return keepWords
	}
	return c.Bulk.Keep
}

// isBulk says whether a mail is an automail: sent by a machine, read once — of a kind chosen
// (newsletter, advertising, notification, a step of an order …), and its subject and the
// beginning of its text naming nothing to keep, in any case. Coupons and parcels have their own lists; spam is spam.
func (c *Config) isBulk(m *Mail) bool {
	return c.mayBeBulk(m) && !c.keeps(m)
}

// keeps says whether a mail is to be kept, never cleared away with the automails, coupons or
// parcels: the AI took it to be too important to delete, or its subject or the beginning of its
// text has a keep-word — a booking may name itself in either — in any case.
func (c *Config) keeps(m *Mail) bool {
	if m.Keep != "" {
		return true
	}
	text := strings.ToLower(m.Subject + "\n" + m.Snippet)
	for _, w := range c.keepWords() {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// mayBeBulk says whether a mail is of a kind that makes automails — before what it says is
// looked at.
func (c *Config) mayBeBulk(m *Mail) bool {
	// Not sorted by the AI: a mail that came by a mailing list is a newsletter all the same.
	kind := m.Category
	if kind == "" && m.Listed {
		kind = "newsletter"
	}
	return !m.Coupon && m.Shipment == "" && !m.IsSpam() && slices.Contains(c.bulkKinds(), kind)
}

// ownDomains are the domains of the mailboxes read, from their users: their mail is one's own.
func (c *Config) ownDomains() []string {
	var out []string
	for _, a := range c.Accounts {
		if at := strings.LastIndex(a.User, "@"); at >= 0 {
			if d := strings.ToLower(strings.TrimSpace(a.User[at+1:])); d != "" && !openDomains[d] && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

func (a Account) port() int {
	if a.Port == 0 {
		return 993
	}
	return a.Port
}

// folders are the folders read: INBOX if none are named.
func (a Account) folders() []string {
	if len(a.Folders) == 0 {
		return []string{"INBOX"}
	}
	return a.Folders
}

func (c *Config) budget() float64 {
	if c.Anthropic.Budget <= 0 {
		return defaultBudget
	}
	return c.Anthropic.Budget
}

func (c *Config) model() string {
	if c.Anthropic.Model == "" {
		return defaultModel
	}
	return c.Anthropic.Model
}

// apiKey is the settings' key, or else ANTHROPIC_API_KEY.
func (c *Config) apiKey() string {
	if c.Anthropic.APIKey != "" {
		return c.Anthropic.APIKey
	}
	return os.Getenv("ANTHROPIC_API_KEY")
}

func (c *Config) minutes() int {
	if c.Scan.Minutes <= 0 {
		return 15
	}
	return c.Scan.Minutes
}

func (c *Config) days() int {
	if c.Scan.Days <= 0 {
		return 90
	}
	return c.Scan.Days
}

func (c *Config) account(name string) (Account, bool) {
	for _, a := range c.Accounts {
		if a.Name == name {
			return a, true
		}
	}
	return Account{}, false
}

// check says what is wrong with the settings, if anything.
func (c *Config) check() error {
	seen := map[string]bool{}
	for i, a := range c.Accounts {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			return fmt.Errorf("account %d: no name", i+1)
		}
		if strings.ContainsAny(name, "/|") {
			return fmt.Errorf("account %q: no / or | in the name", name)
		}
		if seen[name] {
			return fmt.Errorf("account %q twice", name)
		}
		seen[name] = true
		if a.Host == "" || a.User == "" {
			return fmt.Errorf("account %q: server and user needed", name)
		}
	}
	return nil
}

// configFile is config.yaml, read and written one at a time.
type configFile struct {
	mu   sync.Mutex
	path string
}

func (f *configFile) dir() string { return filepath.Dir(f.path) }

func (f *configFile) read() (*Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return readConfig(f.path)
}

func readConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{Web: WebConfig{Listen: ":8596"}}, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Web.Listen == "" {
		cfg.Web.Listen = ":8596"
	}
	cfg.moveLegacyPassword()
	return &cfg, nil
}

// change reads the settings, changes them and writes them back, all or nothing.
func (f *configFile) change(fn func(*Config) error) error {
	return f.changeThen(fn, nil)
}

// holding runs fn with the settings as they are, none changing them meanwhile.
func (f *configFile) holding(fn func(*Config)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := readConfig(f.path)
	if err != nil {
		return err
	}
	fn(cfg)
	return nil
}

// changeThen changes the settings as change does, and once they are written runs then (if not
// nil), before anyone reads them anew.
func (f *configFile) changeThen(fn func(*Config) error, then func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := readConfig(f.path)
	if err != nil {
		return err
	}
	if err := fn(cfg); err != nil {
		return err
	}
	if err := cfg.check(); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := writeFile(f.path, data); err != nil {
		return err
	}
	if then != nil {
		then()
	}
	return nil
}

// writeFile writes a file whole or not at all, for its owner only.
func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
