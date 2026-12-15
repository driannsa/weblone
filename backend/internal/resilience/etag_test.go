package resilience

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Perf plan P3.3: a second GET of the same URL sends
// If-None-Match, and a 304 answer is replayed as the cached 200
// body — the upstream never sends the payload twice.
func TestConditionalGET(t *testing.T) {
	var calls atomic.Int32
	var sawINM atomic.Value
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if inm := r.Header.Get("If-None-Match"); inm != "" {
			sawINM.Store(inm)
			return &http.Response{
				StatusCode: http.StatusNotModified, Proto: "HTTP/1.1",
				Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")),
				Request: r,
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK, Proto: "HTTP/1.1",
			Header:  http.Header{"Etag": {`"v1"`}},
			Body:    io.NopCloser(strings.NewReader("payload")),
			Request: r,
		}, nil
	})
	tr := &Transport{Base: base, Sleep: func(time.Duration) {}}
	client := &http.Client{Transport: tr}

	for i := 0; i < 2; i++ {
		resp, err := client.Get("http://upstream.test/series/1")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || string(body) != "payload" {
			t.Fatalf("fetch %d = %d %q", i, resp.StatusCode, body)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls = %d, want 2 (second is the revalidation)", calls.Load())
	}
	if got, _ := sawINM.Load().(string); got != `"v1"` {
		t.Fatalf("If-None-Match sent = %q, want %q", got, `"v1"`)
	}
}

// A no-store response is never cached, and its body passes
// through untouched.
func TestConditionalGETPassthrough(t *testing.T) {
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Proto: "HTTP/1.1",
			Header:  http.Header{"Cache-Control": {"no-store"}, "Etag": {`"x"`}},
			Body:    io.NopCloser(strings.NewReader("fresh")),
			Request: r,
		}, nil
	})
	tr := &Transport{Base: base, Sleep: func(time.Duration) {}}
	req, _ := http.NewRequest(http.MethodGet, "http://upstream.test/a", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "fresh" {
		t.Fatalf("body = %q", body)
	}
	if e := tr.etags.get("http://upstream.test/a"); e != nil {
		t.Fatal("no-store response was cached")
	}
}

// Regression (2026-12-15): an ETagged body larger than
// maxETagBody must reach the caller whole. The probe read used
// to return only the first maxETagBody+1 bytes, truncating
// every manga page image over 1 MiB.
func TestConditionalGETOversizedBodyNotTruncated(t *testing.T) {
	full := strings.Repeat("x", maxETagBody+12345)
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK, Proto: "HTTP/1.1",
			Header:  http.Header{"Etag": {`"big"`}},
			Body:    io.NopCloser(strings.NewReader(full)),
			Request: r,
		}, nil
	})
	tr := &Transport{Base: base, Sleep: func(time.Duration) {}}
	client := &http.Client{Transport: tr}
	resp, err := client.Get("http://upstream.test/page.png")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != len(full) {
		t.Fatalf("body = %d bytes, want full %d (truncated at probe limit)", len(body), len(full))
	}
}
