package mal

// Owner gate tests (owner directive 2026-12-08): this deployment
// is single-user. MAL sync serves only the owner's account; any
// other MAL account is rejected at the OAuth callback and its
// sessions are refused by every gated route.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// loginFlow drives /api/mal/login and returns the state parameter
// from the authorize redirect.
func loginState(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "http://app.example/api/mal/login", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login: status %d, want 302", rec.Code)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	state := loc.Query().Get("state")
	if state == "" {
		t.Fatal("login redirect carried no state")
	}
	return state
}

// A MAL account that is not the owner completes the OAuth dance
// at MAL but is refused at our callback: no tokens stored, no
// session cookie, and a redirect whose reason says owner-only.
func TestOwnerGateRejectsNonOwnerCallback(t *testing.T) {
	c, m, _ := newTestClient(t)
	c.owner = "gotthea" // the mock @me account is "rooks"
	mux := http.NewServeMux()
	c.Register(mux)

	state := loginState(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET",
		"http://app.example/api/mal/callback?code=abc&state="+state, nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("callback: status %d, want 302", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if strings.Contains(loc, "mal=connected") {
		t.Fatalf("non-owner login connected: %q", loc)
	}
	if !strings.Contains(loc, "owner+only") && !strings.Contains(loc, "owner%20only") {
		t.Fatalf("callback reason does not say owner-only: %q", loc)
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); ok {
		t.Fatal("tokens were stored for a non-owner account")
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName && ck.Value != "" {
			t.Fatal("a session cookie was issued to a non-owner account")
		}
	}
	_ = m
}

// The owner's own login passes the gate — case-insensitively —
// and stores tokens + issues the session as before.
func TestOwnerGateAllowsOwnerCallback(t *testing.T) {
	c, _, _ := newTestClient(t)
	c.owner = "ROOKS" // mock @me is "rooks"; compare must fold case
	mux := http.NewServeMux()
	c.Register(mux)

	state := loginState(t, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET",
		"http://app.example/api/mal/callback?code=abc&state="+state, nil))
	if !strings.Contains(rec.Header().Get("Location"), "mal=connected") {
		t.Fatalf("owner callback: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	if _, _, _, ok := c.store.GetOAuthTokens(provider, "rooks"); !ok {
		t.Fatal("owner tokens were not stored")
	}
}

// Even if tokens for a non-owner account somehow exist in the
// store, a session naming that account is refused: status reports
// locked and a gated route returns 403. The owner's session
// works.
func TestOwnerGateRefusesNonOwnerSession(t *testing.T) {
	c, _, _ := newTestClient(t)
	c.owner = "gotthea"
	c.store.SaveOAuthTokens(provider, "acc-x", "ref-x", time.Now().Unix()+86400, "someoneelse")
	c.store.SaveOAuthTokens(provider, "acc-o", "ref-o", time.Now().Unix()+86400, "gotthea")
	mux := http.NewServeMux()
	c.Register(mux)

	// Non-owner session: status must not report unlocked/linked.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "someoneelse", "GET", "http://app.example/api/mal/status", nil))
	if !strings.Contains(rec.Body.String(), `"unlocked":false`) {
		t.Fatalf("non-owner status = %s, want unlocked:false", rec.Body.String())
	}
	// Non-owner session: gated route refuses with 403.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "someoneelse", "GET", "http://app.example/api/mal/list", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-owner /api/mal/list = %d, want 403", rec.Code)
	}
	// Owner session: status reports unlocked + linked.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "gotthea", "GET", "http://app.example/api/mal/status", nil))
	if !strings.Contains(rec.Body.String(), `"unlocked":true`) || !strings.Contains(rec.Body.String(), `"linked":true`) {
		t.Fatalf("owner status = %s, want unlocked:true linked:true", rec.Body.String())
	}
	// The gate's owner comparison folds case (a differently-cased
	// spelling of the owner still counts as the owner session).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, sessionReq(c, "GOTTHEA", "GET", "http://app.example/api/mal/status", nil))
	if !strings.Contains(rec.Body.String(), `"unlocked":true`) {
		t.Fatalf("case-folded owner status = %s, want unlocked:true", rec.Body.String())
	}
}

// With no owner configured (local dev), the gate is open: the
// historical per-account behaviour is unchanged.
func TestOwnerGateOpenWhenUnset(t *testing.T) {
	c, _, _ := newTestClient(t)
	if c.owner != "" {
		t.Fatal("test client unexpectedly has an owner")
	}
	if !c.isOwner("anyone") {
		t.Fatal("isOwner must pass for everyone when WEEB_MAL_OWNER is unset")
	}
}
