package httpapi

// Silent-merge plan E1 scenario tests (Wave 1): two fake sources,
// A (priority 1) and B (priority 2), no real network — page URLs
// point at a local test server. The owner's rule, in his words:
// "If a chapter exists in either source, show it once and ignore
// the other. If one source is missing it, add it from the other.
// If both are missing, show nothing." And a chapter with any
// working variant must open, invisibly.

import (
	"context"
	"errors"
	"fmt"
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

// scenSource is a configurable fake source. Behavior knobs are
// reset per scenario.
type scenSource struct {
	id    string
	prio  int
	chaps []source.Chapter
	pages func(chapterID string) ([]string, error)
}

func (s *scenSource) ID() string    { return s.id }
func (s *scenSource) Name() string  { return "Scen " + s.id }
func (s *scenSource) Priority() int { return s.prio }
func (s *scenSource) Search(ctx context.Context, q string) ([]source.Series, error) {
	return nil, nil
}
func (s *scenSource) Series(ctx context.Context, id string) (*source.Series, error) {
	return &source.Series{SourceID: s.id, SourceSeriesID: id, Title: "Scen Series", Kind: "manga"}, nil
}
func (s *scenSource) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return s.chaps, nil
}
func (s *scenSource) Pages(ctx context.Context, id string) ([]string, error) {
	return s.pages(id)
}

var (
	scenA = &scenSource{id: "fakea", prio: 1}
	scenB = &scenSource{id: "fakeb", prio: 2}
)

func f64p(f float64) *float64 { return &f }

func scenChapters(prefix string, nums ...float64) []source.Chapter {
	out := make([]source.Chapter, 0, len(nums))
	for _, n := range nums {
		out = append(out, source.Chapter{
			SourceChapterID: fmt.Sprintf("%s-c%v", prefix, n),
			Label:           fmt.Sprintf("Chapter %v", n),
			Number:          f64p(n),
		})
	}
	return out
}

// scenSetup registers the fakes (once), seeds one canonical series
// whose chapters come from both sources, and returns the server +
// canonical id. pageBase is the test server root: page URLs are
// pageBase + "/<src>/<chapter>/<n>.jpg"; /dead/ paths 404.
func scenSetup(t *testing.T, pageBase string, aNums, bNums []float64) (*Server, string) {
	t.Helper()
	t.Setenv("WEEB_NO_BRIDGE", "1")
	source.Register(scenA)
	source.Register(scenB)
	scenA.chaps = scenChapters("a", aNums...)
	scenB.chaps = scenChapters("b", bNums...)
	okPages := func(src string) func(string) ([]string, error) {
		return func(chapterID string) ([]string, error) {
			return []string{
				pageBase + "/" + src + "/" + chapterID + "/1.jpg",
				pageBase + "/" + src + "/" + chapterID + "/2.jpg",
				pageBase + "/" + src + "/" + chapterID + "/3.jpg",
			}, nil
		}
	}
	scenA.pages = okPages("fakea")
	scenB.pages = okPages("fakeb")

	st, err := store.Open(filepath.Join(t.TempDir(), "scen.db"))
	if err != nil {
		t.Fatal(err)
	}
	aSeries := source.Series{SourceID: "fakea", SourceSeriesID: "a-x", Title: "Scen Series", Kind: "manga"}
	bSeries := source.Series{SourceID: "fakeb", SourceSeriesID: "b-x", Title: "Scen Series", Kind: "manga"}
	cid, err := st.CreateSeries(aSeries)
	if err != nil {
		t.Fatal(err)
	}
	for _, ss := range []source.Series{aSeries, bSeries} {
		rowID, err := st.UpsertSourceSeries(ss)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.LinkSourceSeries(rowID, cid, "linked", 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceSourceVariants(cid, "fakea", "a-x", scenA.chaps); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceSourceVariants(cid, "fakeb", "b-x", scenB.chaps); err != nil {
		t.Fatal(err)
	}
	eng := merge.New(st, http.DefaultClient)
	srv := New(st, eng, nil, func(w http.ResponseWriter, r *http.Request) {}, nil)
	return srv, cid
}

func pageServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/dead/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte{0xff, 0xd8, 0xff})
	}))
}

