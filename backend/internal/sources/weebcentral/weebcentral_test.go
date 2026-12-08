package weebcentral

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// rewriteTransport points weebcentral.com requests at the test
// server (the adapter's base URL is a constant).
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

func testSource(t *testing.T, mux *http.ServeMux) *Source {
	t.Helper()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	client := &http.Client{Transport: rewriteTransport{u, http.DefaultTransport}}
	return New(client, func([]string) {})
}

func TestHotSeriesParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/hot-series", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
			<a href="/series/DEF456/one-piece">One Piece</a>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
		</div>`))
	})
	s := testSource(t, mux)
	items, err := s.hotSeries("weekly_views")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("hot items = %d, want 2 (deduped)", len(items))
	}
	if items[0].ID != "ABC123" || items[0].Title != "Solo Leveling" {
		t.Fatalf("first item = %+v", items[0])
	}
	if items[0].Cover != "https://temp.compsci88.com/cover/small/ABC123.webp" {
		t.Fatalf("cover = %q", items[0].Cover)
	}
}

func TestLatestUpdatesParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest-updates/1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div data-tip="Solo Leveling"></div>
		<article>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
			<a href="/chapters/XYZ789">Chapter 12</a>
		</article>`))
	})
	s := testSource(t, mux)
	ups, err := s.latestUpdatesPage("1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 1 {
		t.Fatalf("updates = %d, want 1", len(ups))
	}
	u := ups[0]
	if u.SeriesID != "ABC123" || u.ChapterID != "XYZ789" || u.SeriesTitle != "Solo Leveling" {
		t.Fatalf("update = %+v", u)
	}
}

func TestSearchParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/search/simple", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div>
			<a href="/series/ABC123/solo-leveling"><img alt="Solo Leveling cover"></a>
			<a href="/series/DEF456/one-piece"><img alt="One Piece cover"></a>
		</div>`))
	})
	s := testSource(t, mux)
	items, err := s.search("solo")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "ABC123" || items[0].Title != "Solo Leveling" {
		t.Fatalf("search items = %+v", items)
	}
}

func TestSeriesDetailParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/series/ABC123/x", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head>
			<title>Solo Leveling | Weeb Central</title>
			<link rel="canonical" href="https://weebcentral.com/series/ABC123/solo-leveling">
			<meta property="og:description" content="A hunter rises. Read at Weeb Central.">
			</head><body>
			<a href="/search?author=Sung-Lak">Author(s):</a>
			<a href="/search/data?included_tag=Action">Action</a>
			<a href="/search/data?included_tag=Fantasy">Fantasy</a>
		</body></html>`))
	})
	mux.HandleFunc("/series/ABC123/full-chapter-list", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div>
			<a href="/chapters/CH2"><span>Episode 2</span></a>
			<a href="/chapters/CH1"><span>Episode 1</span></a>
		</div>`))
	})
	mux.HandleFunc("/series/NOPE/x", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	s := testSource(t, mux)
	d, err := s.seriesDetail("ABC123")
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Solo Leveling" || d.Slug != "solo-leveling" {
		t.Fatalf("detail = %+v", d)
	}
	if d.Description != "A hunter rises. Read" {
		t.Fatalf("description = %q", d.Description)
	}
	if len(d.Tags) != 2 || len(d.Chapters) != 2 {
		t.Fatalf("tags=%v chapters=%v", d.Tags, d.Chapters)
	}
	if d.Chapters[0].ID != "CH2" || d.Chapters[0].Label != "Episode 2" {
		t.Fatalf("first chapter = %+v", d.Chapters[0])
	}
	if _, err := s.seriesDetail("NOPE"); err != ErrNotFound {
		t.Fatalf("404 detail err = %v, want ErrNotFound", err)
	}
}

func TestChapterPagesParsing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/chapters/CH1/images", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div>
			<img src="https://cdn.example.test/p1.jpg">
			<img src="https://cdn.example.test/p2.jpg">
			<img src="https://cdn.example.test/p1.jpg">
		</div>`))
	})
	mux.HandleFunc("/chapters/CH1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><title>Chapter 1 | Weeb Central</title></head><body>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
			<script>
			window.location.href = "https://weebcentral.com/chapters/CH0?is_prev=True";
			window.location.href = "https://weebcentral.com/chapters/CH2";
			is_first_chapter: 'False'
			is_last_chapter: 'False'
			</script>
		</body></html>`))
	})
	s := testSource(t, mux)
	ch, err := s.ChapterPages("CH1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Pages) != 2 {
		t.Fatalf("pages = %v, want 2 deduped", ch.Pages)
	}
	if ch.SeriesID != "ABC123" || ch.PrevID != "CH0" || ch.NextID != "CH2" {
		t.Fatalf("chapter = %+v", ch)
	}
	if !strings.HasPrefix(ch.Label, "Chapter 1") {
		t.Fatalf("label = %q", ch.Label)
	}
}
