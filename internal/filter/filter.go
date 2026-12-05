package filter

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mighty-mail-filter/internal/ai"
	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"
)

// The filter at work: every few minutes the mailboxes are read, the new mails shown to the AI,
// and — as far as the settings say so — spam moved to the junk folder and coupons past their date
// to the trash. And a question about the mail answered: narrowed down by the AI, then judged mail
// by mail, the matches handed on as they are found.

// maxCandidates is the most mails a question has judged by the AI: the newest, should more be
// left after narrowing down.
const maxCandidates = 1500

// Filter is the work behind the page.
type Filter struct {
	Cfg     *config.ConfigFile
	Store   *store.Store
	History *store.History // every move made; nil keeps none
	Log     *log.Logger

	mu      sync.Mutex
	running bool
	stop    context.CancelFunc // stops the run under way
	last    time.Time
	lastErr string
	Wakeup  chan struct{}
	// sortOnce: the mails not sorted yet shown to the AI on the next run, as asked on the KI tab.
	sortOnce bool
	// How far the sorting under way is: mails done of all.
	sortDone, sortTotal int

	// work is the long action the page waits for — moving or deleting many mails — and how far
	// it got; one at a time.
	workMu sync.Mutex
	work   Work

	// The exports of mailboxes, under way or ended since the start, by mailbox.
	exportMu  sync.Mutex
	exportBy  map[string]*ExportState
	restoreBy map[string]*RestoreState // the restores, by the mailbox restored into
}

