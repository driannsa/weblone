package main

// End-to-end merge-engine tests against a temp SQLite store with
// fabricated source data (no network). Covers alias matching, the
// candidate queue band, chapter union with gap filling, and the
// three duplicate-policy layers.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	os.Setenv("WEEB_NO_BRIDGE", "1")
	st, err := openStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	store = st
	// fake sources for priority resolution
	registerSource(fakeSource{id: "fakewc", prio: 1})
	registerSource(fakeSource{id: "fakemd", prio: 2})
	return st
}

type fakeSource struct {
	id   string
	prio int
}

func (f fakeSource) ID() string    { return f.id }
func (f fakeSource) Name() string  { return f.id }
func (f fakeSource) Priority() int { return f.prio }
func (f fakeSource) Search(ctx context.Context, q string) ([]SourceSeries, error) {
	return nil, nil
}
func (f fakeSource) Series(ctx context.Context, id string) (*SourceSeries, error) {
	return nil, errMangaDotPending
}
func (f fakeSource) Chapters(ctx context.Context, id string) ([]SourceChapter, error) {
	return nil, nil
}
func (f fakeSource) Pages(ctx context.Context, id string) ([]string, error) {
	return nil, nil
}

func TestMergeAliasMatch(t *testing.T) {
	testStore(t)
	ctx := context.Background()
	c1, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakewc", SourceSeriesID: "wc-aot",
		Title: "Attack on Titan", Author: "Hajime Isayama", Year: 2009, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Romaji copy whose alt titles include the English title -> same work.
	c2, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakemd", SourceSeriesID: "md-aot",
		Title: "Shingeki no Kyojin", AltTitles: []string{"Attack on Titan"},
		Author: "Hajime Isayama", Year: 2009, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c1 != c2 {
		t.Fatalf("alias match failed: %s != %s", c1, c2)
	}
	// Searching by romaji now finds the canonical series.
	rows, err := store.SearchSeries("Shingeki")
	if err != nil || len(rows) != 1 || rows[0].ID != c1 {
		t.Fatalf("romaji search: rows=%v err=%v", rows, err)
	}
}

func TestMergeCandidateBand(t *testing.T) {
	testStore(t)
	ctx := context.Background()
	_, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakewc", SourceSeriesID: "wc-sao",
		Title: "Shin Angyo Onshi", Author: "Youn In-wan", Artist: "Yang Kyung-il",
		Year: 2001, Kind: "manhwa",
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakemd", SourceSeriesID: "md-sao",
		Title: "Blade of the Phantom Master", Author: "Youn In-wan", Artist: "Yang Kyung-il",
		Year: 2001, Kind: "manhwa",
	})
	if err != nil {
		t.Fatal(err)
	}
	// author 20 + artist 10 + year 10 + kind 5 = 45 -> candidate, but the
	// second copy still gets its own canonical until a human accepts.
	pend, err := store.ListPendingCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if len(pend) != 1 {
		t.Fatalf("want 1 pending candidate, got %d", len(pend))
	}
	// Accept -> copies share one canonical; the loser's canonical pruned.
	if err := acceptCandidate(pend[0]); err != nil {
		t.Fatal(err)
	}
	rowB, err := store.GetSourceSeriesByNative("fakemd", "md-sao")
	if err != nil {
		t.Fatal(err)
	}
	if rowB.SeriesID == "" || rowB.SeriesID == c2 {
		t.Fatalf("accept did not re-link: %q (was %q)", rowB.SeriesID, c2)
	}
	if _, err := store.GetSeries(c2); err == nil {
		t.Fatalf("empty canonical %s should have been pruned", c2)
	}
}

