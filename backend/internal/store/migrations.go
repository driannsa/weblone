package store

// Versioned schema migrations (plan §3.5). Open() creates the base
// tables (schemaStmts, CREATE TABLE IF NOT EXISTS) and then applies
// every migration whose version is not yet recorded in
// schema_migrations, in order. Migrations must be idempotent in
// effect on a fresh database: a fresh DB runs all of them against
// empty/base tables.
//
//   v1 baseline_columns — the two historical ad-hoc migrations
//      (series.mal_id column; oauth_tokens rebuilt per-account).
//   v2 foreign_keys — rebuild the child tables with real FOREIGN
//      KEY constraints (plan §3.1 item 5). The FK pragma was always
//      on but no REFERENCES existed. source_id columns deliberately
//      carry no FK: the source registry lives in code, and a source
//      being absent from the sources table (e.g. in tests, or
//      before boot upserts) must not block writes. Integrity for
//      source ids is enforced by PruneUnregisteredSources.
//   v3 perf_indexes — perf plan P1.3: covering indexes for the
//      hot read paths (chapter lists by series in sort order,
//      per-series source rows, pending match queue, variants by
//      chapter+source, aliases by series) + ANALYZE so the query
//      planner has statistics to pick them with.

import (
	"database/sql"
	"fmt"
	"strings"
)

type migration struct {
	version int
	name    string
	up      func(*sql.DB) error
}

var migrations = []migration{
	{1, "baseline_columns", migrateBaselineColumns},
	{2, "foreign_keys", migrateForeignKeys},
	{3, "perf_indexes", migratePerfIndexes},
	{4, "variant_health", migrateVariantHealth},
	{5, "cover_hashes", migrateCoverHashes},
	{6, "response_cache", migrateResponseCache},
}

func runMigrations(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}
	applied := map[int]bool{}
	rows, err := db.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := m.up(db); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at)
			VALUES (?, CAST(strftime('%s','now') AS INTEGER))`, m.version); err != nil {
			return fmt.Errorf("recording migration %d: %w", m.version, err)
		}
	}
	return nil
}

// PendingMigrationVersions opens the database at path read-only
// and lists migration versions not yet applied, without changing
// anything. Backs the --migrate-dry-run subcommand (§3.5).
func PendingMigrationVersions(path string) ([]int, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return PendingMigrations(db)
}

// PendingMigrations lists migration versions not yet applied.
func PendingMigrations(db *sql.DB) ([]int, error) {
	applied := map[int]bool{}
	rows, err := db.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		// Table may not exist on a pre-framework database.
		if !strings.Contains(err.Error(), "no such table") {
			return nil, err
		}
	} else {
		for rows.Next() {
			var v int
			if err := rows.Scan(&v); err == nil {
				applied[v] = true
			}
		}
		rows.Close()
	}
	var out []int
	for _, m := range migrations {
		if !applied[m.version] {
			out = append(out, m.version)
		}
	}
	return out, nil
}

func migrateBaselineColumns(db *sql.DB) error {
	// Columns added after the first release: CREATE TABLE IF NOT
	// EXISTS does not retrofit them onto an existing database.
	var malCol int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('series') WHERE name='mal_id'`).Scan(&malCol)
	if malCol == 0 {
		if _, err := db.Exec(`ALTER TABLE series ADD COLUMN mal_id INTEGER`); err != nil {
			return fmt.Errorf("migrate mal_id: %w", err)
		}
	}
	// oauth_tokens started out keyed by provider alone: one linked
	// MAL account for the whole site. Sync is per-account now (any
	// visitor may link their own MAL), so rebuild the table keyed
	// by (provider, account), keeping any existing link.
	var oauthSQL string
	db.QueryRow(`SELECT COALESCE(sql,'') FROM sqlite_master WHERE type='table' AND name='oauth_tokens'`).Scan(&oauthSQL)
	if !strings.Contains(oauthSQL, "PRIMARY KEY (provider, account)") {
		for _, q := range []string{
			`CREATE TABLE oauth_tokens_new (
				provider TEXT NOT NULL, access_token TEXT NOT NULL,
				refresh_token TEXT, expires_at INTEGER, account TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (provider, account))`,
			`INSERT OR REPLACE INTO oauth_tokens_new(provider, access_token, refresh_token, expires_at, account)
				SELECT provider, access_token, refresh_token, expires_at, COALESCE(account,'') FROM oauth_tokens`,
			`DROP TABLE oauth_tokens`,
			`ALTER TABLE oauth_tokens_new RENAME TO oauth_tokens`,
		} {
			if _, err := db.Exec(q); err != nil {
				return fmt.Errorf("migrate oauth_tokens: %w", err)
			}
		}
	}
	return nil
}

