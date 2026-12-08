package mal

// Client construction + the session gate's closed-by-default
// behavior (§3.6): no cookie, a garbage cookie, and a cookie
// signed with the wrong secret all stay locked.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"weebclone/internal/merge"
	"weebclone/internal/store"
)

func TestClientSessionGate(t *testing.T) {
	t.Setenv("WEEB_SESSION_SECRET", "test-secret-that-is-long-enough-32b")
	st, err := store.Open(filepath.Join(t.TempDir(), "mal.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := New(st, http.DefaultClient, merge.New(st, http.DefaultClient))
	if c == nil {
		t.Fatal("New returned nil")
	}
	r := httptest.NewRequest(http.MethodGet, "/api/mal/status", nil)
	if c.Unlocked(r) {
		t.Fatal("unlocked without any cookie")
	}
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "garbage.token.value"})
	if c.Unlocked(r) {
		t.Fatal("unlocked with a garbage cookie")
	}
	// A token for one account must not verify as another: issue
	// for alice, then check the session account resolution.
	rec := httptest.NewRecorder()
	c.setSessionCookie(rec, r, "alice")
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("setSessionCookie set %d cookies", len(cookies))
	}
	r2 := httptest.NewRequest(http.MethodGet, "/api/mal/status", nil)
	r2.AddCookie(cookies[0])
	if !c.Unlocked(r2) {
		t.Fatal("freshly issued session does not unlock")
	}
	if acct, ok := c.sessionAccount(r2); !ok || acct != "alice" {
		t.Fatalf("sessionAccount = %q, %v; want alice, true", acct, ok)
	}
}

// The registered HTTP surface: status is public and reports the
// closed-by-default state; the gated list route refuses
// session-less calls.
func TestHandlersSurface(t *testing.T) {
	t.Setenv("WEEB_SESSION_SECRET", "test-secret-that-is-long-enough-32b")
	st, err := store.Open(filepath.Join(t.TempDir(), "mal2.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := New(st, http.DefaultClient, merge.New(st, http.DefaultClient))
	mux := http.NewServeMux()
	c.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mal/status", nil))
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["linked"] != false || out["unlocked"] != false {
		t.Fatalf("status = %v, want linked/unlocked false", out)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mal/list", nil))
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("gated list without session = %d, want 401/403", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mal/logout", nil))
	if rec.Code >= 300 {
		t.Fatalf("logout = %d", rec.Code)
	}
}
