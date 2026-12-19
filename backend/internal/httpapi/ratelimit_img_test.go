package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"weebclone/internal/ratelimit"
)

func TestRateLimitImageClass(t *testing.T) {
	srv := svcTestServer(t)
	// Exhaust the read limiter; image routes must still pass on
	// their own limiter.
	srv.limRead = ratelimit.New(1, 1)
	srv.limImg = ratelimit.New(100, 100)
	h := srv.rateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	for _, path := range []string{"/api/hot", "/api/hot"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		_ = rec
	}
	for _, path := range []string{"/i/abc123", "/img"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s = %d, want 200 (image limiter)", path, rec.Code)
		}
	}
}
