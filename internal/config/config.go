package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"mighty-mail-filter/internal/store"

	"gopkg.in/yaml.v3"
)

// The settings: the mailboxes, the AI's key and model, how often and how far back the mail is
// read, and what happens on its own. Kept in config.yaml beside the binary, readable by its owner
// only: it holds the mailboxes' passwords and the API key. The page never gets them back.

// defaultModel is the Claude model asked unless the settings name another.
const DefaultModel = "claude-haiku-5-5"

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
	Parcels   ParcelConfig  `yaml:"parcels,omitempty"`
	Codes     CodeConfig    `yaml:"codes,omitempty"`
	Lists     ListConfig    `yaml:"lists"`
	Cleanup   CleanupConfig `yaml:"cleanup"`
	Report    ReportConfig  `yaml:"report,omitempty"`
	Backup    BackupConfig  `yaml:"backup,omitempty"`
	Digest    DigestConfig  `yaml:"digest,omitempty"`
}

// WebConfig is where the page is served, and its password's bcrypt hash: without one, the page
// answers the home network only.
type WebConfig struct {
	Listen string `yaml:"listen"`
	// Password is the one page password of before users: read, and made an admin's.
	Password string `yaml:"password,omitempty"`
	// Outside says the page answers from outside the home network too — behind a proxy with
	// HTTPS; then only users with 2FA log in from there. Off: the home network only.
	Outside bool `yaml:"outside,omitempty"`
	// ProxyToken is what a reverse proxy outside the home network's addresses — Caddy in Docker,
	// say — sends in X-Proxy-Token to have its X-Forwarded-For believed. Empty: none such.
	ProxyToken string `yaml:"proxyToken,omitempty"`
}

// AIConfig is the Anthropic API: the key, from console.anthropic.com, and the model.
type AIConfig struct {
	// Provider is who answers: anthropic (the default), openai, openrouter or huggingface.
	Provider string `yaml:"provider,omitempty"`
	APIKey   string `yaml:"api_key,omitempty"` // Anthropic's
	// Keys are the other providers' keys, by provider: each kept, switching back and forth.
	Keys  map[string]string `yaml:"keys,omitempty"`
	Model string            `yaml:"model,omitempty"`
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
	// Digest: whether it gets the daily digest, when that is on; nil: yes.
	Digest *bool `yaml:"digest,omitempty"`
}

// reviewed says whether the mailbox gets the weekly review.
func (a Account) Reviewed() bool { return a.Review == nil || *a.Review }

// Digested says whether the mailbox gets the daily digest, when that is on.
func (a Account) Digested() bool { return a.Digest == nil || *a.Digest }

// ScanConfig is how often the mailboxes are read, and how many days back.
type ScanConfig struct {
	Minutes int `yaml:"minutes,omitempty"`
	Days    int `yaml:"days,omitempty"`
	// All reads every mail, however old: no days back at all.
	All bool `yaml:"all,omitempty"`
}

