package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// What is known of the mail, kept beside the settings: each mail's header and the beginning of
// its text, and what the AI made of it — so that a question is answered without reading the
// mailboxes again. And what was learned: mails someone marked as spam or not, and their senders.

// Mail is one mail as kept: where it is, its header, its text's beginning, and what it is.
type Mail struct {
	ID          string    `json:"id"`
	Account     string    `json:"account"`
	Folder      string    `json:"folder"`
	UIDValidity uint32    `json:"uidValidity"`
	UID         uint32    `json:"uid"`
	From        string    `json:"from"`
	FromAddr    string    `json:"fromAddr"`
	To          string    `json:"to,omitempty"`
	Subject     string    `json:"subject"`
	Date        time.Time `json:"date"`
	Snippet     string    `json:"snippet"`
	Seen        bool      `json:"seen,omitempty"`
	// Flagged in the mail program (\Flagged): kept as it is — never moved to the trash or the
	// junk folder by the filter, never pre-ticked.
	Flagged bool `json:"flagged,omitempty"`

	// What the AI made of it, once it has looked.
	Classified    bool   `json:"classified,omitempty"`
	Category      string `json:"category,omitempty"`
	Spam          bool   `json:"spam,omitempty"`
	SpamWhy       string `json:"spamWhy,omitempty"`
	Coupon        bool   `json:"coupon,omitempty"`
	CouponWhat    string `json:"couponWhat,omitempty"`
	CouponExpires string `json:"couponExpires,omitempty"` // YYYY-MM-DD, "" if it does not say
	// Someone said so: spam or not, whatever the AI thinks.
	Marked string `json:"marked,omitempty"` // "spam", "ham" or ""

	// Where the mailing list it came by can be left in one click (RFC 8058), if it can; ListChecked
	// once its headers were read for it.
	Unsubscribe string `json:"unsubscribe,omitempty"`
	ListChecked bool   `json:"listChecked,omitempty"`
	// Listed: it came by a mailing list — a List-Unsubscribe or List-Id header, whatever kind: a
	// newsletter, without the AI. ListedChecked once read for it.
	Listed        bool `json:"listed,omitempty"`
	ListedChecked bool `json:"listedChecked,omitempty"`
	// Signed: the domains the provider found the mail signed by (DKIM, "dkim=pass header.d=…" in
	// its Authentication-Results) — a sender that cannot be faked. AuthChecked once read for it.
	Signed      []string `json:"signed,omitempty"`
	AuthChecked bool     `json:"authChecked,omitempty"`
	// From its headers too: its Message-ID — to find it again after a move, for undoing one —
	// its size in bytes, and what its provider's SPF and DMARC checks said ("pass", "fail" …).
	// HeadChecked once read for them.
	MessageID   string `json:"messageId,omitempty"`
	Size        uint32 `json:"size,omitempty"`
	SPF         string `json:"spf,omitempty"`
	DMARC       string `json:"dmarc,omitempty"`
	HeadChecked bool   `json:"headChecked,omitempty"`
	// Attachments is how many files it has attached — not the pictures of an HTML mail —
	// read from its MIME structure; PartsChecked once read for it.
	Attachments  int  `json:"attachments,omitempty"`
	PartsChecked bool `json:"partsChecked,omitempty"`
	// Phish says why the mail looks faked — its sender not who it claims to be — or "": spam
	// then, whatever the AI or a sender taught as wanted says, unless someone said otherwise.
	// "dmarc|domain", "named|domain named|domain", "name|name taught|domain".
	Phish string `json:"phish,omitempty"`

	// A parcel's mail: its state as the AI read it ("receipt", "transit", "delivered" …), the
	// tracking or order number tying the mails of one parcel together, carrier and what. ShipChecked
	// once the AI was asked about parcels — mails sorted before it was are asked again, once.
	Shipment     string `json:"shipment,omitempty"`
	ShipmentRef  string `json:"shipmentRef,omitempty"`
	ShipmentWhat string `json:"shipmentWhat,omitempty"`
	ShipChecked  bool   `json:"shipChecked,omitempty"`

	// A verification or one-time code's mail, as the AI read it: gone once read and an hour old.
	Code bool `json:"code,omitempty"`

	// Too important to delete as the AI read it — a booking, ticket, licence, invoice … — and why
	// in a few words; "" if not. KeepChecked once the AI was asked: automails sorted before it was
	// are asked again, once.
	Keep        string `json:"keep,omitempty"`
	KeepChecked bool   `json:"keepChecked,omitempty"`
}

