package merge

// Engine tests ported from the root package's end-to-end suite so
// coverage is measured where the code lives (§3.6): alias matching,
// the candidate band + accept flow, chapter union with gap filling
// and the duplicate-policy layers. Titles here are unique to this
// file — the source registry is package-global and shared with
// the bridge-pass test.

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"weebclone/internal/source"
	"weebclone/internal/store"
)

type engAdapter struct {
	id       string
	prio     int
	chapters map[string][]source.Chapter
}

func (a engAdapter) ID() string    { return a.id }
func (a engAdapter) Name() string  { return a.id }
func (a engAdapter) Priority() int { return a.prio }
func (a engAdapter) Search(ctx context.Context, q string) ([]source.Series, error) {
	return nil, nil
}
func (a engAdapter) Series(ctx context.Context, id string) (*source.Series, error) {
	if _, ok := a.chapters[id]; !ok {
		return nil, fmt.Errorf("not found")
	}
	return &source.Series{SourceID: a.id, SourceSeriesID: id, Title: "Engine Union Series"}, nil
}
func (a engAdapter) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return a.chapters[id], nil
}
func (a engAdapter) Pages(ctx context.Context, id string) ([]string, error) {
	return nil, nil
}

func engStore(t *testing.T) (*store.Store, *Engine) {
	t.Helper()
	t.Setenv("WEEB_NO_BRIDGE", "1")
	st, err := store.Open(filepath.Join(t.TempDir(), "eng.db"))
	if err != nil {
		t.Fatal(err)
	}
	return st, New(st, nil)
}

