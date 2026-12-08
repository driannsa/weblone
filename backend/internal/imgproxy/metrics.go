package imgproxy

// Perf plan P6.1: resize latency histogram by target-width
// bucket, exported via the httpapi /metrics handler.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var resizeBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5}

type resizeHist struct {
	counts []uint64
	sum    float64
	count  uint64
}

var (
	resizeMu    sync.Mutex
	resizeHists = map[string]*resizeHist{}
)

func widthBucket(w int) string {
	switch {
	case w <= 300:
		return "le300"
	case w <= 600:
		return "le600"
	case w <= 1200:
		return "le1200"
	default:
		return "gt1200"
	}
}

func observeResize(width int, d time.Duration) {
	resizeMu.Lock()
	defer resizeMu.Unlock()
	k := widthBucket(width)
	h := resizeHists[k]
	if h == nil {
		h = &resizeHist{counts: make([]uint64, len(resizeBuckets)+1)}
		resizeHists[k] = h
	}
	v := d.Seconds()
	i := len(resizeBuckets)
	for j, b := range resizeBuckets {
		if v <= b {
			i = j
			break
		}
	}
	h.counts[i]++
	h.sum += v
	h.count++
}

// Disk tier counters (perf plan P4.5), same package-global
// pattern as the resize histogram above.
var (
	diskMu        sync.Mutex
	diskHits      uint64
	diskMisses    uint64
	diskWrites    uint64
	diskEvictions uint64
)

func recordDiskHit()      { diskMu.Lock(); diskHits++; diskMu.Unlock() }
func recordDiskMiss()     { diskMu.Lock(); diskMisses++; diskMu.Unlock() }
func recordDiskWrite()    { diskMu.Lock(); diskWrites++; diskMu.Unlock() }
func recordDiskEviction() { diskMu.Lock(); diskEvictions++; diskMu.Unlock() }

// RenderDiskCache returns the Prometheus text for the
// weeb_imgproxy_disk_* counters; empty until the disk tier
// sees its first event.
func RenderDiskCache() string {
	diskMu.Lock()
	defer diskMu.Unlock()
	if diskHits+diskMisses+diskWrites+diskEvictions == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# HELP weeb_imgproxy_disk_events_total Disk image cache events by kind.\n")
	b.WriteString("# TYPE weeb_imgproxy_disk_events_total counter\n")
	fmt.Fprintf(&b, "weeb_imgproxy_disk_events_total{event=\"hit\"} %d\n", diskHits)
	fmt.Fprintf(&b, "weeb_imgproxy_disk_events_total{event=\"miss\"} %d\n", diskMisses)
	fmt.Fprintf(&b, "weeb_imgproxy_disk_events_total{event=\"write\"} %d\n", diskWrites)
	fmt.Fprintf(&b, "weeb_imgproxy_disk_events_total{event=\"eviction\"} %d\n", diskEvictions)
	return b.String()
}

// RenderResize returns the Prometheus text for
// weeb_imgproxy_resize_seconds{width_bucket}.
func RenderResize() string {
	resizeMu.Lock()
	defer resizeMu.Unlock()
	if len(resizeHists) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# HELP weeb_imgproxy_resize_seconds Image decode+resize+encode latency by target width bucket.\n")
	b.WriteString("# TYPE weeb_imgproxy_resize_seconds histogram\n")
	keys := make([]string, 0, len(resizeHists))
	for k := range resizeHists {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := resizeHists[k]
		var cum uint64
		for i, bound := range resizeBuckets {
			cum += h.counts[i]
			fmt.Fprintf(&b, "weeb_imgproxy_resize_seconds_bucket{width_bucket=%q,le=%q} %d\n",
				k, strconv.FormatFloat(bound, 'g', -1, 64), cum)
		}
		cum += h.counts[len(resizeBuckets)]
		fmt.Fprintf(&b, "weeb_imgproxy_resize_seconds_bucket{width_bucket=%q,le=\"+Inf\"} %d\n", k, cum)
		fmt.Fprintf(&b, "weeb_imgproxy_resize_seconds_sum{width_bucket=%q} %f\n", k, h.sum)
		fmt.Fprintf(&b, "weeb_imgproxy_resize_seconds_count{width_bucket=%q} %d\n", k, h.count)
	}
	return b.String()
}
