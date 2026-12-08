package store

// Perf plan P1.2/P1.3 verification: the tuned pragmas are actually
// in effect on an opened store, and the v3 migration's indexes
// exist.

import (
	"path/filepath"
	"testing"
)

func TestPerfPragmasAndIndexes(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "perf.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	var syncMode, cacheSize, tempStore int
	if err := st.db.QueryRow(`PRAGMA synchronous`).Scan(&syncMode); err != nil {
		t.Fatal(err)
	}
	if syncMode != 1 { // 1 = NORMAL
		t.Errorf("synchronous = %d, want 1 (NORMAL)", syncMode)
	}
	if err := st.db.QueryRow(`PRAGMA cache_size`).Scan(&cacheSize); err != nil {
		t.Fatal(err)
	}
	if cacheSize != -64000 {
		t.Errorf("cache_size = %d, want -64000", cacheSize)
	}
	if err := st.db.QueryRow(`PRAGMA temp_store`).Scan(&tempStore); err != nil {
		t.Fatal(err)
	}
	if tempStore != 2 { // 2 = MEMORY
		t.Errorf("temp_store = %d, want 2 (MEMORY)", tempStore)
	}

	for _, idx := range []string{
		"idx_chapters_series_sort", "idx_source_series_series",
		"idx_candidates_state", "idx_variants_chapter_source",
		"idx_aliases_series",
	} {
		var n int
		if err := st.db.QueryRow(
			`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, idx).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("index %s missing", idx)
		}
	}
	// Migration v3 recorded.
	var v int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=3`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != 1 {
		t.Error("migration v3 (perf_indexes) not recorded")
	}
}