// mailID is a mail's key: its mailbox, folder and IMAP UID within the folder's UIDVALIDITY.
func MailID(account, folder string, validity, uid uint32) string {
	return fmt.Sprintf("%s|%s|%d|%d", account, folder, validity, uid)
}

// folderKey is a folder's key: its mailbox and name.
func FolderKey(account, folder string) string { return account + "|" + folder }

// Expired says whether a coupon's date has passed by the given day.
func (m *Mail) Expired(today time.Time) bool {
	if !m.Coupon || m.CouponExpires == "" {
		return false
	}
	day, err := time.ParseInLocation("2006-01-02", m.CouponExpires, time.Local)
	if err != nil {
		return false
	}
	return today.After(day.AddDate(0, 0, 1).Add(-time.Nanosecond))
}

// IsSpam is spam as someone marked it, else as the AI saw it — shown the provider's checks and
// the header check — else, not yet sorted, as the header check took it: faked.
func (m *Mail) IsSpam() bool {
	switch m.Marked {
	case "spam":
		return true
	case "ham":
		return false
	}
	return m.Spam || (m.Phish != "" && !m.Classified)
}

// folderState is how far a folder was read: its UIDVALIDITY, and when.
type FolderState struct {
	UIDValidity uint32    `json:"uidValidity"`
	Synced      time.Time `json:"synced"`
}

// Example is a mail someone marked: what the AI is shown to learn from.
type Example struct {
	From    string    `json:"from"`
	Subject string    `json:"subject"`
	Snippet string    `json:"snippet"`
	At      time.Time `json:"at"`
}

// Learned is what someone taught: mails as spam or not, and senders always one or the other.
type Learned struct {
	Spam    []Example         `json:"spam"`
	Ham     []Example         `json:"ham"`
	Senders map[string]string `json:"senders"` // address → "spam" or "ham"
	// The lists left, the latest last: to look up, not shown to the AI.
	Unsubscribed []Left `json:"unsubscribed,omitempty"`
	// Own are the domains of the mailboxes read: their mail is wanted when signed by them — not
	// kept on disk, taken from the settings.
	Own []string `json:"own,omitempty"`
}

// Left is a list left, or tried to: the sender, when, and what went wrong if it did.
type Left struct {
	From  string    `json:"from"`
	Addr  string    `json:"addr"`
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
}

// maxLeft is how many lists left are kept to look up.
const maxLeft = 200

// maxExamples is how many marked mails of each kind the AI is shown: the latest.
const maxExamples = 40

// Store is the mail known and what was learned, written to disk on every change.
type Store struct {
	own []string // the domains of the mailboxes read

	carry map[string]carried // mails the filter moved, how they were sorted, by moveKey

	gone     map[string]goneMail // mails gone from a folder, by moveKey
	movedOut int                 // mails taken out of the junk folder by hand, not logged yet
	movedIn  int                 // mails put into it by hand, not logged yet
	// junkedByHand are the mails put into the junk folder by hand, not handed on yet: their lists
	// left, as the button Spam leaves them.
	junkedByHand []Mail

	mu      sync.Mutex
	dir     string
	mails   map[string]*Mail
	folders map[string]FolderState
	learned Learned
	saved   time.Time // when the index was last written
}

type indexFile struct {
	Mails   []*Mail                `json:"mails"`
	Folders map[string]FolderState `json:"folders"`
	Carried map[string]carried     `json:"carried,omitempty"`
}

// carried is how a mail the filter moved itself was sorted, kept until it is read in its new
// folder, by its moveKey — so that it is not shown to the AI, and paid for, a second time.
type carried struct {
	Mail Mail      `json:"mail"`
	At   time.Time `json:"at"`
}

