package merge

// Silent-merge Wave 2 tests (E1.14–1.18): chapter-title overlap
// signal (B2), chapter-count similarity (B3), the configurable
// auto-merge threshold (B5), the 24h counterpart TTL (B1), and
// the candidate rescore second pass.

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"weebclone/internal/source"
	"weebclone/internal/store"
)

func numSet(nums ...float64) map[float64]bool {
	m := map[float64]bool{}
	for _, n := range nums {
		m[n] = true
	}
	return m
}

func rangeSet(lo, hi float64) map[float64]bool {
	m := map[float64]bool{}
	for n := lo; n <= hi; n++ {
		m[n] = true
	}
	return m
}

// E1.14 — B2: >=3 shared normalized chapter titles add +15.
func TestChapterTitleOverlapSignal(t *testing.T) {
	a := source.Series{Title: "Alpha", Author: "Auth", Year: 2020, Kind: "manga"}
	b := source.Series{Title: "Beta", Author: "Auth", Year: 2020, Kind: "manga"}
	aT := []string{"The Beginning", "vs. Kaido", "A New Dawn", "Filler One"}
	bT := []string{"the beginning", "VS. KAIDO", "a new dawn", "Other"}
	bs := ScorePairWithChapters(a, b, nil, nil, numSet(1, 2), numSet(1, 2), aT, bT, 0, 0)
	if bs.Titles != 15 {
		t.Fatalf("Titles = %d, want 15 (3 shared titles)", bs.Titles)
	}
	bs = ScorePairWithChapters(a, b, nil, nil, numSet(1, 2), numSet(1, 2), aT, []string{"the beginning", "vs. kaido"}, 0, 0)
	if bs.Titles != 0 {
		t.Fatalf("Titles = %d, want 0 (only 2 shared)", bs.Titles)
	}
}

// E1.15 — B3: counts within 10% and both >=10 add +5.
func TestChapterCountSimilarity(t *testing.T) {
	a := source.Series{Title: "Alpha"}
	b := source.Series{Title: "Beta"}
	bs := ScorePair(a, b, nil, nil, rangeSet(1, 20), rangeSet(1, 21), 0, 0)
	if bs.CountSim != 5 {
		t.Fatalf("CountSim = %d, want 5 (20 vs 21)", bs.CountSim)
	}
	bs = ScorePair(a, b, nil, nil, rangeSet(1, 10), rangeSet(1, 30), 0, 0)
	if bs.CountSim != 0 {
		t.Fatalf("CountSim = %d, want 0 (10 vs 30)", bs.CountSim)
	}
	bs = ScorePair(a, b, nil, nil, rangeSet(1, 9), rangeSet(1, 9), 0, 0)
	if bs.CountSim != 0 {
		t.Fatalf("CountSim = %d, want 0 (both <10)", bs.CountSim)
	}
}

// E1.16 — B5: threshold env parsing.
func TestAutoMergeThresholdEnv(t *testing.T) {
	if got := autoMergeThreshold(); got != 80 {
		t.Fatalf("default = %d, want 80", got)
	}
	t.Setenv("WEEB_AUTO_MERGE_THRESHOLD", "95")
	if got := autoMergeThreshold(); got != 95 {
		t.Fatalf("env 95 = %d", got)
	}
	t.Setenv("WEEB_AUTO_MERGE_THRESHOLD", "junk")
	if got := autoMergeThreshold(); got != 80 {
		t.Fatalf("junk = %d, want fallback 80", got)
	}
	t.Setenv("WEEB_AUTO_MERGE_THRESHOLD", "0")
	if got := autoMergeThreshold(); got != 80 {
		t.Fatalf("0 = %d, want fallback 80", got)
	}
}

// E1.17a — B1: counterpart TTL is 24h.
func TestCounterpartTTL24h(t *testing.T) {
	if ttlCounterpart != 24*time.Hour {
		t.Fatalf("ttlCounterpart = %v, want 24h", ttlCounterpart)
	}
}

