package httpapi

// Perf plan P1.5/P1.6/P6.2 tests: gzip threshold + exclusions,
// ETag/304 on cacheable GETs only, vitals beacon.

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func bigBodyHandler(s *Server) http.Handler {
	return s.gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(strings.Repeat(`{"x":1},`, 300)))
	}))
}

func TestGzipCompressesLargeResponses(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest("GET", "/api/search?q=x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	bigBodyHandler(s).ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	if len(raw) < 1024 {
		t.Fatalf("decompressed body = %d bytes, want the full payload", len(raw))
	}
}

func TestGzipSkipsSmallAndMAL(t *testing.T) {
	s := &Server{}
	small := s.gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	req := httptest.NewRequest("GET", "/api/search?q=x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	small.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("small response was gzipped")
	}
	// MAL routes are never compressed (perf plan security note).
	req = httptest.NewRequest("GET", "/api/mal/status", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	bigBodyHandler(s).ServeHTTP(rec, req)
	// bigBodyHandler is the gzip middleware around a handler; the
	// MAL skip lives in the middleware's path check, so exercise
	// it directly:
	rec = httptest.NewRecorder()
	s.gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", 3000)))
	})).ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("/api/mal/* response was gzipped")
	}
}

func TestETagAnd304(t *testing.T) {
	s := &Server{}
	h := s.etagMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"genres":[]}`))
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/genres", nil))
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag on cacheable GET")
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "stale-while-revalidate=300") {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	req := httptest.NewRequest("GET", "/api/genres", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: status %d, want 304", rec.Code)
	}
	// Chapter payloads are never cached this way.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/chapter/abc", nil))
	if rec.Header().Get("ETag") != "" {
		t.Fatal("ETag leaked onto /api/chapter")
	}
}

func TestVitalsBeacon(t *testing.T) {
	s := testServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/vitals", strings.NewReader(`{"name":"LCP","value":1234.5,"route":"#/browse"}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("vitals: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/vitals", strings.NewReader(`{"bogus":1}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("vitals invalid: status %d, want 400", rec.Code)
	}
}
