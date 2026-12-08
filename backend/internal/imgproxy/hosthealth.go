package imgproxy

// Per-host failure tracking (silent-merge plan C3): 3 failures
// inside 5 minutes deprioritize a host when the chapter page
// alternates are ordered. A host is NEVER removed from the
// allowlist for failures — deprioritization only changes attempt
// order, and a success clears the record.

import (
	"sync"
	"time"
)

type hostRecord struct {
	fails  []time.Time
	downAt time.Time
}

var (
	hostMu      sync.Mutex
	hostRecords = map[string]*hostRecord{}
)

// recordHostResult notes a fetch outcome for a host.
func recordHostResult(host string, ok bool) {
	if host == "" {
		return
	}
	hostMu.Lock()
	defer hostMu.Unlock()
	if ok {
		delete(hostRecords, host)
		return
	}
	rec := hostRecords[host]
	if rec == nil {
		rec = &hostRecord{}
		hostRecords[host] = rec
	}
	now := time.Now()
	rec.fails = append(rec.fails, now)
	// keep only the trailing 5 minutes
	cut := now.Add(-5 * time.Minute)
	kept := rec.fails[:0]
	for _, t := range rec.fails {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	rec.fails = kept
}

// HostDeprioritized reports whether a host has >=3 failures in
// the trailing 5 minutes.
func HostDeprioritized(host string) bool {
	hostMu.Lock()
	defer hostMu.Unlock()
	rec := hostRecords[host]
	if rec == nil {
		return false
	}
	cut := time.Now().Add(-5 * time.Minute)
	n := 0
	for _, t := range rec.fails {
		if t.After(cut) {
			n++
		}
	}
	return n >= 3
}
