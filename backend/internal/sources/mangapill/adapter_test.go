package mangapill

// Adapter-level tests (§3.6): Search/Series/Chapters/Pages
// through the package HTTP client, redirected to a test server
// by swapping its transport (the base URL is a constant).

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type mpRewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt mpRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.URL.Scheme = rt.target.Scheme
	r2.URL.Host = rt.target.Host
	return rt.base.RoundTrip(r2)
}

func TestAdapterMethods(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<a href="/manga/1234/solo-leveling" class="mb-2"><div class="mt-3 font-black leading-tight line-clamp-2">Solo Leveling</div></a>`))
	})
	mux.HandleFunc("/manga/1234/solo-leveling", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><meta property="og:image" content="https://cdn.readdetectiveconan.com/file/mangapill/i/1234.jpeg"></head><body>
			<h1 class="font-bold text-lg md:text-2xl">Solo Leveling</h1>
			<p>A hunter rises.</p>
			</div><div class="grid grid-cols-1 md:grid-cols-3 gap-3 mb-3">
			<div><label class="text-secondary">Type</label><div>Manhwa</div></div>
			<div><label class="text-secondary">Status</label><div>Ongoing</div></div>
			<div><label class="text-secondary">Year</label><div>2018</div></div></div>
			<a href="/chapters/1234-2/solo-leveling-chapter-2">Chapter 2</a>
			<a href="/chapters/1234-1/solo-leveling-chapter-1">Chapter 1</a>
			</body></html>`))
	})
	mux.HandleFunc("/chapters/1234-1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<img data-src="https://cdn.readdetectiveconan.com/file/mangap/1234/1/001.jpg">
			<img data-src="https://cdn.readdetectiveconan.com/file/mangap/1234/1/002.jpg">`))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	old := mpHTTP
	mpHTTP = &http.Client{Transport: mpRewriteTransport{u, http.DefaultTransport}}
	defer func() { mpHTTP = old }()
	mpCacheMu.Lock()
	mpCache = map[string]mpCacheEntry{}
	mpCacheMu.Unlock()

	src := Source{}
	if src.ID() != "mangapill" || src.Priority() != 2 || src.Name() == "" {
		t.Fatalf("identity = %q %d", src.ID(), src.Priority())
	}
	ctx := context.Background()

	hits, err := src.Search(ctx, "Solo")
	if err != nil || len(hits) != 1 || hits[0].Title != "Solo Leveling" {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	detail, err := src.Series(ctx, "1234/solo-leveling")
	if err != nil || detail.Title != "Solo Leveling" {
		t.Fatalf("series = %+v, %v", detail, err)
	}
	chs, err := src.Chapters(ctx, "1234/solo-leveling")
	if err != nil || len(chs) != 2 {
		t.Fatalf("chapters = %+v, %v", chs, err)
	}
	pages, err := src.Pages(ctx, "1234-1")
	if err != nil || len(pages) != 2 {
		t.Fatalf("pages = %v, %v", pages, err)
	}
	if _, err := src.Pages(ctx, "9999-9"); err == nil {
		t.Fatal("pages for unknown chapter returned no error")
	}
}
