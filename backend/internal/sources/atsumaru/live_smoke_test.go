package atsumaru

import (
	"context"
	"os"
	"testing"
)

func TestLiveSmoke(t *testing.T) {
	if os.Getenv("ATSU_LIVE") == "" {
		t.Skip("set ATSU_LIVE=1")
	}
	ctx := context.Background()
	s := Source{}
	hits, err := s.Search(ctx, "Vagabond")
	if err != nil || len(hits) == 0 {
		t.Fatalf("search: %v hits=%d", err, len(hits))
	}
	t.Logf("search top: %s %s cover=%s", hits[0].SourceSeriesID, hits[0].Title, hits[0].CoverURL)
	ss, err := s.Series(ctx, hits[0].SourceSeriesID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("series: %s anilist=%d author=%s", ss.Title, ss.AnilistID, ss.Author)
	chs, err := s.Chapters(ctx, hits[0].SourceSeriesID)
	if err != nil || len(chs) == 0 {
		t.Fatalf("chapters: %v n=%d", err, len(chs))
	}
	t.Logf("chapters: %d newest=%s pages=%d title=%q", len(chs), chs[0].Label, chs[0].PageCount, chs[0].Title)
	pages, err := s.Pages(ctx, chs[0].SourceChapterID)
	if err != nil || len(pages) == 0 {
		t.Fatalf("pages: %v n=%d", err, len(pages))
	}
	t.Logf("pages: %d first=%s", len(pages), pages[0])
	// Multi-scanlator dedupe check.
	sl, err := s.Chapters(ctx, "oZOG5")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("solo leveling deduped chapters: %d newest=%s title=%q", len(sl), sl[0].Label, sl[0].Title)
	if len(sl) > 220 {
		t.Fatalf("dedupe failed: %d chapters", len(sl))
	}
}
