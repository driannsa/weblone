package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"weebclone/internal/source"
)

// Reader copy round, item 2: the chapter payload carries a
// pageDims array parallel to pages. The assembly pipeline holds
// no page bytes (probeOne is HEAD / 1-byte ranged GETs), so every
// entry is null today — the contract under test is the shape:
// same length as pages, nulls where dims are unknown, and the
// chapter still serves.
func TestChapterPageDimsParallelNulls(t *testing.T) {
	source.Register(fakeSource{})
	srv := svcTestServer(t)
	ctx := context.Background()

	items, err := srv.svcSearch(ctx, "Svc Series", false)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := srv.svcSeriesDetail(ctx, items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	out, err := srv.svcChapter(ctx, detail.Chapters[0].ChosenVariantID)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Pages) == 0 {
		t.Fatal("fixture chapter has no pages")
	}
	if len(out.PageDims) != len(out.Pages) {
		t.Fatalf("pageDims len = %d, pages len = %d", len(out.PageDims), len(out.Pages))
	}
	for i, d := range out.PageDims {
		if d != nil {
			t.Fatalf("pageDims[%d] = %v, want nil (no dims source at assembly time)", i, *d)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"pageDims":[null,null]`) {
		t.Fatalf("marshaled chapter lacks parallel null pageDims: %s", b)
	}
}

// The wire shape the reader consumes for a known dimension: a
// [width, height] pair in place of the null.
func TestPageDimsMarshalKnownEntry(t *testing.T) {
	out := &chapterReadOut{
		ID:       "v1",
		Pages:    []string{"a.jpg", "b.jpg"},
		PageDims: []*[2]int{{800, 1200}, nil},
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"pageDims":[[800,1200],null]`) {
		t.Fatalf("unexpected pageDims wire shape: %s", b)
	}
	if got := pageDimsFor([]string{"x", "y", "z"}); len(got) != 3 {
		t.Fatalf("pageDimsFor len = %d, want 3", len(got))
	}
}
