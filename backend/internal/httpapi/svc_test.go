package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"weebclone/internal/merge"
	"weebclone/internal/source"
	"weebclone/internal/store"
)

// fakeSource is a one-series source used to drive the service
// layer end to end without network.
type fakeSource struct{}

func (fakeSource) ID() string    { return "fakesvc" }
func (fakeSource) Name() string  { return "FakeSvc" }
func (fakeSource) Priority() int { return 1 }
func (fakeSource) Search(ctx context.Context, q string) ([]source.Series, error) {
	return []source.Series{{
		SourceID: "fakesvc", SourceSeriesID: "svc-x", Title: "Svc Series",
		Author: "Auth", Year: 2021, Kind: "manga",
		CoverURL: "https://cdn.example.test/cover.jpg",
	}}, nil
}
func (fakeSource) Series(ctx context.Context, id string) (*source.Series, error) {
	s := source.Series{
		SourceID: "fakesvc", SourceSeriesID: "svc-x", Title: "Svc Series",
		Author: "Auth", Year: 2021, Kind: "manga", Description: "desc",
		CoverURL: "https://cdn.example.test/cover.jpg",
	}
	return &s, nil
}
func (fakeSource) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	n1, n2 := 1.0, 2.0
	return []source.Chapter{
		{SourceID: "fakesvc", SourceChapterID: "svc-c1", SourceSeriesID: "svc-x", Label: "Chapter 1", Number: &n1},
		{SourceID: "fakesvc", SourceChapterID: "svc-c2", SourceSeriesID: "svc-x", Label: "Chapter 2", Number: &n2},
	}, nil
}
func (fakeSource) Pages(ctx context.Context, id string) ([]string, error) {
	return []string{"https://cdn.example.test/p1.jpg", "https://cdn.example.test/p2.jpg"}, nil
}

func svcTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("WEEB_NO_BRIDGE", "1")
	st, err := store.Open(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatal(err)
	}
	eng := merge.New(st, http.DefaultClient)
	return New(st, eng, nil, func(w http.ResponseWriter, r *http.Request) {}, nil)
}

func TestSvcSearchDetailChapterFlow(t *testing.T) {
	source.Register(fakeSource{})
	srv := svcTestServer(t)
	ctx := context.Background()

	// Cold search: DB empty -> live search -> ingest -> DB hit.
	items, err := srv.svcSearch(ctx, "Svc Series", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Svc Series" {
		t.Fatalf("search items = %+v", items)
	}
	cid := items[0].ID

	// Warm search: served from the DB.
	items, err = srv.svcSearch(ctx, "Svc", false)
	if err != nil || len(items) != 1 {
		t.Fatalf("warm search = %+v, %v", items, err)
	}

	// Detail syncs chapters from the source.
	detail, err := srv.svcSeriesDetail(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Chapters) != 2 {
		t.Fatalf("detail chapters = %d", len(detail.Chapters))
	}
	if detail.Chapters[0].ChosenVariantID == "" {
		t.Fatal("no chosen variant on chapter")
	}

	// Reading the chosen variant returns its pages and neighbours.
	out, err := srv.svcChapter(ctx, detail.Chapters[0].ChosenVariantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Pages) != 2 {
		t.Fatalf("pages = %v", out.Pages)
	}
	// Chapters list is newest-first: chapter 2 has a prev, no next.
	if out.PrevID == "" || out.NextID != "" {
		t.Fatalf("neighbours: prev=%q next=%q", out.PrevID, out.NextID)
	}

	// Reading by canonical chapter id works too.
	out2, err := srv.svcChapter(ctx, detail.Chapters[1].ID)
	if err != nil || len(out2.Pages) != 2 {
		t.Fatalf("by chapter id: %+v, %v", out2, err)
	}

	// Unknown series detail is a not-found.
	if _, err := srv.svcSeriesDetail(ctx, "nope"); err == nil {
		t.Fatal("unknown series detail returned no error")
	}
}

// Perf plan P5.1: server-side chapter pagination — the detail
// endpoint slices by offset/limit in both orders and reports
// the full total; the chapters endpoint returns the same page
// without the detail payload.
func TestSeriesChapterPagination(t *testing.T) {
	srv := svcTestServer(t)
	ctx := context.Background()
	items, err := srv.svcSearch(ctx, "Svc Series", false)
	if err != nil || len(items) != 1 {
		t.Fatalf("search = %+v, %v", items, err)
	}
	cid := items[0].ID

	page, err := srv.svcSeriesDetailPaged(ctx, cid, 0, 1, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if page.ChapterTotal != 2 || len(page.Chapters) != 1 {
		t.Fatalf("page = total %d, chapters %d", page.ChapterTotal, len(page.Chapters))
	}
	if page.FirstChapterID == "" || page.FirstChapterID == page.Chapters[0].ID {
		t.Fatalf("first_chapter_id = %q, page head = %q", page.FirstChapterID, page.Chapters[0].ID)
	}

	asc, err := srv.svcSeriesDetailPaged(ctx, cid, 0, 1, "asc")
	if err != nil {
		t.Fatal(err)
	}
	if asc.Chapters[0].ID != page.FirstChapterID {
		t.Fatalf("asc head = %q, want oldest %q", asc.Chapters[0].ID, page.FirstChapterID)
	}

	cp, err := srv.svcSeriesChapters(ctx, cid, 1, 1, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if cp.Total != 2 || cp.Offset != 1 || len(cp.Chapters) != 1 || cp.Chapters[0].ID != page.FirstChapterID {
		t.Fatalf("chapters page = %+v", cp)
	}

	// An offset past the end is an empty page, not an error.
	past, err := srv.svcSeriesChapters(ctx, cid, 99, 10, "desc")
	if err != nil || len(past.Chapters) != 0 || past.Total != 2 {
		t.Fatalf("past-end page = %+v, %v", past, err)
	}
}
