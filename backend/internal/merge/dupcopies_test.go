package merge

import (
	"path/filepath"
	"testing"

	"weebclone/internal/source"
	"weebclone/internal/store"
)

// Duplicate-copy cleanup (2026-12-19): display picks one best
// copy per source; sync fetches only the best same-title copy,
// distinct-title editions keep syncing.
func TestDuplicateCopySelection(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "dup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := New(st, nil)
	cid, err := st.CreateSeries(source.Series{SourceID: "fakea", SourceSeriesID: "x", Title: "Solo Leveling"})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(src, native, title string, variants int) *store.SourceSeriesRow {
		rowID, err := st.UpsertSourceSeries(source.Series{SourceID: src, SourceSeriesID: native, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.LinkSourceSeries(rowID, cid, "linked", 100); err != nil {
			t.Fatal(err)
		}
		if variants > 0 {
			chs := []source.Chapter{}
			for i := 1; i <= variants; i++ {
				n := float64(i)
				chs = append(chs, source.Chapter{SourceID: src, SourceSeriesID: native,
					SourceChapterID: native + "-c" + string(rune('0'+i)), Label: "Chapter", Number: &n})
			}
			if err := st.ReplaceSourceVariants(cid, src, native, chs); err != nil {
				t.Fatal(err)
			}
		}
		row, err := st.GetSourceSeries(rowID)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	vol := mk("atsumaru", "EPL96", "Solo Leveling (Volume)", 3)
	main := mk("atsumaru", "oZOG5", "Solo Leveling", 2)
	dup := mk("atsumaru", "dup1", "Solo Leveling", 1)
	copies := []*store.SourceSeriesRow{vol, main, dup}

	best := eng.BestCopyBySource(cid, copies)
	if best["atsumaru"] != main {
		t.Fatalf("best copy = %s, want main oZOG5 (exact title, most variants)", best["atsumaru"].SourceSeriesID)
	}
	sync := eng.syncCopies(cid, copies)
	if len(sync) != 2 {
		t.Fatalf("sync copies = %d, want 2 (edition + best main)", len(sync))
	}
	for _, cp := range sync {
		if cp == dup {
			t.Fatal("same-title duplicate should not sync")
		}
	}
}
