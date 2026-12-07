package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/filter"
	"mighty-mail-filter/internal/mailbox"
	"mighty-mail-filter/internal/store"

	"golang.org/x/crypto/bcrypt"
)

// The page and its API. Without a password set, only the home network gets in; with one, a
// login first, from anywhere — the mail is nobody else's business. Every answer in JSON, a
// question's answer as lines of JSON as it is found.

//go:embed static
var webFiles embed.FS

const sessionCookie = "mmf_session"

// sessionFor is how long a login lasts.
const sessionFor = 30 * 24 * time.Hour

type server struct {
	cfg    *config.ConfigFile
	store  *store.Store
	filter *filter.Filter
	logs   *ringLog

	mu sync.Mutex
	// sessions are the logins, by their token's SHA-256: until when. Kept on disk too, so that a
	// restart logs nobody out; the file holds no token that would let one in.
	sessions map[string]session
	// trusted are the browsers that gave a user's authenticator code, by the token's SHA-256.
	trusted  map[string]session
	totp     totpState
	failures map[string]*failure
	// Logins failed from outside, from any address, within allWindow; past maxAllFailures all
	// logins from outside wait until allUntil — a botnet trying many addresses. Home goes on.
	allFailed []time.Time
	allUntil  time.Time
}

type failure struct {
	n     int
	until time.Time
}

func NewServer(cfg *config.ConfigFile, index *store.Store, flt *filter.Filter, logs *ringLog) *server {
	s := &server{cfg: cfg, store: index, filter: flt, logs: logs, failures: map[string]*failure{}}
	s.sessions = readSessions(s.sessionsPath())
	s.trusted = readSessions(s.trustedPath())
	if s.sessions == nil {
		s.sessions = map[string]session{}
	}
	return s
}

func (s *server) sessionsPath() string {
	return filepath.Join(s.cfg.Dir(), "mighty-mail-filter-sessions.json")
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// saveSessions writes the logins still running; s.mu held.
func (s *server) saveSessions() {
	now := time.Now()
	for k, ses := range s.sessions {
		if now.After(ses.Until) {
			delete(s.sessions, k)
		}
	}
	if err := store.WriteJSON(s.sessionsPath(), s.sessions); err != nil {
		s.filter.Log.Printf("logins: %v", err)
	}
}

// routes are the page, its files and its API — every one behind homeOnly, the API behind the login.
func (s *server) Routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFiles, "static")
	files := http.FileServer(http.FS(static))
	mux.HandleFunc("GET /{$}", s.page("index.html"))
	mux.HandleFunc("GET /login", s.loginPage)
	for _, name := range []string{"style.css", "app.js", "login.js", "lang.js", "theme.js", "logo.webp", "paperclip.png", "favicon.ico", "apple-touch-icon.png"} {
		mux.Handle("GET /"+name, files)
	}
	mux.HandleFunc("GET /unsubscribe", s.optOutPage)
	mux.HandleFunc("POST /unsubscribe", s.optOut)
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	// Everyone logged in: the Spam, Automails and Aufräumen tabs, of their mailbox. The rest:
	// admins only.
	api := func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, s.guard(h)) }
	admin := func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, s.guard(s.adminOnly(h))) }
	api("GET /api/status", s.status)
	api("POST /api/sync", s.sync)
	api("POST /api/stop", func(w http.ResponseWriter, r *http.Request) { reply(w, map[string]bool{"stopped": s.filter.Stop()}) })
	admin("POST /api/query", s.query)
	api("POST /api/mails/delete", s.deleteMails)
	api("POST /api/mails/strip", s.stripMails)
	api("POST /api/mails/spam", s.markSpam)
	api("GET /api/work", func(w http.ResponseWriter, r *http.Request) { reply(w, s.filter.Work()) })
	admin("POST /api/assist/do", s.doProposal)
	api("GET /api/spam", s.spamList)
	api("GET /api/coupons", s.couponList)
	api("GET /api/shipments", s.shipmentList)
	api("GET /api/bulk", s.bulkList)
	api("GET /api/junk", s.junkList)
	api("GET /api/senders", s.senderList)
	api("GET /api/big", s.bigList)
	api("GET /api/history", s.historyList)
	api("POST /api/history/undo", s.undo)
	admin("GET /api/report/preview", s.reportPreview)
	admin("GET /api/digest/preview", s.digestPreview)
	admin("POST /api/sort", func(w http.ResponseWriter, r *http.Request) {
		s.filter.SortNow()
		reply(w, map[string]bool{"ok": true})
	})
	api("GET /api/learned", s.learned)
	admin("POST /api/learned/forget", s.forget)
	admin("POST /api/learned/rule", s.rule)
	admin("GET /api/settings", s.getSettings)
	admin("PUT /api/settings", s.putSettings)
	admin("POST /api/accounts/folders", s.folders)
	admin("POST /api/accounts/empty-trash", s.emptyTrash)
	admin("POST /api/accounts/trash", s.trashCount)
	admin("POST /api/backup", s.startExport)
	admin("GET /api/backup", s.exportStatus)
	admin("GET /api/backup/file", s.exportDownload)
	admin("DELETE /api/backup", s.exportRemove)
	admin("POST /api/restore", s.startRestore)
	admin("GET /api/backup/kept", s.keptBackups)
	admin("POST /api/restore/upload", s.uploadRestore)
	admin("GET /api/restore", s.restoreStatus)
	admin("GET /api/log", s.logLines)
	admin("POST /api/totp/setup", s.totpSetup)
	admin("POST /api/totp/confirm", s.totpConfirm)
	admin("POST /api/totp/remove", s.totpRemove)
	admin("DELETE /api/log", func(w http.ResponseWriter, r *http.Request) {
		if err := s.logs.Clear(); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	api("GET /api/mails/view", s.viewMail)
	return secure(s.homeOnly(mux))
}

// homeOnly answers the home network only, password or not: the mailbox passwords are
// behind this page, so nobody from outside — through a port the router forwards, say —
// gets even the login. Unless the page is open to the outside, behind a proxy with HTTPS: then
// only users with 2FA, as fromOutsideAllowed says.
func (s *server) homeOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := s.cfg.Read()
		// Opting out of a mail works from wherever the mail is read: its token is the key.
		if err == nil && (r.URL.Path == "/unsubscribe" || r.URL.Path == "/style.css" || r.URL.Path == "/logo.webp") {
			next.ServeHTTP(w, r)
			return
		}
		if err != nil || (!cfg.Web.Outside && !atHome(s.clientIP(r))) {
			http.Error(w, "Only from the home network", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// secure sets the headers every answer has: no scripts but the page's own, no framing.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// clientIP is who asks: behind a proxy, the address it forwards — the last entry of
// X-Forwarded-For, the one the proxy added. A proxy is believed in the home network, or with the
// proxy token: anyone else could claim any address.
func (s *server) clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && s.proxied(r, ip) {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			if f := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); f != nil {
				return f
			}
		}
		if real := net.ParseIP(r.Header.Get("X-Real-IP")); real != nil {
			return real
		}
	}
	return ip
}

