package resilience

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRT struct {
	calls *atomic.Int32
	fn    func(call int) (*http.Response, error)
}

func (f fakeRT) RoundTrip(req *http.Request) (*http.Response, error) {
	return f.fn(int(f.calls.Add(1)))
}

func resp(status int) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader("x")),
	}
}

func get(t *testing.T, tr *Transport) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequest("GET", "http://upstream.test/data", nil)
	if err != nil {
		t.Fatal(err)
	}
	return tr.RoundTrip(req)
}

func TestRetriesOn5xxThenSucceeds(t *testing.T) {
	calls := &atomic.Int32{}
	tr := &Transport{
		Base: fakeRT{calls, func(n int) (*http.Response, error) {
			if n < 3 {
				return resp(500), nil
			}
			return resp(200), nil
		}},
		Sleep:  func(time.Duration) {},
		Thresh: 100, // keep the breaker out of this test
	}
	r, err := get(t, tr)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != 200 || calls.Load() != 3 {
		t.Fatalf("status=%d calls=%d, want 200 after 3 calls", r.StatusCode, calls.Load())
	}
}

func TestBreakerOpensAfterThreshold(t *testing.T) {
	calls := &atomic.Int32{}
	tr := &Transport{
		Base: fakeRT{calls, func(n int) (*http.Response, error) {
			return nil, errors.New("connection refused")
		}},
		Sleep:    func(time.Duration) {},
		Thresh:   3,
		MaxRetry: 0, // one attempt per RoundTrip (plus default would retry; set explicitly below)
	}
	// MaxRetry<=0 means default 2 retries; each RoundTrip below makes
	// up to 3 attempts, so the breaker opens during the first call.
	_, _ = get(t, tr)
	before := calls.Load()
	_, err := get(t, tr)
	if err == nil || !strings.Contains(err.Error(), "circuit open") {
		t.Fatalf("second call err = %v, want circuit open", err)
	}
	if calls.Load() != before {
		t.Fatal("breaker open but the upstream was still called")
	}
	if !tr.BreakerOpen("upstream.test") {
		t.Fatal("BreakerOpen reports closed")
	}
}

func TestClientErrorDoesNotTripBreaker(t *testing.T) {
	calls := &atomic.Int32{}
	tr := &Transport{
		Base:   fakeRT{calls, func(n int) (*http.Response, error) { return resp(404), nil }},
		Sleep:  func(time.Duration) {},
		Thresh: 2,
	}
	for i := 0; i < 4; i++ {
		r, err := get(t, tr)
		if err != nil || r.StatusCode != 404 {
			t.Fatalf("call %d: status/err = %v/%v", i, r, err)
		}
	}
	if tr.BreakerOpen("upstream.test") {
		t.Fatal("404s tripped the breaker")
	}
}
