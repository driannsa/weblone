package mal

// Cross-account isolation — the hard invariant of the per-account
// MAL model (owner's final directive 2026-12-08: per-account MAL
// stands; no owner gate). No user may ever read or sync another
// user's MAL library or tokens. Every gated route resolves the
// caller from the signed session and acts on that account's link
// only; there is no route that takes an account parameter.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// enroll runs a full login → callback flow for the mock's current
// @me account and returns the issued session cookie value.
func enroll(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "http://app.example/api/mal/login", nil))
	loc, _ := url.Parse(rec.Header().Get("Location"))
	state := loc.Query().Get("state")
	if state == "" {
		t.Fatal("login redirect carried no state")
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET",
		"http://app.example/api/mal/callback?code=abc&state="+state, nil))
	if !strings.Contains(rec.Header().Get("Location"), "mal=connected") {
		t.Fatalf("callback = %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName {
			return ck.Value
		}
	}
	t.Fatal("callback issued no session cookie")
	return ""
}

func sessionCookieReq(c *Client, cookie, method, target string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
	return r
}

func TestCrossAccountIsolation(t *testing.T) {
	c, m, _ := newTestClient(t)
	mux := http.NewServeMux()
	c.Register(mux)

	// Two different MAL accounts enroll on the same deployment.
	m.meName = "alice"
	aliceCookie := enroll(t, mux)
	m.meName = "bob"
	bobCookie := enroll(t, mux)

	// Give each link distinct token values so any cross-account
	// read is visible.
	exp := time.Now().Unix() + 86400
	c.store.SaveOAuthTokens(provider, "acc-alice", "ref-alice", exp, "alice")
	c.store.SaveOAuthTokens(provider, "acc-bob", "ref-bob", exp, "bob")

	// Each session sees exactly its own account and link.
	for cookie, want := range map[string]string{aliceCookie: "alice", bobCookie: "bob"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, sessionCookieReq(c, cookie, "GET", "http://app.example/api/mal/status"))
		body := rec.Body.String()
		if !strings.Contains(body, `"account":"`+want+`"`) || !strings.Contains(body, `"linked":true`) {
			t.Fatalf("status for %s = %s", want, body)
		}
	}

	// A validly-signed session for an account with NO link cannot
	// read anyone's library: list refuses (not linked), and its
	// status reports linked:false rather than borrowing a link.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "carol", "GET", "http://app.example/api/mal/list", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("carol /api/mal/list = %d, want 401 (no link of her own)", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "carol", "GET", "http://app.example/api/mal/status", nil))
	if !strings.Contains(rec.Body.String(), `"linked":false`) {
		t.Fatalf("carol status = %s, want linked:false", rec.Body.String())
	}

	// Alice unlinks: only HER tokens are deleted. Bob's link —
	// tokens and library access — is untouched.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionCookieReq(c, aliceCookie, "POST", "http://app.example/api/mal/unlink"))
	if rec.Code != http.StatusOK {
		t.Fatalf("alice unlink = %d", rec.Code)
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "alice"); ok {
		t.Fatal("alice's tokens survived her own unlink")
	}
	acc, ref, _, ok := c.store.GetOAuthTokens(provider, "bob")
	if !ok || acc != "acc-bob" || ref != "ref-bob" {
		t.Fatalf("bob's tokens were disturbed by alice's unlink: ok=%v acc=%q ref=%q", ok, acc, ref)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionCookieReq(c, bobCookie, "GET", "http://app.example/api/mal/list"))
	if rec.Code != http.StatusOK {
		t.Fatalf("bob /api/mal/list after alice's unlink = %d, want 200", rec.Code)
	}

	// Token values are account-scoped in the store itself: alice's
	// (now deleted) slot never aliases bob's.
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "alice"); ok {
		t.Fatal("alice token slot resurrected")
	}
}
