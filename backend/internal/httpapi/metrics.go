package httpapi

// Minimal Prometheus-text metrics (plan §4.3), dependency-free:
// HTTP request counts and latency sums by route pattern and
// status class, plus apiCache hit/miss counters. Exposed at
// /metrics only when WEEB_METRICS_TOKEN is set, and only to
// callers presenting that token.

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type metricsRegistry struct {
	mu       sync.Mutex
	requests map[string]int64   // key: route|status
	latency  map[string]float64 // key: route, seconds sum
	latCount map[string]int64
	cacheHit int64
	cacheMis int64
	started  time.Time
}

func newMetrics() *metricsRegistry {
	return &metricsRegistry{
		requests: map[string]int64{},
		latency:  map[string]float64{},
		latCount: map[string]int64{},
		started:  time.Now(),
	}
}

func (m *metricsRegistry) observe(route string, status int, d time.Duration) {
	if route == "" {
		route = "unmatched"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[fmt.Sprintf("%s|%d", route, status)]++
	m.latency[route] += d.Seconds()
	m.latCount[route]++
}

func (m *metricsRegistry) cache(hit bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if hit {
		m.cacheHit++
	} else {
		m.cacheMis++
	}
}

func (m *metricsRegistry) render() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var b strings.Builder
	b.WriteString("# HELP weebclone_http_requests_total HTTP requests by route pattern and status.\n")
	b.WriteString("# TYPE weebclone_http_requests_total counter\n")
	keys := make([]string, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, "|", 2)
		fmt.Fprintf(&b, "weebclone_http_requests_total{route=%q,status=%q} %d\n", parts[0], parts[1], m.requests[k])
	}
	b.WriteString("# HELP weebclone_http_request_duration_seconds_sum HTTP request latency sum by route pattern.\n")
	b.WriteString("# TYPE weebclone_http_request_duration_seconds_sum counter\n")
	rkeys := make([]string, 0, len(m.latency))
	for k := range m.latency {
		rkeys = append(rkeys, k)
	}
	sort.Strings(rkeys)
	for _, k := range rkeys {
		fmt.Fprintf(&b, "weebclone_http_request_duration_seconds_sum{route=%q} %f\n", k, m.latency[k])
		fmt.Fprintf(&b, "weebclone_http_request_duration_seconds_count{route=%q} %d\n", k, m.latCount[k])
	}
	fmt.Fprintf(&b, "weebclone_cache_hits_total %d\n", m.cacheHit)
	fmt.Fprintf(&b, "weebclone_cache_misses_total %d\n", m.cacheMis)
	fmt.Fprintf(&b, "weebclone_uptime_seconds %f\n", time.Since(m.started).Seconds())
	return b.String()
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	token := os.Getenv("WEEB_METRICS_TOKEN")
	if token == "" {
		http.NotFound(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || !constTimeEqual(strings.TrimPrefix(auth, "Bearer "), token) {
		writeErrR(w, r, http.StatusUnauthorized, "metrics token required")
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Write([]byte(s.metrics.render()))
}