// carryDays is how long a mail moved is waited for in its new folder.
const carryDays = 7

func (s *Store) indexPath() string   { return filepath.Join(s.dir, "mighty-mail-filter-index.json") }
func (s *Store) learnedPath() string { return filepath.Join(s.dir, "mighty-mail-filter-learned.json") }

// openStore reads what was kept in dir; nothing yet is an empty store.
func OpenStore(dir string) (*Store, error) {
	s := &Store{dir: dir, mails: map[string]*Mail{}, folders: map[string]FolderState{}, learned: Learned{Senders: map[string]string{}}}
	var idx indexFile
	if err := ReadJSON(s.indexPath(), &idx); err != nil {
		return nil, err
	}
	for _, m := range idx.Mails {
		s.mails[m.ID] = m
	}
	if idx.Folders != nil {
		s.folders = idx.Folders
	}
	s.carry = idx.Carried
	if s.carry == nil {
		s.carry = map[string]carried{}
	}
	if err := ReadJSON(s.learnedPath(), &s.learned); err != nil {
		return nil, err
	}
	if s.learned.Senders == nil {
		s.learned.Senders = map[string]string{}
	}
	if s.relearn() > 0 {
		if err := s.saveIndex(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// readJSON reads a file into v; a file not there yet is no error, v stays as it was.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// writeJSON writes v to a file, whole or not at all (a new file, then renamed).
func WriteJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFile(path, data)
}

// saveIndex writes the mail known; called with mu held.
func (s *Store) saveIndex() error {
	for k, c := range s.carry {
		if time.Since(c.At) > carryDays*24*time.Hour {
			delete(s.carry, k)
		}
	}
	idx := indexFile{Folders: s.folders, Carried: s.carry}
	for _, m := range s.mails {
		idx.Mails = append(idx.Mails, m)
	}
	sort.Slice(idx.Mails, func(i, j int) bool { return idx.Mails[i].ID < idx.Mails[j].ID })
	return WriteJSON(s.indexPath(), idx)
}

// Save writes the mail known.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = time.Now()
	return s.saveIndex()
}

// saveEvery is how often a long read or sort writes what it has so far: the whole file each
// time, ten years of mail some megabytes — not after every few mails, on a Pi's SD card.
const saveEvery = 15 * time.Second

// SaveSoon writes the mail known if it was not written for a while: during a long read or sort,
// so that a restart loses little. The end of the read or sort saves for good.
func (s *Store) SaveSoon() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.saved) < saveEvery {
		return nil
	}
	s.saved = time.Now()
	return s.saveIndex()
}

// Fingerprint changes whenever something a list shows does: a mail come or gone, moved, sorted,
// marked, flagged; a sender taught, an example, a list left. Open pages ask for it to know when
// to read their lists anew. The mails' order does not matter to it.
func (s *Store) Fingerprint() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sum uint64
	for _, m := range s.mails {
		h := fnv.New64a()
		fmt.Fprintf(h, "%s|%s|%s|%t|%t|%s|%t|%s|%s|%t|%s", m.ID, m.Folder, m.Marked, m.Spam, m.Classified,
			m.Category, m.Coupon, m.CouponExpires, m.Shipment, m.Flagged, m.Keep)
		sum += h.Sum64()
	}
	l := s.learned
	return fmt.Sprintf("%x-%d-%d-%d-%d-%d", sum, len(s.mails), len(l.Senders), len(l.Spam), len(l.Ham), len(l.Unsubscribed))
}

// SetFolder notes a folder read. A new UIDVALIDITY drops what was known of it: its UIDs mean
// other mails now.
func (s *Store) SetFolder(account, folder string, st FolderState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := FolderKey(account, folder)
	if old, ok := s.folders[key]; ok && old.UIDValidity != st.UIDValidity {
		for id, m := range s.mails {
			if m.Account == account && m.Folder == folder {
				delete(s.mails, id)
			}
		}
	}
	s.folders[key] = st
}

// UIDs are the UIDs known in a folder.
func (s *Store) UIDs(account, folder string) map[uint32]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uint32]bool{}
	for _, m := range s.mails {
		if m.Account == account && m.Folder == folder {
			out[m.UID] = true
		}
	}
	return out
}