func TestChapterUnionGapFillAndPolicies(t *testing.T) {
	testStore(t)
	ctx := context.Background()
	cid, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakewc", SourceSeriesID: "wc-x", Title: "Series X",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ingestSeries(ctx, SourceSeries{
		SourceID: "fakemd", SourceSeriesID: "md-x", Title: "Series X",
	}); err != nil {
		t.Fatal(err)
	}
	mk := func(src, id string, n float64) SourceChapter {
		return SourceChapter{SourceID: src, SourceChapterID: id, SourceSeriesID: "s",
			Label: "Chapter " + fmtNum(n), Number: &n}
	}
	// WC has 1,2,3 — MD has 2,3,4 (4 is the gap fill)
	if err := store.ReplaceSourceVariants(cid, "fakewc", "s", []SourceChapter{
		mk("fakewc", "wc-c1", 1), mk("fakewc", "wc-c2", 2), mk("fakewc", "wc-c3", 3),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceSourceVariants(cid, "fakemd", "s", []SourceChapter{
		mk("fakemd", "md-c2", 2), mk("fakemd", "md-c3", 3), mk("fakemd", "md-c4", 4),
	}); err != nil {
		t.Fatal(err)
	}
	chs, err := store.GetChapters(cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 4 {
		t.Fatalf("union should have 4 chapters, got %d", len(chs))
	}
	byNum := map[float64]*ChapterRow{}
	for _, c := range chs {
		byNum[c.Number.Float64] = c
	}
	if len(byNum[2].Variants) != 2 {
		t.Fatalf("chapter 2 should have 2 variants, got %d", len(byNum[2].Variants))
	}
	if len(byNum[4].Variants) != 1 || byNum[4].Variants[0].SourceID != "fakemd" {
		t.Fatalf("chapter 4 should be a MangaDot-only gap fill")
	}
	// global priority: WC (prio 1) wins chapter 2 by default
	policies := store.GetSeriesPolicy(cid)
	if v := chooseVariant(byNum[2], policies); v == nil || v.SourceID != "fakewc" {
		t.Fatalf("default choice should be fakewc, got %+v", v)
	}
	// per-series ignore: WC invisible -> MD chosen; ch.1 (WC-only) falls
	// back to its only variant rather than vanishing from reading
	if err := store.SetSeriesPolicy(cid, "fakewc", "ignore"); err != nil {
		t.Fatal(err)
	}
	policies = store.GetSeriesPolicy(cid)
	if v := chooseVariant(byNum[2], policies); v == nil || v.SourceID != "fakemd" {
		t.Fatalf("ignore should switch choice to fakemd, got %+v", v)
	}
	// per-chapter explicit choice beats policy
	var wcVariant string
	for _, v := range byNum[3].Variants {
		if v.SourceID == "fakewc" {
			wcVariant = v.ID
		}
	}
	if err := store.SetSeriesPolicy(cid, "fakewc", "fill"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetChoice(byNum[3].ID, wcVariant); err != nil {
		t.Fatal(err)
	}
	policies = store.GetSeriesPolicy(cid)
	if v := chooseVariant(byNum[3], policies); v == nil || v.ID != wcVariant {
		t.Fatalf("explicit choice should win, got %+v", v)
	}
}

func fmtNum(n float64) string {
	if n == float64(int64(n)) {
		return string(rune('0' + int64(n))) // tests only use 1..4
	}
	return "x"
}

// Two copies from the SAME source (duplicate upstream listings, e.g.
// Toonkotsu bm0ssx + rrlgug for one work): each copy's sync must only
// prune its own variants, never the other copy's.
func TestReplaceVariantsTwoCopiesSameSource(t *testing.T) {
	testStore(t)
	ctx := context.Background()
	cid, err := ingestSeries(ctx, SourceSeries{
		SourceID: "faketk", SourceSeriesID: "tk-a", Title: "Series Y",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ingestSeries(ctx, SourceSeries{
		SourceID: "faketk", SourceSeriesID: "tk-b", Title: "Series Y",
	}); err != nil {
		t.Fatal(err)
	}
	mk := func(seriesID, id string, n float64) SourceChapter {
		return SourceChapter{SourceID: "faketk", SourceChapterID: id, SourceSeriesID: seriesID,
			Label: "Chapter " + fmtNum(n), Number: &n}
	}
	// copy A has chapters 1,2 — copy B has 2,3
	if err := store.ReplaceSourceVariants(cid, "faketk", "tk-a", []SourceChapter{
		mk("tk-a", "a-c1", 1), mk("tk-a", "a-c2", 2),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceSourceVariants(cid, "faketk", "tk-b", []SourceChapter{
		mk("tk-b", "b-c2", 2), mk("tk-b", "b-c3", 3),
	}); err != nil {
		t.Fatal(err)
	}
	chs, err := store.GetChapters(cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 3 {
		t.Fatalf("want union of 3 chapters, got %d", len(chs))
	}
	byNum := map[float64]int{}
	for _, c := range chs {
		byNum[c.Number.Float64] = len(c.Variants)
	}
	if byNum[1] != 1 || byNum[2] != 2 || byNum[3] != 1 {
		t.Fatalf("variant counts wrong: %v (ch2 must keep both copies)", byNum)
	}
	// Re-syncing copy A must not prune copy B's chapter 3.
	if err := store.ReplaceSourceVariants(cid, "faketk", "tk-a", []SourceChapter{
		mk("tk-a", "a-c1", 1), mk("tk-a", "a-c2", 2),
	}); err != nil {
		t.Fatal(err)
	}
	chs, _ = store.GetChapters(cid)
	if len(chs) != 3 {
		t.Fatalf("after A re-sync, want 3 chapters, got %d", len(chs))
	}
}
