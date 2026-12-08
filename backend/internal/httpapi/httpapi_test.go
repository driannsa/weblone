package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"weebclone/internal/ratelimit"
	"weebclone/internal/sources/weebcentral"
	"weebclone/internal/store"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	return New(st, nil, nil, func(w http.ResponseWriter, r *http.Request) {}, nil)
}

func get(t *testing.T, h http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	rec := get(t, testServer(t).Handler(), "/healthz", nil)
	if rec.Code != 200 {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestReadyzFailsWithoutSources(t *testing.T) {
	// No sources are registered in this test binary, so readiness
	// must fail and name the failing check (§3.3).
	rec := get(t, testServer(t).Handler(), "/readyz", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "sources_registered") {
		t.Fatalf("readyz body does not name the failing check: %s", rec.Body.String())
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := get(t, testServer(t).Handler(), "/api/genres", nil)
	if rec.Code != 200 {
		t.Fatalf("genres = %d", rec.Code)
	}
	for h, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if got := rec.Header().Get(h); got != want {
			t.Errorf("header %s = %q, want %q", h, got, want)
		}
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("no CSP header")
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("no X-Request-ID header")
	}
}

func TestCORSAllowlist(t *testing.T) {
	h := testServer(t).Handler()

	// Allowed origin is reflected, with Vary: Origin.
	rec := get(t, h, "/api/genres", map[string]string{"Origin": "https://cloned.up.railway.app"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://cloned.up.railway.app" {
		t.Errorf("allowed origin ACAO = %q", got)
	}
	if rec.Header().Get("Vary") != "Origin" {
		t.Error("missing Vary: Origin")
	}

	// Disallowed origin gets no ACAO header.
	rec = get(t, h, "/api/genres", map[string]string{"Origin": "https://evil.example"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("evil origin ACAO = %q, want empty", got)
	}

	// Preflight from a disallowed origin is refused.
	req := httptest.NewRequest("OPTIONS", "/api/genres", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("evil preflight = %d, want 403", rec.Code)
	}

	// No-Origin (native client) requests succeed untouched.
	rec = get(t, h, "/api/genres", nil)
	if rec.Code != 200 {
		t.Errorf("no-origin request = %d, want 200", rec.Code)
	}
}

func TestRateLimit(t *testing.T) {
	srv := testServer(t)
	srv.limRead = ratelimit.New(60, 1) // burst 1
	h := srv.Handler()
	if rec := get(t, h, "/api/genres", nil); rec.Code != 200 {
		t.Fatalf("first request = %d", rec.Code)
	}
	rec := get(t, h, "/api/genres", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("429 without Retry-After")
	}
}

func TestValidationAndErrorShape(t *testing.T) {
	h := testServer(t).Handler()

	rec := get(t, h, "/api/search?q="+strings.Repeat("x", 201), nil)
	if rec.Code != 400 {
		t.Fatalf("long query = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"request_id"`) {
		t.Errorf("error body lacks request_id: %s", rec.Body.String())
	}

	rec = get(t, h, "/api/browse?sort=Nope", nil)
	if rec.Code != 400 {
		t.Fatalf("bad sort = %d, want 400", rec.Code)
	}
	rec = get(t, h, "/api/browse?order=Sideways", nil)
	if rec.Code != 400 {
		t.Fatalf("bad order = %d, want 400", rec.Code)
	}
}

// §3.1 item 1: with WeebCentral disabled (wc == nil), a chapter id
// that misses every store lookup must 404, not panic.
func TestSvcChapterNilWCGuard(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{store: st, wc: nil}
	_, err = srv.svcChapter(context.Background(), "no-such-chapter")
	if !errors.Is(err, weebcentral.ErrNotFound) {
		t.Fatalf("svcChapter err = %v, want ErrNotFound", err)
	}
}

func TestOpenAPIServed(t *testing.T) {
	h := testServer(t).Handler()
	rec := get(t, h, "/api/openapi.yaml", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "openapi: 3.1.0") {
		t.Fatalf("openapi.yaml = %d", rec.Code)
	}
	rec = get(t, h, "/api/version", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"version"`) {
		t.Fatalf("version = %d: %s", rec.Code, rec.Body.String())
	}
	rec = get(t, h, "/metrics", nil)
	if rec.Code != 404 {
		t.Fatalf("metrics without token configured = %d, want 404", rec.Code)
	}
}