// proxied says whether the request comes by a proxy to believe: from the home network, or with
// the proxy token set — Caddy in Docker, whose address is not at home.
func (s *server) proxied(r *http.Request, from net.IP) bool {
	if atHome(from) {
		return true
	}
	cfg, err := s.cfg.Read()
	if err != nil || cfg.Web.ProxyToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Proxy-Token")), []byte(cfg.Web.ProxyToken)) == 1
}

// docker is 172.16.0.0/12, private but where Docker puts its containers: one of them, open to
// the internet — Caddy, say — is not at home, or the whole internet would be through it.
var docker = &net.IPNet{IP: net.IPv4(172, 16, 0, 0), Mask: net.CIDRMask(12, 32)}

// atHome says whether an address is in the home network: loopback, private, link-local — not
// Docker's 172.16–31.
func atHome(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || (ip.IsPrivate() && !docker.Contains(ip)))
}

// allowed says whether the request gets in, at home already: without users, yes; with them,
// once logged in as one.
func (s *server) allowed(r *http.Request) (bool, error) {
	if _, err := s.cfg.Read(); err != nil {
		return false, err
	}
	_, ok := s.who(r)
	return ok, nil
}

// guard lets a call through with a login, or without one when no password is set.
func (s *server) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.allowed(r)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		if !ok {
			fail(w, http.StatusUnauthorized, errors.New(say(r, "bitte anmelden", "please log in")))
			return
		}
		h(w, r)
	}
}

func (s *server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, _ := s.allowed(r); !ok {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		data, _ := webFiles.ReadFile("static/" + name)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	}
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	data, _ := webFiles.ReadFile("static/login.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// session says whether a login is needed, who can log in, and who is: an admin or not, and
// the mailbox one not an admin is held to.
func (s *server) session(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	// No users shown: the email is typed, at home too.
	out := map[string]any{"set": len(cfg.Users) > 0, "allowed": false, "names": []string{}, "typed": len(cfg.Users) > 0}
	if u, ok := s.who(r); ok {
		out["allowed"] = true
		out["user"] = map[string]any{"name": u.Name, "admin": u.Admin, "account": u.Account}
	}
	reply(w, out)
}

// maxAllFailures are the failed logins from outside, from all addresses together, within
// allWindow, before all logins from outside wait allWindow — as in feed-my-accounting.
const (
	maxAllFailures = 20
	allWindow      = 15 * time.Minute
)

// locked is how long an address waits after wrong passwords: 15 min after five, doubling — and,
// from outside, while all logins from there wait.
func (s *server) locked(ip string, home bool) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.failures[ip]; ok && time.Now().Before(f.until) {
		return time.Until(f.until)
	}
	if !home && time.Now().Before(s.allUntil) {
		return time.Until(s.allUntil)
	}
	return 0
}

func (s *server) failed(ip string, home bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !home {
		now := time.Now()
		s.allFailed = append(slices.DeleteFunc(s.allFailed, func(t time.Time) bool { return now.Sub(t) > allWindow }), now)
		if len(s.allFailed) >= maxAllFailures {
			s.allFailed, s.allUntil = nil, now.Add(allWindow)
		}
	}
	f, ok := s.failures[ip]
	if !ok {
		f = &failure{}
		s.failures[ip] = f
	}
	f.n++
	if f.n >= 5 && f.n%5 == 0 {
		f.until = time.Now().Add(15 * time.Minute << min((f.n/5)-1, 6))
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r).String()
	home := atHome(s.clientIP(r))
	if d := s.locked(ip, home); d > 0 {
		fail(w, http.StatusTooManyRequests, errors.New(say(r, "zu viele Versuche — später wieder", "too many attempts — try again later")))
		return
	}
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"` // the authenticator's, if the user has one
	}
	if !read(w, r, &in) {
		return
	}
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	if len(cfg.Users) == 0 {
		if !home {
			fail(w, http.StatusForbidden, errors.New(say(r, "von außen erst, wenn Benutzer mit 2FA eingerichtet sind", "from outside only once users with 2FA are set up")))
			return
		}
		reply(w, map[string]bool{"ok": true})
		return
	}
	// No name given (a page of before) and only one user: that one.
	if in.Name == "" && len(cfg.Users) == 1 {
		in.Name = cfg.Users[0].Name
	}
	u, known := cfg.User(in.Name)
	hash := u.Password
	if !known {
		hash = dummyHash() // as long as for a name known: a wrong name is not told by the time
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !known {
		s.failed(ip, home)
		s.filter.Log.Printf("login failed from %s", ip)
		fail(w, http.StatusUnauthorized, errors.New(say(r, "Passwort falsch", "wrong password")))
		return
	}
	// From outside, 2FA is a must: the passwords of every mailbox are behind this page.
	if !home && u.TOTP == "" {
		s.filter.Log.Printf("login from %s refused: %s has no 2FA", ip, u.Name)
		fail(w, http.StatusForbidden, errors.New(say(r, "von außen nur mit 2FA — erst im Heimnetz unter Einstellungen › Benutzer einrichten", "from outside only with 2FA — set it up at home first, under Settings › Users")))
		return
	}
	// With an authenticator, its code from outside — unless this browser gave one within
	// trustedFor; at home the password is enough, as in feed-my-accounting. Asked for, without
	// one: the password was right, the page shows the field.
	if u.TOTP != "" && !home && !s.trustedBrowser(r, u.Name) {
		askCode := func(msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "code": true})
		}
		if strings.TrimSpace(in.Code) == "" {
			askCode(say(r, "Code aus der Authenticator-App eingeben", "enter the code from the authenticator app"))
			return
		}
		if !s.totp.check(u.Name, u.TOTP, in.Code) {
			s.failed(ip, home)
			s.filter.Log.Printf("login failed from %s: wrong code", ip)
			askCode(say(r, "Code falsch", "wrong code"))
			return
		}
		if err := s.trust(w, r, u.Name); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.mu.Lock()
	delete(s.failures, ip)
	s.mu.Unlock()
	if err := s.startSession(w, r, u.Name); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// startSession logs the asker in as the user: after the password, or after setting up the
// users on the page.
func (s *server) startSession(w http.ResponseWriter, r *http.Request, user string) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.sessions[tokenKey(token)] = session{User: user, Until: time.Now().Add(sessionFor)}
	s.saveSessions()
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: int(sessionFor.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
	return nil
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		delete(s.sessions, tokenKey(c.Value))
		s.saveSessions()
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	reply(w, map[string]bool{"ok": true})
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// status is how the filter stands: for one not an admin, the counts of their mailbox only.
func (s *server) status(w http.ResponseWriter, r *http.Request) {
	st := s.filter.Status()
	if held := s.scope(r); held != "" {
		n := st.ByAccount[held]
		st.Mails, st.Classified, st.Accounts = n[0], n[1], 1
		st.ByAccount = map[string][2]int{held: n}
		st.Error = ""
	}
	reply(w, st)
}

func (s *server) sync(w http.ResponseWriter, r *http.Request) {
	s.filter.Wake()
	reply(w, map[string]bool{"ok": true})
}

// query answers a question, a line of JSON for each thing found, as it is found.
func (s *server) query(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question string `json:"question"`
		Account  string `json:"account"` // "" for all
	}
	if !read(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Question) == "" {
		fail(w, http.StatusBadRequest, errors.New(say(r, "keine Frage", "no question")))
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	emit := func(e filter.QueryEvent) {
		enc.Encode(e)
		if flusher != nil {
			flusher.Flush()
		}
	}
	s.filter.Log.Printf("question: %s", in.Question)
	if err := s.filter.Query(r.Context(), in.Question, in.Account, emit); err != nil && r.Context().Err() == nil {
		emit(filter.QueryEvent{Type: "error", Error: err.Error()})
	}
}

type idsIn struct {
	IDs  []string `json:"ids"`
	Spam bool     `json:"spam"`
	// Only cleared away — parcels arrived, coupons run out: their lists not left.
	KeepLists bool `json:"keepLists"`
	// The mails ticked or unticked by hand: learned; the others only done. Nil: an older page.
	Learn []string `json:"learn"`
}

// deleteMails moves mails to the trash as a long action of its own: its number at once.
func (s *server) deleteMails(w http.ResponseWriter, r *http.Request) {
	var in idsIn
	if !read(w, r, &in) {
		return
	}
	in.IDs = s.owned(r, in.IDs) // of one not an admin: of their mailbox only
	label := say(r, "Mails in den Papierkorb", "Mails to the trash")
	s.startWork(w, r, label, len(in.IDs), func(step func(int)) (any, error) {
		n, u, err := s.filter.DeleteEach(in.IDs, !in.KeepLists, step)
		return map[string]any{"moved": n, "unsubscribed": u}, err
	})
}

// stripMails takes the attachments out of mails as a long action of its own.
func (s *server) stripMails(w http.ResponseWriter, r *http.Request) {
	var in idsIn
	if !read(w, r, &in) {
		return
	}
	in.IDs = s.owned(r, in.IDs) // of one not an admin: of their mailbox only
	s.startWork(w, r, say(r, "Anhänge löschen", "Deleting attachments"), len(in.IDs), func(step func(int)) (any, error) {
		return s.filter.StripEach(in.IDs, step)
	})
}

// markSpam marks mails as spam or not as a long action of its own: its number at once.
func (s *server) markSpam(w http.ResponseWriter, r *http.Request) {
	var in idsIn
	if !read(w, r, &in) {
		return
	}
	in.IDs = s.owned(r, in.IDs) // of one not an admin: of their mailbox only
	// Not spam: back to the inbox only those in the junk folder; the others stay where they are.
	label := say(r, "Als kein Spam markieren", "Marking as not spam")
	if !in.Spam && s.anyInJunk(in.IDs) {
		label = say(r, "Kein Spam — zurück in den Posteingang", "Not spam — back to the inbox")
	}
	if in.Spam {
		label = say(r, "In den Spam-Ordner", "To the junk folder")
	}
	s.startWork(w, r, label, len(in.IDs), func(step func(int)) (any, error) {
		n, back, u, err := s.filter.MarkSpamEach(in.IDs, in.Spam, in.Learn, step)
		return map[string]any{"marked": n, "back": back, "unsubscribed": u}, err
	})
}

// anyInJunk says whether any of the mails is in a junk folder.
func (s *server) anyInJunk(ids []string) bool {
	cfg, err := s.filter.Cfg.Read()
	if err != nil {
		return true
	}
	for _, id := range ids {
		if m, ok := s.store.Get(id); ok && config.InJunkFolder(cfg, &m) {
			return true
		}
	}
	return false
}

// doProposal makes a change asked for in the chat, once confirmed on the page.
func (s *server) doProposal(w http.ResponseWriter, r *http.Request) {
	var p filter.Proposal
	if !read(w, r, &p) {
		return
	}
	marked, work, err := s.filter.DoProposal(p)
	switch {
	case errors.Is(err, filter.ErrBusy):
		fail(w, http.StatusConflict, errors.New(say(r, "Es läuft noch etwas — bitte warten", "Something is still under way — please wait")))
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		reply(w, map[string]int{"marked": marked, "work": work})
	}
}

// startWork answers at once — the action's number — and runs it on its own: the page shows its
// progress from /api/work, however long it takes, and no request waits for it.
func (s *server) startWork(w http.ResponseWriter, r *http.Request, label string, total int, run func(step func(int)) (any, error)) {
	id, err := s.filter.Start(label, total, run)
	if errors.Is(err, filter.ErrBusy) {
		fail(w, http.StatusConflict, errors.New(say(r, "Es läuft noch etwas — bitte warten", "Something is still under way — please wait")))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]int{"work": id})
}

// config is the settings for a handler; on an error said to the page, ok false.
func (s *server) config(w http.ResponseWriter) (*config.Config, bool) {
	cfg, err := s.cfg.Read()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return nil, false
	}
	return cfg, true
}