// Keep drops the mails of a folder no longer there. Only those the search could have found: a
// mail older than `since` (zero: none) was not looked for, not deleted — it stays known, sorted,
// so that reading further back again finds nothing new. A day's grace for the server's dates.
func (s *Store) Keep(account, folder string, uids map[uint32]bool, since time.Time) []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	var gone []Mail
	for id, m := range s.mails {
		if !since.IsZero() && m.Date.Before(since.AddDate(0, 0, 2)) {
			continue
		}
		if m.Account == account && m.Folder == folder && !uids[m.UID] {
			gone = append(gone, *m)
			delete(s.mails, id)
		}
	}
	return gone
}

// noteMoved counts mails moved by hand, for the log; TakeMoved says how many since it was last
// asked: out of the junk folder, into it.
func (s *Store) NoteMoved(out, in int) {
	s.mu.Lock()
	s.movedOut += out
	s.movedIn += in
	s.mu.Unlock()
}

func (s *Store) TakeMoved() (out, in int, junked []Mail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, in, junked = s.movedOut, s.movedIn, s.junkedByHand
	s.movedOut, s.movedIn, s.junkedByHand = 0, 0, nil
	return out, in, junked
}

// moveKey is what a mail keeps when it is moved to another folder: sender, subject, date.
func moveKey(m Mail) string {
	return strings.ToLower(m.FromAddr) + "|" + m.Subject + "|" + fmt.Sprint(m.Date.Unix())
}

// Moved learns from mails moved by hand, in a mail program, between the junk folder and the
// others: gone from one, come up in another. Out of the junk folder, a mail is not spam; into it,
// it is — and its sender too, from then on. Mails gone are remembered a day, for a move seen
// over two fetches. The filter's own moves are not among them: it forgets a mail it moves.
// It says how many were taken out of the junk folder, and how many put into it.
func (s *Store) Moved(leftJunk, leftOther, intoJunk, intoOther []Mail) (out, in int, err error) {
	s.mu.Lock()
	now := time.Now()
	if s.gone == nil {
		s.gone = map[string]goneMail{}
	}
	for k, g := range s.gone {
		if now.Sub(g.at) > 24*time.Hour {
			delete(s.gone, k)
		}
	}
	for _, m := range leftJunk {
		s.gone[moveKey(m)] = goneMail{at: now, junk: true}
	}
	for _, m := range leftOther {
		s.gone[moveKey(m)] = goneMail{at: now}
	}
	match := func(arrived []Mail, fromJunk bool) []Mail {
		var found []Mail
		for _, m := range arrived {
			if g, ok := s.gone[moveKey(m)]; ok && g.junk == fromJunk {
				delete(s.gone, moveKey(m))
				found = append(found, m)
			}
		}
		return found
	}
	rescued, junked := match(intoOther, true), match(intoJunk, false)
	s.junkedByHand = append(s.junkedByHand, junked...)
	s.mu.Unlock()
	if err := s.TeachAll(rescued, false); err != nil {
		return 0, 0, err
	}
	return len(rescued), len(junked), s.TeachAll(junked, true)
}

// goneMail is a mail gone from a folder: when, and whether from the junk folder.
type goneMail struct {
	at   time.Time
	junk bool
}

// Forget drops what was known of folders no longer read, and of mailboxes gone.
func (s *Store) Forget(read map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, m := range s.mails {
		if !read[FolderKey(m.Account, m.Folder)] {
			delete(s.mails, id)
		}
	}
	for key := range s.folders {
		if !read[key] {
			delete(s.folders, key)
		}
	}
}