// E1.18 — the rescore pass auto-accepts a candidate whose chapter
// evidence (identical number sets + shared chapter titles) lifts
// it over the threshold, and the two copies end up on one
// canonical.
func TestRescoreAutoAcceptsWithChapterEvidence(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "w2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := New(st, nil)

	mk := func(srcID, native, title string) (string, string) {
		ss := source.Series{SourceID: srcID, SourceSeriesID: native, Title: title,
			Author: "Same Author", Artist: "Same Artist", Year: 2020, Kind: "manga"}
		cid, err := st.CreateSeries(ss)
		if err != nil {
			t.Fatal(err)
		}
		rowID, err := st.UpsertSourceSeries(ss)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.LinkSourceSeries(rowID, cid, "auto", 50); err != nil {
			t.Fatal(err)
		}
		var chs []source.Chapter
		for n := 1; n <= 12; n++ {
			f := float64(n)
			chs = append(chs, source.Chapter{
				SourceID: srcID, SourceChapterID: fmt.Sprintf("%s-c%d", srcID, n),
				SourceSeriesID: native, Label: fmt.Sprintf("Chapter %d", n), Number: &f,
			})
		}
		if err := st.ReplaceSourceVariants(cid, srcID, native, chs); err != nil {
			t.Fatal(err)
		}
		return cid, rowID
	}
	cidA, rowA := mk("fakea", "a-x", "Alpha Title")
	cidB, rowB := mk("fakeb", "b-x", "Beta Title")
	candID, err := st.CreateCandidate(rowA, rowB, 65, "{}")
	if err != nil {
		t.Fatal(err)
	}

	updated, accepted := eng.RescoreCandidates(context.Background())
	if accepted != 1 {
		t.Fatalf("accepted = %d (updated %d), want 1", accepted, updated)
	}
	cand, err := st.GetCandidate(candID)
	if err != nil || cand.State != "accepted" {
		t.Fatalf("candidate state = %q, %v", cand.State, err)
	}
	copiesA, _ := st.ListSourceSeriesForCanonical(cidA)
	copiesB, _ := st.ListSourceSeriesForCanonical(cidB)
	if len(copiesA)+len(copiesB) != 2 || (len(copiesA) != 2 && len(copiesB) != 2) {
		t.Fatalf("copies not merged: A=%d B=%d", len(copiesA), len(copiesB))
	}
	_ = cidA
	_ = cidB
}

// B7: a stale (>24h) pending candidate with >=3 shared chapter
// titles auto-accepts; a fresh one does not.
func TestAutoAcceptStaleCandidates(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "b7.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := New(st, nil)
	mk := func(srcID, native, title string) (string, string) {
		ss := source.Series{SourceID: srcID, SourceSeriesID: native, Title: title, Kind: "manga"}
		cid, err := st.CreateSeries(ss)
		if err != nil {
			t.Fatal(err)
		}
		rowID, err := st.UpsertSourceSeries(ss)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.LinkSourceSeries(rowID, cid, "auto", 50); err != nil {
			t.Fatal(err)
		}
		var chs []source.Chapter
		for n := 1; n <= 5; n++ {
			f := float64(n)
			chs = append(chs, source.Chapter{SourceID: srcID,
				SourceChapterID: fmt.Sprintf("%s-c%d", srcID, n), SourceSeriesID: native,
				Label: fmt.Sprintf("Chapter %d", n), Number: &f})
		}
		if err := st.ReplaceSourceVariants(cid, srcID, native, chs); err != nil {
			t.Fatal(err)
		}
		return cid, rowID
	}
	_, rowA := mk("fakea", "a-x", "Alpha Title")
	_, rowB := mk("fakeb", "b-x", "Beta Title")
	candID, err := st.CreateCandidate(rowA, rowB, 65, "{}")
	if err != nil {
		t.Fatal(err)
	}
	// Fresh candidate: grace period not over.
	if n := eng.AutoAcceptStale(context.Background()); n != 0 {
		t.Fatalf("fresh candidate auto-accepted (%d)", n)
	}
	// Age it past 24h: now it merges.
	if _, err := st.DB().Exec(`UPDATE match_candidates SET created_at=? WHERE id=?`,
		time.Now().Add(-25*time.Hour).Unix(), candID); err != nil {
		t.Fatal(err)
	}
	if n := eng.AutoAcceptStale(context.Background()); n != 1 {
		t.Fatalf("stale candidate: accepted = %d, want 1", n)
	}
	cand, _ := st.GetCandidate(candID)
	if cand.State != "accepted" {
		t.Fatalf("state = %q, want accepted", cand.State)
	}
}

// Perf plan P3.4: TTL wiring — the series-detail TTL is 24h by
// default and 48h only under WEEB_ADAPTIVE_TTL=1; the chapter
// list TTL is wired at 6h.
func TestPerfTTLs(t *testing.T) {
	if ttlChapterList != 6*time.Hour {
		t.Fatalf("ttlChapterList = %v, want 6h", ttlChapterList)
	}
	t.Setenv("WEEB_ADAPTIVE_TTL", "")
	if got := seriesDetailTTL(); got != 24*time.Hour {
		t.Fatalf("default seriesDetailTTL = %v, want 24h", got)
	}
	t.Setenv("WEEB_ADAPTIVE_TTL", "1")
	if got := seriesDetailTTL(); got != 48*time.Hour {
		t.Fatalf("adaptive seriesDetailTTL = %v, want 48h", got)
	}
	t.Setenv("WEEB_ADAPTIVE_TTL", "0")
	if got := seriesDetailTTL(); got != 24*time.Hour {
		t.Fatalf("WEEB_ADAPTIVE_TTL=0 seriesDetailTTL = %v, want 24h", got)
	}
}