// brief is mails as a list shows them: without the beginning of their text, which a list never
// shows — a junk folder of ten thousand mails is 18 MB with it, a few without.
func brief(mails []store.Mail) []store.Mail {
	for i := range mails {
		mails[i].Snippet = ""
	}
	return mails
}

// spamList is the spam recognised that is still where it arrived.
func (s *server) spamList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	reply(w, map[string]any{"mails": brief(nonNil(s.store.All(s.sees(r, func(m *store.Mail) bool { return m.IsSpam() && !config.InJunk(cfg, m) }))))})
}

// junkList is the junk folders' mail, the newest first: what the AI took for no spam to be
// brought back, the rest to be looked through.
func (s *server) junkList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := brief(s.store.All(s.sees(r, func(m *store.Mail) bool { return config.InJunkFolder(cfg, m) })))
	slices.SortStableFunc(mails, func(a, b store.Mail) int { return b.Date.Compare(a.Date) })
	reply(w, map[string]any{"mails": nonNil(mails)})
}

// couponList are the coupons, those running out soonest first, those without a date last.
func (s *server) couponList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	all := s.store.All(s.sees(r, func(m *store.Mail) bool { return m.Coupon && !m.IsSpam() && !config.InJunk(cfg, m) }))
	kept := keptOf(cfg, all) // with the text's beginning, before brief drops it
	mails := brief(all)
	slices.SortStableFunc(mails, func(a, b store.Mail) int {
		switch {
		case a.CouponExpires == b.CouponExpires:
			return 0
		case a.CouponExpires == "":
			return 1
		case b.CouponExpires == "":
			return -1
		}
		return strings.Compare(a.CouponExpires, b.CouponExpires)
	})
	type coupon struct {
		store.Mail
		Expired bool `json:"expired"`
		Tick    bool `json:"tick"`
	}
	out := []coupon{}
	now := time.Now()
	cutoff := now.AddDate(0, -cfg.CleanupMonths(), 0)
	for i := range mails {
		out = append(out, coupon{Mail: mails[i], Expired: mails[i].Expired(now), Tick: !mails[i].Flagged && !kept[mails[i].ID] && filter.TickCoupon(mails[i], mails[i].Date.Before(cutoff), now)})
	}
	reply(w, map[string]any{"mails": out})
}

