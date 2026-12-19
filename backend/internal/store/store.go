package store

// Package store is weebclone's SQLite metadata store
// (docs/MERGE-SOURCE-DESIGN.md §6). Metadata only — page images are
// never stored; they flow through the image proxy.

import (
	"regexp"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"weebclone/internal/source"
	"weebclone/internal/textutil"
)

// newULID returns a 26-char Crockford base32 ULID (time + randomness).
func newULID() string {
	const enc = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var b [16]byte
	ms := uint64(time.Now().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err)
	}
	out := make([]byte, 26)
	bits := 0
	var acc uint32
	j := 25
	for i := 15; i >= 0; i-- {
		acc |= uint32(b[i]) << bits
		bits += 8
		for bits >= 5 {
			out[j] = enc[acc&31]
			j--
			acc >>= 5
			bits -= 5
		}
	}
	if bits > 0 {
		out[j] = enc[acc&31]
	}
	return string(out)
}

type Store struct {
	db *sql.DB
	// tokenKey is the AES-256 key for OAuth tokens at rest
	// (tokencrypto.go); nil means tokens are stored plaintext.
	tokenKey []byte
}

// DB exposes the handle for the merge engine's canonical-merge
// transactions, which run multi-table SQL that has no single-row
// repository shape. Callers outside this package should prefer the
// typed methods; this is the documented exception.
func (s *Store) DB() *sql.DB { return s.db }

var schemaStmts = []string{
	`CREATE TABLE IF NOT EXISTS sources (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, base_url TEXT NOT NULL,
		enabled INTEGER NOT NULL DEFAULT 1, priority INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS series (
		id TEXT PRIMARY KEY, display_title TEXT NOT NULL,
		author TEXT, artist TEXT, year INTEGER, status TEXT, kind TEXT,
		description TEXT, cover_url TEXT,
		anilist_id INTEGER, mangaupdates_id TEXT, mal_id INTEGER, -- mangaupdates_id is reserved: no code writes it yet (plan §3.1 item 4); kept so a future MangaUpdates bridge needs no migration
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS series_aliases (
		series_id TEXT NOT NULL, alias TEXT NOT NULL, alias_norm TEXT NOT NULL,
		kind TEXT NOT NULL, origin TEXT NOT NULL,
		PRIMARY KEY (series_id, alias_norm))`,
	`CREATE INDEX IF NOT EXISTS idx_alias_norm ON series_aliases(alias_norm)`,
	`CREATE TABLE IF NOT EXISTS source_series (
		id TEXT PRIMARY KEY, source_id TEXT NOT NULL, source_series_id TEXT NOT NULL,
		url TEXT, title_raw TEXT, author_raw TEXT, artist_raw TEXT, year INTEGER,
		status_raw TEXT, kind_raw TEXT, desc_raw TEXT, cover_raw TEXT, tags_raw TEXT,
		series_id TEXT, match_state TEXT NOT NULL DEFAULT 'unmatched',
		match_score REAL, last_synced_at INTEGER,
		UNIQUE (source_id, source_series_id))`,
	`CREATE TABLE IF NOT EXISTS chapters (
		id TEXT PRIMARY KEY, series_id TEXT NOT NULL, number REAL,
		number_key TEXT NOT NULL, volume INTEGER, title TEXT, sort_key REAL NOT NULL,
		UNIQUE (series_id, number_key))`,
	`CREATE TABLE IF NOT EXISTS chapter_variants (
		id TEXT PRIMARY KEY, chapter_id TEXT NOT NULL, source_id TEXT NOT NULL,
		source_chapter_id TEXT NOT NULL, source_series_id TEXT NOT NULL,
		label_raw TEXT, page_count INTEGER, published_at INTEGER, last_synced_at INTEGER,
		UNIQUE (source_id, source_chapter_id))`,
	`CREATE INDEX IF NOT EXISTS idx_variant_chapter ON chapter_variants(chapter_id)`,
	`CREATE TABLE IF NOT EXISTS series_source_policy (
		series_id TEXT NOT NULL, source_id TEXT NOT NULL, mode TEXT NOT NULL,
		PRIMARY KEY (series_id, source_id))`,
	`CREATE TABLE IF NOT EXISTS chapter_choice (
		chapter_id TEXT PRIMARY KEY, variant_id TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS match_candidates (
		id TEXT PRIMARY KEY, source_series_a TEXT NOT NULL, source_series_b TEXT NOT NULL,
		score REAL NOT NULL, breakdown TEXT, state TEXT NOT NULL,
		created_at INTEGER NOT NULL, decided_at INTEGER,
		UNIQUE (source_series_a, source_series_b))`,
	`CREATE TABLE IF NOT EXISTS sync_state (
		entity TEXT NOT NULL, entity_id TEXT NOT NULL, fetched_at INTEGER NOT NULL,
		last_error TEXT, PRIMARY KEY (entity, entity_id))`,
	`CREATE TABLE IF NOT EXISTS oauth_tokens (
		provider TEXT NOT NULL, access_token TEXT NOT NULL,
		refresh_token TEXT, expires_at INTEGER, account TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (provider, account))`,
}

