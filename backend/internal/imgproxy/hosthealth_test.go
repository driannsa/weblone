package imgproxy

// Silent-merge C3: host deprioritization thresholds and the
// retry classification for upstream fetches.

import (
	"errors"
	"testing"
)

func TestHostDeprioritization(t *testing.T) {
	const host = "cdn-test.example"
	if HostDeprioritized(host) {
		t.Fatal("unknown host deprioritized")
	}
	recordHostResult(host, false)
	recordHostResult(host, false)
	if HostDeprioritized(host) {
		t.Fatal("2 failures deprioritized, want threshold 3")
	}
	recordHostResult(host, false)
	if !HostDeprioritized(host) {
		t.Fatal("3 failures not deprioritized")
	}
	// A success clears the record entirely.
	recordHostResult(host, true)
	if HostDeprioritized(host) {
		t.Fatal("success did not clear deprioritization")
	}
	// Empty host is a no-op.
	recordHostResult("", false)
}

func TestRetryableFetchErr(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("status 500"), true},
		{errors.New("status 503"), true},
		{errors.New("status 404"), false},
		{errors.New("status 403"), false},
		{errors.New("dial tcp: connection refused"), true},
	}
	for _, c := range cases {
		if got := retryableFetchErr(c.err); got != c.want {
			t.Errorf("retryableFetchErr(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