func TestEngineAliasMatch(t *testing.T) {
	st, eng := engStore(t)
	source.Register(engAdapter{id: "engwc", prio: 1})
	source.Register(engAdapter{id: "engmd", prio: 2})
	ctx := context.Background()
	c1, err := eng.IngestSeries(ctx, source.Series{
		SourceID: "engwc", SourceSeriesID: "eng-aot",
		Title: "Engine Attack Titan", Author: "Eng Author", Year: 2009, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := eng.IngestSeries(ctx, source.Series{
		SourceID: "engmd", SourceSeriesID: "eng-aot-md",
		Title: "Engine Shingeki", AltTitles: []string{"Engine Attack Titan"},
		Author: "Eng Author", Year: 2009, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c1 != c2 {
		t.Fatalf("alias match failed: %s != %s", c1, c2)
	}
	rows, err := st.SearchSeries("Engine Shingeki")
	if err != nil || len(rows) != 1 || rows[0].ID != c1 {
		t.Fatalf("romaji search: rows=%v err=%v", rows, err)
	}
}

func TestEngineCandidateBandAndAccept(t *testing.T) {
	st, eng := engStore(t)
	ctx := context.Background()
	if _, err := eng.IngestSeries(ctx, source.Series{
		SourceID: "engwc", SourceSeriesID: "eng-sao",
		Title: "Engine Shin Angyo", Author: "Eng Youn", Artist: "Eng Yang",
		Year: 2001, Kind: "manhwa",
	}); err != nil {
		t.Fatal(err)
	}
	c2, err := eng.IngestSeries(ctx, source.Series{
		SourceID: "engmd", SourceSeriesID: "eng-sao-md",
		Title: "Engine Blade Phantom", Author: "Eng Youn", Artist: "Eng Yang",
		Year: 2001, Kind: "manhwa",
	})
	if err != nil {
		t.Fatal(err)
	}
	pend, err := st.ListPendingCandidates()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range pend {
		if p.ASeries != nil && p.BSeries != nil &&
			(p.ASeries.SourceSeriesID == "eng-sao" || p.BSeries.SourceSeriesID == "eng-sao") {
			found = true
			if err := eng.AcceptCandidate(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !found {
		t.Fatalf("no pending candidate for the eng-sao pair among %d", len(pend))
	}
	rowB, err := st.GetSourceSeriesByNative("engmd", "eng-sao-md")
	if err != nil {
		t.Fatal(err)
	}
	if rowB.SeriesID == "" || rowB.SeriesID == c2 {
		t.Fatalf("accept did not re-link: %q (was %q)", rowB.SeriesID, c2)
	}
	if _, err := st.GetSeries(c2); err == nil {
		t.Fatalf("empty canonical %s should have been pruned", c2)
	}
}

func TestEngineChapterUnionAndPolicies(t *testing.T) {
	st, eng := engStore(t)
	mk := func(src, sid, cid string, n float64) source.Chapter {
		return source.Chapter{SourceID: src, SourceChapterID: cid, SourceSeriesID: sid,
			Label: fmt.Sprintf("Chapter %v", n), Number: &n}
	}
	source.Register(engAdapter{id: "engwc2", prio: 1, chapters: map[string][]source.Chapter{
		"s": {mk("engwc2", "s", "w1", 1), mk("engwc2", "s", "w2", 2)},
	}})
	source.Register(engAdapter{id: "engmd2", prio: 2, chapters: map[string][]source.Chapter{
		"s": {mk("engmd2", "s", "m2", 2), mk("engmd2", "s", "m3", 3)},
	}})
	ctx := context.Background()
	cid, err := eng.IngestSeries(ctx, source.Series{SourceID: "engwc2", SourceSeriesID: "s", Title: "Engine Union Series"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.IngestSeries(ctx, source.Series{SourceID: "engmd2", SourceSeriesID: "s", Title: "Engine Union Series"}); err != nil {
		t.Fatal(err)
	}
	eng.SyncSeriesDetail(ctx, cid, true)
	chs, err := st.GetChapters(cid)
	if err != nil || len(chs) != 3 {
		t.Fatalf("union chapters = %d, %v (want 3: 1, 2 shared, 3 fill)", len(chs), err)
	}
	// Chapter 2 has both variants.
	for _, ch := range chs {
		if ch.Number.Float64 == 2 && len(ch.Variants) != 2 {
			t.Fatalf("chapter 2 variants = %d, want 2", len(ch.Variants))
		}
	}
	// Default choice prefers the higher-priority source's variant.
	policies := st.GetSeriesPolicy(cid)
	for _, ch := range chs {
		if ch.Number.Float64 == 2 {
			if v := eng.ChooseVariant(ch, policies); v == nil || v.SourceID != "engwc2" {
				t.Fatalf("chosen variant = %+v, want engwc2", v)
			}
		}
	}
	// Ignoring the filler hides its exclusive chapter (3).
	if err := st.SetSeriesPolicy(cid, "engmd2", "ignore"); err != nil {
		t.Fatal(err)
	}
	policies = st.GetSeriesPolicy(cid)
	visible := 0
	for _, ch := range chs {
		for _, v := range ch.Variants {
			if policies[v.SourceID] != "ignore" {
				visible++
				break
			}
		}
	}
	if visible != 2 {
		t.Fatalf("visible chapters with engmd2 ignored = %d, want 2", visible)
	}
}

// §3.1 item 6: pickBridge edge semantics — a NOVEL only wins when
// no non-novel match exists, and the chapter-fraction filter only
// applies when a plausible candidate survives it.
func TestPickBridgeEdgeCases(t *testing.T) {
	novel := &bridgeResult{ID: 11, English: "Engine Novel Series", Format: "NOVEL", Chapters: 12}
	if got := pickBridge([]*bridgeResult{novel}, []string{"Engine Novel Series"}, 0); got != novel {
		t.Fatalf("novel-only: picked %v, want the novel (id 11)", got)
	}
	tiny := &bridgeResult{ID: 12, English: "Engine Long Series", Format: "MANGA", Chapters: 1}
	big := &bridgeResult{ID: 13, English: "Engine Long Series", Format: "MANGA", Chapters: 90}
	if got := pickBridge([]*bridgeResult{tiny, big}, []string{"Engine Long Series"}, 100); got != big {
		t.Fatalf("chapter fraction: picked id %d, want 13", got.ID)
	}
	// When every candidate is implausibly short, the filter must
	// not reject them all.
	if got := pickBridge([]*bridgeResult{tiny}, []string{"Engine Long Series"}, 100); got != tiny {
		t.Fatalf("chapter fraction all-tiny: picked %v, want the tiny candidate", got)
	}
}
