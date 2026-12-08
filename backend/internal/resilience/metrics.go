package resilience

// Perf plan P6.1: upstream latency histogram, exported in
// Prometheus text by the httpapi /metrics handler. The label is
// the upstream host (weebcentral.com, mangapill.com,
// api.myanimelist.net, image CDNs) — the closest stable identity
// a transport-level observer has for "source".

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var upstreamBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type upstreamHist struct {
	counts []uint64
	sum    float64
	count  uint64
}

var (
	upstreamMu    sync.Mutex
	upstreamHists = map[string]*upstreamHist{}
)

func observeUpstream(host string, d time.Duration) {
	upstreamMu.Lock()
	defer upstreamMu.Unlock()
	h := upstreamHists[host]
	if h == nil {
		h = &upstreamHist{counts: make([]uint64, len(upstreamBuckets)+1)}
		upstreamHists[host] = h
	}
	v := d.Seconds()
	i := len(upstreamBuckets)
	for j, b := range upstreamBuckets {
		if v <= b {
			i = j
			break
		}
	}
	h.counts[i]++
	h.sum += v
	h.count++
}

// RenderUpstream returns the Prometheus text for
// weeb_upstream_duration_seconds{source,op}.
func RenderUpstream() string {
	upstreamMu.Lock()
	defer upstreamMu.Unlock()
	if len(upstreamHists) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# HELP weeb_upstream_duration_seconds Upstream round-trip latency by host.\n")
	b.WriteString("# TYPE weeb_upstream_duration_seconds histogram\n")
	keys := make([]string, 0, len(upstreamHists))
	for k := range upstreamHists {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := upstreamHists[k]
		var cum uint64
		for i, bound := range upstreamBuckets {
			cum += h.counts[i]
			fmt.Fprintf(&b, "weeb_upstream_duration_seconds_bucket{source=%q,op=%q,le=%q} %d\n",
				k, "roundtrip", strconv.FormatFloat(bound, 'g', -1, 64), cum)
		}
		cum += h.counts[len(upstreamBuckets)]
		fmt.Fprintf(&b, "weeb_upstream_duration_seconds_bucket{source=%q,op=%q,le=\"+Inf\"} %d\n", k, "roundtrip", cum)
		fmt.Fprintf(&b, "weeb_upstream_duration_seconds_sum{source=%q,op=%q} %f\n", k, "roundtrip", h.sum)
		fmt.Fprintf(&b, "weeb_upstream_duration_seconds_count{source=%q,op=%q} %d\n", k, "roundtrip", h.count)
	}
	return b.String()
}
