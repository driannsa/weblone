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
