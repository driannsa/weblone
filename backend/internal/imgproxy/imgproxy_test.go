package imgproxy

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// rewriteTransport points every request at the test server,
// keeping the path — the proxy builds absolute upstream URLs, so
// tests stand in for the CDN this way.
type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.URL.Scheme = rt.target.Scheme
	r2.URL.Host = rt.target.Host
	return rt.base.RoundTrip(r2)
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{200, 40, 40, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testProxy(t *testing.T, upstream http.Handler) *Proxy {
	t.Helper()
	ts := httptest.NewServer(upstream)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	client := &http.Client{Transport: rewriteTransport{u, http.DefaultTransport}}
	p := New(client)
	p.hosts["cdn.example.test"] = true
	return p
}

func TestHostAllowlist(t *testing.T) {
	p := testProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("img"))
	}))
	rec := httptest.NewRecorder()
	p.Handler(rec, httptest.NewRequest("GET", "/img?u=https://not-allowed.example/x.png", nil))
	if rec.Code != 400 {
		t.Fatalf("unlisted host = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.Handler(rec, httptest.NewRequest("GET", "/img", nil))
	if rec.Code != 400 {
		t.Fatalf("missing u = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	p.Handler(rec, httptest.NewRequest("GET", "/img?u=http://cdn.example.test/x.png", nil))
	if rec.Code != 400 {
		t.Fatalf("http (not https) URL = %d, want 400", rec.Code)
	}
}

func TestFetchAndResize(t *testing.T) {
	body := pngBytes(t, 800, 400)
	p := testProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(body)
	}))
	rec := httptest.NewRecorder()
	p.Handler(rec, httptest.NewRequest("GET", "/img?u=https://cdn.example.test/pic.png&w=400", nil))
	if rec.Code != 200 {
		t.Fatalf("resized fetch = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("resized content type = %q, want image/jpeg", ct)
	}
	img, _, err := image.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 400 {
		t.Fatalf("resized width = %d, want 400", img.Bounds().Dx())
	}
	// Second request is a cache HIT.
	rec2 := httptest.NewRecorder()
	p.Handler(rec2, httptest.NewRequest("GET", "/img?u=https://cdn.example.test/pic.png&w=400", nil))
	if rec2.Header().Get("X-Cache") != "HIT" {
		t.Fatal("second request was not a cache hit")
	}
}

func TestSingleflight(t *testing.T) {
	var hits atomic.Int32
	p := testProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(80 * time.Millisecond)
		w.Header().Set("Content-Type", "image/png")
		fmt.Fprint(w, "notreallyapng")
	}))
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			p.Handler(rec, httptest.NewRequest("GET", "/img?u=https://cdn.example.test/slow.png", nil))
			codes[i] = rec.Code
		}(i)
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1 (singleflight)", hits.Load())
	}
	for _, c := range codes {
		if c != 200 {
			t.Fatalf("concurrent code = %d", c)
		}
	}
}

func TestLearnHostsOnlyHTTPS(t *testing.T) {
	p := New(http.DefaultClient)
	p.LearnHosts([]string{"https://new-cdn.example.test/a.jpg", "http://insecure.example.test/b.jpg", "not a url"})
	if !p.hostAllowed("new-cdn.example.test") {
		t.Error("https host not learned")
	}
	if p.hostAllowed("insecure.example.test") {
		t.Error("http host learned; must stay https-only")
	}
	if strings.Contains(fmt.Sprint(p.hosts), "not a url") {
		t.Error("garbage URL learned")
	}
}
