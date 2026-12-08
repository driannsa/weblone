package httpapi

// Perf plan P1.5 (gzip) and P1.6 (ETag / Cache-Control) middleware.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
)

// ---------- gzip (P1.5) ----------

// gzipResponse buffers the response until it either ends or
// crosses the 1KB threshold: small responses are not worth
// compressing. Once compressing, it streams through gzip.
// Content-Length set by the handler is dropped when the body is
// transformed.
type gzipResponse struct {
	http.ResponseWriter
	buf     bytes.Buffer
	status  int
	gz      *gzip.Writer
	started bool // encoding decided
	plain   bool
}

func (g *gzipResponse) WriteHeader(code int) {
	if g.status == 0 {
		g.status = code
	}
}

func (g *gzipResponse) decide() {
	g.started = true
	if g.status == 0 {
		g.status = 200
	}
	if g.buf.Len() < 1024 {
		g.plain = true
		g.ResponseWriter.WriteHeader(g.status)
		g.ResponseWriter.Write(g.buf.Bytes())
		return
	}
	h := g.ResponseWriter.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(g.status)
	g.gz = gzip.NewWriter(g.ResponseWriter)
	g.gz.Write(g.buf.Bytes())
}

func (g *gzipResponse) Write(p []byte) (int, error) {
	if !g.started {
		g.buf.Write(p)
		if g.buf.Len() >= 1024 {
			g.decide()
		}
		return len(p), nil
	}
	if g.plain {
		return g.ResponseWriter.Write(p)
	}
	return g.gz.Write(p)
}

func (g *gzipResponse) finish() {
	if !g.started {
		g.decide()
	}
	if g.gz != nil {
		g.gz.Close()
	}
}

// gzipMiddleware compresses responses ≥1KB for clients that
// accept gzip. Skipped: the image proxy (already-encoded bytes),
// auth-gated MAL routes (per the perf plan's security note), and
// requests with a Range header.
func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			r.Header.Get("Range") != "" ||
			r.URL.Path == "/img" ||
			strings.HasPrefix(r.URL.Path, "/api/mal/") {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipResponse{ResponseWriter: w}
		next.ServeHTTP(g, r)
		g.finish()
	})
}

// ---------- ETag + Cache-Control (P1.6) ----------

// etagResponse buffers a cacheable GET response so an ETag can be
// computed over the exact body before anything is written.
type etagResponse struct {
	http.ResponseWriter
	buf    bytes.Buffer
	status int
}

func (e *etagResponse) WriteHeader(code int) {
	if e.status == 0 {
		e.status = code
	}
}

func (e *etagResponse) Write(p []byte) (int, error) {
	if e.status == 0 {
		e.status = 200
	}
	return e.buf.Write(p)
}

// cacheableGET reports whether a path gets public caching +
// ETags. Chapter payloads (per-user read state nearby) and all
// MAL routes are deliberately excluded.
func cacheableGET(path string) bool {
	switch {
	case path == "/api/hot", path == "/api/genres", path == "/api/browse":
		return true
	case strings.HasPrefix(path, "/api/latest/"), strings.HasPrefix(path, "/api/series/"):
		// /api/series/{id}/chapters is a sub-resource of the same
		// public catalog data.
		return true
	}
	return false
}

func (s *Server) etagMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !cacheableGET(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		e := &etagResponse{ResponseWriter: w}
		next.ServeHTTP(e, r)
		status := e.status
		if status == 0 {
			status = 200
		}
		h := w.Header()
		if status == 200 && e.buf.Len() > 0 {
			sum := sha256.Sum256(e.buf.Bytes())
			etag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
			if h.Get("Cache-Control") == "" {
				h.Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
			}
			h.Set("ETag", etag)
			if match := r.Header.Get("If-None-Match"); match != "" &&
				(match == etag || match == "*") {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.WriteHeader(status)
		io.Copy(w, &e.buf)
	})
}
