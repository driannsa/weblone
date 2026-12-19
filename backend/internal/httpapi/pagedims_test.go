package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/store"
)

// Reader copy round, item 2: the chapter payload carries a
// pageDims array parallel to pages. Dims are resolved by the
// probe pass (pagedims.go); this fixture's pages live on the
// unreachable cdn.example.test, so every probe fails soft and
// every entry stays null — the contract under test is the shape:
// same length as pages, nulls where dims are unknown, and the
// chapter still serves. Real dimensions through the same path
// are covered by TestChapterPageDimsFromProbe below.
func TestChapterPageDimsParallelNulls(t *testing.T) {
	source.Register(fakeSource{})
	srv := svcTestServer(t)
	ctx := context.Background()

	items, err := srv.svcSearch(ctx, "Svc Series", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("search returned no items")
	}
	detail, err := srv.svcSeriesDetail(ctx, items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	out, err := srv.svcChapter(ctx, detail.Chapters[0].ChosenVariantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Pages) == 0 {
		t.Fatal("fixture chapter has no pages")
	}
	if len(out.PageDims) != len(out.Pages) {
		t.Fatalf("pageDims len = %d, pages len = %d", len(out.PageDims), len(out.Pages))
	}
	for i, d := range out.PageDims {
		if d != nil {
			t.Fatalf("pageDims[%d] = %v, want nil (fixture pages unreachable)", i, *d)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"pageDims":[null,null]`) {
		t.Fatalf("marshaled chapter lacks parallel null pageDims: %s", b)
	}
}

// dimsSource is a one-chapter source whose page list the test
// points at a local httptest server, so the probe pass fetches
// real image bytes through the svcChapter path.
type dimsSource struct{ pages []string }

func (s *dimsSource) ID() string    { return "fakedims" }
func (s *dimsSource) Name() string  { return "FakeDims" }
func (s *dimsSource) Priority() int { return 1 }
func (s *dimsSource) Search(ctx context.Context, q string) ([]source.Series, error) {
	return nil, nil
}
func (s *dimsSource) Series(ctx context.Context, id string) (*source.Series, error) {
	return &source.Series{SourceID: "fakedims", SourceSeriesID: "dims-x", Title: "Dims Series", Kind: "manga"}, nil
}
func (s *dimsSource) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return []source.Chapter{{SourceID: "fakedims", SourceChapterID: "dims-c1", SourceSeriesID: "dims-x", Label: "Chapter 1", Number: f64p(1)}}, nil
}
func (s *dimsSource) Pages(ctx context.Context, id string) ([]string, error) {
	return s.pages, nil
}

var dimsSrc = &dimsSource{}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Real dimensions end to end: the probe pass fetches each page's
// first chunk from the page server, DecodeConfig reads the PNG
// headers, and pageDims carries the exact dimensions. A page
// serving garbage bytes and a missing page both degrade to null
// while the chapter still serves. A second read on a fresh
// Server over the same store is served from the persistent dims
// cache — the page server sees no new requests.
func TestChapterPageDimsFromProbe(t *testing.T) {
	t.Setenv("WEEB_NO_BRIDGE", "1")
	p1 := pngBytes(t, 17, 29)
	p2 := pngBytes(t, 2, 3)
	var hits atomic.Int64
	ps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/p1.png":
			http.ServeContent(w, r, "p1.png", time.Time{}, bytes.NewReader(p1))
		case "/p2.png":
			http.ServeContent(w, r, "p2.png", time.Time{}, bytes.NewReader(p2))
		case "/garbage.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("this is not an image at all"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ps.Close()

	source.Register(dimsSrc)
	dimsSrc.pages = []string{ps.URL + "/p1.png", ps.URL + "/garbage.jpg", ps.URL + "/p2.png", ps.URL + "/missing.jpg"}

	st, err := store.Open(filepath.Join(t.TempDir(), "dims.db"))
	if err != nil {
		t.Fatal(err)
	}
	series := source.Series{SourceID: "fakedims", SourceSeriesID: "dims-x", Title: "Dims Series", Kind: "manga"}
	cid, err := st.CreateSeries(series)
	if err != nil {
		t.Fatal(err)
	}
	rowID, err := st.UpsertSourceSeries(series)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LinkSourceSeries(rowID, cid, "linked", 100); err != nil {
		t.Fatal(err)
	}
	chaps, err := dimsSrc.Chapters(context.Background(), "dims-x")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSourceVariants(cid, "fakedims", "dims-x", chaps); err != nil {
		t.Fatal(err)
	}
	newSrv := func() *Server {
		return New(st, merge.New(st, http.DefaultClient), nil, func(w http.ResponseWriter, r *http.Request) {}, nil)
	}
	ctx := context.Background()
	srv := newSrv()
	detail, err := srv.svcSeriesDetail(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Chapters) != 1 {
		t.Fatalf("detail chapters = %d, want 1", len(detail.Chapters))
	}
	out, err := srv.svcChapter(ctx, detail.Chapters[0].ChosenVariantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Pages) != 4 || len(out.PageDims) != 4 {
		t.Fatalf("pages = %d, pageDims = %d, want 4 and 4", len(out.Pages), len(out.PageDims))
	}
	want := []*[2]int{{17, 29}, nil, {2, 3}, nil}
	for i, w := range want {
		got := out.PageDims[i]
		if w == nil {
			if got != nil {
				t.Fatalf("pageDims[%d] = %v, want nil", i, *got)
			}
			continue
		}
		if got == nil || *got != *w {
			t.Fatalf("pageDims[%d] = %v, want %v", i, got, *w)
		}
	}

	// Persistent layer: a fresh Server (cold in-memory caches)
	// over the same store serves the same dims without touching
	// the page server again.
	before := hits.Load()
	out2, err := newSrv().svcChapter(ctx, out.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range want {
		got := out2.PageDims[i]
		if w == nil {
			if got != nil {
				t.Fatalf("cached pageDims[%d] = %v, want nil", i, *got)
			}
			continue
		}
		if got == nil || *got != *w {
			t.Fatalf("cached pageDims[%d] = %v, want %v", i, got, *w)
		}
	}
	if got := hits.Load(); got != before {
		t.Fatalf("second read hit the page server %d more times, want 0 (persistent dims cache)", got-before)
	}
}

// Probes must identify as a browser: page CDNs 403 the default
// Go UA, which condemned healthy chapters as "page probe failed".
// A live probe against a recording server shows the UA on the
// wire; the MangaPill CDN Referer rule is asserted on the built
// request, since no test can route traffic to the real host.
func TestProbeSendsBrowserHeaders(t *testing.T) {
	var gotUA, gotReferer atomic.Value
	ps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA.Store(r.Header.Get("User-Agent"))
		gotReferer.Store(r.Header.Get("Referer"))
		http.ServeContent(w, r, "p.png", time.Time{}, bytes.NewReader(pngBytes(t, 4, 5)))
	}))
	defer ps.Close()

	ok, dims := probePage(context.Background(), ps.URL+"/p.png")
	if !ok || dims == nil || *dims != [2]int{4, 5} {
		t.Fatalf("probePage = (%v, %v), want (true, [4 5])", ok, dims)
	}
	if ua, _ := gotUA.Load().(string); ua != probeUserAgent {
		t.Fatalf("probe User-Agent = %q, want %q", ua, probeUserAgent)
	}
	if ref, _ := gotReferer.Load().(string); ref != "" {
		t.Fatalf("probe Referer = %q, want empty for a non-CDN host", ref)
	}

	for _, tc := range []struct {
		url     string
		wantRef string
	}{
		{"https://cdn.readdetectiveconan.com/file/mangapill/i/1.jpg", "https://mangapill.com/"},
		{"https://scans-hot.example.test/pages/1.jpg", ""},
	} {
		req, err := http.NewRequest(http.MethodGet, tc.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		setProbeHeaders(req, tc.url)
		if ua := req.Header.Get("User-Agent"); ua != probeUserAgent {
			t.Fatalf("%s: User-Agent = %q, want %q", tc.url, ua, probeUserAgent)
		}
		if ref := req.Header.Get("Referer"); ref != tc.wantRef {
			t.Fatalf("%s: Referer = %q, want %q", tc.url, ref, tc.wantRef)
		}
	}
}

// The wire shape the reader consumes for a known dimension: a
// [width, height] pair in place of the null.
func TestPageDimsMarshalKnownEntry(t *testing.T) {
	out := &chapterReadOut{
		ID:       "v1",
		Pages:    []string{"a.jpg", "b.jpg"},
		PageDims: []*[2]int{{800, 1200}, nil},
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"pageDims":[[800,1200],null]`) {
		t.Fatalf("unexpected pageDims wire shape: %s", b)
	}
	if got := pageDimsFor([]string{"x", "y", "z"}); len(got) != 3 {
		t.Fatalf("pageDimsFor len = %d, want 3", len(got))
	}
}
