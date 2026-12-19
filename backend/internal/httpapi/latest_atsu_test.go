package httpapi

import (
	"context"
	"testing"

	"weebclone/internal/source"
)

// Atsumaru Latest merge: items whose canonical already has
// chapters resolve to the newest chapter; unknown series are
// skipped (kicked to background sync) instead of linking nowhere.
func TestResolveAtsuLatest(t *testing.T) {
	ps := pageServer(t)
	defer ps.Close()
	srv, cid := scenSetup(t, ps.URL, []float64{1, 2}, []float64{1})
	srv.store.AddAlias(cid, "Scen Series", "title", "test")
	ctx := context.Background()
	ups := []source.Update{
		{Series: source.Series{SourceID: "atsumaru", SourceSeriesID: "atsu-x", Title: "Scen Series", Kind: "manga"}},
		{Series: source.Series{SourceID: "atsumaru", SourceSeriesID: "atsu-new", Title: "Totally Unknown Series Zzz", Kind: "manga"}},
	}
	out := srv.resolveAtsuLatest(ctx, ups)
	if len(out) != 1 {
		t.Fatalf("resolved = %d, want 1 (%+v)", len(out), out)
	}
	if out[0].SeriesID != cid || out[0].Source != "atsumaru" || out[0].ChapterID == "" {
		t.Fatalf("entry = %+v", out[0])
	}
	if want := srv.store.NewestChapterID(cid); out[0].ChapterID != want {
		t.Fatalf("chapter = %s, want newest %s", out[0].ChapterID, want)
	}
}
