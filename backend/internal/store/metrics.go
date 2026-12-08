package store

// Perf plan P6.1: DB latency histogram for the hot read ops,
// exported via the httpapi /metrics handler.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var dbBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1}

type dbHist struct {
	counts []uint64
	sum    float64
	count  uint64
}

var (
	dbMu    sync.Mutex
	dbHists = map[string]*dbHist{}
)

func observeDB(op string, d time.Duration) {
	dbMu.Lock()
	defer dbMu.Unlock()
	h := dbHists[op]
	if h == nil {
		h = &dbHist{counts: make([]uint64, len(dbBuckets)+1)}
		dbHists[op] = h
	}
	v := d.Seconds()
	i := len(dbBuckets)
	for j, b := range dbBuckets {
		if v <= b {
			i = j
			break
		}
	}
	h.counts[i]++
	h.sum += v
	h.count++
}

// RenderDBMetrics returns the Prometheus text for
// weeb_db_duration_seconds{op}.
func RenderDBMetrics() string {
	dbMu.Lock()
	defer dbMu.Unlock()
	if len(dbHists) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# HELP weeb_db_duration_seconds SQLite op latency for hot read paths.\n")
	b.WriteString("# TYPE weeb_db_duration_seconds histogram\n")
	keys := make([]string, 0, len(dbHists))
	for k := range dbHists {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := dbHists[k]
		var cum uint64
		for i, bound := range dbBuckets {
			cum += h.counts[i]
			fmt.Fprintf(&b, "weeb_db_duration_seconds_bucket{op=%q,le=%q} %d\n",
				k, strconv.FormatFloat(bound, 'g', -1, 64), cum)
		}
		cum += h.counts[len(dbBuckets)]
		fmt.Fprintf(&b, "weeb_db_duration_seconds_bucket{op=%q,le=\"+Inf\"} %d\n", k, cum)
		fmt.Fprintf(&b, "weeb_db_duration_seconds_sum{op=%q} %f\n", k, h.sum)
		fmt.Fprintf(&b, "weeb_db_duration_seconds_count{op=%q} %d\n", k, h.count)
	}
	return b.String()
}