// Rename moves what is known of a mailbox to its new name: its mails — their IDs made of it —
// how they were sorted, and its folders. Renamed in the settings, a mailbox is the same one:
// its mails are not new, nor sorted again.
func (s *Store) Rename(old, name string) {
	if old == "" || old == name {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, m := range s.mails {
		if m.Account != old {
			continue
		}
		delete(s.mails, id)
		m.Account = name
		m.ID = MailID(name, m.Folder, m.UIDValidity, m.UID)
		s.mails[m.ID] = m
	}
	for key, st := range s.folders {
		if rest, ok := strings.CutPrefix(key, old+"|"); ok {
			delete(s.folders, key)
			s.folders[FolderKey(name, rest)] = st
		}
	}
	_ = s.saveIndex()
}

// Add keeps mails read.
func (s *Store) Add(mails []*Mail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// What was taught of a sender holds for a new mail at once, before the AI sees it — or if
	// it never does.
	j := s.learned.judge()
	for _, m := range mails {
		// Moved by the filter itself: sorted as it was, not shown to the AI again.
		if c, ok := s.carry[moveKey(*m)]; ok && !m.Classified {
			keepSorting(m, c.Mail)
			delete(s.carry, moveKey(*m))
		}
		if m.HeadChecked {
			m.Phish = j.phish(*m)
		}
		if m.Marked == "" {
			m.Marked = j.verdict(*m)
		}
		s.mails[m.ID] = m
	}
}

// ForgetRule forgets a sender, domain or name taught, and what it marked: the mails it fits that
// carry its mark lose it, other rules and the AI deciding again. It says how many lost it.
func (s *Store) ForgetRule(key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was, ok := s.learned.Senders[key]
	if !ok {
		return 0, nil
	}
	delete(s.learned.Senders, key)
	s.rephish()
	n := 0
	for _, m := range s.mails {
		if Matches(key, *m) && m.Marked == was {
			m.Marked = ""
			n++
		}
	}
	s.relearn()
	if err := s.saveIndex(); err != nil {
		return 0, err
	}
	return n, WriteJSON(s.learnedPath(), s.learned)
}

// SetFlagged notes which mails of a folder are flagged, as the server says now.
func (s *Store) SetFlagged(account, folder string, uids []uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	on := map[uint32]bool{}
	for _, u := range uids {
		on[u] = true
	}
	for _, m := range s.mails {
		if m.Account == account && m.Folder == folder {
			m.Flagged = on[m.UID]
		}
	}
}

// SetUnseen notes which mails of a folder are unread, as the server says now.
func (s *Store) SetUnseen(account, folder string, uids []uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unseen := map[uint32]bool{}
	for _, u := range uids {
		unseen[u] = true
	}
	for _, m := range s.mails {
		if m.Account == account && m.Folder == folder {
			m.Seen = !unseen[m.UID]
		}
	}
}

// MarkOnly marks mails spam or not, these mails only: nothing learned of their senders.
func (s *Store) MarkOnly(ids []string, mark string) error {
	if len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if m, ok := s.mails[id]; ok {
			m.Marked = mark
		}
	}
	return s.saveIndex()
}

// MovedAway drops mails the filter itself moved to another folder, keeping how each was sorted
// for when it is read there.
func (s *Store) MovedAway(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.carry == nil {
		s.carry = map[string]carried{}
	}
	now := time.Now()
	for _, id := range ids {
		if m, ok := s.mails[id]; ok {
			if m.Classified {
				s.carry[moveKey(*m)] = carried{Mail: *m, At: now}
			}
			delete(s.mails, id)
		}
	}
}

// keepSorting gives a mail read anew what was made of it before: the AI's verdict, and what
// someone said.
func keepSorting(m *Mail, was Mail) {
	m.Classified, m.Category, m.Spam, m.SpamWhy = was.Classified, was.Category, was.Spam, was.SpamWhy
	m.Coupon, m.CouponWhat, m.CouponExpires = was.Coupon, was.CouponWhat, was.CouponExpires
	m.Shipment, m.ShipmentRef, m.ShipmentWhat, m.ShipChecked = was.Shipment, was.ShipmentRef, was.ShipmentWhat, was.ShipChecked
	m.Keep, m.KeepChecked = was.Keep, was.KeepChecked
	if m.Marked == "" {
		m.Marked = was.Marked
	}
}

// Get is a copy of the mail with the ID, if known.
func (s *Store) Get(id string) (Mail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.mails[id]
	if !ok {
		return Mail{}, false
	}
	return *m, true
}

// Update changes a mail known, if it still is.
func (s *Store) Update(id string, fn func(*Mail)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.mails[id]; ok {
		fn(m)
	}
}