// keptOf are the IDs of those mails to be kept (Config.keeps), looked at with their text.
func keptOf(cfg *config.Config, mails []store.Mail) map[string]bool {
	kept := map[string]bool{}
	for i := range mails {
		if cfg.Keeps(&mails[i]) {
			kept[mails[i].ID] = true
		}
	}
	return kept
}

// bulkList are the automails, the newest first; ticked once older than the months set.
func (s *server) bulkList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	mails := brief(s.store.All(s.sees(r, func(m *store.Mail) bool { return cfg.IsBulk(m) && !config.InJunk(cfg, m) })))
	slices.SortStableFunc(mails, func(a, b store.Mail) int { return b.Date.Compare(a.Date) })
	type bulk struct {
		store.Mail
		Tick bool `json:"tick"`
	}
	out := []bulk{}
	cutoff := time.Now().AddDate(0, -cfg.CleanupMonths(), 0)
	for i := range mails {
		out = append(out, bulk{Mail: mails[i], Tick: !mails[i].Flagged && mails[i].Date.Before(cutoff)})
	}
	reply(w, map[string]any{"mails": out})
}

// shipmentList are the parcels' mails, the newest first, each with whether its parcel arrived:
// one of the mails with its number says delivered. A proof of posting is never "arrived": the
// person sent it, and keeps it.
func (s *server) shipmentList(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	all := s.store.All(s.sees(r, func(m *store.Mail) bool { return m.Shipment != "" && !m.IsSpam() && !config.InJunk(cfg, m) }))
	kept := keptOf(cfg, all) // with the text's beginning, before brief drops it
	mails := brief(all)
	arrived := filter.Arrivals(mails)
	done := filter.Superseded(mails)
	type shipment struct {
		store.Mail
		Arrived bool `json:"arrived"`
		Done    bool `json:"done,omitempty"` // a newer mail of its parcel is there: this one is done with
		Tick    bool `json:"tick"`
	}
	out := []shipment{}
	cutoff := time.Now().AddDate(0, -cfg.CleanupMonths(), 0)
	for _, m := range mails {
		tick := done[m.ID] || filter.TickParcel(m, arrived[m.ID], m.Date.Before(cutoff))
		out = append(out, shipment{Mail: m, Arrived: arrived[m.ID], Done: done[m.ID], Tick: !m.Flagged && !kept[m.ID] && tick})
	}
	// Auto: what Erledigte would tick goes on its own — the older mails of a parcel, and every one
	// older than the months set.
	reply(w, map[string]any{"mails": out, "auto": !cfg.Parcels.KeepAll && cfg.Bulk.DeleteOld})
}

// learned is what was taught: senders and rules, example mails, lists left, own domains.
func (s *server) learned(w http.ResponseWriter, r *http.Request) {
	l := s.store.Learned()
	// One not an admin: only the lists left by senders of their mailbox — nothing taught, no
	// examples, which are everyone's.
	if held := s.scope(r); held != "" {
		from := map[string]bool{}
		for _, m := range s.store.All(func(m *store.Mail) bool { return m.Account == held }) {
			from[strings.ToLower(m.FromAddr)] = true
		}
		var left []store.Left
		for _, u := range l.Unsubscribed {
			if from[strings.ToLower(u.Addr)] {
				left = append(left, u)
			}
		}
		reply(w, map[string]any{"unsubscribed": nonNilLeft(left), "spam": []store.Example{}, "ham": []store.Example{}, "senders": map[string]string{}})
		return
	}
	if l.Spam == nil {
		l.Spam = []store.Example{}
	}
	if l.Ham == nil {
		l.Ham = []store.Example{}
	}
	reply(w, l)
}

// forget forgets a sender or rule (its marks with it), or an example mail.
func (s *server) forget(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sender  string `json:"sender"`
		From    string `json:"from"`
		Subject string `json:"subject"`
	}
	if !read(w, r, &in) {
		return
	}
	if err := s.store.Unlearn(in.Sender, in.From, in.Subject); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// rule teaches a sender, a domain or a name as always spam or always not.
func (s *server) rule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
		Spam bool   `json:"spam"`
	}
	if !read(w, r, &in) {
		return
	}
	n, err := s.store.Rule(in.Text, in.Spam)
	if errors.Is(err, store.ErrOwn) {
		err = errors.New(say(r, "Eigene Domain — sie ist automatisch erwünscht, wenn der Mailserver die Mail als echt bestätigt; eine Regel dafür gibt es nicht.", "Own domain — wanted on its own when the mail server confirms the mail as genuine; there is no rule for it."))
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.filter.Log.Printf("rule %q: %s, %d mail(s) marked", store.RuleKey(in.Text), map[bool]string{true: "spam", false: "not spam"}[in.Spam], n)
	reply(w, map[string]int{"marked": n})
}

// settingsOut are the settings as the page gets them: the secrets only as set or not.
type settingsOut struct {
	Listen      string                 `json:"listen"`
	Users       []userOut              `json:"users"`
	HasKey      bool                   `json:"hasKey"`
	KeyFromEnv  bool                   `json:"keyFromEnv"`
	Provider    string                 `json:"provider"`
	Providers   map[string]providerOut `json:"providers"`
	Model       string                 `json:"model"`
	Accounts    []accountOut           `json:"accounts"`
	Minutes     int                    `json:"minutes"`
	Days        int                    `json:"days"`
	AllMail     bool                   `json:"allMail"`
	SpamAuto    bool                   `json:"spamAuto"`
	CouponsAuto bool                   `json:"couponsAuto"`
	BulkAuto    bool                   `json:"bulkAuto"`
	BulkKinds   []string               `json:"bulkKinds"`
	BulkChoices []string               `json:"bulkChoices"`
	KeepWords   []string               `json:"keepWords"`
	Unsubscribe bool                   `json:"unsubscribe"`
	Budget      float64                `json:"budget"`
	AutoSort    bool                   `json:"autoSort"`
	Cleanup     int                    `json:"cleanup"`
	Report      reportOut              `json:"report"`
	// Outside: the page answers from outside too, users with 2FA only; the proxy token only as
	// set or not.
	Outside       bool `json:"outside"`
	HasProxyToken bool `json:"hasProxyToken"`
	// ParcelsTidy: a parcel keeps only its newest mail.
	ParcelsTidy bool `json:"parcelsTidy"`
	// CodesTidy: codes' mails go once read and an hour old.
	CodesTidy bool `json:"codesTidy"`
	// ReviewsTidy: of the reviews and digests only the newest stays, the older go once read.
	ReviewsTidy bool      `json:"reviewsTidy"`
	Backup      backupOut `json:"backup"`
	Digest      digestOut `json:"digest"`
}

// digestOut is the daily digest as the page gets and sends it.
type digestOut struct {
	On       bool `json:"on"`
	Hour     int  `json:"hour"`
	MarkRead bool `json:"markRead"`
}

