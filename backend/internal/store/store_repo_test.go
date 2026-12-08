package store

import (
	"path/filepath"
	"testing"
	"time"

	"weebclone/internal/source"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "repo.db"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func f64(v float64) *float64 { return &v }

// Exercises the repository surface the merge engine and HTTP layer
// depend on: source series upserts, canonical creation, alias
// search, chapter variant replacement, policies, choices,
// candidates, sync state, and pruning.
func TestRepositoryRoundTrip(t *testing.T) {
	st := openTestStore(t)

	st.UpsertSourceRow("fakewc", "FakeWC", "https://example.test", 1)
	if n, err := st.SourceCount(); err != nil || n != 1 {
		t.Fatalf("SourceCount = %d, %v", n, err)
	}
	if err := st.Ping(); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	cid, err := st.CreateSeries(source.Series{Title: "Series X", Author: "Auth", Year: 2020, Kind: "manga"})
	if err != nil || cid == "" {
		t.Fatalf("CreateSeries: %v", err)
	}
	rowID, err := st.UpsertSourceSeries(source.Series{
		SourceID: "fakewc", SourceSeriesID: "x1", Title: "Series X",
		Author: "Auth", Year: 2020, Kind: "manga", Tags: []string{"Action"},
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := st.GetSourceSeries(rowID)
	if err != nil || row.Title != "Series X" || len(row.Tags) != 1 {
		t.Fatalf("GetSourceSeries = %+v, %v", row, err)
	}
	if _, err := st.GetSourceSeriesByNative("fakewc", "x1"); err != nil {
		t.Fatalf("GetSourceSeriesByNative: %v", err)
	}
	if err := st.LinkSourceSeries(rowID, cid, "exact", 100); err != nil {
		t.Fatal(err)
	}
	copies, err := st.ListSourceSeriesForCanonical(cid)
	if err != nil || len(copies) != 1 {
		t.Fatalf("ListSourceSeriesForCanonical = %d, %v", len(copies), err)
	}

	st.AddAlias(cid, "Series X", "title", "source")
	st.AddAlias(cid, "Shirizu X", "alt", "source")
	if got := st.AliasesOf(cid); len(got) != 2 {
		t.Fatalf("AliasesOf = %v", got)
	}
	if id, ok := st.SeriesByAliasNorm("series x"); !ok || id != cid {
		t.Fatalf("SeriesByAliasNorm = %q, %v", id, ok)
	}
	if norms := st.AliasNormsOf(cid); !norms["shirizu x"] {
		t.Fatalf("AliasNormsOf = %v", norms)
	}
	hits, err := st.SearchSeries("Shirizu")
	if err != nil || len(hits) != 1 || hits[0].ID != cid {
		t.Fatalf("SearchSeries = %v, %v", hits, err)
	}
	all, err := st.ListAllSeriesLight()
	if err != nil || len(all) != 1 {
		t.Fatalf("ListAllSeriesLight = %d, %v", len(all), err)
	}

	// Chapters + variants.
	chs := []source.Chapter{
		{SourceID: "fakewc", SourceChapterID: "c1", SourceSeriesID: "x1", Label: "Chapter 1", Number: f64(1)},
		{SourceID: "fakewc", SourceChapterID: "c2", SourceSeriesID: "x1", Label: "Chapter 2", Number: f64(2)},
	}
	if err := st.ReplaceSourceVariants(cid, "fakewc", "x1", chs); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetChapters(cid)
	if err != nil || len(got) != 2 {
		t.Fatalf("GetChapters = %d, %v", len(got), err)
	}
	if got[0].Number.Float64 != 2 {
		t.Fatalf("chapters not newest-first: first = %v", got[0].Number.Float64)
	}
	ch1, err := st.GetChapter(got[1].ID)
	if err != nil || len(ch1.Variants) != 1 {
		t.Fatalf("GetChapter = %+v, %v", ch1, err)
	}
	v := ch1.Variants[0]
	if _, err := st.GetVariant(v.ID); err != nil {
		t.Fatalf("GetVariant: %v", err)
	}
	if _, err := st.GetVariantByNative("fakewc", "c1"); err != nil {
		t.Fatalf("GetVariantByNative: %v", err)
	}
	st.SetVariantPageCount(v.ID, 12)
	if v2, _ := st.GetVariant(v.ID); v2.PageCount != 12 {
		t.Fatalf("page count = %d", v2.PageCount)
	}

	// Policies & choices.
	if err := st.SetSeriesPolicy(cid, "fakewc", "ignore"); err != nil {
		t.Fatal(err)
	}
	if pol := st.GetSeriesPolicy(cid); pol["fakewc"] != "ignore" {
		t.Fatalf("policy = %v", pol)
	}
	if err := st.SetSeriesPolicy(cid, "fakewc", "fill"); err != nil {
		t.Fatal(err)
	}
	if pol := st.GetSeriesPolicy(cid); len(pol) != 0 {
		t.Fatalf("fill policy should delete the row, got %v", pol)
	}
	if err := st.SetChoice(ch1.ID, v.ID); err != nil {
		t.Fatal(err)
	}
	if st.GetChoice(ch1.ID) != v.ID {
		t.Fatal("choice not stored")
	}
	if err := st.ClearChoice(ch1.ID); err != nil {
		t.Fatal(err)
	}
	if st.GetChoice(ch1.ID) != "" {
		t.Fatal("choice not cleared")
	}

	// Candidates.
	row2ID, err := st.UpsertSourceSeries(source.Series{SourceID: "fakewc", SourceSeriesID: "x2", Title: "Series X Alt"})
	if err != nil {
		t.Fatal(err)
	}
	candID, err := st.CreateCandidate(rowID, row2ID, 45, "author+year")
	if err != nil || candID == "" {
		t.Fatalf("CreateCandidate: %v", err)
	}
	if st.CandidateState(rowID, row2ID) != "pending" {
		t.Fatal("candidate not pending")
	}
	pend, err := st.ListPendingCandidates()
	if err != nil || len(pend) != 1 {
		t.Fatalf("ListPendingCandidates = %d, %v", len(pend), err)
	}
	cand, err := st.GetCandidate(candID)
	if err != nil || cand.ASeries == nil {
		t.Fatalf("GetCandidate = %+v, %v", cand, err)
	}
	if err := st.DecideCandidate(candID, "rejected"); err != nil {
		t.Fatal(err)
	}
	if st.CandidateState(rowID, row2ID) != "rejected" {
		t.Fatal("candidate not rejected")
	}

	// Sync state.
	if st.Fresh("series", cid, time.Hour) {
		t.Fatal("Fresh before any sync")
	}
	st.SetSync("series", cid, nil)
	if !st.Fresh("series", cid, time.Hour) || !st.SyncOK("series", cid) {
		t.Fatal("sync state not recorded")
	}
	if _, ok := st.SyncFetchedAt("series", cid); !ok {
		t.Fatal("SyncFetchedAt missing")
	}
	st.SetSync("series", cid, errTest)
	if st.SyncOK("series", cid) {
		t.Fatal("SyncOK true after an error was recorded")
	}

	// Anilist / MAL id stamps.
	st.SetSeriesAnilist(cid, 42)
	if r, err := st.SeriesByAnilist(42); err != nil || r.ID != cid {
		t.Fatalf("SeriesByAnilist = %v, %v", r, err)
	}
	st.SetSeriesMalID(cid, 77)
	if r, err := st.SeriesByMalID(77); err != nil || r.ID != cid {
		t.Fatalf("SeriesByMalID = %v, %v", r, err)
	}

	// Prune: dropping every source but an unknown one removes the
	// source's data and the orphaned canonical.
	pruned, err := st.PruneUnregisteredSources([]string{"someoneelse"})
	if err != nil {
		t.Fatal(err)
	}
	if pruned["source_series"] == 0 {
		t.Fatalf("prune removed nothing: %v", pruned)
	}
	if _, err := st.GetSeries(cid); err == nil {
		t.Fatal("canonical survived prune with no copies left")
	}
	if _, err := st.PruneUnregisteredSources(nil); err == nil {
		t.Fatal("prune with an empty keep list must refuse")
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "test error" }

// BackupTo produces a loadable snapshot (§4.2).
func TestBackupTo(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.CreateSeries(source.Series{Title: "Backup Me"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "snap.db")
	if err := st.BackupTo(path); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	all, err := st2.ListAllSeriesLight()
	if err != nil || len(all) != 1 || all[0].DisplayTitle != "Backup Me" {
		t.Fatalf("snapshot contents = %v, %v", all, err)
	}
}