// Work is a long action the page shows with a progress bar, over a page it cannot be used
// beside: what, how far, and how it ended.
type Work struct {
	ID     int    `json:"id"`
	Label  string `json:"label"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Active bool   `json:"active"`
	Error  string `json:"error,omitempty"`
	Result any    `json:"result,omitempty"`
}

// errBusy: a long action is under way already.
var ErrBusy = errors.New("busy")

// Start runs a long action on its own, the page told how far it got; its result once done. It
// says the action's number, or errBusy.
func (f *Filter) Start(label string, total int, run func(step func(int)) (any, error)) (int, error) {
	f.workMu.Lock()
	if f.work.Active {
		f.workMu.Unlock()
		return 0, ErrBusy
	}
	f.work = Work{ID: f.work.ID + 1, Label: label, Total: total, Active: true}
	id := f.work.ID
	f.workMu.Unlock()
	go func() {
		result, err := run(func(n int) {
			f.workMu.Lock()
			f.work.Done = min(f.work.Done+n, f.work.Total)
			f.workMu.Unlock()
		})
		f.workMu.Lock()
		defer f.workMu.Unlock()
		f.work.Active, f.work.Result, f.work.Done = false, result, f.work.Total
		if err != nil {
			f.work.Error = err.Error()
		}
	}()
	return id, nil
}

// Work is the long action under way, or the last one.
func (f *Filter) Work() Work {
	f.workMu.Lock()
	defer f.workMu.Unlock()
	return f.work
}

// Status is what the page shows above: when the mail was last read, and how it went.
type Status struct {
	Running    bool      `json:"running"`
	Last       time.Time `json:"last"`
	Next       time.Time `json:"next"` // when the mail is read again on its own
	Error      string    `json:"error,omitempty"`
	Mails      int       `json:"mails"`
	Classified int       `json:"classified"`
	// The same per mailbox: mails, sorted — for the status line when one mailbox is picked.
	ByAccount map[string][2]int `json:"byAccount"`
	// Changes whenever what a list shows does: a page reads its lists anew then.
	Fingerprint string `json:"fingerprint"`
	AI          bool   `json:"ai"`
	Accounts    int    `json:"accounts"`
	// The AI: the mails it has yet to sort, whether it sorts them on its own, the month's spending.
	Unsorted int     `json:"unsorted"`
	AutoSort bool    `json:"autoSort"`
	Sorting  bool    `json:"sorting"`
	Spent    float64 `json:"spent"`
	Budget   float64 `json:"budget"`
	Requests int     `json:"requests"`
	Model    string  `json:"model"`
	SortCost float64 `json:"sortCost"` // about what sorting the unsorted would cost, in US dollars
	// The sorting under way: mails done of all; 0 of 0 when none is.
	SortDone  int `json:"sortDone"`
	SortTotal int `json:"sortTotal"`
}

// unsorted are the mails the AI has yet to sort: never shown it, or not yet asked about parcels.
func (f *Filter) unsorted() []store.Mail {
	return f.Store.All(func(m *store.Mail) bool { return !m.Classified || (!m.ShipChecked && maybeParcel(m.Category)) })
}

// recheckShare is how much of the month's budget may be spent before mails sorted already are
// asked again (about parcels, about being important): the rest is left for new mail.
const recheckShare = 0.8

// mayRecheck says whether mails sorted already may be asked again now.
func mayRecheck(cfg *config.Config) bool {
	spent, _ := ai.Spending.Spent()
	return spent < recheckShare*cfg.Budget()
}

// SortNow has the mails not sorted yet shown to the AI, now.
func (f *Filter) SortNow() {
	f.mu.Lock()
	f.sortOnce = true
	f.mu.Unlock()
	f.Wake()
}

// Status is what the page shows above: the last run, the next, how sorting and spending stand.
func (f *Filter) Status() Status {
	f.mu.Lock()
	st := Status{Running: f.running, Last: f.last, Error: f.lastErr, Sorting: f.sortOnce || f.sortTotal > 0, SortDone: f.sortDone, SortTotal: f.sortTotal}
	f.mu.Unlock()
	st.Mails, st.Classified, st.ByAccount = f.Store.Count()
	st.Fingerprint = f.Store.Fingerprint()
	st.Unsorted = len(f.unsorted())
	st.Spent, st.Requests = ai.Spending.Spent()
	if cfg, err := f.Cfg.Read(); err == nil {
		st.AI = cfg.ApiKey() != ""
		st.Accounts = len(cfg.Accounts)
		st.AutoSort, st.Budget, st.Model = cfg.Anthropic.AutoSort, cfg.Budget(), cfg.Model()
		if !st.Last.IsZero() {
			st.Next = st.Last.Add(time.Duration(cfg.Minutes()) * time.Minute)
		}
		// A mail sorted is about 700 tokens in (its 1200 characters and its share of the
		// instructions) and 120 out.
		p := ai.PriceOf(st.Model)
		st.SortCost = float64(st.Unsorted) * (700*p.In + 120*p.Out) / 1e6
	}
	return st
}

// Wake reads the mail now, rather than when it is due.
func (f *Filter) Wake() {
	select {
	case f.Wakeup <- struct{}{}:
	default:
	}
}

// Loop reads the mail every few minutes, as the settings say, until ctx is done.
func (f *Filter) Loop(ctx context.Context) {
	for {
		f.Run(ctx)
		cfg, err := f.Cfg.Read()
		wait := 15 * time.Minute
		if err == nil {
			wait = time.Duration(cfg.Minutes()) * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-f.Wakeup:
		}
	}
}

// Run reads the mailboxes, shows the new mails to the AI, and does what the settings say.
func (f *Filter) Run(ctx context.Context) {
	f.mu.Lock()
	if f.running {
		f.mu.Unlock()
		return
	}
	f.running = true
	runCtx, cancel := context.WithCancel(ctx)
	f.stop = cancel
	f.mu.Unlock()
	err := f.run(runCtx)
	cancel()
	f.mu.Lock()
	f.running = false
	f.stop = nil
	f.last = time.Now()
	f.lastErr = ""
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		f.Log.Printf("stopped")
		err = nil
	}
	if err != nil {
		f.lastErr = err.Error()
		f.Log.Printf("ERROR: %v", err)
	}
	f.mu.Unlock()
}

// Stop stops the run under way, if one is: between mailboxes, and before the next portion
// shown to the AI. What is done stays done.
func (f *Filter) Stop() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sortOnce = false // a sorting asked for and not begun yet: not begun
	if f.stop == nil {
		return false
	}
	f.stop()
	return true
}

// run is one round: the mailboxes read, the folders no longer read forgotten, the own domains
// taken from the settings, the AI asked to sort (if so set, or asked once), then what runs on
// its own.
func (f *Filter) run(ctx context.Context) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	since := cfg.Since(time.Now())
	read := map[string]bool{}
	var errs []error
	for _, a := range cfg.Accounts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, folder := range a.FolderList() {
			read[store.FolderKey(a.Name, folder)] = true
		}
		n, err := mailbox.SyncAccount(a, f.Store, since)
		if err != nil {
			errs = append(errs, err)
		}
		if n > 0 {
			f.Log.Printf("%s: %d new mail(s)", a.Name, n)
		}
	}
	f.movedByHand(cfg)
	// By the settings as they are now, none changing them meanwhile: a mailbox renamed during
	// the run is not forgotten under its new name.
	if err := f.Cfg.Holding(func(now *config.Config) {
		read = map[string]bool{}
		for _, a := range now.Accounts {
			for _, folder := range a.FolderList() {
				read[store.FolderKey(a.Name, folder)] = true
			}
		}
		f.Store.Forget(read)
	}); err != nil {
		errs = append(errs, err)
	}
	f.Store.SetOwn(cfg.OwnDomains())
	f.Store.Relearn()
	if err := f.Store.Save(); err != nil {
		errs = append(errs, err)
	}
	// The AI only on its own when the settings say so; else when asked on the KI tab.
	f.mu.Lock()
	sort := cfg.Anthropic.AutoSort || f.sortOnce
	f.mu.Unlock()
	if sort && ctx.Err() == nil {
		err := f.Classify(ctx, cfg)
		f.mu.Lock()
		f.sortOnce = false
		f.mu.Unlock()
		if err != nil && !errors.Is(err, ai.ErrNoKey) {
			errs = append(errs, err)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := f.autoActions(cfg); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// classify shows the mails the AI has not looked at to it, a batch at a time. A sender someone
// taught is spam or not without asking.
func (f *Filter) Classify(ctx context.Context, cfg *config.Config) error {
	// Sorted before parcels were asked about: the kinds a parcel's mail may be of are asked again,
	// once; the rest are known not to be one.
	for _, m := range f.Store.All(func(m *store.Mail) bool { return m.Classified && !m.ShipChecked && !maybeParcel(m.Category) }) {
		f.Store.Update(m.ID, func(mm *store.Mail) { mm.ShipChecked = true })
	}
	// Sorted before the AI was asked what to keep: only automails need to know, asked again once;
	// the rest are taken as checked.
	for _, m := range f.Store.All(func(m *store.Mail) bool { return m.Classified && !m.KeepChecked && !cfg.MayBeBulk(m) }) {
		f.Store.Update(m.ID, func(mm *store.Mail) { mm.KeepChecked = true })
	}
	recheck := mayRecheck(cfg)
	todo := f.Store.All(func(m *store.Mail) bool {
		return !m.Classified || (recheck && (!m.ShipChecked || !m.KeepChecked))
	})
	if len(todo) == 0 {
		return nil
	}
	bot, err := ai.NewAI(cfg)
	if err != nil {
		return err
	}
	learned := f.Store.Learned()
	done := 0
	f.mu.Lock()
	f.sortDone, f.sortTotal = 0, len(todo)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.sortDone, f.sortTotal = 0, 0
		f.mu.Unlock()
	}()
	for start := 0; start < len(todo); start += ai.ClassifyBatch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		batch := todo[start:min(start+ai.ClassifyBatch, len(todo))]
		// Taught while sorting: heeded from the next batch on.
		learned = f.Store.Learned()
		verdicts, err := bot.Classify(ctx, batch, learned)
		if err != nil {
			return fmt.Errorf("AI: %w", err)
		}
		for i, m := range batch {
			v, ok := verdicts[i]
			if !ok {
				continue
			}
			f.Store.Update(m.ID, func(mm *store.Mail) {
				mm.Classified = true
				mm.Category, mm.Spam, mm.SpamWhy = v.Category, v.Spam, v.SpamWhy
				mm.Coupon, mm.CouponWhat, mm.CouponExpires = v.Coupon, v.CouponWhat, v.CouponExpires
				mm.Shipment, mm.ShipmentRef, mm.ShipmentWhat, mm.ShipChecked = v.Shipment, strings.TrimSpace(v.ShipmentRef), v.ShipmentWhat, true
				mm.Keep, mm.KeepChecked = strings.TrimSpace(v.Keep), true
				mm.Code = v.Code
				switch v := learned.Verdict(*mm); v {
				case "spam":
					mm.Spam, mm.SpamWhy = true, "sender marked as spam"
				case "ham":
					mm.Spam, mm.SpamWhy = false, ""
				}
				if mm.Marked == "" {
					mm.Marked = learned.Verdict(*mm)
				}
			})
			done++
		}
		if err := f.Store.SaveSoon(); err != nil {
			return err
		}
		f.mu.Lock()
		f.sortDone = start + len(batch)
		f.mu.Unlock()
	}
	if err := f.Store.Save(); err != nil {
		return err
	}
	f.Log.Printf("AI: %d mail(s) looked at", done)
	return nil
}

// maybeParcel says whether a mail of the kind may be about a parcel.
func maybeParcel(category string) bool {
	switch category {
	case "order", "notification", "shopping", "other", "":
		return true
	}
	return false
}

// autoActions moves spam and coupons past their date, as far as the settings say so.
// arrivals says of each parcel mail, by ID, whether its parcel arrived: it, or a mail with its
// number, says delivered.
func Arrivals(mails []store.Mail) map[string]bool {
	delivered := map[string]bool{}
	for _, m := range mails {
		if m.Shipment == "delivered" && m.ShipmentRef != "" {
			delivered[strings.ToLower(m.ShipmentRef)] = true
		}
	}
	out := map[string]bool{}
	for _, m := range mails {
		if m.Shipment != "" {
			out[m.ID] = m.Shipment != "receipt" && (m.Shipment == "delivered" || (m.ShipmentRef != "" && delivered[strings.ToLower(m.ShipmentRef)]))
		}
	}
	return out
}

// Superseded are the parcel mails done with, by ID: of each parcel — the mails tied together by
// its tracking or order number — every mail but the newest, which tells how far it got: ordered
// goes once sent comes, sent once out for delivery, that once delivered. A proof of posting is
// never one, nor counts as the newest: the person keeps it. A mail without a number stands alone.
func Superseded(mails []store.Mail) map[string]bool {
	newest := map[string]store.Mail{} // by number
	for _, m := range mails {
		ref := strings.ToLower(strings.TrimSpace(m.ShipmentRef))
		if m.Shipment == "" || m.Shipment == "receipt" || ref == "" {
			continue
		}
		if l, ok := newest[ref]; !ok || m.Date.After(l.Date) || (m.Date.Equal(l.Date) && m.ID > l.ID) {
			newest[ref] = m
		}
	}
	out := map[string]bool{}
	for _, m := range mails {
		l, ok := newest[strings.ToLower(strings.TrimSpace(m.ShipmentRef))]
		if !ok || m.Shipment == "" || m.Shipment == "receipt" || m.ID == l.ID {
			continue
		}
		out[m.ID] = true
	}
	return out
}

// tickParcel says whether a parcel mail comes ticked: once older than the months set — the
// cleanup's time, as for every automail — anything but a proof of posting, which is kept
// whatever its age. A parcel just arrived stays a while: its mail may still be needed.
func TickParcel(m store.Mail, arrived, old bool) bool {
	return old && m.Shipment != "" && m.Shipment != "receipt"
}

// tickCoupon says whether a coupon mail comes ticked: expired, or old and not valid by its date
// any more — a gift card still valid stays unticked, however old.
func TickCoupon(m store.Mail, old bool, now time.Time) bool {
	return m.Expired(now) || (old && m.CouponExpires == "")
}

// autoMoveDays is how new a mail is moved to the junk folder on its own.
const autoMoveDays = 14

// autoActions does what runs on its own after a round: spam decided always to the junk folder;
// as the settings say, expired and old coupons and old automails to the trash, and what the AI
// alone took for spam — at most two weeks old — to the junk folder.
func (f *Filter) autoActions(cfg *config.Config) error {
	var errs []error
	today := time.Now()
	// Spam by someone's decision — the mail, its sender, a rule: always to the junk folder, of
	// whatever age, whatever the settings. Only what the AI alone thinks waits for them.
	taught := f.Store.All(func(m *store.Mail) bool { return m.Marked == "spam" && !config.InJunk(cfg, m) })
	if n, err := f.moveTo(cfg, taught, true, store.WhyTaughtSpam); err != nil {
		errs = append(errs, err)
	} else if n > 0 {
		f.Log.Printf("%d mail(s) of senders taught as spam moved to the junk folder", n)
	}
	// And the other way: wanted by someone's decision — the mail, its sender, a rule, one's own
	// signed domain — out of the junk folder into the inbox, whatever put it there.
	wanted := f.Store.All(func(m *store.Mail) bool { return m.Marked == "ham" && config.InJunkFolder(cfg, m) })
	if n, err := f.toInbox(cfg, wanted, store.WhyTaughtHam, nil); err != nil {
		errs = append(errs, err)
	} else if n > 0 {
		f.Log.Printf("%d mail(s) of senders taught as wanted moved to the inbox", n)
	}
	if cfg.Coupons.DeleteExpired {
		// Past their date — and those without one older than the months set: as they come
		// ticked, so they go. One still valid by its date never.
		cutoff := today.AddDate(0, -cfg.CleanupMonths(), 0)
		expired := f.Store.All(func(m *store.Mail) bool {
			return m.Coupon && !m.IsSpam() && !config.InJunk(cfg, m) && !cfg.Keeps(m) && TickCoupon(*m, m.Date.Before(cutoff), today)
		})
		if n, err := f.moveTo(cfg, expired, false, store.WhyCoupons); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			f.Log.Printf("%d expired coupon(s) moved to the trash", n)
		}
	}
	if !cfg.Parcels.KeepAll {
		// Parcels delivered: the mails of their way to the trash, the last saying delivered kept —
		// not one flagged, kept as important, spam or in the junk folder.
		parcels := f.Store.All(func(m *store.Mail) bool { return m.Shipment != "" && !m.IsSpam() && !config.InJunk(cfg, m) })
		done := Superseded(parcels)
		var gone []store.Mail
		for _, m := range parcels {
			if done[m.ID] && !m.Flagged && !cfg.Keeps(&m) {
				gone = append(gone, m)
			}
		}
		if n, err := f.moveTo(cfg, gone, false, store.WhyParcels); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			f.Log.Printf("%d parcel mail(s) moved to the trash, a newer one of each kept", n)
		}
	}
	if !cfg.Codes.KeepAll {
		// Verification and one-time codes: worthless once used — read, and an hour old.
		codes := f.Store.All(func(m *store.Mail) bool { return CodeGone(cfg, *m, time.Now()) })
		if n, err := f.moveTo(cfg, codes, false, store.WhyCodes); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			f.Log.Printf("%d code mail(s) moved to the trash, read and an hour old", n)
		}
	}
	if !cfg.Report.KeepAll {
		// The filter's own reviews and digests: each mailbox keeps the newest, the older go once read.
		reviews := ReviewsGone(cfg, f.Store.All(func(m *store.Mail) bool { return true }))
		if n, err := f.moveTo(cfg, reviews, false, store.WhyReviews); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			f.Log.Printf("%d older review mail(s) moved to the trash, read, the newest kept", n)
		}
	}
	if cfg.Bulk.DeleteOld {
		// Old automails: to the trash, the lists not left — subscribed is wanted.
		cutoff := today.AddDate(0, -cfg.CleanupMonths(), 0)
		old := f.Store.All(func(m *store.Mail) bool { return cfg.IsBulk(m) && m.Date.Before(cutoff) && !config.InJunk(cfg, m) })
		if n, err := f.moveTo(cfg, old, false, store.WhyAutomails); err != nil {
			errs = append(errs, err)
		} else if n > 0 {
			f.Log.Printf("%d automail(s) older than %d months moved to the trash", n, cfg.CleanupMonths())
		}
	}
	if cfg.Spam.AutoMove {
		// Only new mail: the old, read later on, is listed to be looked through — a sort
		// over years must not move hundreds unseen.
		recent := today.AddDate(0, 0, -autoMoveDays)
		spam := f.Store.All(func(m *store.Mail) bool { return m.IsSpam() && m.Date.After(recent) })
		// Kept in the history by why: a rule, a faked sender, the AI.
		by := map[string][]store.Mail{}
		for _, m := range spam {
			by[spamWhy(m)] = append(by[spamWhy(m)], m)
		}
		for _, why := range []string{store.WhyTaughtSpam, store.WhyPhish, store.WhyAISpam} {
			if n, err := f.moveTo(cfg, by[why], true, why); err != nil {
				errs = append(errs, err)
			} else if n > 0 {
				f.Log.Printf("%d spam mail(s) moved to the junk folder (%s)", n, why)
			}
		}
	}
	return errors.Join(errs...)
}

// spamWhy is why a mail is spam, as the history keeps it: marked — by a sender's rule, or
// someone — a faked sender the AI has not judged yet, or the AI's verdict.
func spamWhy(m store.Mail) string {
	switch {
	case m.Marked == "spam":
		return store.WhyTaughtSpam
	case m.Phish != "" && !m.Classified:
		return store.WhyPhish
	}
	return store.WhyAISpam
}

// place is a folder of an account: what mail is moved by, a connection each.
type place struct{ account, folder string }

// byPlace groups mails by their account and folder, the places in a steady order.
func byPlace(mails []store.Mail) (map[place][]store.Mail, []place) {
	groups := map[place][]store.Mail{}
	for _, m := range mails {
		p := place{m.Account, m.Folder}
		groups[p] = append(groups[p], m)
	}
	places := make([]place, 0, len(groups))
	for p := range groups {
		places = append(places, p)
	}
	sort.Slice(places, func(i, j int) bool { return places[i].account+places[i].folder < places[j].account+places[j].folder })
	return groups, places
}

// moveTo moves mails to their account's trash, or junk folder: those there already stay. It
// says how many it moved.
func (f *Filter) moveTo(cfg *config.Config, mails []store.Mail, junk bool, why string) (int, error) {
	return f.moveToEach(cfg, mails, junk, why, nil)
}

// moveToEach moves as moveTo does, telling step how many each portion moved; each move is kept
// in the history, with why.
func (f *Filter) moveToEach(cfg *config.Config, mails []store.Mail, junk bool, why string, step func(int)) (int, error) {
	groups, keys := byPlace(mails)
	destinations := map[string]string{}
	moved := 0
	var errs []error
	for _, k := range keys {
		a, ok := cfg.Account(k.account)
		if !ok {
			continue
		}
		dest, ok := destinations[a.Name]
		if !ok {
			_, trash, junkFolder, err := mailbox.AccountFolders(a)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			dest = trash
			if junk {
				dest = junkFolder
			}
			if dest == "" {
				what := "trash"
				if junk {
					what = "junk"
				}
				errs = append(errs, fmt.Errorf("%s: no %s folder found — set it in the settings", a.Name, what))
				continue
			}
			destinations[a.Name] = dest
		}
		if k.folder == dest {
			continue
		}
		var uids []uint32
		idOf := map[uint32]string{}
		for _, m := range groups[k] {
			uids = append(uids, m.UID)
			idOf[m.UID] = m.ID
		}
		// Flagged ones stay where they are: the server asked right before moving.
		done, kept, err := mailbox.MoveUnflagged(a, k.folder, uids, dest, step)
		var ids []string
		var went []store.Mail
		byID := map[string]store.Mail{}
		for _, m := range groups[k] {
			byID[m.ID] = m
		}
		for _, u := range done {
			ids = append(ids, idOf[u])
			went = append(went, byID[idOf[u]])
		}
		kind := map[bool]string{true: "junk", false: "trash"}[junk]
		f.History.Note(a.Name, k.folder, dest, kind, why, went)
		f.Store.MovedAway(ids)
		moved += len(ids)
		if len(kept) > 0 {
			f.Log.Printf("%s/%s: %d flagged mail(s) left where they are", a.Name, k.folder, len(kept))
			var flagged []string
			for _, u := range kept {
				flagged = append(flagged, idOf[u])
			}
			for _, id := range flagged {
				f.Store.Update(id, func(m *store.Mail) { m.Flagged = true })
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s/%s: %w", a.Name, k.folder, err))
			continue
		}
	}
	if err := f.Store.Save(); err != nil {
		errs = append(errs, err)
	}
	return moved, errors.Join(errs...)
}

// Unsubscribed is what leaving the mails' lists came to: lists left, tries that failed, and
// mails that offered no way in one click.
type Unsubscribed struct {
	Left    int `json:"left"`
	Failed  int `json:"failed"`
	Without int `json:"without"`
}

// unsubscribe leaves the lists the mails came by, where they offer it in one click — before
// they are moved away, their headers read afresh where it is: each sender's list once.
func (f *Filter) unsubscribe(cfg *config.Config, mails []store.Mail) Unsubscribed {
	var out Unsubscribed
	if len(mails) == 0 {
		return out
	}
	groups, places := byPlace(mails)
	links := map[string]string{} // mail ID → link
	for _, k := range places {
		group := groups[k]
		a, ok := cfg.Account(k.account)
		if !ok {
			continue
		}
		c, err := mailbox.Dial(a)
		if err != nil {
			f.Log.Printf("unsubscribe: %s: %v", a.Name, err)
			continue
		}
		if _, err := c.Select(k.folder, true); err == nil {
			uids := make([]uint32, 0, len(group))
			for _, m := range group {
				uids = append(uids, m.UID)
			}
			if found, err := mailbox.OneClicks(c, uids); err == nil {
				for _, m := range group {
					if link := found[m.UID].Link; link != "" {
						links[m.ID] = link
					}
				}
			}
		}
		c.Logout()
	}
	// Each sender once; at most four at a time.
	type try struct {
		mail store.Mail
		link string
	}
	var tries []try
	seen := map[string]bool{}
	for _, m := range mails {
		link := links[m.ID]
		if link == "" {
			link = m.Unsubscribe // read before, should the server not say now
		}
		if link == "" {
			out.Without++
			continue
		}
		key := m.FromAddr
		if key == "" {
			key = link
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		tries = append(tries, try{m, link})
	}
	left := make([]store.Left, len(tries))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, t := range tries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			left[i] = store.Left{From: t.mail.From, Addr: t.mail.FromAddr, At: time.Now()}
			if err := mailbox.PostOneClick(ctx, t.link); err != nil {
				left[i].Error = err.Error()
			}
		}()
	}
	wg.Wait()
	for _, l := range left {
		if l.Error != "" {
			out.Failed++
			f.Log.Printf("unsubscribe from %s failed: %s", l.Addr, l.Error)
		} else {
			out.Left++
		}
	}
	if err := f.Store.Leave(left); err != nil {
		f.Log.Printf("unsubscribe: %v", err)
	}
	if len(tries) > 0 {
		f.Log.Printf("unsubscribed from %d list(s), %d failed", out.Left, out.Failed)
	}
	return out
}

// DeleteEach moves the mails with the IDs to the trash, the lists they came by left first —
// unless leave is false, they are only cleared away (parcels arrived, coupons run out): then
// only moved. step (if not nil) is told how many each portion moved.
func (f *Filter) DeleteEach(ids []string, leave bool, step func(int)) (int, Unsubscribed, error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, Unsubscribed{}, err
	}
	mails := f.byIDs(ids)
	var u Unsubscribed
	if leave {
		u = f.unsubscribe(cfg, mails)
	}
	n, err := f.moveToEach(cfg, mails, false, store.WhyDelete, step)
	if n > 0 {
		f.Log.Printf("%d mail(s) moved to the trash", n)
	}
	return n, u, err
}

// MarkSpamEach marks the mails as spam and moves them to the junk folder, the lists they came by
// left first — or marks them as not spam, and moves those in the junk folder back to the inbox.
// step (if not nil) is told how many each portion moved.
//
// learn are the mails someone ticked or unticked by hand: only they are learned — sender and
// example; the rest is marked and moved as it came, the AI's pre-selection not taught back to it.
// Nil (a page of before): what the AI took the other way is learned, a correction. It says how
// many were marked, and how many of them came back from the junk folder.
func (f *Filter) MarkSpamEach(ids []string, spam bool, learn []string, step func(int)) (int, int, Unsubscribed, error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, 0, Unsubscribed{}, err
	}
	mails := f.byIDs(ids)
	// Learned is what someone decided, not what the AI said and was only confirmed: ten thousand
	// pre-ticked at a press, looked at by no one, would teach the AI its own verdict. So only
	// the mails ticked or unticked by hand are taught — sender and example; the rest is marked.
	byHand := map[string]bool{}
	for _, id := range learn {
		byHand[id] = true
	}
	var taught []store.Mail
	var only []string
	for _, m := range mails {
		corrected := m.Classified && m.Spam != spam // the AI said the other way
		if (learn != nil && byHand[m.ID]) || (learn == nil && (spam || corrected)) {
			taught = append(taught, m)
		} else {
			only = append(only, m.ID)
		}
	}
	if err := f.Store.MarkOnly(only, map[bool]string{true: "spam", false: "ham"}[spam]); err != nil {
		return 0, 0, Unsubscribed{}, err
	}
	if err := f.Store.TeachAll(taught, spam); err != nil {
		return 0, 0, Unsubscribed{}, err
	}
	if spam {
		// Spam's lists left only if the settings say so; a button "Abmelden" always leaves them.
		var u Unsubscribed
		if !cfg.Lists.StaySubscribed {
			u = f.unsubscribe(cfg, mails)
		}
		n, err := f.moveToEach(cfg, mails, true, store.WhySpam, step)
		f.Log.Printf("%d mail(s) marked as spam, %d moved to the junk folder", len(mails), n)
		return len(mails), 0, u, err
	}
	// Those in their account's junk folder go back to the inbox: the junk folder looked up once
	// an account — a login each, not one a mail (ten thousand logins would lock an account).
	junkOf := map[string]string{}
	var back []store.Mail
	for _, m := range mails {
		a, ok := cfg.Account(m.Account)
		if !ok {
			continue
		}
		junk, seen := junkOf[a.Name]
		if !seen {
			_, _, junk, _ = mailbox.AccountFolders(a)
			junkOf[a.Name] = junk
		}
		if junk != "" && m.Folder == junk {
			back = append(back, m)
		}
	}
	moved, err := f.toInbox(cfg, back, store.WhyHam, step)
	if err != nil {
		f.Log.Printf("moving back to the inbox: %v", err)
		return 0, 0, Unsubscribed{}, err
	}
	f.Log.Printf("%d mail(s) marked as not spam, %d moved back to the inbox", len(mails), len(back))
	return len(mails), moved, Unsubscribed{}, f.Store.Save()
}

// toInbox moves mails to their account's inbox, one connection a folder, not one a mail. It
// says how many it moved.
func (f *Filter) toInbox(cfg *config.Config, mails []store.Mail, why string, step func(int)) (int, error) {
	groups, places := byPlace(mails)
	moved := 0
	for _, p := range places {
		a, ok := cfg.Account(p.account)
		if !ok {
			continue
		}
		var uids []uint32
		var gone []string
		for _, m := range groups[p] {
			uids = append(uids, m.UID)
			gone = append(gone, m.ID)
		}
		if err := mailbox.MoveMailsEach(a, p.folder, uids, "INBOX", step); err != nil {
			return moved, err
		}
		f.History.Note(a.Name, p.folder, "INBOX", "inbox", why, groups[p])
		f.Store.MovedAway(gone)
		moved += len(gone)
	}
	return moved, nil
}

// byIDs are the mails known with these IDs, those not known left out.
func (f *Filter) byIDs(ids []string) []store.Mail {
	var out []store.Mail
	for _, id := range ids {
		if m, ok := f.Store.Get(id); ok {
			out = append(out, m)
		}
	}
	return out
}

// QueryEvent is what a question hands on as it goes: the plan, how far it is, a match, the end.
type QueryEvent struct {
	Type    string      `json:"type"` // "plan", "progress", "match", "done", "error"
	Plan    *ai.Plan    `json:"plan,omitempty"`
	Done    int         `json:"done,omitempty"`
	Total   int         `json:"total,omitempty"`
	Mail    *store.Mail `json:"mail,omitempty"`
	Why     string      `json:"why,omitempty"`
	Error   string      `json:"error,omitempty"`
	Capped  bool        `json:"capped,omitempty"`
	Matches int         `json:"matches"`
	// Set when the question reaches further back than the mail read: since when it was.
	ReadSince string `json:"readSince,omitempty"`
	// An explanation, for a question about the filter's own doing.
	Text string `json:"text,omitempty"`
	// A change asked for — a rule, a folder — to be confirmed before it is made.
	Proposal *Proposal `json:"proposal,omitempty"`
}

// Proposal is a change asked for in the chat, shown before it is made: a rule (Rule, As, what it
// was) or a folder on the server (Account, Folder, Op, Target, its mails). Problem, if set, says
// why it cannot be: "no_rule", "not_found", "ambiguous", "protected", "not_empty", "no_target".
type Proposal struct {
	Kind    string `json:"kind"`
	Rule    string `json:"rule,omitempty"`
	As      string `json:"as,omitempty"`
	Current string `json:"current,omitempty"`
	Account string `json:"account,omitempty"`
	Folder  string `json:"folder,omitempty"`
	Op      string `json:"op,omitempty"`
	Target  string `json:"target,omitempty"`
	Count   int    `json:"count"`
	Problem string `json:"problem,omitempty"`
}

// beyondRead is the first day of the mail read, YYYY-MM-DD, if the plan asks for older mail
// than that — "" if it does not.
func beyondRead(plan ai.Plan, since time.Time) string {
	if since.IsZero() {
		return "" // all of it is read
	}
	day := since.Format("2006-01-02")
	if (plan.Before != "" && plan.Before <= day) || (plan.Since != "" && plan.Since < day) {
		return day
	}
	return ""
}

// Query answers a question about the mail, handing on what it finds as it goes.
// Query answers a question about the mail of one account, or of all ("").
func (f *Filter) Query(ctx context.Context, question, account string, emit func(QueryEvent)) error {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return err
	}
	bot, err := ai.NewAI(cfg)
	if err != nil {
		return err
	}
	plan, err := bot.Plan(ctx, question, places(cfg))
	if err != nil {
		return err
	}
	switch plan.Kind {
	case "explain":
		answer, err := bot.Explain(ctx, question, f.explainData(cfg, plan.About, account))
		if err != nil {
			return err
		}
		emit(QueryEvent{Type: "answer", Text: answer})
		return nil
	case "rule":
		p := f.ruleProposal(plan.RuleText, plan.RuleAs)
		emit(QueryEvent{Type: "proposal", Proposal: &p})
		return nil
	case "folder":
		p := f.folderProposal(cfg, plan.FolderAccount, account, plan.FolderName, plan.FolderOp, plan.FolderTarget)
		emit(QueryEvent{Type: "proposal", Proposal: &p})
		return nil
	}
	emit(QueryEvent{Type: "plan", Plan: &plan})
	readSince := beyondRead(plan, cfg.Since(time.Now()))
	candidates := f.Store.All(func(m *store.Mail) bool { return (account == "" || m.Account == account) && plan.Admits(m, time.Now()) })
	capped := len(candidates) > maxCandidates
	if capped {
		candidates = candidates[:maxCandidates]
	}
	matches := 0
	if strings.TrimSpace(plan.Criteria) == "" {
		// Nothing left to judge: what the plan admits is the answer.
		for i := range candidates {
			emit(QueryEvent{Type: "match", Mail: &candidates[i]})
		}
		emit(QueryEvent{Type: "done", Matches: len(candidates), Total: len(candidates), Capped: capped, ReadSince: readSince})
		return nil
	}
	emit(QueryEvent{Type: "progress", Done: 0, Total: len(candidates), Capped: capped})
	for start := 0; start < len(candidates); start += ai.MatchBatch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		batch := candidates[start:min(start+ai.MatchBatch, len(candidates))]
		found, err := bot.Matches(ctx, question, plan.Criteria, batch)
		if err != nil {
			return err
		}
		for _, m := range found {
			mail := batch[m.Index]
			emit(QueryEvent{Type: "match", Mail: &mail, Why: m.Why})
			matches++
		}
		emit(QueryEvent{Type: "progress", Done: start + len(batch), Total: len(candidates), Capped: capped})
	}
	emit(QueryEvent{Type: "done", Matches: matches, Total: len(candidates), Capped: capped, ReadSince: readSince})
	return nil
}

// places are the accounts and their folders as the AI is told them.
func places(cfg *config.Config) string {
	var parts []string
	for _, a := range cfg.Accounts {
		parts = append(parts, fmt.Sprintf("%q (folders: %s)", a.Name, strings.Join(a.FolderList(), ", ")))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "; ")
}

// explainData is what the filter knows, as the AI is shown it to answer a question about the
// filter's own doing: settings, rules, counts, and the mails the question is about.
func (f *Filter) explainData(cfg *config.Config, about, account string) string {
	var b strings.Builder
	l := f.Store.Learned()
	fmt.Fprintf(&b, "Settings: AI sorts new mail on its own: %v. Spam the AI alone finds moved to the junk folder on its own (at most two weeks old): %v. Old automails deleted on their own: %v, after %d months; kinds: %s. Expired and old coupons deleted on their own: %v. Unsubscribe when deleting: %v.\n",
		cfg.Anthropic.AutoSort, cfg.Spam.AutoMove, cfg.Bulk.DeleteOld, cfg.CleanupMonths(), strings.Join(cfg.BulkKinds(), ", "), cfg.Coupons.DeleteExpired, !cfg.Lists.StaySubscribed)
	fmt.Fprintf(&b, "Own domains (wanted when signed by them): %s\n", strings.Join(l.Own, ", "))
	mine := func(m *store.Mail) bool { return account == "" || m.Account == account }
	all := f.Store.All(mine)
	groups, order := byPlace(all)
	b.WriteString("Mails known, per folder (total; the AI took for spam; marked spam; marked not spam; not sorted yet):\n")
	for _, p := range order {
		var aiSpam, markedSpam, markedHam, unsorted int
		for _, m := range groups[p] {
			switch {
			case !m.Classified:
				unsorted++
			case m.Spam:
				aiSpam++
			}
			switch m.Marked {
			case "spam":
				markedSpam++
			case "ham":
				markedHam++
			}
		}
		fmt.Fprintf(&b, "- %s / %s: %d; %d; %d; %d; %d\n", p.account, p.folder, len(groups[p]), aiSpam, markedSpam, markedHam, unsorted)
	}
	about = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(about), "@")))
	var rules []string
	ham, spam := 0, 0
	for k, v := range l.Senders {
		if v == "ham" {
			ham++
		} else {
			spam++
		}
		general := !strings.Contains(k, "@") || strings.HasPrefix(k, "@")
		if (about != "" && (strings.Contains(k, about) || strings.Contains(about, strings.TrimPrefix(k, "@")))) || (about == "" && general) {
			rules = append(rules, fmt.Sprintf("%s → %s", k, map[string]string{"ham": "always wanted", "spam": "always spam"}[v]))
		}
	}
	sort.Strings(rules)
	fmt.Fprintf(&b, "Senders taught: %d as not spam, %d as spam. Rules that bear on the question:\n", ham, spam)
	for _, r := range rules[:min(len(rules), 60)] {
		b.WriteString("- " + r + "\n")
	}
	if about != "" {
		var hits []store.Mail
		for _, m := range all {
			if strings.Contains(strings.ToLower(m.FromAddr), about) || strings.Contains(strings.ToLower(m.From), about) || strings.Contains(strings.ToLower(m.Subject), about) {
				hits = append(hits, m)
			}
		}
		sort.Slice(hits, func(i, j int) bool { return hits[i].Date.After(hits[j].Date) })
		fmt.Fprintf(&b, "Mails about %q: %d; the newest:\n", about, len(hits))
		for _, m := range hits[:min(len(hits), 40)] {
			verdict := "not sorted yet"
			if m.Classified {
				verdict = "not spam, " + m.Category
				if m.Spam {
					verdict = "spam (" + m.SpamWhy + ")"
				}
			}
			marked := map[string]string{"spam": "marked spam", "ham": "marked not spam", "": "not marked"}[m.Marked]
			signed := "not signed"
			if len(m.Signed) > 0 {
				signed = "signed by " + strings.Join(m.Signed, ", ")
			}
			fmt.Fprintf(&b, "- %s | %s / %s | %s <%s> | %q | AI: %s | %s | %s\n", m.Date.Format("2006-01-02"), m.Account, m.Folder, m.From, m.FromAddr, m.Subject, verdict, marked, signed)
		}
	}
	return b.String()
}

// ruleProposal is a rule asked for in the chat: what it is now, how many mails it fits.
func (f *Filter) ruleProposal(text, as string) Proposal {
	key := store.RuleKey(text)
	p := Proposal{Kind: "rule", Rule: key, As: as}
	if key == "" || (as != "ham" && as != "spam" && as != "forget") {
		p.Problem = "no_rule"
		return p
	}
	l := f.Store.Learned()
	if as != "forget" && store.OwnKey(key, l.Own) {
		p.Problem = "own_domain"
		return p
	}
	p.Current = l.Senders[key]
	if as == "forget" && p.Current == "" {
		p.Problem = "no_rule"
		return p
	}
	p.Count = len(f.Store.All(func(m *store.Mail) bool { return store.Matches(key, *m) }))
	return p
}

// folderProposal is a folder asked for in the chat, found on the server: in which account, how
// many mails it holds, and whether what is asked may be done. One login per account looked in.
func (f *Filter) folderProposal(cfg *config.Config, named, picked, folder, op, target string) Proposal {
	p := Proposal{Kind: "folder", Op: op, Target: target}
	if op == "move_all" || op == "move_all_delete" {
		if strings.TrimSpace(p.Target) == "" {
			p.Target = "INBOX"
		}
	} else {
		p.Op, p.Target = "delete", ""
	}
	want := strings.ToLower(strings.TrimSpace(folder))
	var accounts []config.Account
	for _, a := range cfg.Accounts {
		n := strings.ToLower(named)
		switch {
		case named != "" && (strings.EqualFold(a.Name, named) || strings.Contains(strings.ToLower(a.User), n) || strings.Contains(strings.ToLower(a.Name), n)):
			accounts = append(accounts, a)
		case named == "" && (picked == "" || a.Name == picked):
			accounts = append(accounts, a)
		}
	}
	type found struct {
		a           config.Account
		folder      mailbox.FolderInfo
		folders     []mailbox.FolderInfo
		trash, junk string
	}
	var hits []found
	for _, a := range accounts {
		folders, trash, junk, err := mailbox.AccountFoldersCounted(a)
		if err != nil {
			continue
		}
		for _, fi := range folders {
			if strings.ToLower(fi.Name) == want {
				hits = append(hits, found{a: a, folder: fi, folders: folders, trash: trash, junk: junk})
			}
		}
	}
	p.Folder = folder
	switch len(hits) {
	case 0:
		p.Problem = "not_found"
		return p
	case 1:
	default:
		p.Problem = "ambiguous"
		return p
	}
	h := hits[0]
	p.Account, p.Folder, p.Count = h.a.Name, h.folder.Name, h.folder.Count
	if p.Op != "move_all" && (strings.EqualFold(h.folder.Name, "INBOX") || h.folder.Name == h.trash || h.folder.Name == h.junk) {
		p.Problem = "protected"
		return p
	}
	if p.Target != "" {
		t := ""
		for _, fi := range h.folders {
			if strings.EqualFold(fi.Name, p.Target) && fi.Name != h.folder.Name {
				t = fi.Name
			}
		}
		if t == "" {
			p.Problem = "no_target"
			return p
		}
		p.Target = t
	}
	if p.Op == "delete" && p.Count > 0 {
		p.Problem = "not_empty"
	}
	return p
}

// DoProposal makes a change asked for in the chat and confirmed: a rule at once — its marks
// with it — or a folder, as a long action of its own (its number); checked again first.
func (f *Filter) DoProposal(p Proposal) (marked, work int, err error) {
	cfg, err := f.Cfg.Read()
	if err != nil {
		return 0, 0, err
	}
	switch p.Kind {
	case "rule":
		key := store.RuleKey(p.Rule)
		switch p.As {
		case "ham", "spam":
			marked, err = f.Store.Rule(key, p.As == "spam")
		case "forget":
			marked, err = f.Store.ForgetRule(key)
		default:
			return 0, 0, errors.New("no rule")
		}
		f.Log.Printf("rule %q: %s (asked in the chat), %d mail(s)", key, p.As, marked)
		return marked, 0, err
	case "folder":
		now := f.folderProposal(cfg, p.Account, "", p.Folder, p.Op, p.Target)
		if now.Problem != "" || now.Account != p.Account {
			return 0, 0, fmt.Errorf("the folder cannot be changed so: %s", now.Problem)
		}
		a, _ := cfg.Account(now.Account)
		label := fmt.Sprintf("%s → %s", now.Folder, now.Target)
		if now.Op == "delete" {
			label = now.Folder
		}
		work, err = f.Start(label, max(now.Count, 1), func(step func(int)) (any, error) {
			moved := 0
			if now.Op != "delete" {
				uids, err := mailbox.MoveFolderAll(a, now.Folder, now.Target, step)
				if err != nil {
					return nil, err
				}
				moved = len(uids)
				// Moved by the filter itself: their sorting kept for the folder they come up in.
				f.Store.MovedAway(idsOf(f.Store.All(func(m *store.Mail) bool { return m.Account == a.Name && m.Folder == now.Folder })))
				f.Store.Save()
				f.Log.Printf("%s: %d mail(s) moved from %s to %s (asked in the chat)", a.Name, moved, now.Folder, now.Target)
			}
			deleted := false
			if now.Op != "move_all" {
				if err := mailbox.DeleteEmptyFolder(a, now.Folder); err != nil {
					return map[string]any{"moved": moved}, err
				}
				deleted = true
				f.Log.Printf("%s: folder %s deleted (asked in the chat)", a.Name, now.Folder)
				// No longer read either.
				f.Cfg.Change(func(c *config.Config) error {
					for i := range c.Accounts {
						if c.Accounts[i].Name == a.Name {
							c.Accounts[i].Folders = slices.DeleteFunc(c.Accounts[i].Folders, func(x string) bool { return x == now.Folder })
						}
					}
					return nil
				})
			}
			step(max(now.Count, 1))
			return map[string]any{"moved": moved, "deleted": deleted}, nil
		})
		return 0, work, err
	}
	return 0, 0, errors.New("nothing to do")
}

// idsOf are the mails' IDs.
func idsOf(mails []store.Mail) []string {
	out := make([]string, 0, len(mails))
	for _, m := range mails {
		out = append(out, m.ID)
	}
	return out
}

// movedByHand says what was learned from mails moved by hand in a mail program, and leaves the
// lists of those put into the junk folder — as the button Spam leaves them, in one click where
// offered, as the settings say.
func (f *Filter) movedByHand(cfg *config.Config) Unsubscribed {
	out, in, junked := f.Store.TakeMoved()
	if out+in == 0 {
		return Unsubscribed{}
	}
	f.Log.Printf("moved by hand: %d out of the junk folder, learned as not spam; %d into it, learned as spam", out, in)
	if cfg.Lists.StaySubscribed || len(junked) == 0 {
		return Unsubscribed{}
	}
	u := f.unsubscribe(cfg, junked)
	if u.Left > 0 {
		f.Log.Printf("moved into the junk folder by hand: %d list(s) left", u.Left)
	}
	return u
}
