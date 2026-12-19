package merge

// Silent-merge Wave 3 tests: variant health table (A3) driving
// OrderedVariants, including the 30-minute quiet reset.

import (
	"path/filepath"
	"testing"
	"time"

	"weebclone/internal/store"
)

func TestOrderedVariantsDemotesFailingVariant(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "w3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := New(st, nil)

	ch := &store.ChapterRow{ID: "ch-1", SeriesID: "srs-1"}
	ch.Variants = []*store.VariantRow{
		{ID: "var-a", ChapterID: "ch-1", SourceID: "fakea"},
		{ID: "var-b", ChapterID: "ch-1", SourceID: "fakeb"},
	}
	policies := map[string]string{}

	// Healthy: natural order preserved.
	out := eng.OrderedVariants(ch, policies)
	if out[0].ID != "var-a" {
		t.Fatalf("healthy order = %s first, want var-a", out[0].ID)
	}

	// 3 consecutive failures inside 30 min: demoted to last.
	for i := 0; i < 3; i++ {
		st.RecordVariantResult("var-a", false)
	}
	out = eng.OrderedVariants(ch, policies)
	if out[0].ID != "var-b" || out[1].ID != "var-a" {
		t.Fatalf("failing order = [%s %s], want [var-b var-a]", out[0].ID, out[1].ID)
	}

	// A success resets the counter: natural order returns.
	st.RecordVariantResult("var-a", true)
	out = eng.OrderedVariants(ch, policies)
	if out[0].ID != "var-a" {
		t.Fatalf("after success order = %s first, want var-a", out[0].ID)
	}

	// 30+ quiet minutes also reset: age the failures and the
	// variant returns to its natural position.
	for i := 0; i < 3; i++ {
		st.RecordVariantResult("var-a", false)
	}
	old := time.Now().Add(-31 * time.Minute).Unix()
	if _, err := st.DB().Exec(`UPDATE chapter_variant_health SET last_failure_at=? WHERE variant_id='var-a'`, old); err != nil {
		t.Fatal(err)
	}
	out = eng.OrderedVariants(ch, policies)
	if out[0].ID != "var-a" {
		t.Fatalf("after quiet period order = %s first, want var-a", out[0].ID)
	}
}

// Owner rule 2026-12-19 (Atsumaru add): a substantially fuller
// copy reads first, but only when both page counts are known —
// a source reporting counts up front must not beat an unknown
// count sight unseen.
func TestOrderedVariantsFullerCopyFirst(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "w3b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := New(st, nil)
	policies := map[string]string{}
	mk := func(aPages, bPages int) *store.ChapterRow {
		return &store.ChapterRow{ID: "ch-2", SeriesID: "srs-2", Variants: []*store.VariantRow{
			{ID: "var-a", ChapterID: "ch-2", SourceID: "fakea", PageCount: aPages},
			{ID: "var-b", ChapterID: "ch-2", SourceID: "fakeb", PageCount: bPages},
		}}
	}
	if out := eng.OrderedVariants(mk(20, 30), policies); out[0].ID != "var-b" {
		t.Fatalf("fuller copy order = %s first, want var-b", out[0].ID)
	}
	if out := eng.OrderedVariants(mk(20, 21), policies); out[0].ID != "var-a" {
		t.Fatalf("within tolerance order = %s first, want var-a", out[0].ID)
	}
	if out := eng.OrderedVariants(mk(0, 30), policies); out[0].ID != "var-a" {
		t.Fatalf("unknown count order = %s first, want var-a", out[0].ID)
	}
}
