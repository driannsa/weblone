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
	"strconv"
	"strings"
	"sync"
	"time"

	"weebclone/internal/imgproxy"
	"weebclone/internal/resilience"
	"weebclone/internal/store"
)

type metricsRegistry struct {
	mu       sync.Mutex
	requests map[string]int64   // key: route|status
	latency  map[string]float64 // key: route, seconds sum
	latCount map[string]int64
	reqHist  map[string]*histogram // key: route (perf plan P6.1)
	vitals   map[string]int64      // web-vitals beacon counts by metric name (P6.2)
	cacheHit int64
	cacheMis int64
	started  time.Time
}

func newMetrics() *metricsRegistry {
	return &metricsRegistry{
		requests: map[string]int64{},
		latency:  map[string]float64{},
		latCount: map[string]int64{},
		reqHist:  map[string]*histogram{},
		vitals:   map[string]int64{},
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
	h := m.reqHist[route]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(histBuckets)+1)}
		m.reqHist[route] = h
	}
	h.observe(d.Seconds())
}

// vital records one web-vitals beacon report (perf plan P6.2).
func (m *metricsRegistry) vital(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vitals[name]++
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
	renderHistogram(&b, "weeb_request_duration_seconds", "HTTP request latency by route pattern.", m.reqHist, "route")
	vkeys := make([]string, 0, len(m.vitals))
	for k := range m.vitals {
		vkeys = append(vkeys, k)
	}
	sort.Strings(vkeys)
	if len(vkeys) > 0 {
		b.WriteString("# HELP weeb_web_vitals_total Web-vitals reports received by metric name.\n")
		b.WriteString("# TYPE weeb_web_vitals_total counter\n")
		for _, k := range vkeys {
			fmt.Fprintf(&b, "weeb_web_vitals_total{name=%q} %d\n", k, m.vitals[k])
		}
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
	// Perf plan P6.1: the request histograms above plus the
	// upstream (resilience), DB (store) and resize (imgproxy)
	// histograms each package maintains.
	w.Write([]byte(s.metrics.render() +
		resilience.RenderUpstream() +
		store.RenderDBMetrics() +
		imgproxy.RenderResize() +
		imgproxy.RenderDiskCache()))
}

// ---------- histograms (perf plan P6.1) ----------

// histBuckets are the shared latency buckets (seconds) for every
// histogram this service exports.
var histBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type histogram struct {
	counts []uint64 // len(histBuckets)+1; last is +Inf
	sum    float64
	count  uint64
}

func (h *histogram) observe(v float64) {
	i := len(histBuckets)
	for j, b := range histBuckets {
		if v <= b {
			i = j
			break
		}
	}
	// Prometheus buckets are cumulative; store per-bucket and
	// accumulate at render time.
	h.counts[i]++
	h.sum += v
	h.count++
}

func renderHistogram(b *strings.Builder, name, help string, series map[string]*histogram, labelName string) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s histogram\n", name, help, name)
	keys := make([]string, 0, len(series))
	for k := range series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := series[k]
		var cum uint64
		for i, bound := range histBuckets {
			cum += h.counts[i]
			fmt.Fprintf(b, "%s_bucket{%s=%q,le=%q} %d\n", name, labelName, k, strconv.FormatFloat(bound, 'g', -1, 64), cum)
		}
		cum += h.counts[len(histBuckets)]
		fmt.Fprintf(b, "%s_bucket{%s=%q,le=\"+Inf\"} %d\n", name, labelName, k, cum)
		fmt.Fprintf(b, "%s_sum{%s=%q} %f\n", name, labelName, k, h.sum)
		fmt.Fprintf(b, "%s_count{%s=%q} %d\n", name, labelName, k, h.count)
	}
}
