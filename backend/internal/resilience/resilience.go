// Package resilience wraps an http.RoundTripper with the retry /
// backoff / circuit-breaker behaviour plan §3.4 asks for, keyed by
// upstream host: idempotent GETs retry up to twice with jittered
// exponential backoff (honouring Retry-After), and a host whose
// requests fail 5 times in a row is circuit-broken for a cooldown
// so a flapping upstream stops costing every request a timeout.
//
// Only transport-level errors and 5xx/429 responses count as
// failures; a 4xx is the upstream answering correctly.
package resilience

import (
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type hostState struct {
	failures  int
	openUntil time.Time
	halfOpen  bool
}

type Transport struct {
	Base     http.RoundTripper
	MaxRetry int           // extra attempts for GETs (default 2)
	BaseWait time.Duration // first backoff (default 200ms)
	Cooldown time.Duration // breaker open duration (default 30s)
	Thresh   int           // consecutive failures to open (default 5)

	mu    sync.Mutex
	hosts map[string]*hostState
	etags etagCache // conditional-GET cache (perf plan P3.3)
	Sleep func(time.Duration) // injectable for tests
	Now   func() time.Time    // injectable for tests
}

func (t *Transport) base() http.RoundTripper {
	if t.Base != nil {
		return t.Base
	}
	return http.DefaultTransport
}

func (t *Transport) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Transport) sleep(d time.Duration) {
	if t.Sleep != nil {
		t.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (t *Transport) maxRetry() int {
	if t.MaxRetry > 0 {
		return t.MaxRetry
	}
	return 2
}

func (t *Transport) thresh() int {
	if t.Thresh > 0 {
		return t.Thresh
	}
	return 5
}

func (t *Transport) cooldown() time.Duration {
	if t.Cooldown > 0 {
		return t.Cooldown
	}
	return 30 * time.Second
}

func (t *Transport) baseWait() time.Duration {
	if t.BaseWait > 0 {
		return t.BaseWait
	}
	return 200 * time.Millisecond
}

// BreakerOpen reports whether host is currently circuit-broken.
func (t *Transport) BreakerOpen(host string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.hosts[host]
	return st != nil && t.now().Before(st.openUntil)
}

func (t *Transport) state(host string) *hostState {
	if t.hosts == nil {
		t.hosts = map[string]*hostState{}
	}
	st, ok := t.hosts[host]
	if !ok {
		st = &hostState{}
		t.hosts[host] = st
	}
	return st
}

func (t *Transport) record(host string, failed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.state(host)
	if !failed {
		st.failures = 0
		st.openUntil = time.Time{}
		st.halfOpen = false
		return
	}
	st.failures++
	if st.halfOpen || st.failures >= t.thresh() {
		st.openUntil = t.now().Add(t.cooldown())
		st.halfOpen = false
	}
}

// admit reports whether a request to host may proceed. After the
// cooldown, exactly one half-open probe is admitted.
func (t *Transport) admit(host string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.state(host)
	if t.now().Before(st.openUntil) {
		return false
	}
	if !st.openUntil.IsZero() && !st.halfOpen {
		st.halfOpen = true // this request is the probe
	}
	return true
}

func retryAfter(resp *http.Response, fallback time.Duration) time.Duration {
	if resp == nil {
		return fallback
	}
	if v := resp.Header.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return fallback
}

// shared is the transport the running server was built with, so
// other packages can ask about breaker state (silent-merge plan
// C1) without threading the instance through every call.
var shared *Transport

// New builds a Transport over base and registers it as the
// shared instance for BreakerOpen queries.
func New(base http.RoundTripper) *Transport {
	t := &Transport{Base: base}
	shared = t
	return t
}

// BreakerOpen reports whether the circuit for host is currently
// open on the shared transport. No shared transport (tests,
// tools) means "not open" — fail-open by design.
func BreakerOpen(host string) bool {
	t := shared
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.hosts[host]
	return st != nil && t.now().Before(st.openUntil)
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Conditional GET (perf plan P3.3): revalidate against the
	// cached ETag for this URL when the caller did not set one.
	if req.Method == http.MethodGet && req.Header.Get("If-None-Match") == "" {
		if e := t.etags.get(req.URL.String()); e != nil {
			req = req.Clone(req.Context())
			req.Header.Set("If-None-Match", e.etag)
		}
	}
	host := req.URL.Host
	start := time.Now()
	defer func() { observeUpstream(host, time.Since(start)) }()
	if !t.admit(host) {
		return nil, fmt.Errorf("resilience: circuit open for %s", host)
	}
	attempts := 1
	if req.Method == http.MethodGet {
		attempts += t.maxRetry()
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				break
			}
			req = req.Clone(req.Context())
			req.Body = body
		}
		resp, err := t.base().RoundTrip(req)
		if err != nil {
			lastErr = err
			t.record(host, true)
			if i < attempts-1 {
				t.sleep(t.backoff(i, nil))
				continue
			}
			return nil, err
		}
		failed := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		t.record(host, failed)
		if failed && i < attempts-1 {
			wait := t.backoff(i, resp)
			// Drain + close so the connection can be reused.
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			t.sleep(wait)
			continue
		}
		if req.Method == http.MethodGet {
			return t.conditional(req, resp)
		}
		return resp, nil
	}
	return nil, lastErr
}

func (t *Transport) backoff(attempt int, resp *http.Response) time.Duration {
	wait := t.baseWait() << attempt
	jitter := time.Duration(rand.Int63n(int64(t.baseWait())))
	wait += jitter
	if ra := retryAfter(resp, 0); ra > 0 {
		wait = ra
	}
	if wait > 10*time.Second {
		wait = 10 * time.Second
	}
	return wait
}
