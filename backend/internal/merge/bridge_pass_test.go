package merge

// Bridge-pass test: a filler source lists a work under its romaji
// title only, so title-based counterpart discovery cannot match it.
// The AniList bridge pass must supply the romaji title as a canonical
// alias and link the copy on retry. The stub simulates production
// conditions: the per-copy bridge at ingest finds nothing (the
// canonical seed — SourceID empty — is what the bridge answers).

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"weebclone/internal/source"
	"weebclone/internal/store"
	"weebclone/internal/textutil"
)

type fakeAdapter struct {
	id      string
	prio    int
	catalog []source.Series
}

func (f fakeAdapter) ID() string    { return f.id }
func (f fakeAdapter) Name() string  { return f.id }
func (f fakeAdapter) Priority() int { return f.prio }

func (f fakeAdapter) Search(ctx context.Context, q string) ([]source.Series, error) {
	nq := textutil.NormalizeTitle(q)
	var out []source.Series
	for _, s := range f.catalog {
		nt := textutil.NormalizeTitle(s.Title)
		if strings.Contains(nt, nq) || strings.Contains(nq, nt) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f fakeAdapter) Series(ctx context.Context, id string) (*source.Series, error) {
	for _, s := range f.catalog {
		if s.SourceSeriesID == id {
			cp := s
			return &cp, nil
		}
	}
	return nil, nil
}

func (f fakeAdapter) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return nil, nil
}

func (f fakeAdapter) Pages(ctx context.Context, id string) ([]string, error) {
	return nil, nil
}

func TestBridgePassLinksRomajiCounterpart(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	source.Register(fakeAdapter{id: "fakebase", prio: 1, catalog: []source.Series{
		{SourceID: "fakebase", SourceSeriesID: "base-1", Title: "English Title", Author: "Some Author", Year: 2020, Kind: "manga"},
	}})
	source.Register(fakeAdapter{id: "fakefiller", prio: 2, catalog: []source.Series{
		{SourceID: "fakefiller", SourceSeriesID: "fill-1", Title: "Romaji Title", Year: 2020, Kind: "manga"},
	}})

	bridgeCalls := 0
	e := &Engine{store: st, bridge: func(ctx context.Context, ss source.Series, localChapters int) (*bridgeResult, error) {
		if ss.SourceID != "" {
			return nil, nil // per-copy enrichment at ingest: no match
		}
		bridgeCalls++
		return &bridgeResult{ID: 4242, Romaji: "Romaji Title", English: "English Title"}, nil
	}}
	ctx := context.Background()

	cid, err := e.IngestSeries(ctx, source.Series{
		SourceID: "fakebase", SourceSeriesID: "base-1",
		Title: "English Title", Author: "Some Author", Year: 2020, Kind: "manga",
	})
	if err != nil {
		t.Fatal(err)
	}
	copies, _ := st.ListSourceSeriesForCanonical(cid)
	if len(copies) != 1 {
		t.Fatalf("after ingest: want 1 linked copy, got %d", len(copies))
	}

	e.discoverCounterparts(ctx, cid, true)

	copies, _ = st.ListSourceSeriesForCanonical(cid)
	if len(copies) != 2 {
		t.Fatalf("bridge pass: want 2 linked copies, got %d", len(copies))
	}
	row, _ := st.GetSeries(cid)
	if !row.AnilistID.Valid || row.AnilistID.Int64 != 4242 {
		t.Fatalf("bridge pass: canonical anilist id = %v, want 4242", row.AnilistID)
	}
	found := false
	for _, a := range st.AliasesOf(cid) {
		if a == "Romaji Title" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bridge pass: romaji alias missing, aliases = %v", st.AliasesOf(cid))
	}
	if bridgeCalls != 1 {
		t.Fatalf("bridge called %d times, want exactly 1", bridgeCalls)
	}

	// Once per canonical: a second discovery must not re-bridge.
	e.discoverCounterparts(ctx, cid, true)
	if bridgeCalls != 1 {
		t.Fatalf("bridge called %d times after re-discovery, want 1", bridgeCalls)
	}
}