// backupOut is the weekly backup as the page gets and sends it.
type backupOut struct {
	On          bool   `json:"on"`
	Weekday     int    `json:"weekday"`
	Hour        int    `json:"hour"`
	Attachments bool   `json:"attachments"`
	Dir         string `json:"dir"`
	Keep        int    `json:"keep"`
}

// reportOut is the weekly review's settings as the page gets and sends them: its password only
// as set or not — sent, only when given anew.
type reportOut struct {
	Enabled     bool   `json:"enabled"`
	From        string `json:"from"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Password    string `json:"password,omitempty"`
	HasPassword bool   `json:"hasPassword"`
	Weekday     int    `json:"weekday"`
	Hour        int    `json:"hour"`
	Link        string `json:"link"`
}

type accountOut struct {
	Name        string   `json:"name"`
	Was         string   `json:"was,omitempty"`
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	User        string   `json:"user"`
	Password    string   `json:"password,omitempty"`
	HasPassword bool     `json:"hasPassword"`
	Folders     []string `json:"folders"`
	Trash       string   `json:"trash"`
	Junk        string   `json:"junk"`
	Review      *bool    `json:"review,omitempty"` // gets the weekly review; not sent: as it was
	Digest      *bool    `json:"digest,omitempty"` // gets the daily digest; not sent: as it was
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	out := settingsOut{
		Listen: cfg.Web.Listen, Users: usersOut(cfg), HasKey: cfg.ApiKey() != "",
		KeyFromEnv: providersOut(cfg)[cfg.Provider()].KeyFromEnv, Provider: cfg.Provider(), Providers: providersOut(cfg), Model: cfg.Model(), Accounts: []accountOut{},
		Minutes: cfg.Minutes(), Days: cfg.Days(), AllMail: cfg.Scan.All, SpamAuto: cfg.Spam.AutoMove, CouponsAuto: cfg.Coupons.DeleteExpired, BulkAuto: cfg.Bulk.DeleteOld,
		BulkKinds: cfg.BulkKinds(), BulkChoices: config.BulkChoices, KeepWords: cfg.KeepWords(),
		Unsubscribe: !cfg.Lists.StaySubscribed, Budget: cfg.Budget(), AutoSort: cfg.Anthropic.AutoSort, Cleanup: cfg.CleanupMonths(),
		Report: reportOut{Enabled: cfg.Report.Enabled, From: cfg.Report.From, Host: cfg.Report.Host, Port: cfg.Report.SMTPPort(), User: cfg.Report.User,
			HasPassword: cfg.Report.Password != "", Weekday: int(cfg.Report.Day()), Hour: cfg.Report.AtHour(), Link: cfg.Report.Link},
		Outside: cfg.Web.Outside, HasProxyToken: cfg.Web.ProxyToken != "", ParcelsTidy: !cfg.Parcels.KeepAll, CodesTidy: !cfg.Codes.KeepAll, ReviewsTidy: !cfg.Report.KeepAll,
		Digest: digestOut{On: cfg.Digest.On, Hour: cfg.Digest.AtHour(), MarkRead: !cfg.Digest.KeepUnread},
		Backup: backupOut{On: cfg.Backup.On, Weekday: int(cfg.Backup.Day()), Hour: cfg.Backup.AtHour(), Attachments: !cfg.Backup.NoAttachments,
			Dir: cfg.Backup.Dir, Keep: cfg.Backup.KeepCopies()},
	}
	for _, a := range cfg.Accounts {
		out.Accounts = append(out.Accounts, accountOut{Name: a.Name, Was: a.Name, Host: a.Host, Port: a.IMAPPort(), User: a.User, HasPassword: a.Password != "", Folders: a.FolderList(), Trash: a.Trash, Junk: a.Junk, Review: new(a.Reviewed() && cfg.Report.Enabled), Digest: new(a.Digested() && cfg.Digest.On)})
	}
	reply(w, out)
}

// settingsIn are the settings as the page sends them: a secret left empty stays as it was.
type settingsIn struct {
	Users       *[]userOut   `json:"users"`    // not sent: as they are
	Provider    string       `json:"provider"` // empty: as it is
	APIKey      string       `json:"apiKey"`
	RemoveKey   bool         `json:"removeKey"`
	Model       string       `json:"model"`
	Accounts    []accountOut `json:"accounts"`
	Minutes     int          `json:"minutes"`
	Days        int          `json:"days"`
	AllMail     *bool        `json:"allMail"`
	SpamAuto    bool         `json:"spamAuto"`
	CouponsAuto bool         `json:"couponsAuto"`
	BulkAuto    *bool        `json:"bulkAuto"`
	BulkKinds   []string     `json:"bulkKinds"`
	KeepWords   []string     `json:"keepWords"`
	Unsubscribe *bool        `json:"unsubscribe"`
	Budget      *float64     `json:"budget"`
	AutoSort    *bool        `json:"autoSort"`
	Cleanup     *int         `json:"cleanup"`
	Report      *reportOut   `json:"report"`
	Outside     *bool        `json:"outside"`
	Listen      *string      `json:"listen"`     // nil: as it is
	ProxyToken  string       `json:"proxyToken"` // empty: as it is
	NoProxy     bool         `json:"noProxyToken"`
	ParcelsTidy *bool        `json:"parcelsTidy"`
	CodesTidy   *bool        `json:"codesTidy"`
	ReviewsTidy *bool        `json:"reviewsTidy"`
	Backup      *backupOut   `json:"backup"`
	Digest      *digestOut   `json:"digest"`
}

// providerOut is an AI provider as the settings page shows it: its name, models to choose from,
// whether a key is kept for it — never the key — or comes from the environment.
type providerOut struct {
	config.ProviderInfo
	HasKey     bool `json:"hasKey"`
	KeyFromEnv bool `json:"keyFromEnv"`
}

func providersOut(cfg *config.Config) map[string]providerOut {
	out := map[string]providerOut{}
	for id, p := range config.Providers {
		kept := cfg.Anthropic.Keys[id]
		if id == config.Anthropic {
			kept = cfg.Anthropic.APIKey
		}
		out[id] = providerOut{ProviderInfo: p, HasKey: cfg.KeyOf(id) != "", KeyFromEnv: kept == "" && cfg.KeyOf(id) != ""}
	}
	return out
}

// putSettings saves the settings sent, checked; passwords and the key only when given anew.
func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if !read(w, r, &in) {
		return
	}
	var renamed [][2]string
	var users usersChange
	hadUsers := false
	err := s.cfg.ChangeThen(func(cfg *config.Config) error {
		renamed = nil
		hadUsers = len(cfg.Users) > 0
		if in.Users != nil {
			ch, err := setUsers(r, cfg, *in.Users)
			if err != nil {
				return err
			}
			users = ch
		}
		if in.Provider != "" {
			if _, ok := config.Providers[in.Provider]; !ok {
				return errors.New(say(r, "unbekannter KI-Provider", "unknown AI provider"))
			}
			cfg.Anthropic.Provider = in.Provider
			if in.Provider == config.Anthropic {
				cfg.Anthropic.Provider = ""
			}
		}
		// The key given is the provider's chosen; each provider keeps its own.
		if in.APIKey != "" {
			cfg.SetKey(cfg.Provider(), strings.TrimSpace(in.APIKey))
		} else if in.RemoveKey {
			cfg.SetKey(cfg.Provider(), "")
		}
		if in.Budget != nil {
			if *in.Budget < 0 || *in.Budget > 1000 {
				return errors.New(say(r, "das Budget liegt zwischen 0 und 1000 $", "the budget is between $0 and $1000"))
			}
			cfg.Anthropic.Budget = *in.Budget
		}
		if in.Cleanup != nil {
			if *in.Cleanup < 1 || *in.Cleanup > 120 {
				return errors.New(say(r, "Monate zwischen 1 und 120", "months between 1 and 120"))
			}
			cfg.Cleanup.Months = *in.Cleanup
		}
		if in.BulkAuto != nil {
			cfg.Bulk.DeleteOld = *in.BulkAuto
		}
		if in.BulkKinds != nil {
			for _, k := range in.BulkKinds {
				if !slices.Contains(config.BulkChoices, k) {
					return fmt.Errorf("%s: %q", say(r, "Unbekannte Art", "Unknown kind"), k)
				}
			}
			// The defaults are kept as none, so that later defaults reach them too.
			if slices.Equal(in.BulkKinds, config.BulkKinds) {
				in.BulkKinds = nil
			}
			cfg.Bulk.Kinds = in.BulkKinds
		}
		if in.KeepWords != nil {
			var words []string
			for _, w := range in.KeepWords {
				if w = strings.TrimSpace(w); w != "" && !slices.Contains(words, w) {
					words = append(words, w)
				}
			}
			if slices.Equal(words, config.KeepWords) {
				words = nil // empty, or as by default: the defaults
			}
			cfg.Bulk.Keep = words
		}
		if in.AutoSort != nil {
			cfg.Anthropic.AutoSort = *in.AutoSort
		}
		if in.Outside != nil {
			cfg.Web.Outside = *in.Outside
		}
		if in.Listen != nil {
			listen, err := listenAddress(*in.Listen)
			if err != nil {
				return errors.New(say(r, "Adresse: "+err.Error(), "address: "+err.Error()))
			}
			cfg.Web.Listen = listen
		}
		if in.ParcelsTidy != nil {
			cfg.Parcels.KeepAll = !*in.ParcelsTidy
		}
		if in.CodesTidy != nil {
			cfg.Codes.KeepAll = !*in.CodesTidy
		}
		if in.ReviewsTidy != nil {
			cfg.Report.KeepAll = !*in.ReviewsTidy
		}
		if d := in.Digest; d != nil {
			if d.Hour < 0 || d.Hour > 23 {
				return errors.New(say(r, "Überblick: die Uhrzeit stimmt nicht", "Digest: the hour is wrong"))
			}
			hour := d.Hour
			cfg.Digest = config.DigestConfig{Hour: &hour, KeepUnread: !d.MarkRead}
		}
		if b := in.Backup; b != nil {
			if b.Weekday < 0 || b.Weekday > 6 || b.Hour < 0 || b.Hour > 23 || b.Keep < 1 || b.Keep > 52 {
				return errors.New(say(r, "Sicherung: Tag, Uhrzeit oder Anzahl stimmt nicht", "Backup: day, hour or number is wrong"))
			}
			dir := strings.TrimSpace(b.Dir)
			if dir != "" && !filepath.IsAbs(dir) {
				return errors.New(say(r, "Sicherung: der Ordner ist ein ganzer Pfad, z. B. /mnt/nas/Mail-Backups", "Backup: the folder is a whole path, /mnt/nas/Mail-Backups say"))
			}
			if dir != "" {
				if info, err := os.Stat(dir); err != nil || !info.IsDir() {
					return errors.New(say(r, "Sicherung: den Ordner gibt es nicht — das NAS eingehängt?", "Backup: the folder is not there — the NAS mounted?"))
				}
			}
			day, hour := b.Weekday, b.Hour
			cfg.Backup = config.BackupConfig{On: b.On, Weekday: &day, Hour: &hour, NoAttachments: !b.Attachments, Dir: dir, Keep: b.Keep}
		}
		if t := strings.TrimSpace(in.ProxyToken); t != "" {
			if len(t) < 24 {
				return errors.New(say(r, "das Proxy-Token ist kürzer als 24 Zeichen — openssl rand -hex 32", "the proxy token is shorter than 24 characters — openssl rand -hex 32"))
			}
			cfg.Web.ProxyToken = t
		} else if in.NoProxy {
			cfg.Web.ProxyToken = ""
		}
		if rp := in.Report; rp != nil {
			from := strings.TrimSpace(rp.From)
			if from != "" {
				if a, err := mail.ParseAddress(from); err != nil || a.Address != from {
					return errors.New(say(r, "Wochenrückblick: die Absender-Adresse ist keine Mail-Adresse", "Weekly review: the sender address is no mail address"))
				}
			}
			if rp.Weekday < 0 || rp.Weekday > 6 || rp.Hour < 0 || rp.Hour > 23 || rp.Port < 0 || rp.Port > 65535 {
				return errors.New(say(r, "Wochenrückblick: Tag, Uhrzeit oder Port stimmt nicht", "Weekly review: day, hour or port is wrong"))
			}
			if rp.Link != "" && !strings.HasPrefix(rp.Link, "http://") && !strings.HasPrefix(rp.Link, "https://") {
				return errors.New(say(r, "Wochenrückblick: die Adresse der Seite beginnt mit http:// oder https://", "Weekly review: the page's address begins with http:// or https://"))
			}
			password := cfg.Report.Password
			if rp.Password != "" {
				password = rp.Password
			}
			day, hour := rp.Weekday, rp.Hour
			port := rp.Port
			if port == 465 {
				port = 0
			}
			cfg.Report = config.ReportConfig{From: from, Host: strings.TrimSpace(rp.Host), Port: port, User: strings.TrimSpace(rp.User),
				Password: password, Weekday: &day, Hour: &hour, Link: strings.TrimSpace(rp.Link), KeepAll: cfg.Report.KeepAll}
		}
		cfg.Anthropic.Model = strings.TrimSpace(in.Model)
		if cfg.Anthropic.Model == config.Providers[cfg.Provider()].Model {
			cfg.Anthropic.Model = ""
		}
		old := map[string]config.Account{}
		for _, a := range cfg.Accounts {
			old[a.Name] = a
		}
		cfg.Accounts = nil
		for _, a := range in.Accounts {
			acc := config.Account{Name: strings.TrimSpace(a.Name), Host: strings.TrimSpace(a.Host), Port: a.Port, User: strings.TrimSpace(a.User), Password: a.Password, Trash: strings.TrimSpace(a.Trash), Junk: strings.TrimSpace(a.Junk)}
			if acc.Port == 993 {
				acc.Port = 0
			}
			for _, f := range a.Folders {
				if f = strings.TrimSpace(f); f != "" && !slices.Contains(acc.Folders, f) {
					acc.Folders = append(acc.Folders, f)
				}
			}
			if acc.Password == "" {
				acc.Password = old[a.Was].Password
			}
			switch {
			case a.Review == nil:
				acc.Review = old[a.Was].Review
			case !*a.Review:
				acc.Review = new(false)
			}
			switch {
			case a.Digest == nil:
				acc.Digest = old[a.Was].Digest
			case !*a.Digest:
				acc.Digest = new(false)
			}
			cfg.Accounts = append(cfg.Accounts, acc)
			// Renamed: the same mailbox — its mails, their sorting and its history go along.
			if _, was := old[a.Was]; was && a.Was != acc.Name {
				renamed = append(renamed, [2]string{a.Was, acc.Name})
			}
		}
		cfg.Scan.Minutes, cfg.Scan.Days = max(in.Minutes, 0), max(in.Days, 0)
		if in.AllMail != nil {
			cfg.Scan.All = *in.AllMail
		}
		cfg.Spam.AutoMove, cfg.Coupons.DeleteExpired = in.SpamAuto, in.CouponsAuto
		if in.Unsubscribe != nil {
			cfg.Lists.StaySubscribed = !*in.Unsubscribe
		}
		// A mailbox renamed: those held to it follow.
		for _, rn := range renamed {
			for i := range cfg.Users {
				if cfg.Users[i].Account == rn[0] {
					cfg.Users[i].Account = rn[1]
				}
			}
		}
		// The weekly review and the daily digest go as the mailboxes are ticked for them — once the
		// sender is set up; there is no switch of their own on the page any more.
		sender := cfg.Report.From != "" && cfg.Report.Host != "" && cfg.Report.Password != ""
		cfg.Report.Enabled = sender && len(filter.Reviewable(cfg)) > 0
		cfg.Digest.On = sender && len(filter.Digested(cfg)) > 0
		if err := cfg.CheckUsers(); err != nil {
			return errors.New(say(r, usersErrorDE(err), err.Error()))
		}
		return nil
	}, func() {
		for _, r := range renamed {
			s.store.Rename(r[0], r[1])
			s.filter.History.Rename(r[0], r[1])
		}
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Users != nil {
		// The asker's own login stays — unless their own password changed: then a new one, and
		// every other login of theirs ends.
		var keep string
		if c, err := r.Cookie(sessionCookie); err == nil {
			keep = tokenKey(c.Value)
		}
		asker, _ := s.sessionUser(r)
		if users.ended[asker] {
			keep = ""
		}
		s.applyUsers(users, keep)
		if cfg, err := s.cfg.Read(); err == nil && asker != "" && users.ended[asker] {
			if _, still := cfg.User(asker); still {
				if err := s.startSession(w, r, asker); err != nil {
					fail(w, http.StatusInternalServerError, err)
					return
				}
			}
		}
		// The first users set up: who did it is logged in, as the first admin.
		if cfg, err := s.cfg.Read(); err == nil && !hadUsers && len(cfg.Users) > 0 {
			for _, u := range cfg.Users {
				if u.Admin {
					if err := s.startSession(w, r, u.Name); err != nil {
						fail(w, http.StatusInternalServerError, err)
						return
					}
					break
				}
			}
			s.filter.Log.Printf("users set up from %s", s.clientIP(r))
		}
	}
	s.filter.Log.Println("settings saved")
	s.filter.Wake()
	reply(w, map[string]bool{"ok": true})
}

// folders logs in to an account as the page has it and lists its folders: to choose from, and
// to see the login works. A password left empty is the one saved.
func (s *server) folders(w http.ResponseWriter, r *http.Request) {
	var in accountOut
	if !read(w, r, &in) {
		return
	}
	a := config.Account{Name: in.Name, Host: strings.TrimSpace(in.Host), Port: in.Port, User: strings.TrimSpace(in.User), Password: in.Password, Trash: in.Trash, Junk: in.Junk}
	if a.Password == "" {
		cfg, ok := s.config(w)
		if !ok {
			return
		}
		saved, _ := cfg.Account(in.Was)
		a.Password = saved.Password
	}
	folders, trash, junk, quota, err := mailbox.FoldersAndQuota(a, true)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]any{"folders": folders, "trash": trash, "junk": junk, "quota": quota})
}

func (s *server) logLines(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]any{"lines": s.logs.Lines()})
}

func nonNilLeft(l []store.Left) []store.Left {
	if l == nil {
		return []store.Left{}
	}
	return l
}

func nonNil(m []store.Mail) []store.Mail {
	if m == nil {
		return []store.Mail{}
	}
	return m
}

// read decodes the request's JSON, answering 400 if it cannot.
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// say is the text in the page's language.
func say(r *http.Request, de, en string) string {
	if r.Header.Get("X-Lang") == "en" || r.URL.Query().Get("lang") == "en" {
		return en
	}
	return de
}

// viewPolicy is how a mail is shown: in a frame of this page only, no script, no form, nothing
// from the network — a picture from the internet would tell the sender the mail was opened —
// its own styles kept. Links open in a new tab, outside the frame.
const viewPolicy = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; base-uri 'none'; form-action 'none'; " +
	"frame-ancestors 'self'; sandbox allow-popups allow-popups-to-escape-sandbox"

// viewWithImages is viewPolicy with the pictures from the internet let in, when someone asks for
// them — still no script, no form, nothing else.
const viewWithImages = "default-src 'none'; img-src data: https: http:; style-src 'unsafe-inline'; font-src data:; base-uri 'none'; form-action 'none'; " +
	"frame-ancestors 'self'; sandbox allow-popups allow-popups-to-escape-sandbox"

// trashOf is a saved mailbox's trash folder, found as when deleting.
func (s *server) trashOf(r *http.Request, name string) (config.Account, string, int, error) {
	cfg, err := s.cfg.Read()
	if err != nil {
		return config.Account{}, "", http.StatusInternalServerError, err
	}
	a, ok := cfg.Account(name)
	if !ok {
		return a, "", http.StatusNotFound, errors.New(say(r, "Postfach nicht gefunden — erst speichern", "Mailbox not found — save it first"))
	}
	_, trash, _, err := mailbox.AccountFolders(a)
	if err == nil && trash == "" {
		err = errors.New(say(r, "Kein Papierkorb gefunden — unter Postfächer eintragen", "No trash folder found — enter it under Mailboxes"))
	}
	if err != nil {
		return a, "", http.StatusBadGateway, err
	}
	return a, trash, 0, nil
}

// trashCount says how many mails a mailbox's trash holds: shown before it is emptied.
func (s *server) trashCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Account string `json:"account"`
	}
	if !read(w, r, &in) {
		return
	}
	a, trash, code, err := s.trashOf(r, in.Account)
	if err != nil {
		fail(w, code, err)
		return
	}
	n, err := mailbox.FolderCount(a, trash)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	reply(w, map[string]any{"count": n, "folder": trash})
}

// emptyTrash erases the mail in a mailbox's trash for good, when asked to on the page.
func (s *server) emptyTrash(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Account string `json:"account"`
	}
	if !read(w, r, &in) {
		return
	}
	a, trash, code, err := s.trashOf(r, in.Account)
	if err != nil {
		fail(w, code, err)
		return
	}
	n, err := mailbox.EmptyFolder(a, trash)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	s.filter.Log.Printf("%s: trash emptied, %d mail(s) erased", a.Name, n)
	reply(w, map[string]any{"erased": n, "folder": trash})
}

// viewMail is a mail as a page of its own, for the frame it is opened in: its HTML if it has any,
// else its text. Read from the mailbox each time, whole; not kept.
func (s *server) viewMail(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	if r.URL.Query().Get("images") == "1" {
		h.Set("Content-Security-Policy", viewWithImages)
	} else {
		h.Set("Content-Security-Policy", viewPolicy)
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	page := func(status int, body string) {
		w.WriteHeader(status)
		io.WriteString(w, `<!doctype html><meta charset="utf-8"><base target="_blank">`+body)
	}
	note := func(status int, text string) {
		page(status, `<p style="font:14px/1.5 sans-serif;color:#666;padding:12px">`+html.EscapeString(text)+`</p>`)
	}
	m, ok := s.store.Get(r.URL.Query().Get("id"))
	if held := s.scope(r); held != "" && m.Account != held {
		ok = false
	}
	if !ok {
		note(http.StatusNotFound, say(r, "Diese Mail ist nicht mehr da.", "This mail is gone."))
		return
	}
	cfg, err := s.cfg.Read()
	if err != nil {
		note(http.StatusInternalServerError, err.Error())
		return
	}
	a, ok := cfg.Account(m.Account)
	if !ok {
		note(http.StatusNotFound, say(r, "Das Postfach gibt es nicht mehr.", "The mailbox is gone."))
		return
	}
	text, isHTML, err := mailbox.MailText(a, m)
	switch {
	case err != nil:
		note(http.StatusBadGateway, err.Error())
	case isHTML:
		page(http.StatusOK, text)
	case text == "":
		note(http.StatusOK, say(r, "(kein Text)", "(no text)"))
	default:
		page(http.StatusOK, `<pre style="white-space:pre-wrap;word-wrap:break-word;font:14px/1.5 ui-monospace,monospace;margin:12px">`+html.EscapeString(text)+`</pre>`)
	}
}

// startExport begins backing up a saved mailbox as a ZIP, kept to be downloaded.
func (s *server) startExport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Account     string `json:"account"`
		Attachments bool   `json:"attachments"`
	}
	if !read(w, r, &in) {
		return
	}
	if err := s.filter.StartExport(in.Account, in.Attachments); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.filter.Log.Printf("%s: export started", in.Account)
	st, _ := s.filter.ExportStatus(in.Account)
	reply(w, st)
}

// exportDownload sends a mailbox's ZIP, as a file to save.
func (s *server) exportDownload(w http.ResponseWriter, r *http.Request) {
	path, file, ok := s.filter.ExportFile(r.URL.Query().Get("account"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New(say(r, "kein Export da", "no export there")))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	http.ServeContent(w, r, file, info.ModTime(), f)
}

// exportRemove removes a mailbox's ZIP from the machine.
func (s *server) exportRemove(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("account")
	if err := s.filter.RemoveExport(name); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.filter.Log.Printf("%s: export removed", name)
	reply(w, map[string]bool{"ok": true})
}

// exportStatus is how the export of a mailbox goes; none: {}.
func (s *server) exportStatus(w http.ResponseWriter, r *http.Request) {
	st, ok := s.filter.ExportStatus(r.URL.Query().Get("account"))
	if !ok {
		reply(w, map[string]any{})
		return
	}
	reply(w, st)
}

// startRestore puts the backup kept of a mailbox back into a mailbox — the same or another.
func (s *server) startRestore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target string `json:"target"` // the mailbox restored into
		From   string `json:"from"`   // the mailbox whose backup is restored
		File   string `json:"file"`   // or a backup in the folder set, by its name
	}
	if !read(w, r, &in) {
		return
	}
	if in.File != "" {
		cfg, ok := s.config(w)
		if !ok {
			return
		}
		path, err := s.filter.KeptPath(cfg, in.File)
		if err == nil {
			err = s.filter.StartRestore(in.Target, path, in.File, false)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		s.filter.Log.Printf("%s: restore from %s started", in.Target, in.File)
		st, _ := s.filter.RestoreStatus(in.Target)
		reply(w, st)
		return
	}
	path, file, ok := s.filter.ExportFile(in.From)
	if !ok {
		fail(w, http.StatusBadRequest, errors.New(say(r, "von diesem Postfach ist keine Sicherung da", "there is no backup of this mailbox")))
		return
	}
	if err := s.filter.StartRestore(in.Target, path, file, false); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.filter.Log.Printf("%s: restore from %s started", in.Target, file)
	st, _ := s.filter.RestoreStatus(in.Target)
	reply(w, st)
}

// maxUpload is the biggest ZIP taken to restore.
const maxUpload = 20 << 30

// uploadRestore takes a ZIP sent as the request's body and puts it back into the mailbox target:
// written to a file of its own first, removed once restored.
func (s *server) uploadRestore(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("target")
	name := filepath.Base(r.URL.Query().Get("name"))
	dir := filepath.Join(s.cfg.Dir(), "exports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	f, err := os.CreateTemp(dir, "upload-*.zip")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.filter.StartRestore(target, f.Name(), name, true)
	}
	if err != nil {
		os.Remove(f.Name())
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.filter.Log.Printf("%s: restore from %s (uploaded) started", target, name)
	st, _ := s.filter.RestoreStatus(target)
	reply(w, st)
}

// restoreStatus is how the restore into a mailbox goes; none: {}.
func (s *server) restoreStatus(w http.ResponseWriter, r *http.Request) {
	st, ok := s.filter.RestoreStatus(r.URL.Query().Get("target"))
	if !ok {
		reply(w, map[string]any{})
		return
	}
	reply(w, st)
}

// keptBackups are the weekly backups in the folder set, the newest first.
func (s *server) keptBackups(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.config(w)
	if !ok {
		return
	}
	kept, err := s.filter.KeptBackups(cfg)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if kept == nil {
		kept = []filter.Kept{}
	}
	reply(w, map[string]any{"kept": kept, "dir": cfg.Backup.Folder()})
}

// listenAddress is the address the page is to answer on, as typed: host and port, or the port
// alone — ":8596" on every address, "localhost:8596" on this machine only. Empty: the default.
func listenAddress(in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return ":8596", nil
	}
	if !strings.Contains(in, ":") {
		in = ":" + in
	}
	_, port, err := net.SplitHostPort(in)
	if err != nil {
		return "", fmt.Errorf("Host:Port, etwa :8596 oder localhost:8596")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("der Port liegt zwischen 1 und 65535")
	}
	return in, nil
}
