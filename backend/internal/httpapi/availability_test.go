package httpapi

// Library availability endpoint: the batch chapter data the
// Library view captions its cards from. Store-only — a series
// syncs through the normal detail flow first, then availability
// reports what the catalog holds.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"weebclone/internal/source"
)

func TestLibraryAvailability(t *testing.T) {
	source.Register(fakeSource{})
	srv := svcTestServer(t)
	ctx := context.Background()

	// Empty ids: an empty result, not an error.
	if got := srv.svcLibraryAvailability(nil, nil); len(got) != 0 {
		t.Fatalf("empty ids = %+v, want empty map", got)
	}

	// Unknown id: omitted from the result.
	if got := srv.svcLibraryAvailability([]string{"nope"}, nil); len(got) != 0 {
		t.Fatalf("unknown id = %+v, want empty map", got)
	}

	// Ingest one series with two chapters through the normal flow.
	items, err := srv.svcSearch(ctx, "Svc Series", false)
	if err != nil || len(items) != 1 {
		t.Fatalf("search = %+v, %v", items, err)
	}
	cid := items[0].ID
	detail, err := srv.svcSeriesDetail(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Chapters) != 2 {
		t.Fatalf("detail chapters = %d, want 2", len(detail.Chapters))
	}
	// The list is newest-first: [0] is Chapter 2, [1] is Chapter 1.
	newest, oldest := detail.Chapters[0], detail.Chapters[1]

	got := srv.svcLibraryAvailability([]string{cid, "nope"}, nil)
	entry, ok := got[cid]
	if !ok {
		t.Fatalf("availability missing %s: %+v", cid, got)
	}
	if len(got) != 1 {
		t.Fatalf("availability has %d entries, want 1 (unknown omitted)", len(got))
	}
	if entry.Total != 2 {
		t.Fatalf("total = %d, want 2", entry.Total)
	}
	if entry.LatestLabel != "Chapter 2" {
		t.Fatalf("latestLabel = %q, want Chapter 2", entry.LatestLabel)
	}
	if entry.Cover != "https://cdn.example.test/cover.jpg" {
		t.Fatalf("cover = %q, want the catalog cover URL", entry.Cover)
	}
	if len(entry.Chapters) != 2 || entry.Chapters[0].ID != newest.ID || entry.Chapters[1].ID != oldest.ID {
		t.Fatalf("chapters = %+v, want newest-first pair", entry.Chapters)
	}
	if entry.Chapters[0].Number == nil || *entry.Chapters[0].Number != 2 {
		t.Fatalf("newest number = %v, want 2", entry.Chapters[0].Number)
	}
	if entry.NextAfter != nil {
		t.Fatalf("nextAfter = %+v, want nil without an anchor", entry.NextAfter)
	}

	// Anchored at Chapter 1 (by canonical id, then by chosen
	// variant id): the next chapter in reading order is Chapter 2.
	for _, anchor := range []string{oldest.ID, oldest.ChosenVariantID} {
		got = srv.svcLibraryAvailability([]string{cid}, map[string]string{cid: anchor})
		na := got[cid].NextAfter
		if na == nil || na.ID != newest.ID || na.Label != "Chapter 2" {
			t.Fatalf("nextAfter(anchor %q) = %+v, want Chapter 2 (%s)", anchor, na, newest.ID)
		}
	}

	// Anchored at the latest chapter: nothing follows it.
	got = srv.svcLibraryAvailability([]string{cid}, map[string]string{cid: newest.ID})
	if got[cid].NextAfter != nil {
		t.Fatalf("nextAfter at latest = %+v, want nil", got[cid].NextAfter)
	}
}

func TestLibraryAvailabilityHTTP(t *testing.T) {
	srv := svcTestServer(t)
	h := srv.Handler()

	// No ids at all: 200 with an empty object.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/library-availability", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no-ids status = %d, want 200", rec.Code)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body) != 0 {
		t.Fatalf("no-ids body = %q, want {}", rec.Body.String())
	}

	// Unknown ids only: still 200, still empty.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/library-availability?ids=nope,nada", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("unknown-ids status = %d, want 200", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body) != 0 {
		t.Fatalf("unknown-ids body = %q, want {}", rec.Body.String())
	}
}