// All are copies of the mails for which keep says yes, the newest first.
func (s *Store) All(keep func(*Mail) bool) []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Mail
	for _, m := range s.mails {
		if keep == nil || keep(m) {
			out = append(out, *m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Count is how many mails are known, and how many the AI has looked at.
func (s *Store) Count() (all, classified int, byAccount map[string][2]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	byAccount = map[string][2]int{}
	for _, m := range s.mails {
		all++
		c := byAccount[m.Account]
		c[0]++
		if m.Classified {
			classified++
			c[1]++
		}
		byAccount[m.Account] = c
	}
	return
}

// Learned is a copy of what was taught.
func (s *Store) Learned() Learned {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := Learned{Spam: append([]Example(nil), s.learned.Spam...), Ham: append([]Example(nil), s.learned.Ham...), Senders: map[string]string{},
		Unsubscribed: append([]Left(nil), s.learned.Unsubscribed...)}
	for k, v := range s.learned.Senders {
		l.Senders[k] = v
	}
	l.Own = append([]string(nil), s.own...)
	return l
}

// errOwn: a rule asked for one's own domain, which is wanted by its signature already.
var ErrOwn = errors.New("own domain: wanted on its own when signed by it — no rule for it")

// ownKey says whether an address, a domain rule ("@domain") or an address's domain is one of
// one's own domains or below one.
func OwnKey(key string, own []string) bool {
	d := strings.ToLower(key)
	if at := strings.LastIndex(d, "@"); at >= 0 {
		d = d[at+1:]
	}
	for _, o := range own {
		o = strings.ToLower(o)
		if d != "" && (d == o || strings.HasSuffix(d, "."+o)) {
			return true
		}
	}
	return false
}

// SetOwn sets the domains of the mailboxes read, from the settings: their signed mail is wanted.
func (s *Store) SetOwn(domains []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.own = domains
	s.learned.Own = domains
}

// TeachAll notes mails as spam or not — each as an example, its sender as always so — all at
// once: one pass over the mail known, one write; hundreds taught in a moment.
func (s *Store) TeachAll(mails []Mail, spam bool) error {
	if len(mails) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	mark := map[bool]string{true: "spam", false: "ham"}[spam]
	addrs := map[string]bool{}
	for _, m := range mails {
		ex := Example{From: m.From, Subject: m.Subject, Snippet: Cut(m.Snippet, 300), At: time.Now()}
		// The same mail's example of the other kind goes: someone changed their mind.
		drop := func(list []Example) []Example {
			var out []Example
			for _, e := range list {
				if !strings.EqualFold(e.From, m.From) || e.Subject != m.Subject {
					out = append(out, e)
				}
			}
			return out
		}
		s.learned.Spam, s.learned.Ham = drop(s.learned.Spam), drop(s.learned.Ham)
		if spam {
			s.learned.Spam = latest(append(s.learned.Spam, ex))
		} else {
			s.learned.Ham = latest(append(s.learned.Ham, ex))
		}
		// One's own domains are wanted by their signature, never taught: a rule for them would
		// outrank it — spam marked "from" oneself teaching one's own address as spam.
		if addr := strings.ToLower(m.FromAddr); addr != "" && !OwnKey(addr, s.own) {
			s.learned.Senders[addr] = mark
			addrs[addr] = true
		}
		if mm, ok := s.mails[m.ID]; ok {
			mm.Marked = mark
		}
	}
	// Every mail known of those senders: spam, or not, from now on — those read before as well.
	for _, mm := range s.mails {
		if addrs[strings.ToLower(mm.FromAddr)] {
			mm.Marked = mark
		}
	}
	s.relearn() // the senders' domains, for not spam
	if err := s.saveIndex(); err != nil {
		return err
	}
	return WriteJSON(s.learnedPath(), s.learned)
}

// Unlearn forgets a sender — with the marks it made, as ForgetRule — or an example by its
// subject and sender.
func (s *Store) Unlearn(sender, from, subject string) error {
	if sender != "" {
		if _, err := s.ForgetRule(strings.ToLower(sender)); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if subject != "" || from != "" {
		keep := func(list []Example) []Example {
			var out []Example
			for _, e := range list {
				if e.From != from || e.Subject != subject {
					out = append(out, e)
				}
			}
			return out
		}
		s.learned.Spam, s.learned.Ham = keep(s.learned.Spam), keep(s.learned.Ham)
	}
	return WriteJSON(s.learnedPath(), s.learned)
}

// Leave notes lists left, or tried to.
func (s *Store) Leave(left []Left) error {
	if len(left) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learned.Unsubscribed = append(s.learned.Unsubscribed, left...)
	if n := len(s.learned.Unsubscribed); n > maxLeft {
		s.learned.Unsubscribed = s.learned.Unsubscribed[n-maxLeft:]
	}
	return WriteJSON(s.learnedPath(), s.learned)
}

// ruleKey is what a rule typed in is kept as: an address as it is, a domain as "@domain", anything
// else as a name — all in lower case; "" if nothing.
func RuleKey(text string) string {
	t := strings.ToLower(strings.TrimSpace(text))
	t = strings.TrimSuffix(strings.TrimPrefix(t, "<"), ">")
	switch {
	case t == "":
		return ""
	case strings.HasPrefix(t, "@"):
		return t
	case strings.Contains(t, "@"):
		return t
	case strings.Contains(t, ".") && !strings.ContainsAny(t, " \t"):
		return "@" + t
	}
	return t
}

// matches says whether a rule's key fits the mail's sender: its address; its domain, or one
// below it ("@shop.example" fits news.shop.example, not myshop.example); or a name, in the sender's
// name ("arcade" fits "ARCADE (via Fanclub)").
func Matches(key string, m Mail) bool {
	addr := strings.ToLower(m.FromAddr)
	switch {
	case strings.HasPrefix(key, "@"):
		at := strings.LastIndex(addr, "@")
		if at < 0 {
			return false
		}
		domain, d := addr[at+1:], key[1:]
		return domain == d || strings.HasSuffix(domain, "."+d)
	case strings.Contains(key, "@"):
		return addr == key
	}
	return key != "" && strings.Contains(strings.ToLower(m.From), key)
}

// Verdict is what was taught of the mail's sender: "spam", "ham" or "". The address taught wins;
// else a domain or name, not spam before spam; else an address taught as not spam vouches for
// its whole domain (bank.example for emails.bank.example) — not where anyone can have an address, a mail
// provider's or a marketplace's.
func (l Learned) Verdict(m Mail) string { return l.judge().verdict(m) }

// judge is what was taught, laid out to judge many mails quickly.
type judge struct {
	addrs map[string]string // address → verdict
	rules [][2]string       // domain or name rules: key, verdict
	vouch map[string]bool   // domains vouched for by an address taught as not spam
	own   map[string]bool   // the domains of the mailboxes read
}

// ownSigned says whether a mail comes from one of the own domains and the provider found it
// signed by that domain: one's own, not faked — a common trick of spam, "from" oneself.
func (j judge) ownSigned(m Mail) bool {
	at := strings.LastIndex(m.FromAddr, "@")
	if at < 0 || len(j.own) == 0 {
		return false
	}
	domain := strings.ToLower(m.FromAddr[at+1:])
	if !j.own[domain] {
		return false
	}
	for _, d := range m.Signed {
		if strings.EqualFold(d, domain) {
			return true
		}
	}
	return false
}

func (l Learned) judge() judge {
	j := judge{addrs: map[string]string{}, vouch: map[string]bool{}, own: map[string]bool{}}
	for _, d := range l.Own {
		j.own[strings.ToLower(d)] = true
	}
	for key, v := range l.Senders {
		if strings.Contains(key, "@") && !strings.HasPrefix(key, "@") {
			j.addrs[key] = v
			if d := VouchDomain(key); v == "ham" && d != "" {
				j.vouch[d] = true
			}
		} else {
			j.rules = append(j.rules, [2]string{key, v})
		}
	}
	return j
}

// A mail that looks faked (Phish) is never wanted by what was taught: its sender is not who it
// claims to be, so "always wanted" for that sender does not hold for it — spam still does.
func (j judge) verdict(m Mail) string {
	faked := m.Phish != ""
	if v := j.addrs[strings.ToLower(m.FromAddr)]; v != "" && !(faked && v == "ham") {
		return v
	}
	found := ""
	for _, r := range j.rules {
		if faked && r[1] == "ham" {
			continue
		}
		if Matches(r[0], m) && (found == "" || r[1] == "ham") {
			found = r[1]
		}
	}
	if found != "" || faked {
		return found
	}
	if j.ownSigned(m) {
		return "ham"
	}
	if d := VouchDomain(m.FromAddr); d != "" && j.vouch[d] {
		return "ham"
	}
	return ""
}

// openDomains are the domains anyone can have an address at: one of them taught says nothing of the
// others.
var OpenDomains = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "gmx.de": true, "gmx.net": true, "gmx.at": true, "gmx.ch": true,
	"web.de": true, "t-online.de": true, "freenet.de": true, "mail.de": true, "posteo.de": true, "arcor.de": true,
	"outlook.com": true, "outlook.de": true, "hotmail.com": true, "hotmail.de": true, "live.com": true, "live.de": true,
	"msn.com": true, "yahoo.com": true, "yahoo.de": true, "icloud.com": true, "me.com": true, "mac.com": true,
	"aol.com": true, "aol.de": true, "proton.me": true, "protonmail.com": true, "gmx.com": true, "mail.com": true,
	"yandex.com": true, "yandex.ru": true, "mail.ru": true, "zoho.com": true,
}

// vouchDomain is the domain an address taught as not spam vouches for: its registered domain
// (bank.example for emails.bank.example, shop.co.uk for news.shop.co.uk); "" where anyone has an address.
func VouchDomain(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at < 0 {
		return ""
	}
	domain := strings.ToLower(strings.TrimSuffix(addr[at+1:], ">"))
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || labels[0] == "members" {
		return ""
	}
	n := 2
	if second := labels[len(labels)-2]; len(labels) >= 3 && len(labels[len(labels)-1]) == 2 &&
		(second == "co" || second == "com" || second == "or" || second == "ac" || second == "gv" || second == "net" || second == "org" || second == "ne") {
		n = 3 // co.uk, com.au, or.at
	}
	if n > len(labels) {
		n = len(labels)
	}
	base := strings.Join(labels[len(labels)-n:], ".")
	if OpenDomains[base] || OpenDomains[domain] {
		return ""
	}
	return base
}

// Rule teaches a sender, a domain or a name as always spam or always not, and marks every mail
// known that fits. It says how many.
func (s *Store) Rule(text string, spam bool) (int, error) {
	key := RuleKey(text)
	if key == "" {
		return 0, errors.New("no sender")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if OwnKey(key, s.own) {
		return 0, ErrOwn
	}
	mark := map[bool]string{true: "spam", false: "ham"}[spam]
	s.learned.Senders[key] = mark
	s.rephish()
	n := 0
	for _, mm := range s.mails {
		if Matches(key, *mm) && mm.Marked != mark && !(spam == false && mm.Phish != "") {
			mm.Marked = mark
			n++
		}
	}
	n += s.relearn()
	if err := s.saveIndex(); err != nil {
		return 0, err
	}
	return n, WriteJSON(s.learnedPath(), s.learned)
}

// Relearn marks the mails not marked yet whose sender was taught, and saves if it marked any.
func (s *Store) Relearn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relearn() > 0 {
		s.saveIndex()
	}
}

// relearn marks the mails not marked yet whose sender was taught: those read, or sorted, before.
func (s *Store) relearn() int {
	n := 0
	j := s.learned.judge()
	for _, mm := range s.mails {
		if mm.Marked == "" {
			if v := j.verdict(*mm); v != "" {
				mm.Marked = v
				n++
			}
		}
	}
	return n
}

// latest are the newest maxExamples of a list.
func latest(list []Example) []Example {
	if len(list) > maxExamples {
		return list[len(list)-maxExamples:]
	}
	return list
}

// cut is s at most n runes long.
func Cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// writeFile writes a file whole or not at all, for its owner only.
func WriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
