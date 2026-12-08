package weebcentral

// Adapter-level tests (§3.6): the source.Source methods
// themselves (Search/Browse/Hot/Latest/Series/Chapters/Pages),
// not just the parsers under them.

import (
	"context"
	"net/http"
	"testing"

	"weebclone/internal/source"
)

const browseCard = `<article class="bg-base-300 rounded p-2">
<section>
  <a href="https://weebcentral.com/series/ABC123/solo-leveling">x</a>
  <div data-tip="Solo Leveling"><a href="https://weebcentral.com/series/ABC123/solo-leveling">Solo Leveling</a></div>
  <p><strong>Year:</strong> <span>2018</span></p>
  <p><strong>Status:</strong> <span>Ongoing</span></p>
  <p><strong>Type:</strong> <span>Manhwa</span></p>
  <p><strong>Author(s): </strong> <span><a href="/search?author=x">Chugong</a></span></p>
  <div><strong>Tag(s): </strong><span>Action</span>, <span>Fantasy</span></div>
</section>
<section><p>extra</p></section>
</article>`

func adapterMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/hot-series", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<a href="/series/ABC123/solo-leveling">Solo Leveling</a>`))
	})
	mux.HandleFunc("/latest-updates/1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div data-tip="Solo Leveling"></div>
		<article>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
			<a href="/chapters/XYZ789">Chapter 12</a>
		</article>`))
	})
	mux.HandleFunc("/search/simple", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div><a href="/series/ABC123/solo-leveling"><img alt="Solo Leveling cover"></a></div>`))
	})
	mux.HandleFunc("/search/data", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "0" {
			w.Write([]byte(browseCard))
			return
		}
		w.Write([]byte(`<div></div>`))
	})
	mux.HandleFunc("/series/ABC123/x", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head>
			<title>Solo Leveling | Weeb Central</title>
			<link rel="canonical" href="https://weebcentral.com/series/ABC123/solo-leveling">
			<meta property="og:description" content="A hunter rises. Read at Weeb Central.">
			</head><body>
			<a href="/search?author=Sung-Lak">Author(s):</a>
			<a href="/search/data?included_tag=Action">Action</a>
			</body></html>`))
	})
	mux.HandleFunc("/series/ABC123/full-chapter-list", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<div>
			<a href="/chapters/CH2"><span>Episode 2</span></a>
			<a href="/chapters/CH1"><span>Episode 1</span></a>
			</div>`))
	})
	mux.HandleFunc("/chapters/CH1/images", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<img src="https://cdn.example.test/p1.jpg">`))
	})
	mux.HandleFunc("/chapters/CH1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><title>Chapter 1 | Weeb Central</title></head><body>
			<a href="/series/ABC123/solo-leveling">Solo Leveling</a>
			<script>is_first_chapter: 'True'
			is_last_chapter: 'False'</script>
			</body></html>`))
	})
	return mux
}

func TestAdapterMethods(t *testing.T) {
	s := testSource(t, adapterMux())
	ctx := context.Background()
	if s.ID() != "weebcentral" || s.Name() == "" || s.Priority() != 1 {
		t.Fatalf("identity = %q %q %d", s.ID(), s.Name(), s.Priority())
	}

	hot, err := s.Hot(ctx, "weekly_views")
	if err != nil || len(hot) != 1 || hot[0].SourceSeriesID != "ABC123" {
		t.Fatalf("hot = %+v, %v", hot, err)
	}

	search, err := s.Search(ctx, "Solo")
	if err != nil || len(search) != 1 || search[0].Title != "Solo Leveling" {
		t.Fatalf("search = %+v, %v", search, err)
	}

	browse, err := s.Browse(ctx, source.BrowseFilter{Sort: "Popularity", Order: "Descending"})
	if err != nil || len(browse) != 1 {
		t.Fatalf("browse = %+v, %v", browse, err)
	}
	if browse[0].Author != "Chugong" || browse[0].Year != 2018 || browse[0].Kind != "Manhwa" {
		t.Fatalf("browse item = %+v", browse[0])
	}

	latest, err := s.Latest(ctx, 1)
	if err != nil || len(latest) != 1 || latest[0].Series.SourceSeriesID != "ABC123" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}

	detail, err := s.Series(ctx, "ABC123")
	if err != nil || detail.Title != "Solo Leveling" {
		t.Fatalf("series = %+v, %v", detail, err)
	}

	chs, err := s.Chapters(ctx, "ABC123")
	if err != nil || len(chs) != 2 || chs[0].Number == nil || *chs[0].Number != 2 {
		t.Fatalf("chapters = %+v, %v", chs, err)
	}

	pages, err := s.Pages(ctx, "CH1")
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages = %v, %v", pages, err)
	}
}
