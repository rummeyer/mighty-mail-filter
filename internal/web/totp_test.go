package web

import (
	"mighty-mail-filter/internal/config"

	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// RFC 6238's test vector: the secret "12345678901234567890", at 59 seconds, 287082 (SHA-1).
func TestTOTPCode(t *testing.T) {
	secret := totpBase32.EncodeToString([]byte("12345678901234567890"))
	if got, _ := totpCode(secret, 59/totpPeriod); got != "287082" {
		t.Errorf("%s", got)
	}
	if matchTOTP(secret, "287 082", time.Unix(59, 0)) < 0 || matchTOTP(secret, "000000", time.Unix(59, 0)) >= 0 {
		t.Error("match")
	}
}

// Set up, confirmed with a code; then logging in asks for the code, takes it once, and trusts
// the browser: asked for the password only after that.
func TestTOTPLogin(t *testing.T) {
	s := testServer(t)
	h := s.Routes()
	home := "127.0.0.1:1"
	w := do(h, "PUT", "/api/settings", `{"users":[{"name":"Admin","admin":true,"password":"`+testPassword+`"}]}`, home)
	if w.Code != 200 {
		t.Fatalf("users: %d %s", w.Code, w.Body)
	}
	admin := w.Result().Cookies()[0]
	w = do(h, "POST", "/api/totp/setup", `{"name":"Admin"}`, home, admin)
	var setup struct{ Secret, QR string }
	json.Unmarshal(w.Body.Bytes(), &setup)
	if w.Code != 200 || setup.Secret == "" || !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	step := totpStep(time.Now())
	code := func(d int64) string { c, _ := totpCode(setup.Secret, step+d); return c }
	if w := do(h, "POST", "/api/totp/confirm", `{"name":"Admin","code":"000000"}`, home, admin); w.Code != 400 {
		t.Errorf("wrong code taken: %d", w.Code)
	}
	if w := do(h, "POST", "/api/totp/confirm", `{"name":"Admin","code":"`+code(0)+`"}`, home, admin); w.Code != 200 {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	// At home the password is enough; from outside — open to it — the code too.
	if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`"}`, "10.0.0.7:1"); w.Code != 200 {
		t.Errorf("at home without the code: %d %s", w.Code, w.Body)
	}
	s.cfg.Change(func(c *config.Config) error { c.Web.Outside = true; return nil })
	login := func(code string, cookies ...*http.Cookie) *httpResult {
		w := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`","code":"`+code+`"}`, "203.0.113.7:1", cookies...)
		return &httpResult{w.Code, w.Body.String(), w.Result().Cookies()}
	}
	if r := login(""); r.code != 401 || !strings.Contains(r.body, `"code":true`) {
		t.Errorf("without the code: %d %s", r.code, r.body)
	}
	if r := login(code(0)); r.code != 401 {
		t.Errorf("the code used to confirm, again: %d", r.code)
	}
	r := login(code(1))
	if r.code != 200 {
		t.Fatalf("with the code: %d %s", r.code, r.body)
	}
	var trusted *http.Cookie
	for _, c := range r.cookies {
		if c.Name == trustedCookie {
			trusted = c
		}
	}
	if trusted == nil || trusted.Path != "/api/login" || !trusted.HttpOnly {
		t.Fatalf("trusted: %+v", r.cookies)
	}
	if r := login("", trusted); r.code != 200 {
		t.Errorf("a trusted browser asked again: %d %s", r.code, r.body)
	}
	// Removed: the password alone; the browsers trusted forgotten.
	if w := do(h, "POST", "/api/totp/remove", `{"name":"Admin"}`, home, admin); w.Code != 200 {
		t.Fatalf("remove: %d", w.Code)
	}
	// Without 2FA: no login from outside at all; at home the password, as ever.
	if r := login(""); r.code != 403 {
		t.Errorf("after removing, from outside: %d %s", r.code, r.body)
	}
	if w := do(h, "POST", "/api/login", `{"name":"Admin","password":"`+testPassword+`"}`, "10.0.0.7:1"); w.Code != 200 {
		t.Errorf("after removing, at home: %d %s", w.Code, w.Body)
	}
	if len(s.trusted) != 0 {
		t.Errorf("trusted left: %v", s.trusted)
	}
}

type httpResult struct {
	code    int
	body    string
	cookies []*http.Cookie
}