// fkTable describes one table rebuild for the v2 migration.
type fkTable struct {
	name   string
	create string // full CREATE TABLE for the replacement
	cols   string // column list shared by old and new
}

var fkTables = []fkTable{
	{
		"series_aliases",
		`CREATE TABLE series_aliases (
			series_id TEXT NOT NULL REFERENCES series(id) ON DELETE CASCADE,
			alias TEXT NOT NULL, alias_norm TEXT NOT NULL,
			kind TEXT NOT NULL, origin TEXT NOT NULL,
			PRIMARY KEY (series_id, alias_norm))`,
		"series_id, alias, alias_norm, kind, origin",
	},
	{
		"source_series",
		`CREATE TABLE source_series (
			id TEXT PRIMARY KEY, source_id TEXT NOT NULL, source_series_id TEXT NOT NULL,
			url TEXT, title_raw TEXT, author_raw TEXT, artist_raw TEXT, year INTEGER,
			status_raw TEXT, kind_raw TEXT, desc_raw TEXT, cover_raw TEXT, tags_raw TEXT,
			series_id TEXT REFERENCES series(id) ON DELETE SET NULL,
			match_state TEXT NOT NULL DEFAULT 'unmatched',
			match_score REAL, last_synced_at INTEGER,
			UNIQUE (source_id, source_series_id))`,
		`id, source_id, source_series_id, url, title_raw, author_raw, artist_raw, year,
			status_raw, kind_raw, desc_raw, cover_raw, tags_raw, series_id, match_state,
			match_score, last_synced_at`,
	},
	{
		"chapters",
		`CREATE TABLE chapters (
			id TEXT PRIMARY KEY,
			series_id TEXT NOT NULL REFERENCES series(id) ON DELETE CASCADE,
			number REAL, number_key TEXT NOT NULL, volume INTEGER, title TEXT,
			sort_key REAL NOT NULL,
			UNIQUE (series_id, number_key))`,
		"id, series_id, number, number_key, volume, title, sort_key",
	},
	{
		"chapter_variants",
		`CREATE TABLE chapter_variants (
			id TEXT PRIMARY KEY,
			chapter_id TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE,
			source_id TEXT NOT NULL, source_chapter_id TEXT NOT NULL,
			source_series_id TEXT NOT NULL,
			label_raw TEXT, page_count INTEGER, published_at INTEGER, last_synced_at INTEGER,
			UNIQUE (source_id, source_chapter_id))`,
		`id, chapter_id, source_id, source_chapter_id, source_series_id, label_raw,
			page_count, published_at, last_synced_at`,
	},
	{
		"series_source_policy",
		`CREATE TABLE series_source_policy (
			series_id TEXT NOT NULL REFERENCES series(id) ON DELETE CASCADE,
			source_id TEXT NOT NULL, mode TEXT NOT NULL,
			PRIMARY KEY (series_id, source_id))`,
		"series_id, source_id, mode",
	},
	{
		"chapter_choice",
		`CREATE TABLE chapter_choice (
			chapter_id TEXT PRIMARY KEY REFERENCES chapters(id) ON DELETE CASCADE,
			variant_id TEXT NOT NULL REFERENCES chapter_variants(id) ON DELETE CASCADE)`,
		"chapter_id, variant_id",
	},
	{
		"match_candidates",
		`CREATE TABLE match_candidates (
			id TEXT PRIMARY KEY,
			source_series_a TEXT NOT NULL REFERENCES source_series(id) ON DELETE CASCADE,
			source_series_b TEXT NOT NULL REFERENCES source_series(id) ON DELETE CASCADE,
			score REAL NOT NULL, breakdown TEXT, state TEXT NOT NULL,
			created_at INTEGER NOT NULL, decided_at INTEGER,
			UNIQUE (source_series_a, source_series_b))`,
		"id, source_series_a, source_series_b, score, breakdown, state, created_at, decided_at",
	},
}