func Open(path string) (*Store, error) {
	if path == "" {
		path = "weeb.db"
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	// Perf plan P1.2: WAL + NORMAL sync is the safe/fast pairing
	// for a cache DB; a 64MB page cache, memory temp store, mmap
	// reads and a capped journal keep the hot paths off disk.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-64000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(268435456)&_pragma=journal_size_limit(67108864)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, q := range schemaStmts {
		if _, err := db.Exec(q); err != nil {
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	if err := runMigrations(db); err != nil {
		db.Close()
		return nil, err
	}
	// Perf plan P1.3: keep planner statistics fresh on open
	// (cheap at this DB size; the v3 migration also analyzes).
	if _, err := db.Exec(`ANALYZE`); err != nil {
		return nil, err
	}
	st := &Store{db: db}
	key, err := tokenKeyFromEnv()
	if err != nil {
		return nil, err
	}
	st.tokenKey = key
	if key != nil {
		if err := st.encryptTokensInPlace(); err != nil {
			return nil, fmt.Errorf("encrypting stored tokens: %w", err)
		}
	} else {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM oauth_tokens`).Scan(&n)
		if n > 0 {
			slog.Warn("MAL tokens stored unencrypted; set WEEB_TOKEN_ENC_KEY (base64, 32 bytes) to encrypt tokens at rest", "rows", n)
		}
	}
	return st, nil
}

// Ping reports whether the database answers (readiness checks).
func (s *Store) Ping() error { return s.db.Ping() }

// ---------- persistent response cache (perf plan P3.1) ----------

// ResponseCacheGet returns a non-expired L2 payload for key.
// Expired rows are deleted opportunistically.
func (s *Store) ResponseCacheGet(key string) ([]byte, bool) {
	var payload []byte
	var exp int64
	err := s.db.QueryRow(`SELECT payload, expires_at FROM response_cache WHERE key=?`, key).Scan(&payload, &exp)
	if err != nil {
		return nil, false
	}
	if time.Now().Unix() > exp {
		s.db.Exec(`DELETE FROM response_cache WHERE key=?`, key)
		return nil, false
	}
	return payload, true
}

// ResponseCacheSet stores payload under key for ttl.
func (s *Store) ResponseCacheSet(key string, payload []byte, ttl time.Duration) {
	s.db.Exec(`INSERT INTO response_cache(key, payload, expires_at, size) VALUES(?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET payload=excluded.payload, expires_at=excluded.expires_at, size=excluded.size`,
		key, payload, time.Now().Add(ttl).Unix(), len(payload))
}

// PruneResponseCache enforces the L2 size cap by evicting the
// soonest-to-expire rows first.
func (s *Store) PruneResponseCache(maxBytes int64) {
	var total int64
	s.db.QueryRow(`SELECT COALESCE(SUM(size),0) FROM response_cache`).Scan(&total)
	for total > maxBytes {
		var key string
		var size int64
		err := s.db.QueryRow(`SELECT key, size FROM response_cache ORDER BY expires_at ASC LIMIT 1`).Scan(&key, &size)
		if err != nil {
			return
		}
		if _, err := s.db.Exec(`DELETE FROM response_cache WHERE key=?`, key); err != nil {
			return
		}
		total -= size
	}
}

// Close closes the database handle (graceful shutdown).
func (s *Store) Close() error { return s.db.Close() }

// SourceCount reports how many rows the sources table holds;
// readiness requires the boot seeding to have happened.
func (s *Store) SourceCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM sources`).Scan(&n)
	return n, err
}

// BackupTo writes a consistent snapshot of the database to path
// using SQLite's online backup semantics (VACUUM INTO is safe
// under WAL and never copies a half-written page). The target
// file must not already exist.
func (s *Store) BackupTo(path string) error {
	_, err := s.db.Exec(`VACUUM INTO '` + strings.ReplaceAll(path, "'", "''") + `'`)
	return err
}

func (s *Store) UpsertSourceRow(id, name, base string, prio int) {
	s.db.Exec(`INSERT INTO sources(id,name,base_url,priority) VALUES(?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, priority=excluded.priority`,
		id, name, base, prio)
}

// pruneUnregisteredSources deletes every trace of sources whose id is
// not in keep: their chapter variants, per-source series copies,
// policies and source rows, plus the canonical chapters left with no
// variant at all and the canonical series left with no linked copy.
// It is what makes removing a source take effect on an existing DB —
// without it, a removed source's chapters (say an x.5 chapter only it
// ever had) keep appearing in chapter lists and next-chapter
// navigation even though nothing can serve them anymore. Callers pass
// registered ∪ env-disabled ids as keep, so a temporarily disabled
// source keeps its data. Returns per-table deleted row counts.
func (s *Store) PruneUnregisteredSources(keep []string) (map[string]int64, error) {
	if len(keep) == 0 {
		return nil, fmt.Errorf("prune: refusing to run with an empty keep list")
	}
	ph := make([]string, len(keep))
	args := make([]any, len(keep))
	for i, id := range keep {
		ph[i] = "?"
		args[i] = id
	}
	in := "(" + strings.Join(ph, ",") + ")"
	// Order matters: dependents are cleaned before the rows they
	// reference disappear.
	stmts := []struct {
		table string
		sql   string
		args  []any
	}{
		{"chapter_variants", `DELETE FROM chapter_variants WHERE source_id NOT IN ` + in, args},
		{"chapter_choice", `DELETE FROM chapter_choice WHERE variant_id NOT IN (SELECT id FROM chapter_variants)`, nil},
		{"chapters", `DELETE FROM chapters WHERE id NOT IN (SELECT chapter_id FROM chapter_variants)`, nil},
		{"source_series", `DELETE FROM source_series WHERE source_id NOT IN ` + in, args},
		{"match_candidates", `DELETE FROM match_candidates WHERE source_series_a NOT IN (SELECT id FROM source_series) OR source_series_b NOT IN (SELECT id FROM source_series)`, nil},
		{"series", `DELETE FROM series WHERE id NOT IN (SELECT series_id FROM source_series WHERE series_id IS NOT NULL)`, nil},
		{"series_aliases", `DELETE FROM series_aliases WHERE series_id NOT IN (SELECT id FROM series)`, nil},
		{"series_source_policy", `DELETE FROM series_source_policy WHERE source_id NOT IN ` + in + ` OR series_id NOT IN (SELECT id FROM series)`, args},
		{"sources", `DELETE FROM sources WHERE id NOT IN ` + in, args},
	}
	out := map[string]int64{}
	for _, st := range stmts {
		res, err := s.db.Exec(st.sql, st.args...)
		if err != nil {
			return out, fmt.Errorf("prune %s: %w", st.table, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			out[st.table] = n
		}
	}
	return out, nil
}

// ---------- row types ----------

type SeriesRow struct {
	ID           string
	DisplayTitle string
	Author       string
	Artist       string
	Year         int
	Status       string
	Kind         string
	Description  string
	CoverURL     string
	AnilistID    sql.NullInt64
	MalID        sql.NullInt64
}

type SourceSeriesRow struct {
	ID             string
	SourceID       string
	SourceSeriesID string
	URL            string
	Title          string
	Author         string
	Artist         string
	Year           int
	Status         string
	Kind           string
	Description    string
	CoverURL       string
	Tags           []string
	SeriesID       string // canonical id, "" if unmatched
	MatchState     string
	MatchScore     float64
	LastSyncedAt   int64
}

func tagsJSON(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

// upsertSourceSeries inserts or refreshes a source-native series record and
// returns its row id. It never changes an existing canonical link.
func (s *Store) UpsertSourceSeries(ss source.Series) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM source_series WHERE source_id=? AND source_series_id=?`,
		ss.SourceID, ss.SourceSeriesID).Scan(&id)
	if err == sql.ErrNoRows {
		id = newULID()
		_, err = s.db.Exec(`INSERT INTO source_series
			(id, source_id, source_series_id, url, title_raw, author_raw, artist_raw, year,
			 status_raw, kind_raw, desc_raw, cover_raw, tags_raw, match_state, last_synced_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?, 'unmatched', ?)`,
			id, ss.SourceID, ss.SourceSeriesID, ss.URL, ss.Title, ss.Author, ss.Artist,
			nullableInt(ss.Year), ss.Status, ss.Kind, ss.Description, ss.CoverURL,
			tagsJSON(ss.Tags), time.Now().Unix())
		return id, err
	}
	if err != nil {
		return "", err
	}
	// Refresh metadata, keeping richer existing fields when the new copy is thinner.
	_, err = s.db.Exec(`UPDATE source_series SET
		url=CASE WHEN ?='' THEN url ELSE ? END,
		title_raw=CASE WHEN ?='' THEN title_raw ELSE ? END,
		author_raw=CASE WHEN ?='' THEN author_raw ELSE ? END,
		artist_raw=CASE WHEN ?='' THEN artist_raw ELSE ? END,
		year=CASE WHEN ?=0 THEN year ELSE ? END,
		status_raw=CASE WHEN ?='' THEN status_raw ELSE ? END,
		kind_raw=CASE WHEN ?='' THEN kind_raw ELSE ? END,
		desc_raw=CASE WHEN ?='' THEN desc_raw ELSE ? END,
		cover_raw=CASE WHEN ?='' THEN cover_raw ELSE ? END,
		tags_raw=CASE WHEN ?='' THEN tags_raw ELSE ? END,
		last_synced_at=?
		WHERE id=?`,
		ss.URL, ss.URL, ss.Title, ss.Title, ss.Author, ss.Author, ss.Artist, ss.Artist,
		ss.Year, ss.Year, ss.Status, ss.Status, ss.Kind, ss.Kind,
		ss.Description, ss.Description, ss.CoverURL, ss.CoverURL,
		tagsJSON(ss.Tags), tagsJSON(ss.Tags), time.Now().Unix(), id)
	return id, err
}

func nullableInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func scanSourceSeries(row interface{ Scan(...any) error }) (*SourceSeriesRow, error) {
	var r SourceSeriesRow
	var year, synced sql.NullInt64
	var seriesID, score sql.NullString
	var scoreF sql.NullFloat64
	_ = seriesID
	_ = score
	var tagsRaw sql.NullString
	err := row.Scan(&r.ID, &r.SourceID, &r.SourceSeriesID, &r.URL, &r.Title, &r.Author,
		&r.Artist, &year, &r.Status, &r.Kind, &r.Description, &r.CoverURL, &tagsRaw,
		&r.SeriesID, &r.MatchState, &scoreF, &synced)
	if err != nil {
		return nil, err
	}
	r.Year = int(year.Int64)
	r.LastSyncedAt = synced.Int64
	if scoreF.Valid {
		r.MatchScore = scoreF.Float64
	}
	if tagsRaw.Valid && tagsRaw.String != "" {
		json.Unmarshal([]byte(tagsRaw.String), &r.Tags)
	}
	return &r, nil
}

const sourceSeriesCols = `id, source_id, source_series_id, COALESCE(url,''), COALESCE(title_raw,''),
	COALESCE(author_raw,''), COALESCE(artist_raw,''), year, COALESCE(status_raw,''),
	COALESCE(kind_raw,''), COALESCE(desc_raw,''), COALESCE(cover_raw,''), tags_raw,
	COALESCE(series_id,''), match_state, match_score, last_synced_at`

func (s *Store) GetSourceSeries(id string) (*SourceSeriesRow, error) {
	return scanSourceSeries(s.db.QueryRow(`SELECT `+sourceSeriesCols+` FROM source_series WHERE id=?`, id))
}

func (s *Store) GetSourceSeriesByNative(sourceID, nativeID string) (*SourceSeriesRow, error) {
	return scanSourceSeries(s.db.QueryRow(`SELECT `+sourceSeriesCols+` FROM source_series WHERE source_id=? AND source_series_id=?`, sourceID, nativeID))
}

func (s *Store) LinkSourceSeries(rowID, canonicalID, state string, score float64) error {
	_, err := s.db.Exec(`UPDATE source_series SET series_id=?, match_state=?, match_score=? WHERE id=?`,
		canonicalID, state, score, rowID)
	return err
}

func (s *Store) ListSourceSeriesForCanonical(canonicalID string) ([]*SourceSeriesRow, error) {
	rows, err := s.db.Query(`SELECT `+sourceSeriesCols+` FROM source_series WHERE series_id=?`, canonicalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SourceSeriesRow
	for rows.Next() {
		r, err := scanSourceSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- canonical series ----------

func (s *Store) CreateSeries(from source.Series) (string, error) {
	id := newULID()
	_, err := s.db.Exec(`INSERT INTO series
		(id, display_title, author, artist, year, status, kind, description, cover_url, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		id, from.Title, from.Author, from.Artist, nullableInt(from.Year), from.Status,
		from.Kind, from.Description, from.CoverURL, time.Now().Unix(), time.Now().Unix())
	return id, err
}

func scanSeries(row interface{ Scan(...any) error }) (*SeriesRow, error) {
	var r SeriesRow
	var year sql.NullInt64
	err := row.Scan(&r.ID, &r.DisplayTitle, &r.Author, &r.Artist, &year, &r.Status,
		&r.Kind, &r.Description, &r.CoverURL, &r.AnilistID, &r.MalID)
	if err != nil {
		return nil, err
	}
	r.Year = int(year.Int64)
	return &r, nil
}

const seriesCols = `id, COALESCE(display_title,''), COALESCE(author,''), COALESCE(artist,''),
	year, COALESCE(status,''), COALESCE(kind,''), COALESCE(description,''),
	COALESCE(cover_url,''), anilist_id, mal_id`

func (s *Store) GetSeries(id string) (*SeriesRow, error) {
	defer func(start time.Time) { observeDB("get_series", time.Since(start)) }(time.Now())
	return scanSeries(s.db.QueryRow(`SELECT `+seriesCols+` FROM series WHERE id=?`, id))
}

func (s *Store) SeriesByAnilist(anilistID int64) (*SeriesRow, error) {
	return scanSeries(s.db.QueryRow(`SELECT `+seriesCols+` FROM series WHERE anilist_id=?`, anilistID))
}

func (s *Store) SetSeriesAnilist(id string, anilistID int64) {
	s.db.Exec(`UPDATE series SET anilist_id=? WHERE id=?`, anilistID, id)
}

// ---------- OAuth tokens (tracker integrations) ----------

func (s *Store) SaveOAuthTokens(provider, access, refresh string, expiresAt int64, account string) {
	encAccess, err := s.encryptToken(access)
	if err != nil {
		slog.Error("SaveOAuthTokens: encrypt access token", "err", err)
		return
	}
	encRefresh, err := s.encryptToken(refresh)
	if err != nil {
		slog.Error("SaveOAuthTokens: encrypt refresh token", "err", err)
		return
	}
	s.db.Exec(`INSERT INTO oauth_tokens(provider, access_token, refresh_token, expires_at, account)
		VALUES(?,?,?,?,?)
		ON CONFLICT(provider, account) DO UPDATE SET access_token=excluded.access_token,
			refresh_token=excluded.refresh_token, expires_at=excluded.expires_at,
			account=excluded.account`,
		provider, encAccess, encRefresh, expiresAt, account)
}

func (s *Store) GetOAuthTokens(provider, account string) (access, refresh string, expiresAt int64, ok bool) {
	err := s.db.QueryRow(`SELECT access_token, COALESCE(refresh_token,''), COALESCE(expires_at,0)
		FROM oauth_tokens WHERE provider=? AND account=?`, provider, account).
		Scan(&access, &refresh, &expiresAt)
	if err != nil {
		return "", "", 0, false
	}
	access, err = s.decryptToken(access)
	if err != nil {
		slog.Error("GetOAuthTokens", "err", err)
		return "", "", 0, false
	}
	refresh, err = s.decryptToken(refresh)
	if err != nil {
		slog.Error("GetOAuthTokens", "err", err)
		return "", "", 0, false
	}
	return access, refresh, expiresAt, true
}

func (s *Store) DeleteOAuthTokens(provider, account string) {
	s.db.Exec(`DELETE FROM oauth_tokens WHERE provider=? AND account=?`, provider, account)
}

func (s *Store) SeriesByMalID(malID int64) (*SeriesRow, error) {
	return scanSeries(s.db.QueryRow(`SELECT `+seriesCols+` FROM series WHERE mal_id=?`, malID))
}

func (s *Store) SetSeriesMalID(id string, malID int64) {
	s.db.Exec(`UPDATE series SET mal_id=? WHERE id=?`, malID, id)
}

var reULIDLike = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// RefreshSeriesDisplay copies display fields; a ULID-like title is
// a scraper fallback artifact, never a real title — keep the old one.
func (s *Store) RefreshSeriesDisplay(canonicalID string, from source.Series) {
	if reULIDLike.MatchString(from.Title) {
		from.Title = ""
	}
	s.db.Exec(`UPDATE series SET
		display_title=CASE WHEN ?='' THEN display_title ELSE ? END,
		author=CASE WHEN ?='' THEN author ELSE ? END,
		artist=CASE WHEN ?='' THEN artist ELSE ? END,
		year=CASE WHEN ?=0 THEN year ELSE ? END,
		status=CASE WHEN ?='' THEN status ELSE ? END,
		kind=CASE WHEN ?='' THEN kind ELSE ? END,
		description=CASE WHEN ?='' THEN description ELSE ? END,
		cover_url=CASE WHEN ?='' THEN cover_url ELSE ? END,
		updated_at=? WHERE id=?`,
		from.Title, from.Title, from.Author, from.Author, from.Artist, from.Artist,
		from.Year, from.Year, from.Status, from.Status, from.Kind, from.Kind,
		from.Description, from.Description, from.CoverURL, from.CoverURL,
		time.Now().Unix(), canonicalID)
}

func (s *Store) ListAllSeriesLight() ([]*SeriesRow, error) {
	rows, err := s.db.Query(`SELECT ` + seriesCols + ` FROM series`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SeriesRow
	for rows.Next() {
		r, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- aliases ----------

func (s *Store) AddAlias(seriesID, alias, kind, origin string) {
	norm := textutil.NormalizeTitle(alias)
	if norm == "" {
		return
	}
	s.db.Exec(`INSERT OR IGNORE INTO series_aliases(series_id, alias, alias_norm, kind, origin)
		VALUES (?,?,?,?,?)`, seriesID, alias, norm, kind, origin)
}

func (s *Store) SeriesByAliasNorm(norm string) (string, bool) {
	var id string
	err := s.db.QueryRow(`SELECT series_id FROM series_aliases WHERE alias_norm=? LIMIT 1`, norm).Scan(&id)
	return id, err == nil
}

func (s *Store) AliasesOf(seriesID string) []string {
	rows, err := s.db.Query(`SELECT alias FROM series_aliases WHERE series_id=? ORDER BY alias`, seriesID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		rows.Scan(&a)
		out = append(out, a)
	}
	return out
}

func (s *Store) AliasNormsOf(seriesID string) map[string]bool {
	rows, err := s.db.Query(`SELECT alias_norm FROM series_aliases WHERE series_id=?`, seriesID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out[n] = true
	}
	return out
}

// searchSeries finds canonical series whose aliases contain the query
// (normalized substring match), best (shortest-alias) first.
func (s *Store) SearchSeries(q string) ([]*SeriesRow, error) {
	defer func(start time.Time) { observeDB("search_series", time.Since(start)) }(time.Now())
	norm := textutil.NormalizeTitle(q)
	if norm == "" {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT `+prefixedSeriesCols("s")+` FROM series s
		JOIN series_aliases a ON a.series_id = s.id
		WHERE a.alias_norm LIKE ?
		GROUP BY s.id ORDER BY MIN(LENGTH(a.alias_norm)) ASC LIMIT 60`,
		"%"+norm+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SeriesRow
	for rows.Next() {
		r, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func prefixedSeriesCols(p string) string {
	return p + `.id, COALESCE(` + p + `.display_title,''), COALESCE(` + p + `.author,''),
		COALESCE(` + p + `.artist,''), ` + p + `.year, COALESCE(` + p + `.status,''),
		COALESCE(` + p + `.kind,''), COALESCE(` + p + `.description,''),
		COALESCE(` + p + `.cover_url,''), ` + p + `.anilist_id, ` + p + `.mal_id`
}

// ---------- chapters & variants ----------

type VariantRow struct {
	ID              string
	ChapterID       string
	SourceID        string
	SourceChapterID string
	SourceSeriesID  string
	Label           string
	PageCount       int
	PublishedAt     int64
}

type ChapterRow struct {
	ID        string
	SeriesID  string
	Number    sql.NullFloat64
	NumberKey string
	Volume    sql.NullInt64
	Title     string
	SortKey   float64
	Variants  []*VariantRow
}

// replaceSourceVariants rebuilds one source's variants for a canonical
// series from a fresh chapter fetch. Canonical chapters are upserted by
// number_key; variants from this source that vanished upstream are
// removed, and canonical chapters left with no variants are pruned.
// Callers must only invoke this after a SUCCESSFUL fetch (fail-soft rule).
func (s *Store) ReplaceSourceVariants(canonicalID, sourceID, sourceSeriesID string, chs []source.Chapter) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// largest numbered chapter in this batch (for class/raw sort keys)
	batchMax := 0.0
	for _, ch := range chs {
		n := ch.Number
		if n == nil {
			n = textutil.ParseChapterNumber(ch.Label)
		}
		if n != nil && *n > batchMax {
			batchMax = *n
		}
	}

	seenVariants := map[string]bool{}
	for _, ch := range chs {
		key, sortKey := textutil.ChapterKey(ch, batchMax)
		var chapterID, existingTitle string
		err := tx.QueryRow(`SELECT id, COALESCE(title,'') FROM chapters WHERE series_id=? AND number_key=?`,
			canonicalID, key).Scan(&chapterID, &existingTitle)
		if err == sql.ErrNoRows {
			chapterID = newULID()
			var num any
			if ch.Number != nil {
				num = *ch.Number
			}
			var vol any
			if ch.Volume != nil {
				vol = *ch.Volume
			}
			if _, err := tx.Exec(`INSERT INTO chapters(id, series_id, number, number_key, volume, title, sort_key)
				VALUES (?,?,?,?,?,?,?)`, chapterID, canonicalID, num, key, vol, ch.Title, sortKey); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			// Keep title/sort fresh, with a guard: Atsu/Suki
			// titles carry a "(Scanlator)" suffix and must not
			// overwrite a clean title from another source (it
			// flipped back and forth per sync order). A clean
			// title may overwrite a suffixed one (self-heal);
			// a suffixed title may fill an empty/suffixed one.
			if ch.Title != "" && titleMayOverwrite(existingTitle, ch.Title) {
				tx.Exec(`UPDATE chapters SET title=?, sort_key=? WHERE id=?`, ch.Title, sortKey, chapterID)
			} else {
				tx.Exec(`UPDATE chapters SET sort_key=? WHERE id=?`, sortKey, chapterID)
			}
		}

		var variantID string
		err = tx.QueryRow(`SELECT id FROM chapter_variants WHERE source_id=? AND source_chapter_id=?`,
			sourceID, ch.SourceChapterID).Scan(&variantID)
		if err == sql.ErrNoRows {
			variantID = newULID()
			var pub any
			if ch.PublishedAt != nil {
				pub = ch.PublishedAt.Unix()
			}
			if _, err := tx.Exec(`INSERT INTO chapter_variants
				(id, chapter_id, source_id, source_chapter_id, source_series_id, label_raw, page_count, published_at, last_synced_at)
				VALUES (?,?,?,?,?,?,?,?,?)`,
				variantID, chapterID, sourceID, ch.SourceChapterID, ch.SourceSeriesID,
				ch.Label, ch.PageCount, pub, time.Now().Unix()); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			// A source that does not report page counts (0) must
			// not wipe the count learned on read — the fuller-copy
			// rule compares recorded counts.
			tx.Exec(`UPDATE chapter_variants SET chapter_id=?, label_raw=?,
				page_count=CASE WHEN ?>0 THEN ? ELSE page_count END,
				last_synced_at=? WHERE id=?`,
				chapterID, ch.Label, ch.PageCount, ch.PageCount, time.Now().Unix(), variantID)
		}
		seenVariants[ch.SourceChapterID] = true
	}

	// Remove this copy's variants for this series that were not in the
	// fetch. Scoped to (source_id, source_series_id): a source can have
	// two copies of one canonical (e.g. duplicate listings upstream),
	// and one copy's sync must not prune the other's variants.
	rows, err := tx.Query(`
		SELECT v.id, v.source_chapter_id FROM chapter_variants v
		JOIN chapters c ON c.id = v.chapter_id
		WHERE c.series_id=? AND v.source_id=? AND v.source_series_id=?`, canonicalID, sourceID, sourceSeriesID)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var vid, native string
		rows.Scan(&vid, &native)
		if !seenVariants[native] {
			stale = append(stale, vid)
		}
	}
	rows.Close()
	for _, vid := range stale {
		tx.Exec(`DELETE FROM chapter_choice WHERE variant_id=?`, vid)
		tx.Exec(`DELETE FROM chapter_variants WHERE id=?`, vid)
	}
	// Prune canonical chapters with no variants left.
	tx.Exec(`DELETE FROM chapter_choice WHERE chapter_id IN
		(SELECT id FROM chapters WHERE series_id=? AND id NOT IN (SELECT chapter_id FROM chapter_variants))`, canonicalID)
	tx.Exec(`DELETE FROM chapters WHERE series_id=? AND id NOT IN (SELECT chapter_id FROM chapter_variants)`, canonicalID)
	return tx.Commit()
}

func (s *Store) GetChapters(canonicalID string) ([]*ChapterRow, error) {
	defer func(start time.Time) { observeDB("chapters_of", time.Since(start)) }(time.Now())
	// Newest first — matches the legacy API contract the frontend expects
	// (chapters[0] is the latest chapter, chapters[last] is chapter 1).
	rows, err := s.db.Query(`SELECT id, series_id, number, number_key, volume,
		COALESCE(title,''), sort_key FROM chapters WHERE series_id=? ORDER BY sort_key DESC`, canonicalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ChapterRow
	byID := map[string]*ChapterRow{}
	for rows.Next() {
		var c ChapterRow
		if err := rows.Scan(&c.ID, &c.SeriesID, &c.Number, &c.NumberKey, &c.Volume, &c.Title, &c.SortKey); err != nil {
			return nil, err
		}
		out = append(out, &c)
		byID[c.ID] = &c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	vrows, err := s.db.Query(`
		SELECT v.id, v.chapter_id, v.source_id, v.source_chapter_id, v.source_series_id,
			COALESCE(v.label_raw,''), COALESCE(v.page_count,0), COALESCE(v.published_at,0)
		FROM chapter_variants v JOIN chapters c ON c.id = v.chapter_id
		WHERE c.series_id=? ORDER BY v.source_id`, canonicalID)
	if err != nil {
		return nil, err
	}
	defer vrows.Close()
	for vrows.Next() {
		var v VariantRow
		if err := vrows.Scan(&v.ID, &v.ChapterID, &v.SourceID, &v.SourceChapterID,
			&v.SourceSeriesID, &v.Label, &v.PageCount, &v.PublishedAt); err != nil {
			return nil, err
		}
		if c, ok := byID[v.ChapterID]; ok {
			vv := v
			c.Variants = append(c.Variants, &vv)
		}
	}
	return out, vrows.Err()
}

func (s *Store) GetVariant(id string) (*VariantRow, error) {
	var v VariantRow
	err := s.db.QueryRow(`SELECT id, chapter_id, source_id, source_chapter_id, source_series_id,
		COALESCE(label_raw,''), COALESCE(page_count,0), COALESCE(published_at,0)
		FROM chapter_variants WHERE id=?`, id).
		Scan(&v.ID, &v.ChapterID, &v.SourceID, &v.SourceChapterID, &v.SourceSeriesID,
			&v.Label, &v.PageCount, &v.PublishedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) GetVariantByNative(sourceID, nativeChapterID string) (*VariantRow, error) {
	var v VariantRow
	err := s.db.QueryRow(`SELECT id, chapter_id, source_id, source_chapter_id, source_series_id,
		COALESCE(label_raw,''), COALESCE(page_count,0), COALESCE(published_at,0)
		FROM chapter_variants WHERE source_id=? AND source_chapter_id=?`, sourceID, nativeChapterID).
		Scan(&v.ID, &v.ChapterID, &v.SourceID, &v.SourceChapterID, &v.SourceSeriesID,
			&v.Label, &v.PageCount, &v.PublishedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) GetChapter(id string) (*ChapterRow, error) {
	var c ChapterRow
	err := s.db.QueryRow(`SELECT id, series_id, number, number_key, volume, COALESCE(title,''), sort_key
		FROM chapters WHERE id=?`, id).
		Scan(&c.ID, &c.SeriesID, &c.Number, &c.NumberKey, &c.Volume, &c.Title, &c.SortKey)
	if err != nil {
		return nil, err
	}
	chs, err := s.GetChapters(c.SeriesID)
	if err != nil {
		return nil, err
	}
	for _, ch := range chs {
		if ch.ID == id {
			return ch, nil
		}
	}
	return &c, nil
}

func (s *Store) SetVariantPageCount(variantID string, n int) {
	s.db.Exec(`UPDATE chapter_variants SET page_count=? WHERE id=?`, n, variantID)
}

// ---------- policies & choices ----------

func (s *Store) GetSeriesPolicy(canonicalID string) map[string]string {
	rows, err := s.db.Query(`SELECT source_id, mode FROM series_source_policy WHERE series_id=?`, canonicalID)
	if err != nil {
		return map[string]string{}
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		out[k] = v
	}
	return out
}

func (s *Store) SetSeriesPolicy(canonicalID, sourceID, mode string) error {
	if mode == "fill" { // fill = global default = no row
		_, err := s.db.Exec(`DELETE FROM series_source_policy WHERE series_id=? AND source_id=?`, canonicalID, sourceID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO series_source_policy(series_id, source_id, mode) VALUES (?,?,?)
		ON CONFLICT(series_id, source_id) DO UPDATE SET mode=excluded.mode`, canonicalID, sourceID, mode)
	return err
}

func (s *Store) GetChoice(chapterID string) string {
	var v string
	err := s.db.QueryRow(`SELECT variant_id FROM chapter_choice WHERE chapter_id=?`, chapterID).Scan(&v)
	if err != nil {
		return ""
	}
	return v
}

func (s *Store) SetChoice(chapterID, variantID string) error {
	_, err := s.db.Exec(`INSERT INTO chapter_choice(chapter_id, variant_id) VALUES (?,?)
		ON CONFLICT(chapter_id) DO UPDATE SET variant_id=excluded.variant_id`, chapterID, variantID)
	return err
}

func (s *Store) ClearChoice(chapterID string) error {
	_, err := s.db.Exec(`DELETE FROM chapter_choice WHERE chapter_id=?`, chapterID)
	return err
}

// ---------- match candidates ----------

type CandidateRow struct {
	ID         string
	A          string // source_series.id
	B          string // source_series.id
	Score      float64
	Breakdown  string
	State      string
	CreatedAt  int64
	ASeries    *SourceSeriesRow
	BSeries    *SourceSeriesRow
	ACanonical string
	BCanonical string
}

func (s *Store) CandidateState(a, b string) string {
	var st string
	err := s.db.QueryRow(`SELECT state FROM match_candidates
		WHERE (source_series_a=? AND source_series_b=?) OR (source_series_a=? AND source_series_b=?)`,
		a, b, b, a).Scan(&st)
	if err != nil {
		return ""
	}
	return st
}

func (s *Store) CreateCandidate(a, b string, score float64, breakdown string) (string, error) {
	id := newULID()
	_, err := s.db.Exec(`INSERT OR IGNORE INTO match_candidates
		(id, source_series_a, source_series_b, score, breakdown, state, created_at)
		VALUES (?,?,?,?,?, 'pending', ?)`, id, a, b, score, breakdown, time.Now().Unix())
	return id, err
}

func (s *Store) ListPendingCandidates() ([]*CandidateRow, error) {
	rows, err := s.db.Query(`SELECT id, source_series_a, source_series_b, score,
		COALESCE(breakdown,''), state, created_at FROM match_candidates WHERE state='pending'
		ORDER BY score DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*CandidateRow
	for rows.Next() {
		var c CandidateRow
		if err := rows.Scan(&c.ID, &c.A, &c.B, &c.Score, &c.Breakdown, &c.State, &c.CreatedAt); err != nil {
			return nil, err
		}
		cc := c
		out = append(out, &cc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range out {
		c.ASeries, _ = s.GetSourceSeries(c.A)
		c.BSeries, _ = s.GetSourceSeries(c.B)
		if c.ASeries != nil {
			c.ACanonical = c.ASeries.SeriesID
		}
		if c.BSeries != nil {
			c.BCanonical = c.BSeries.SeriesID
		}
	}
	return out, nil
}

// ListCandidates returns the most recent candidates in any
// state (the advanced overview's decision log, silent-merge D5).
func (s *Store) ListCandidates(limit int) ([]*CandidateRow, error) {
	rows, err := s.db.Query(`SELECT id, source_series_a, source_series_b, score,
		COALESCE(breakdown,''), state, created_at FROM match_candidates
		ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*CandidateRow
	for rows.Next() {
		var c CandidateRow
		if err := rows.Scan(&c.ID, &c.A, &c.B, &c.Score, &c.Breakdown, &c.State, &c.CreatedAt); err != nil {
			return nil, err
		}
		cc := c
		out = append(out, &cc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range out {
		c.ASeries, _ = s.GetSourceSeries(c.A)
		c.BSeries, _ = s.GetSourceSeries(c.B)
		if c.ASeries != nil {
			c.ACanonical = c.ASeries.SeriesID
		}
		if c.BSeries != nil {
			c.BCanonical = c.BSeries.SeriesID
		}
	}
	return out, nil
}

// UpdateCandidateScore refreshes a pending candidate's score and
// breakdown (the merge engine's chapter-evidence second pass,
// silent-merge plan B2). Only pending rows are touched.
func (s *Store) UpdateCandidateScore(id string, score float64, breakdown string) error {
	_, err := s.db.Exec(`UPDATE match_candidates SET score=?, breakdown=? WHERE id=? AND state='pending'`,
		score, breakdown, id)
	return err
}

func (s *Store) DecideCandidate(id, state string) error {
	_, err := s.db.Exec(`UPDATE match_candidates SET state=?, decided_at=? WHERE id=?`,
		state, time.Now().Unix(), id)
	return err
}

func (s *Store) GetCandidate(id string) (*CandidateRow, error) {
	var c CandidateRow
	err := s.db.QueryRow(`SELECT id, source_series_a, source_series_b, score,
		COALESCE(breakdown,''), state, created_at FROM match_candidates WHERE id=?`, id).
		Scan(&c.ID, &c.A, &c.B, &c.Score, &c.Breakdown, &c.State, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.ASeries, _ = s.GetSourceSeries(c.A)
	c.BSeries, _ = s.GetSourceSeries(c.B)
	return &c, nil
}

// ---------- sync state ----------

func (s *Store) SyncFetchedAt(entity, id string) (int64, bool) {
	var t int64
	err := s.db.QueryRow(`SELECT fetched_at FROM sync_state WHERE entity=? AND entity_id=?`, entity, id).Scan(&t)
	if err != nil {
		return 0, false
	}
	return t, true
}

// syncOK reports whether the entity has a sync record with no error —
// i.e. it has been fetched successfully at least once.
func (s *Store) SyncOK(entity, id string) bool {
	var e sql.NullString
	err := s.db.QueryRow(`SELECT last_error FROM sync_state WHERE entity=? AND entity_id=?`, entity, id).Scan(&e)
	return err == nil && !e.Valid
}

func (s *Store) SetSync(entity, id string, fetchErr error) {
	var e any
	if fetchErr != nil {
		e = fetchErr.Error()
	}
	s.db.Exec(`INSERT INTO sync_state(entity, entity_id, fetched_at, last_error) VALUES (?,?,?,?)
		ON CONFLICT(entity, entity_id) DO UPDATE SET fetched_at=excluded.fetched_at, last_error=excluded.last_error`,
		entity, id, time.Now().Unix(), e)
}

// Fresh reports whether entity/id was synced within ttl.
func (s *Store) Fresh(entity, id string, ttl time.Duration) bool {
	t, ok := s.SyncFetchedAt(entity, id)
	return ok && time.Since(time.Unix(t, 0)) < ttl
}

// ---------- variant health (silent-merge plan A3) ----------

// VariantHealth is one variant's recent read record.
type VariantHealth struct {
	Failures    int
	LastFailure int64
	LastSuccess int64
}

// RecordVariantResult notes a read outcome for a variant: a
// success zeroes the consecutive-failure counter; a failure
// increments it and stamps the time.
func (s *Store) RecordVariantResult(variantID string, ok bool) {
	now := time.Now().Unix()
	if ok {
		s.db.Exec(`INSERT INTO chapter_variant_health(variant_id, consecutive_failures, last_failure_at, last_success_at)
			VALUES (?, 0, 0, ?) ON CONFLICT(variant_id) DO UPDATE SET
			consecutive_failures=0, last_success_at=excluded.last_success_at`, variantID, now)
		return
	}
	s.db.Exec(`INSERT INTO chapter_variant_health(variant_id, consecutive_failures, last_failure_at, last_success_at)
		VALUES (?, 1, ?, 0) ON CONFLICT(variant_id) DO UPDATE SET
		consecutive_failures=consecutive_failures+1, last_failure_at=excluded.last_failure_at`, variantID, now)
}

// VariantHealthFor returns health records for the given variants
// (missing rows mean "no record" = healthy).
func (s *Store) VariantHealthFor(ids []string) map[string]VariantHealth {
	out := map[string]VariantHealth{}
	if len(ids) == 0 {
		return out
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT variant_id, consecutive_failures, last_failure_at, last_success_at
		FROM chapter_variant_health WHERE variant_id IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var h VariantHealth
		if err := rows.Scan(&id, &h.Failures, &h.LastFailure, &h.LastSuccess); err == nil {
			out[id] = h
		}
	}
	return out
}

// ---------- cover dHash cache (silent-merge plan B4) ----------

// CoverHash returns the cached dHash for a cover URL key, if any.
func (s *Store) CoverHash(urlKey string) (uint64, bool) {
	var h int64
	err := s.db.QueryRow(`SELECT dhash FROM cover_hashes WHERE url_hash=?`, urlKey).Scan(&h)
	return uint64(h), err == nil
}

// SetCoverHash caches a cover's dHash.
func (s *Store) SetCoverHash(urlKey string, h uint64) {
	s.db.Exec(`INSERT OR REPLACE INTO cover_hashes(url_hash, dhash) VALUES (?,?)`, urlKey, int64(h))
}

// NewestChapterID returns the canonical id of a series' newest
// chapter (highest sort_key), or "" when it has none. Backs the
// Atsumaru Latest merge, whose feed carries no chapter info.
func (s *Store) NewestChapterID(canonicalID string) string {
	var id string
	err := s.db.QueryRow(`SELECT id FROM chapters WHERE series_id=?
		ORDER BY sort_key DESC LIMIT 1`, canonicalID).Scan(&id)
	if err != nil {
		return ""
	}
	return id
}

// VariantCountForCopy counts stored chapter variants belonging to
// one source copy of a series. Used to rank duplicate copies of
// the same source (the copy that actually carries chapters wins).
func (s *Store) VariantCountForCopy(sourceID, sourceSeriesID string) int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM chapter_variants
		WHERE source_id=? AND source_series_id=?`, sourceID, sourceSeriesID).Scan(&n)
	return n
}

// suffixedTitleRe matches a trailing parenthesised credit, e.g.
// "The Gate (Asura)" or a bare "(Asura)".
var suffixedTitleRe = regexp.MustCompile(`\([^()]*\)\s*$`)

func titleMayOverwrite(existing, incoming string) bool {
	if existing == "" {
		return true
	}
	if suffixedTitleRe.MatchString(incoming) && !suffixedTitleRe.MatchString(existing) {
		return false
	}
	return true
}