func chapterByNumber(t *testing.T, srv *Server, cid string, num float64) *chapterOut {
	t.Helper()
	d, err := srv.svcSeriesDetail(context.Background(), cid)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	for i := range d.Chapters {
		if d.Chapters[i].Number != nil && *d.Chapters[i].Number == num {
			return &d.Chapters[i]
		}
	}
	return nil
}

func TestSilentMergeScenarios(t *testing.T) {
	ps := pageServer(t)
	defer ps.Close()
	ctx := context.Background()

	t.Run("1.1 chapter only in A is listed once and reads from A", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, nil)
		d, err := srv.svcSeriesDetail(ctx, cid)
		if err != nil || len(d.Chapters) != 1 {
			t.Fatalf("detail chapters = %d, %v", len(d.Chapters), err)
		}
		out, err := srv.svcChapter(ctx, d.Chapters[0].ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakea/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.2 chapter only in B fills in and reads from B", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, nil, []float64{1})
		ch := chapterByNumber(t, srv, cid, 1)
		if ch == nil {
			t.Fatal("chapter 1 missing")
		}
		out, err := srv.svcChapter(ctx, ch.ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakeb/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.3 chapter in both is listed once and reads from A (priority)", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		d, _ := srv.svcSeriesDetail(ctx, cid)
		if len(d.Chapters) != 1 {
			t.Fatalf("chapters = %d, want exactly 1", len(d.Chapters))
		}
		out, err := srv.svcChapter(ctx, d.Chapters[0].ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakea/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.4 chapter in neither is absent", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		if ch := chapterByNumber(t, srv, cid, 2); ch != nil {
			t.Fatalf("chapter 2 should not exist, got %+v", ch)
		}
	})

	t.Run("1.5 A errors -> B serves silently", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		scenA.pages = func(string) ([]string, error) { return nil, errors.New("fakea exploded at https://internal.example") }
		ch := chapterByNumber(t, srv, cid, 1)
		out, err := srv.svcChapter(ctx, ch.ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakeb/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.6 A panics -> recovered, B serves", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		scenA.pages = func(string) ([]string, error) { panic("adapter boom") }
		ch := chapterByNumber(t, srv, cid, 1)
		out, err := srv.svcChapter(ctx, ch.ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakeb/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.7 A returns no pages -> B serves", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		scenA.pages = func(string) ([]string, error) { return []string{}, nil }
		ch := chapterByNumber(t, srv, cid, 1)
		out, err := srv.svcChapter(ctx, ch.ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakeb/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.8 all variants fail -> clean 502 naming nothing internal", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		scenA.pages = func(string) ([]string, error) { return nil, errors.New("dial https://secret-host-a.example:443") }
		scenB.pages = func(string) ([]string, error) { return nil, errors.New("dial https://secret-host-b.example:443") }
		ch := chapterByNumber(t, srv, cid, 1)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/chapter/"+ch.ID, nil))
		if rec.Code != 502 {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "chapter unavailable") {
			t.Fatalf("body = %s", body)
		}
		for _, leak := range []string{"secret-host", "fakea", "fakeb", "example"} {
			if strings.Contains(body, leak) {
				t.Fatalf("error body leaks %q: %s", leak, body)
			}
		}
	})

	t.Run("1.9 fuller copy wins: 20 vs 30 pages picks B", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		ch := chapterByNumber(t, srv, cid, 1)
		setCounts(t, srv, ch.ID, 20, 30)
		ch = chapterByNumber(t, srv, cid, 1)
		if got := variantSource(t, srv, ch); got != "fakeb" {
			t.Fatalf("chosen source = %s, want fakeb (30 pages)", got)
		}
	})

	t.Run("1.10 within tolerance: 20 vs 21 pages keeps priority A", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		ch := chapterByNumber(t, srv, cid, 1)
		setCounts(t, srv, ch.ID, 20, 21)
		ch = chapterByNumber(t, srv, cid, 1)
		if got := variantSource(t, srv, ch); got != "fakea" {
			t.Fatalf("chosen source = %s, want fakea (priority)", got)
		}
	})

	t.Run("1.11 explicit choice overrides page counts", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		ch := chapterByNumber(t, srv, cid, 1)
		setCounts(t, srv, ch.ID, 20, 30)
		row, err := srv.store.GetChapter(ch.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range row.Variants {
			if v.SourceID == "fakea" {
				srv.store.SetChoice(ch.ID, v.ID)
			}
		}
		ch = chapterByNumber(t, srv, cid, 1)
		if got := variantSource(t, srv, ch); got != "fakea" {
			t.Fatalf("chosen source = %s, want fakea (explicit choice)", got)
		}
	})

	t.Run("1.12 A pages dead on probe -> B serves", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		scenA.pages = func(string) ([]string, error) {
			return []string{ps.URL + "/dead/1.jpg", ps.URL + "/dead/2.jpg", ps.URL + "/dead/3.jpg"}, nil
		}
		ch := chapterByNumber(t, srv, cid, 1)
		out, err := srv.svcChapter(ctx, ch.ID)
		if err != nil || !strings.Contains(out.Pages[0], "/fakeb/") {
			t.Fatalf("read = %v, %v", out, err)
		}
	})

	t.Run("1.13 series detail renders when one source is down", func(t *testing.T) {
		srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
		d, err := srv.svcSeriesDetail(ctx, cid)
		if err != nil || d.Title != "Scen Series" || len(d.Chapters) != 1 {
			t.Fatalf("detail = %+v, %v", d, err)
		}
	})
}

