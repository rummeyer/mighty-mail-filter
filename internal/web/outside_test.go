package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
)

// via is a request as a proxy sends it: from its own address, the client's in X-Forwarded-For,
// with the proxy token if given.
func via(h http.Handler, method, path, body, proxy, client, token string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = proxy
	r.Header.Set("X-Forwarded-For", client)
	if token != "" {
		r.Header.Set("X-Proxy-Token", token)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const proxyToken = "0123456789abcdef0123456789abcdef"

// Open to the outside: only users with 2FA from there, a proxy believed at home or with the
// token — Caddy in Docker, at 172.x, is not at home, or the whole internet would be.
func TestFromOutside(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h) // the admin "Admin", no 2FA, logged in at home
	s.cfg.Change(func(c *config.Config) error { c.Web.Outside, c.Web.ProxyToken = true, proxyToken; return nil })

	// Caddy in Docker without the token: neither at home nor believed — its own address counts.
	if ip := s.clientIP(func() *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "172.18.0.2:1"
		r.Header.Set("X-Forwarded-For", "192.168.1.20")
		return r
	}()); ip.String() != "172.18.0.2" || atHome(ip) {
		t.Fatalf("an unknown proxy in Docker: %v, at home %v", ip, atHome(ip))
	}
	// With the token, the client it forwards counts: from outside here.
	if w := via(h, "GET", "/api/status", "", "172.18.0.2:1", "203.0.113.5", proxyToken, cookie); w.Code != http.StatusUnauthorized {
		t.Errorf("a session without 2FA from outside: %d", w.Code)
	}
	if w := via(h, "GET", "/api/status", "", "172.18.0.2:1", "192.168.1.20", proxyToken, cookie); w.Code != 200 {
		t.Errorf("the same session at home, through the proxy: %d", w.Code)
	}
	if w := via(h, "GET", "/api/session", "", "172.18.0.2:1", "203.0.113.5", proxyToken); strings.Contains(w.Body.String(), "Admin") || !strings.Contains(w.Body.String(), `"typed":true`) {
		t.Errorf("the names shown outside: %s", w.Body)
	}
	if w := via(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`, "172.18.0.2:1", "203.0.113.5", proxyToken); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "2FA") {
		t.Errorf("a login without 2FA from outside: %d %s", w.Code, w.Body)
	}

	// The admin sets up 2FA: from outside, password and code.
	secret, _ := newTOTPSecret()
	s.cfg.Change(func(c *config.Config) error { c.Users[0].TOTP = secret; return nil })
	w := via(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`, "172.18.0.2:1", "203.0.113.5", proxyToken)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"code":true`) {
		t.Fatalf("the code asked for: %d %s", w.Code, w.Body)
	}
	code, _ := totpCode(secret, totpStep(time.Now()))
	w = via(h, "POST", "/api/login", `{"password":"`+testPassword+`","code":"`+code+`"}`, "172.18.0.2:1", "203.0.113.5", proxyToken)
	if w.Code != 200 {
		t.Fatalf("login with 2FA from outside: %d %s", w.Code, w.Body)
	}
	var outside *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			outside = c
		}
	}
	if w := via(h, "GET", "/api/status", "", "172.18.0.2:1", "203.0.113.5", proxyToken, outside); w.Code != 200 {
		t.Errorf("logged in with 2FA, from outside: %d", w.Code)
	}

	// A wrong token: the proxy's own address, not at home — and the outside session as any.
	if w := via(h, "GET", "/api/status", "", "172.18.0.2:1", "192.168.1.20", "wrong", cookie); w.Code != 200 {
		// the home session is the admin's, who now has 2FA: allowed anywhere
		t.Errorf("a wrong token, the admin with 2FA: %d", w.Code)
	}

	// Closed again: nobody from outside, whatever the login.
	s.cfg.Change(func(c *config.Config) error { c.Web.Outside = false; return nil })
	if w := via(h, "GET", "/api/status", "", "172.18.0.2:1", "203.0.113.5", proxyToken, outside); w.Code != http.StatusForbidden {
		t.Errorf("home only again: %d", w.Code)
	}
}

// Without users the page needs no login — at home; from outside nobody gets in so.
func TestNoUsersNotFromOutside(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	s.cfg.Change(func(c *config.Config) error { c.Web.Outside = true; return nil })
	if w := do(h, "GET", "/api/status", "", "192.168.1.20:1"); w.Code != 200 {
		t.Errorf("at home without users: %d", w.Code)
	}
	if w := do(h, "GET", "/api/status", "", "203.0.113.5:1"); w.Code != http.StatusUnauthorized {
		t.Errorf("from outside without users: %d", w.Code)
	}
	if w := do(h, "POST", "/api/login", `{}`, "203.0.113.5:1"); w.Code != http.StatusForbidden {
		t.Errorf("a login from outside without users: %d", w.Code)
	}
}

// The settings: open to the outside and the proxy token, which is never sent back.
func TestOutsideSettings(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	cookie := loggedIn(t, s, h)
	if w := do(h, "PUT", "/api/settings", `{"outside":true,"proxyToken":"short"}`, "192.168.1.20:1", cookie); w.Code != http.StatusBadRequest {
		t.Errorf("a short token: %d", w.Code)
	}
	if w := do(h, "PUT", "/api/settings", `{"outside":true,"proxyToken":"`+proxyToken+`"}`, "192.168.1.20:1", cookie); w.Code != 200 {
		t.Fatalf("saved: %d %s", w.Code, w.Body)
	}
	cfg, _ := s.cfg.Read()
	if !cfg.Web.Outside || cfg.Web.ProxyToken != proxyToken {
		t.Errorf("kept: %+v", cfg.Web)
	}
	w := do(h, "GET", "/api/settings", "", "192.168.1.20:1", cookie)
	if strings.Contains(w.Body.String(), proxyToken) || !strings.Contains(w.Body.String(), `"hasProxyToken":true`) {
		t.Errorf("the token sent back: %s", w.Body)
	}
	if w := do(h, "PUT", "/api/settings", `{"outside":false}`, "192.168.1.20:1", cookie); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if cfg, _ := s.cfg.Read(); cfg.Web.Outside || cfg.Web.ProxyToken != proxyToken {
		t.Errorf("closed, the token kept: %+v", cfg.Web)
	}
}

// From outside the name is typed: a capital letter or a space around it is not a wrong name.
func TestTypedNameIgnoresCaseAndSpaces(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	loggedIn(t, s, h) // the admin "Admin"
	if w := do(h, "POST", "/api/login", `{"name":" admin ","password":"`+testPassword+`"}`, "192.168.1.20:1"); w.Code != 200 {
		t.Errorf("typed as admin: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/login", `{"name":"someone","password":"`+testPassword+`"}`, "192.168.1.20:1"); w.Code != http.StatusUnauthorized {
		t.Errorf("a name not there: %d", w.Code)
	}
}

// Many logins failing from outside, from many addresses — a botnet: all from outside wait; at
// home they go on.
func TestManyAddressesFromOutside(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	loggedIn(t, s, h)
	s.cfg.Change(func(c *config.Config) error { c.Web.Outside = true; return nil })
	for i := 0; i < maxAllFailures; i++ {
		do(h, "POST", "/api/login", `{"name":"Admin","password":"wrong"}`, "203.0.113."+strconv.Itoa(i+1)+":1")
	}
	if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`"}`, "198.51.100.9:1"); w.Code != http.StatusTooManyRequests {
		t.Errorf("a new address from outside: %d", w.Code)
	}
	if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`"}`, "192.168.1.20:1"); w.Code != 200 {
		t.Errorf("at home meanwhile: %d %s", w.Code, w.Body)
	}
}
