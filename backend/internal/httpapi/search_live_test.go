package httpapi

import (
	"context"
	"testing"

	"weebclone/internal/source"
)

// fakeAtsu stands in for the Atsumaru adapter in wait=live tests.
// Disabled by default so other tests' all-source fan-out sees no
// hits from it.
type fakeAtsu struct{ hits *[]source.Series }

func (f fakeAtsu) ID() string    { return "atsumaru" }
func (f fakeAtsu) Name() string  { return "Atsumaru" }
func (f fakeAtsu) Priority() int { return 2 }
func (f fakeAtsu) Search(ctx context.Context, q string) ([]source.Series, error) {
	if f.hits == nil {
		return nil, nil
	}
	return *f.hits, nil
}
func (f fakeAtsu) Series(ctx context.Context, id string) (*source.Series, error) {
	return &source.Series{SourceID: "atsumaru", SourceSeriesID: id, Title: "Live Series"}, nil
}
func (f fakeAtsu) Chapters(ctx context.Context, id string) ([]source.Chapter, error) {
	return nil, nil
}
func (f fakeAtsu) Pages(ctx context.Context, id string) ([]string, error) {
	return nil, nil
}

var liveHits []source.Series

func TestSvcSearchLive(t *testing.T) {
	source.Register(fakeAtsu{hits: &liveHits})
	srv := svcTestServer(t)
	ctx := context.Background()

	// Short query: no live call, empty result.
	liveHits = []source.Series{{SourceID: "atsumaru", SourceSeriesID: "l1", Title: "Live Series"}}
	items, err := srv.svcSearch(ctx, "Li", "live")
	if err != nil || len(items) != 0 {
		t.Fatalf("short query = %+v, %v", items, err)
	}

	// Live hits ingest and return in Typesense order, deduped.
	liveHits = []source.Series{
		{SourceID: "atsumaru", SourceSeriesID: "l1", Title: "Live Series"},
		{SourceID: "atsumaru", SourceSeriesID: "l2", Title: "Live Series"},
		{SourceID: "atsumaru", SourceSeriesID: "l3", Title: "Other Live Series"},
	}
	items, err = srv.svcSearch(ctx, "Live", "live")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title != "Live Series" || items[1].Title != "Other Live Series" {
		t.Fatalf("live items = %+v", items)
	}
	liveHits = nil
}