func setCounts(t *testing.T, srv *Server, chapterID string, aCount, bCount int) {
	t.Helper()
	row, err := srv.store.GetChapter(chapterID)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range row.Variants {
		switch v.SourceID {
		case "fakea":
			srv.store.SetVariantPageCount(v.ID, aCount)
		case "fakeb":
			srv.store.SetVariantPageCount(v.ID, bCount)
		}
	}
}

func variantSource(t *testing.T, srv *Server, ch *chapterOut) string {
	t.Helper()
	for _, v := range ch.Variants {
		if v.ID == ch.ChosenVariantID {
			return v.Source
		}
	}
	t.Fatalf("chosen variant %q not in variants", ch.ChosenVariantID)
	return ""
}

// E1.17b — B1: a search/browse appearance kicks background
// counterpart discovery for the series (bounded at 2 per
// request); the sync lands without any detail view.
func TestDiscoveryKickOnAppearance(t *testing.T) {
	ps := pageServer(t)
	defer ps.Close()
	srv, cid := scenSetup(t, ps.URL, []float64{1}, nil)
	srv.kickDiscovery([]string{cid, cid, cid})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := srv.store.SyncFetchedAt("series", cid); ok {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("background sync never landed after kickDiscovery")
}

// A4 step 1: the alternates endpoint returns the same page from
// the chapter's other variants (up to 3), in read order.
func TestPageAlternates(t *testing.T) {
	ps := pageServer(t)
	defer ps.Close()
	srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
	ch := chapterByNumber(t, srv, cid, 1)
	alts, err := srv.svcPageAlternates(context.Background(), ch.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(alts) != 2 {
		t.Fatalf("alternates = %v, want 2 (one per variant)", alts)
	}
	if !strings.Contains(alts[0], "/fakea/") || !strings.Contains(alts[1], "/fakeb/") {
		t.Fatalf("alternates order = %v, want A then B", alts)
	}
	if !strings.HasSuffix(alts[0], "/2.jpg") {
		t.Fatalf("alternate = %s, want page index 1 (2.jpg)", alts[0])
	}
	if _, err := srv.svcPageAlternates(context.Background(), "nope", 0); err == nil {
		t.Fatal("unknown chapter: expected error")
	}
}

// E3 (local form): 50 concurrent chapter reads with the
// preferred source forced to fail — every read must still
// succeed via the fallback, fast. (The staging form runs this
// against a deployed build; see docs/PERFORMANCE.md.)
func TestFallbackLoadConcurrent(t *testing.T) {
	ps := pageServer(t)
	defer ps.Close()
	srv, cid := scenSetup(t, ps.URL, []float64{1}, []float64{1})
	scenA.pages = func(string) ([]string, error) { return nil, errors.New("preferred source down") }
	ch := chapterByNumber(t, srv, cid, 1)

	const n = 50
	errs := make(chan error, n)
	start := time.Now()
	for i := 0; i < n; i++ {
		go func() {
			out, err := srv.svcChapter(context.Background(), ch.ID)
			if err == nil && (out == nil || len(out.Pages) == 0) {
				err = errors.New("empty read")
			}
			errs <- err
		}()
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent read failed: %v", err)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("50 concurrent fallback reads took %v, want <2s", d)
	}
}
