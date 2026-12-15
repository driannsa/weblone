package httpapi

// Handler-level tests (§3.6): the full mux — routing, middleware,
// validation, the stable error shape, health endpoints, the
// metrics gate, and the paginated series routes — driven through
// httptest with a fake source. No network.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/store"
)

type fakeHTTPSource struct{}

func (fakeHTTPSource) ID() string    { return "fakehttp" }
func (fakeHTTPSource) Name() string  { return "FakeHTTP" }
func (fakeHTTPSource) Priority() int { return 1 }

var httpSeries = source.Series{
	SourceID: "fakehttp", SourceSeriesID: "h-x", Title: "HTTP Series",
	Author: "Auth", Year: 2022, Kind: "manga", Description: "desc",
}

func (fakeHTTPSource) Search(ctx context.Context, q string) ([]source.Series, error) {
	return []source.Series{httpSeries}, nil
}
func (fakeHTTPSource) Series(ctx context.Context, id string) (*source.Series, error) {
	s := httpSeries
	return &s, nil
}
func (fakeHTTPSource) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	n1, n2 := 1.0, 2.0
	return []source.Chapter{
		{SourceID: "fakehttp", SourceChapterID: "h-c1", SourceSeriesID: "h-x", Label: "Chapter 1", Number: &n1},
		{SourceID: "fakehttp", SourceChapterID: "h-c2", SourceSeriesID: "h-x", Label: "Chapter 2", Number: &n2},
	}, nil
}
func (fakeHTTPSource) Pages(ctx context.Context, id string) ([]string, error) {
	return []string{"https://cdn.example.test/p1.jpg"}, nil
}
func (fakeHTTPSource) Hot(ctx context.Context, sort string) ([]source.Series, error) {
	return []source.Series{httpSeries}, nil
}
func (fakeHTTPSource) Latest(ctx context.Context, page int) ([]source.Update, error) {
	n1 := 1.0
	return []source.Update{{Series: httpSeries, Chapter: source.Chapter{
		SourceID: "fakehttp", SourceChapterID: "h-c1", SourceSeriesID: "h-x", Number: &n1,
	}}}, nil
}
func (fakeHTTPSource) Browse(ctx context.Context, f source.BrowseFilter) ([]source.Series, error) {
	return []source.Series{httpSeries}, nil
}

func handlerTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	t.Setenv("WEEB_NO_BRIDGE", "1")
	source.Register(fakeHTTPSource{})
	st, err := store.Open(filepath.Join(t.TempDir(), "handler.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.UpsertSourceRow("fakehttp", "FakeHTTP", "https://example.test", 1)
	eng := merge.New(st, http.DefaultClient)
	srv := New(st, eng, nil, func(w http.ResponseWriter, r *http.Request) {}, nil)
	return srv, srv.Handler()
}

func hget(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandlerHealthVersionDocs(t *testing.T) {
	_, h := handlerTestServer(t)
	if rec := hget(t, h, "/healthz"); rec.Code != 200 {
		t.Fatalf("healthz = %d", rec.Code)
	}
	if rec := hget(t, h, "/readyz"); rec.Code != 200 {
		t.Fatalf("readyz = %d: %s", rec.Code, rec.Body)
	}
	rec := hget(t, h, "/api/version")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"version"`) {
		t.Fatalf("version = %d %s", rec.Code, rec.Body)
	}
	rec = hget(t, h, "/api/openapi.yaml")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "openapi:") {
		t.Fatalf("openapi.yaml = %d", rec.Code)
	}
	if rec := hget(t, h, "/api/docs"); rec.Code != 200 {
		t.Fatalf("docs = %d", rec.Code)
	}
}

func TestHandlerSearchSeriesPaginationChapter(t *testing.T) {
	_, h := handlerTestServer(t)
	rec := hget(t, h, "/api/search?q=HTTP+Series")
	if rec.Code != 200 {
		t.Fatalf("search = %d: %s", rec.Code, rec.Body)
	}
	var items []listItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || len(items) != 1 {
		t.Fatalf("search items = %v, err %v", items, err)
	}
	cid := items[0].ID

	rec = hget(t, h, "/api/series/"+cid+"?limit=1")
	var detail seriesDetailOut
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || detail.ChapterTotal != 2 || len(detail.Chapters) != 1 {
		t.Fatalf("detail = %d total %d chapters %d", rec.Code, detail.ChapterTotal, len(detail.Chapters))
	}

	rec = hget(t, h, "/api/series/"+cid+"/chapters?offset=0&limit=1&order=asc")
	var page chapterPageOut
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || len(page.Chapters) != 1 || page.Chapters[0].ID != detail.FirstChapterID {
		t.Fatalf("chapters page = %+v", page)
	}

	// Chapter read + alternates endpoint.
	rec = hget(t, h, "/api/chapter/"+detail.Chapters[0].ChosenVariantID)
	if rec.Code != 200 {
		t.Fatalf("chapter = %d: %s", rec.Code, rec.Body)
	}
	rec = hget(t, h, "/api/chapter/"+detail.Chapters[0].ID+"/page/0/alternates")
	if rec.Code != 200 {
		t.Fatalf("alternates = %d: %s", rec.Code, rec.Body)
	}

	// Browse/hot/latest are WeebCentral-driven (svcBrowse looks
	// the source up by id); with no weebcentral registered in
	// tests they fail soft to a sanitized 502 — which is itself
	// the behavior worth pinning here.
	if rec := hget(t, h, "/api/browse?sort=Popularity"); rec.Code != 502 {
		t.Fatalf("browse without weebcentral = %d, want fail-soft 502", rec.Code)
	}
}

// cachedJSON (perf plan P3.1/P3.2): first call fetches, second
// is an L1 hit, and after the in-process entry is dropped the
// persistent L2 (SQLite) still serves the payload.
func TestCachedJSONLayers(t *testing.T) {
	srv, _ := handlerTestServer(t)
	fetches := 0
	fetch := func() (any, error) {
		fetches++
		return map[string]string{"v": "one"}, nil
	}
	key := "test:cachedjson"
	for i := 0; i < 2; i++ {
		data, err := srv.cachedJSON(key, time.Minute, fetch)
		if err != nil || string(data) != `{"v":"one"}` {
			t.Fatalf("call %d = %s, %v", i, data, err)
		}
	}
	if fetches != 1 {
		t.Fatalf("fetches = %d, want 1 (L1 hit)", fetches)
	}
	apiCache.Lock()
	delete(apiCache.m, key)
	apiCache.Unlock()
	data, err := srv.cachedJSON(key, time.Minute, func() (any, error) {
		return nil, errFetchBoom
	})
	if err != nil || string(data) != `{"v":"one"}` {
		t.Fatalf("L2 call = %s, %v", data, err)
	}
}

// Regression (2026-12-15): the stale-while-revalidate branch
// returned while still holding apiCache's write lock, so every
// later cachedJSON call blocked forever and /api/hot + /api/latest
// hung until the container was restarted. A stale hit must leave
// the mutex free for the next caller.
func TestCachedJSONStaleRefreshDoesNotDeadlock(t *testing.T) {
	srv, _ := handlerTestServer(t)
	key := "test:cachedjson-stale"
	ttl := time.Minute
	apiCache.Lock()
	apiCache.m[key] = apiCacheEntry{
		data: []byte(`{"v":"stale"}`),
		exp:  time.Now().Add(-ttl / 2), // stale, younger than 2×TTL
	}
	apiCache.Unlock()
	defer func() {
		apiCache.Lock()
		delete(apiCache.m, key)
		delete(apiCache.refreshin, key)
		apiCache.Unlock()
	}()
	fetch := func() (any, error) {
		return map[string]string{"v": "fresh"}, nil
	}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 3; i++ {
			if _, err := srv.cachedJSON(key, ttl, fetch); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cachedJSON deadlocked after stale-while-revalidate refresh")
	}
}

var errFetchBoom = &fetchBoomError{}

type fetchBoomError struct{}

func (*fetchBoomError) Error() string { return "fetch boom" }

func TestHandlerErrorShapeAndValidation(t *testing.T) {
	_, h := handlerTestServer(t)
	rec := hget(t, h, "/api/series/nope")
	if rec.Code != 404 {
		t.Fatalf("unknown series = %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] == "" || body["request_id"] == "" {
		t.Fatalf("error shape = %v", body)
	}
	if rec := hget(t, h, "/api/series/x?order=sideways"); rec.Code != 400 {
		t.Fatalf("bad order = %d", rec.Code)
	}
	if rec := hget(t, h, "/api/search?q="+strings.Repeat("a", 201)); rec.Code != 400 {
		t.Fatalf("long q = %d", rec.Code)
	}
}

func TestHandlerMetricsGateAndVitals(t *testing.T) {
	_, h := handlerTestServer(t)
	if rec := hget(t, h, "/metrics"); rec.Code != 404 {
		t.Fatalf("metrics without token = %d, want 404", rec.Code)
	}
	t.Setenv("WEEB_METRICS_TOKEN", "sekrit")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer sekrit")
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "weebclone_http_requests_total") {
		t.Fatalf("metrics = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/vitals", strings.NewReader(`{"name":"LCP","value":123}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("vitals = %d: %s", rec.Code, rec.Body)
	}
}

func TestHandlerAdvancedOverview(t *testing.T) {
	_, h := handlerTestServer(t)
	if rec := hget(t, h, "/api/advanced/overview"); rec.Code != 200 {
		t.Fatalf("overview = %d: %s", rec.Code, rec.Body)
	}
	if rec := hget(t, h, "/api/matches/pending"); rec.Code != 200 {
		t.Fatalf("matches pending = %d: %s", rec.Code, rec.Body)
	}
}

func TestValidateHelpers(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/x?limit=9999&offset=-3&n=abc", nil)
	if got := limitInt(r, "limit", 1, 500, 100); got != 500 {
		t.Fatalf("limitInt clamp = %d", got)
	}
	if got := limitInt(r, "offset", 0, 100, 0); got != 0 {
		t.Fatalf("limitInt floor = %d", got)
	}
	if got := limitInt(r, "missing", 1, 500, 100); got != 100 {
		t.Fatalf("limitInt default = %d", got)
	}
	if _, err := parseInt("12x"); err == nil {
		t.Fatal("parseInt accepted junk")
	}
	if !oneOf("asc", "asc", "desc") || oneOf("sideways", "asc", "desc") || !oneOf("") {
		t.Fatal("oneOf wrong")
	}
	// decodeBody: unknown fields rejected, known fields accepted.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"known":1,"nope":2}`))
	var v struct {
		Known int `json:"known"`
	}
	if decodeBody(rec, req, &v) {
		t.Fatal("decodeBody accepted unknown field")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"known":3}`))
	if !decodeBody(rec, req, &v) || v.Known != 3 {
		t.Fatalf("decodeBody valid = %v %+v", rec.Code, v)
	}
}
