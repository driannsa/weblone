package merge

// Engine.Bridge (the on-demand MAL-id resolution the MAL sync
// path uses) and mergeCanonicals (the fold two canonical series
// into one), driven with a stubbed bridge.

import (
	"context"
	"path/filepath"
	"testing"

	"weebclone/internal/source"
	"weebclone/internal/store"
)

func TestBridgeOnDemand(t *testing.T) {
	t.Setenv("WEEB_NO_BRIDGE", "")
	st, err := store.Open(filepath.Join(t.TempDir(), "bridge.db"))
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{store: st, bridge: func(ctx context.Context, ss source.Series, localChapters int) (*bridgeResult, error) {
		return &bridgeResult{ID: 777, MalID: 555, English: "Bridge Title"}, nil
	}}
	cid, err := st.CreateSeries(source.Series{SourceID: "fakebase", SourceSeriesID: "b-1", Title: "Bridge Title"})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Bridge(context.Background(), cid); got != 555 {
		t.Fatalf("Bridge = %d, want MAL id 555", got)
	}
	// A proven id is never re-picked: the second call answers
	// from the stored row without the bridge.
	if got := e.Bridge(context.Background(), cid); got != 555 {
		t.Fatalf("Bridge (cached) = %d, want 555", got)
	}
	if got := e.Bridge(context.Background(), "missing"); got != 0 {
		t.Fatalf("Bridge (missing series) = %d, want 0", got)
	}
}

func TestMergeCanonicals(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "fold.db"))
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{store: st}
	ctx := context.Background()
	_ = ctx

	dst, err := st.CreateSeries(source.Series{SourceID: "fakebase", SourceSeriesID: "d-1", Title: "Dst Title"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := st.CreateSeries(source.Series{SourceID: "fakefiller", SourceSeriesID: "s-1", Title: "Src Title"})
	if err != nil {
		t.Fatal(err)
	}
	// Give the source canonical a linked copy and a chapter.
	rowID, err := st.UpsertSourceSeries(source.Series{SourceID: "fakefiller", SourceSeriesID: "s-1", Title: "Src Title"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LinkSourceSeries(rowID, src, "auto", 100); err != nil {
		t.Fatal(err)
	}
	n1 := 1.0
	if err := st.ReplaceSourceVariants(src, "fakefiller", "s-1", []source.Chapter{
		{SourceID: "fakefiller", SourceChapterID: "s-c1", SourceSeriesID: "s-1", Label: "Chapter 1", Number: &n1},
	}); err != nil {
		t.Fatal(err)
	}

	e.mergeCanonicals(dst, src)

	copies, err := st.ListSourceSeriesForCanonical(dst)
	if err != nil || len(copies) != 1 {
		t.Fatalf("dst copies = %d, %v", len(copies), err)
	}
	chs, err := st.GetChapters(dst)
	if err != nil || len(chs) != 1 {
		t.Fatalf("dst chapters = %d, %v", len(chs), err)
	}
	if row, err := st.GetSeries(src); err == nil && row != nil {
		t.Fatalf("src canonical still exists: %+v", row)
	}
	// Folding a series into itself is a no-op.
	e.mergeCanonicals(dst, dst)
	if row, err := st.GetSeries(dst); err != nil || row == nil {
		t.Fatal("dst vanished after self-fold")
	}
}