// since is from when the mail is read; zero, all of it.
func (c *Config) Since(now time.Time) time.Time {
	if c.Scan.All {
		return time.Time{}
	}
	return now.AddDate(0, 0, -c.Days())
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

func (c *Config) CleanupMonths() int {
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

// ParcelConfig: a parcel keeps its newest mail; the ones of its way before — ordered, sent,
// announced, out for delivery — go to the trash on their own as the next comes, unless KeepAll.
type ParcelConfig struct {
	KeepAll bool `yaml:"keep_all,omitempty"`
}

// CodeConfig: the mails of verification and one-time codes go to the trash on their own once read
// and an hour old, unless KeepAll.
type CodeConfig struct {
	KeepAll bool `yaml:"keep_all,omitempty"`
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
	BulkKinds   = []string{"newsletter", "shopping", "social", "notification", "order"}
	BulkChoices = []string{"newsletter", "shopping", "social", "notification", "order", "travel", "other"}
)

// keepWords are what in a subject marks a mail to keep, unless the settings say others: invoices,
// receipts, statements, contracts, documents — for the tax, the warranty, the files — bookings,
// reminders to pay, licences.
var KeepWords = []string{
	"Rechnung", "Invoice", "Receipt", "Quittung", "Beleg", "Kaufbestätigung", "Abrechnung", "Kontoauszug",
	"Gutschrift", "Erstattung", "Refund", "Steuer", "Vertrag", "Contract", "Police", "Dokument", "Document",
	"Kündigung", "Zertifikat", "Certificate", "Garantie", "Warranty",
	// bookings and trips — confirmations needed months later, on the day; appointments too, their
	// mails holding the link to move or cancel them
	"Buchung", "Booking", "Reservierung", "Reservation", "Reiseunterlagen", "Ticket", "Flight", "Boarding",
	"Termin", "Appointment",
	// reminders to pay, access, licences bought
	"Mahnung", "Zahlungserinnerung", "Zugangsdaten", "Lizenz", "License", "Digital content",
}

func (c *Config) BulkKinds() []string {
	if len(c.Bulk.Kinds) == 0 {
		return BulkKinds
	}
	return c.Bulk.Kinds
}

func (c *Config) KeepWords() []string {
	if len(c.Bulk.Keep) == 0 {
		return KeepWords
	}
	return c.Bulk.Keep
}

// isBulk says whether a mail is an automail: sent by a machine, read once — of a kind chosen
// (newsletter, advertising, notification, a step of an order …), and its subject and the
// beginning of its text naming nothing to keep, in any case. Coupons and parcels have their own lists; spam is spam.
func (c *Config) IsBulk(m *store.Mail) bool {
	return c.MayBeBulk(m) && !c.Keeps(m)
}

// keeps says whether a mail is to be kept, never cleared away with the automails, coupons or
// parcels: the AI took it to be too important to delete, or its subject or the beginning of its
// text has a keep-word — a booking may name itself in either — in any case.
func (c *Config) Keeps(m *store.Mail) bool {
	if m.Keep != "" {
		return true
	}
	text := strings.ToLower(m.Subject + "\n" + m.Snippet)
	for _, w := range c.KeepWords() {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && hasKeepWord(text, w) {
			return true
		}
	}
	return false
}

// hasKeepWord says whether text has the keep-word w: a word of three letters or fewer only as a
// word of its own — "key" not in "keys banner image", "monkey" —, a longer one inside words too,
// as German joins them: "Rechnung" in "Handyrechnung".
func hasKeepWord(text, w string) bool {
	if utf8.RuneCountInString(w) > 3 {
		return strings.Contains(text, w)
	}
	for i := 0; ; {
		j := strings.Index(text[i:], w)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(w)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !isWordRune(before) && !isWordRune(after) {
			return true
		}
		i = start + 1
	}
}

func isWordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

// mayBeBulk says whether a mail is of a kind that makes automails — before what it says is
// looked at.
func (c *Config) MayBeBulk(m *store.Mail) bool {
	// Not sorted by the AI: a mail that came by a mailing list is a newsletter all the same.
	kind := m.Category
	if kind == "" && m.Listed {
		kind = "newsletter"
	}
	return !m.Coupon && m.Shipment == "" && !m.IsSpam() && slices.Contains(c.BulkKinds(), kind)
}

// ownDomains are the domains of the mailboxes read, from their users: their mail is one's own.
func (c *Config) OwnDomains() []string {
	var out []string
	for _, a := range c.Accounts {
		if at := strings.LastIndex(a.User, "@"); at >= 0 {
			if d := strings.ToLower(strings.TrimSpace(a.User[at+1:])); d != "" && !store.OpenDomains[d] && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

func (a Account) IMAPPort() int {
	if a.Port == 0 {
		return 993
	}
	return a.Port
}

// folders are the folders read: INBOX if none are named.
func (a Account) FolderList() []string {
	if len(a.Folders) == 0 {
		return []string{"INBOX"}
	}
	return a.Folders
}

func (c *Config) Budget() float64 {
	if c.Anthropic.Budget <= 0 {
		return defaultBudget
	}
	return c.Anthropic.Budget
}

// Model is the model set, if it is one of the provider's — a Claude model with Anthropic
// only, none of Anthropic's elsewhere — else the provider's own default.
func (c *Config) Model() string {
	m, p := c.Anthropic.Model, c.Provider()
	if m == "" || (p == Anthropic) != strings.HasPrefix(m, "claude-") {
		return Providers[p].Model
	}
	return m
}

// ApiKey is the settings' key for the provider chosen, or else its environment variable.
func (c *Config) ApiKey() string {
	return c.KeyOf(c.Provider())
}

// KeyOf is the key kept for a provider, or else its environment variable.
func (c *Config) KeyOf(provider string) string {
	key := c.Anthropic.Keys[provider]
	if provider == Anthropic {
		key = c.Anthropic.APIKey
	}
	if key != "" {
		return key
	}
	return os.Getenv(Providers[provider].Env)
}

// SetKey keeps a provider's key; "" removes it.
func (c *Config) SetKey(provider, key string) {
	if provider == Anthropic {
		c.Anthropic.APIKey = key
		return
	}
	if c.Anthropic.Keys == nil {
		c.Anthropic.Keys = map[string]string{}
	}
	if key == "" {
		delete(c.Anthropic.Keys, provider)
	} else {
		c.Anthropic.Keys[provider] = key
	}
	if len(c.Anthropic.Keys) == 0 {
		c.Anthropic.Keys = nil
	}
}

// Provider is who answers: Anthropic unless another known one is set.
func (c *Config) Provider() string {
	if _, ok := Providers[c.Anthropic.Provider]; ok {
		return c.Anthropic.Provider
	}
	return Anthropic
}

// The AI providers: Anthropic by its own API, the others by the OpenAI-compatible chat
// completions API at their base URL.
const (
	Anthropic   = "anthropic"
	OpenAI      = "openai"
	OpenRouter  = "openrouter"
	HuggingFace = "huggingface"
)

// ProviderInfo is what is known of a provider: its name, where its API is, the environment
// variable its key may come from, the model used unless another is set, and some to choose from.
type ProviderInfo struct {
	Name   string   `json:"name"`
	Base   string   `json:"-"`
	Env    string   `json:"env"`
	Model  string   `json:"model"`
	Models []string `json:"models"`
}

// Providers are the providers known, by their id.
var Providers = map[string]ProviderInfo{
	Anthropic:   {Name: "Anthropic (Claude)", Env: "ANTHROPIC_API_KEY", Model: DefaultModel, Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}},
	OpenAI:      {Name: "OpenAI", Base: "https://api.openai.com/v1", Env: "OPENAI_API_KEY", Model: "gpt-5-mini", Models: []string{"gpt-5-mini", "gpt-5-nano", "gpt-4.1-mini", "gpt-4o-mini"}},
	OpenRouter:  {Name: "OpenRouter", Base: "https://openrouter.ai/api/v1", Env: "OPENROUTER_API_KEY", Model: "openai/gpt-5-mini", Models: []string{"openai/gpt-5-mini", "anthropic/claude-haiku-5-5", "google/gemini-2.5-flash", "meta-llama/llama-3.3-70b-instruct"}},
	HuggingFace: {Name: "Hugging Face", Base: "https://router.huggingface.co/v1", Env: "HF_TOKEN", Model: "openai/gpt-oss-120b", Models: []string{"openai/gpt-oss-120b", "openai/gpt-oss-20b", "meta-llama/Llama-3.3-70B-Instruct", "Qwen/Qwen2.5-72B-Instruct"}},
}

func (c *Config) Minutes() int {
	if c.Scan.Minutes <= 0 {
		return 15
	}
	return c.Scan.Minutes
}

func (c *Config) Days() int {
	if c.Scan.Days <= 0 {
		return 90
	}
	return c.Scan.Days
}

func (c *Config) Account(name string) (Account, bool) {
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
type ConfigFile struct {
	mu   sync.Mutex
	Path string
}

func (f *ConfigFile) Dir() string { return filepath.Dir(f.Path) }

func (f *ConfigFile) Read() (*Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return readConfig(f.Path)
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
func (f *ConfigFile) Change(fn func(*Config) error) error {
	return f.ChangeThen(fn, nil)
}

// holding runs fn with the settings as they are, none changing them meanwhile.
func (f *ConfigFile) Holding(fn func(*Config)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := readConfig(f.Path)
	if err != nil {
		return err
	}
	fn(cfg)
	return nil
}

// changeThen changes the settings as change does, and once they are written runs then (if not
// nil), before anyone reads them anew.
func (f *ConfigFile) ChangeThen(fn func(*Config) error, then func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cfg, err := readConfig(f.Path)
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
	if err := store.WriteFile(f.Path, data); err != nil {
		return err
	}
	if then != nil {
		then()
	}
	return nil
}

const Version = "1.10.0"

// What the AI costs, counted: each answer's tokens at its model's price, by the month, kept
// beside the settings. Past the month's budget the AI is not asked any more until the next month
// — or until the budget is raised under Settings.

// defaultBudget is the month's budget in US dollars unless the settings say another.
const defaultBudget = 5.0