func migrateForeignKeys(db *sql.DB) error {
	// Already rebuilt (e.g. a database created by a newer schema)?
	var chaptersSQL string
	db.QueryRow(`SELECT COALESCE(sql,'') FROM sqlite_master WHERE type='table' AND name='chapters'`).Scan(&chaptersSQL)
	if strings.Contains(chaptersSQL, "REFERENCES") {
		return nil
	}
	// Remove orphans first: rows whose parent is gone would fail
	// the copy into the constrained tables. This mirrors what
	// PruneUnregisteredSources maintains at runtime.
	cleanup := []string{
		`DELETE FROM series_aliases WHERE series_id NOT IN (SELECT id FROM series)`,
		`UPDATE source_series SET series_id = NULL WHERE series_id IS NOT NULL AND series_id NOT IN (SELECT id FROM series)`,
		`DELETE FROM chapters WHERE series_id NOT IN (SELECT id FROM series)`,
		`DELETE FROM chapter_variants WHERE chapter_id NOT IN (SELECT id FROM chapters)`,
		`DELETE FROM series_source_policy WHERE series_id NOT IN (SELECT id FROM series)`,
		`DELETE FROM chapter_choice WHERE chapter_id NOT IN (SELECT id FROM chapters) OR variant_id NOT IN (SELECT id FROM chapter_variants)`,
		`DELETE FROM match_candidates WHERE source_series_a NOT IN (SELECT id FROM source_series) OR source_series_b NOT IN (SELECT id FROM source_series)`,
	}
	for _, q := range cleanup {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("fk cleanup: %w", err)
		}
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.Exec(`PRAGMA foreign_keys=ON`)
	for _, t := range fkTables {
		stmts := []string{
			`ALTER TABLE ` + t.name + ` RENAME TO ` + t.name + `_old_fk`,
			t.create,
			`INSERT INTO ` + t.name + `(` + t.cols + `) SELECT ` + t.cols + ` FROM ` + t.name + `_old_fk`,
			`DROP TABLE ` + t.name + `_old_fk`,
		}
		for _, q := range stmts {
			if _, err := db.Exec(q); err != nil {
				return fmt.Errorf("fk rebuild %s: %w", t.name, err)
			}
		}
	}
	// Indexes that lived on the rebuilt tables.
	for _, q := range []string{
		`CREATE INDEX IF NOT EXISTS idx_alias_norm ON series_aliases(alias_norm)`,
		`CREATE INDEX IF NOT EXISTS idx_variant_chapter ON chapter_variants(chapter_id)`,
	} {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("fk rebuild indexes: %w", err)
		}
	}
	// Prove integrity before recording the migration.
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("foreign_key_check reports violations after rebuild")
	}
	return rows.Err()
}

// migratePerfIndexes (perf plan P1.3) creates the hot-path indexes
// and refreshes planner statistics. Idempotent: CREATE INDEX IF
// NOT EXISTS, and ANALYZE is safe to re-run.
func migratePerfIndexes(db *sql.DB) error {
	for _, q := range []string{
		`CREATE INDEX IF NOT EXISTS idx_chapters_series_sort ON chapters(series_id, sort_key DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_source_series_series ON source_series(series_id)`,
		`CREATE INDEX IF NOT EXISTS idx_candidates_state ON match_candidates(state)`,
		`CREATE INDEX IF NOT EXISTS idx_variants_chapter_source ON chapter_variants(chapter_id, source_id)`,
		`CREATE INDEX IF NOT EXISTS idx_aliases_series ON series_aliases(series_id)`,
		`ANALYZE`,
	} {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("perf indexes: %w", err)
		}
	}
	return nil
}

// migrateVariantHealth (silent-merge plan A3) creates the
// per-variant health table the read path records outcomes into
// and OrderedVariants consults.
func migrateVariantHealth(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS chapter_variant_health (
		variant_id TEXT PRIMARY KEY,
		consecutive_failures INTEGER NOT NULL DEFAULT 0,
		last_failure_at INTEGER NOT NULL DEFAULT 0,
		last_success_at INTEGER NOT NULL DEFAULT 0)`)
	return err
}

// migrateResponseCache (perf plan P3.1) creates the persistent
// L2 response cache: JSON payloads of the hot GET endpoints,
// keyed by the same cache key the in-process L1 uses, so a
// restart does not cold-start every browse/search page.
func migrateResponseCache(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS response_cache (
		key TEXT PRIMARY KEY,
		payload BLOB NOT NULL,
		expires_at INTEGER NOT NULL,
		size INTEGER NOT NULL)`)
	return err
}

// migrateCoverHashes (silent-merge plan B4) creates the dHash
// cache for cover images used by the candidate rescore pass.
func migrateCoverHashes(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS cover_hashes (
		url_hash TEXT PRIMARY KEY,
		dhash INTEGER NOT NULL)`)
	return err
}
