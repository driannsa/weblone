package main

// Merge engine: the implementation lives in internal/merge; this
// file keeps the global store and the original free-function names
// working while packages move out of main one by one
// (modularization, 2026-11-04). The Engine is stateless beyond the
// store and HTTP client, so building one per call is exact.

import (
	"context"

	"weebclone/internal/merge"
	"weebclone/internal/textutil"
)

// store is the global metadata store, opened in main(). It remains a
// global until the HTTP layer moves out (step 6) and can take it as
// a constructor argument everywhere.
var store *Store

func engine() *merge.Engine { return merge.New(store, httpClient) }

// Shared primitives (internal/textutil) under their original names.
func normalizeTitle(t string) string { return textutil.NormalizeTitle(t) }

func parseChapterNumber(label string) *float64 { return textutil.ParseChapterNumber(label) }

func chapterKey(ch SourceChapter, batchMax float64) (string, float64) {
	return textutil.ChapterKey(ch, batchMax)
}

type scoreBreakdown = merge.ScoreBreakdown

func scorePair(a, b SourceSeries, aAliases, bAliases map[string]bool, aChapters, bChapters map[float64]bool, aAnilist, bAnilist int64) scoreBreakdown {
	return merge.ScorePair(a, b, aAliases, bAliases, aChapters, bChapters, aAnilist, bAnilist)
}

func ingestSeries(ctx context.Context, ss SourceSeries) (string, error) {
	return engine().IngestSeries(ctx, ss)
}

func syncSeriesDetail(ctx context.Context, canonicalID string, force bool) {
	engine().SyncSeriesDetail(ctx, canonicalID, force)
}

func acceptCandidate(c *CandidateRow) error { return engine().AcceptCandidate(c) }

func pruneCanonicalIfEmpty(canonicalID string) { engine().PruneCanonicalIfEmpty(canonicalID) }

func preferredCopy(canonicalID string, copies []*SourceSeriesRow, policies map[string]string) *SourceSeriesRow {
	return engine().PreferredCopy(canonicalID, copies, policies)
}

func chooseVariant(ch *ChapterRow, policies map[string]string) *VariantRow {
	return engine().ChooseVariant(ch, policies)
}

func orderedVariants(ch *ChapterRow, policies map[string]string) []*VariantRow {
	return engine().OrderedVariants(ch, policies)
}
