# weeb-v2 Merge-Source Design

**Status:** Implemented 2026-10-26 (Phases 1, 3, 4 in code with tests).
Phase 2 second source shipped as **Toonkotsu** (priority 2, live on
production 2026-10-26) instead of MangaDot: mangadot.net is bot-walled
from every agent channel, and Toonkotsu serves open JSON — with one
hard limit: its chapter *pages* sit behind a Cloudflare Turnstile
human check (`/api/manga/chapter/{id}` → 429 "manga-limit/verify"
until a browser posts a token to `/api/manga/unlock`), so the adapter
is metadata-only (catalog/series/chapter lists merge fully; reading
uses a readable variant, and Toonkotsu-only chapters explain
themselves in the reader and link out). The MangaDot stub remains
registered (priority 3, fail-soft).
Implementation notes beyond the original design: (a) **counterpart
discovery** — search-ingest only merges sources for titles the index
has never seen, so on series open each missing source is asked for
the title (weekly throttle) and matching hits are ingested, letting
pre-existing canonicals gain new sources; (b) a source may have
**two copies** of one canonical (duplicate upstream listings), so
variant pruning is scoped per copy, and a never-synced copy bypasses
the detail TTL; (c) author matching is name-order-insensitive
("AKUTAMI Gege" vs "Gege Akutami"); (d) Toonkotsu series natively
carry their AniList id, feeding the decisive bridge-id match.
**Date:** 2026-10-26
**Scope:** Turn weeb-v2 from a single-source (WeebCentral) stateless scraper into a
multi-source **merge** reader backed by a metadata database.

---

## 1. Goals

1. **Merge, not switch.** Multiple upstream sources contribute to one catalog.
   A series or chapter that exists in any source appears in the catalog.
2. **Fill gaps.** If the primary source is missing a chapter that another
   source has, the chapter list shows it (badged with its source).
3. **Duplicates are a policy, not an accident.** When several sources carry
   the same series/chapter, the user controls what happens — globally,
   per series, and per chapter: *prefer one*, *fill-only*, or *ignore*.
4. **One canonical catalog for clients.** The web UI and the Mihon extension
   both see a single merged catalog with stable IDs, not per-source silos.

## 2. Non-goals

- **No image mirroring.** Page images are never stored. They keep flowing
  through the existing `/img` proxy from the original source at read time.
  The database holds metadata and indexes only.
- **No full-catalog pre-crawl.** We do not bulk-ingest entire sites.
  Ingestion is lazy (see §6).
- **No account/social features.** Personal, single-user deployment, as before.
- **No Cloudflare bypass work.** Sources that cannot be fetched from our
  deployment environment are out of scope until a fetch path exists
  (see §15, Phase 2 note on Kagane/Comix).

## 3. Current state (baseline this design changes)

- Backend: Go stdlib only — `backend/main.go` (routes), `backend/scrape.go`
  (WeebCentral fragment parsers), `backend/imgproxy.go` (byte-capped LRU +
  singleflight image proxy). **Stateless**: every API call scrapes upstream
  live. No database, no persistence.
- API surface: `GET /api/hot`, `/api/latest/{page}`, `/api/search`,
  `/api/genres`, `/api/browse`, `/api/series/{id}`, `/api/chapter/{id}`,
  `GET /img`.
- Core types today: `Series{id, slug, title, cover}`,
  `BrowseItem{id, title, cover, kind, year, status, author, tags}`,
  `SeriesDetail{id, slug, title, cover, description, author, tags, chapters[]}`,
  `Chapter{id, pages[], series_id, prev_id, next_id, label}`.
  All IDs are WeebCentral ULIDs — there is no source dimension anywhere.
- Deployed: Railway (Singapore), single container, distroless Go binary +
  Vue bundle. Railway plan is at its service limit — new infrastructure
  must fit inside the existing service.
- History: on 2026-10-12, Kagane / Comix / MangaDot were probed as candidate
  sources. From the deployment-reachable networks tested, **only MangaDot
  returned usable HTML**; Kagane and Comix returned Cloudflare 403s, and the
  Zyte API route is unavailable (Scrapy Cloud entitlement ≠ Zyte API).
  The idea was then shelved; this design revives it.

## 4. Architecture

```
            ┌───────────── adapters (one per source) ─────────────┐
            │  WeebCentral      MangaDot        (future sources)  │
            └──────┬──────────────┬──────────────────┬────────────┘
                   │  normalized structs (§5)        │
                   ▼                                 ▼
            ┌──────────────────────────────────────────────────┐
            │  Ingest / matcher                                 │
            │  - series identity resolution (§7)              │
            │  - chapter union + variant grouping (§8)        │
            │  - duplicate policy engine (§9)                 │
            └──────────────────────┬───────────────────────────┘
                                   ▼
            ┌──────────────────────────────────────────────────┐
            │  SQLite metadata DB (§6)                          │
            │  canonical series/chapters, source mappings,    │
            │  aliases, policies, match queue, sync state     │
            └──────────────────────┬───────────────────────────┘
                                   ▼
            ┌──────────────────────────────────────────────────┐
            │  API (existing routes, additive fields, §10)     │
            └──────┬──────────────────────────┬────────────────┘
                   ▼                          ▼
              Vue web UI                 Mihon extension
```

The matcher and policy engine are the new intellectual core. Everything else
is storage and plumbing around them.

## 5. Source adapter interface

Every source implements one Go interface and returns **normalized** structs.
Adapters know nothing about merging, the DB, or other sources.

```go
type Source interface {
    ID() string          // "weebcentral", "mangadot"
    Name() string        // display name for badges
    Priority() int       // default preference order, lower = preferred

    Search(ctx context.Context, q string) ([]SourceSeries, error)
    Browse(ctx context.Context, f BrowseFilter) ([]SourceSeries, error)
    Hot(ctx context.Context) ([]SourceSeries, error)
    Latest(ctx context.Context, page int) ([]SourceUpdate, error)
    Series(ctx context.Context, sourceSeriesID string) (*SourceSeriesDetail, error)
    Chapters(ctx context.Context, sourceSeriesID string) ([]SourceChapter, error)
    Pages(ctx context.Context, sourceChapterID string) ([]string, error) // image URLs, proxied by /img as today
}

type SourceSeries struct {
    SourceID       string   // this adapter's ID
    SourceSeriesID string   // source-native ID (ULID, slug, numeric — opaque to us)
    URL            string
    Title          string   // title as the source displays it
    AltTitles      []string // every alternative title the source exposes, if any
    Author         string
    Artist         string
    Year           int      // 0 = unknown
    Status         string   // normalized: ongoing | completed | hiatus | unknown
    Kind           string   // manga | manhwa | manhua | novel | unknown
    Description    string
    CoverURL       string
    Tags           []string
}

type SourceChapter struct {
    SourceID        string
    SourceChapterID string
    SourceSeriesID  string
    Label           string   // raw label, e.g. "Chapter 12.5", "Vol.2 Ch.7"
    Number          *float64 // parsed number if parseable, else nil
    Volume          *int
    Title           string   // chapter title if the source has one
    PageCount       int      // 0 = unknown
    PublishedAt     *time.Time
}
```

Rules:

- Adapters must be **fail-soft**: a source timing out or returning 403
  degrades the merge, it never fails the request (see §6.3).
- Adapter parsing lives per-source in `backend/sources/<id>/`, mirroring how
  `scrape.go` works today for WeebCentral (which becomes the first adapter —
  a refactor, not a rewrite).
- Image URLs returned by `Pages` still go through the existing `/img`
  proxy and its dynamic host-learning, unchanged.

## 6. Database

### 6.1 Why a database at all

Merging is impossible to do well statelessly:

1. **Identity mappings are facts to remember.** "WeebCentral series A is
   MangaDot series B" is discovered once and reused forever.
2. **Duplicate decisions are user state.** Prefer/ignore choices per series
   and per chapter need a home.
3. **Gap detection needs both chapter lists side by side, comparable.**
   Fetching every source live on every page view is slow, doubles upstream
   load, and collapses when one source is down.

### 6.2 Choice: SQLite, metadata-only, lazy

- **SQLite**, one file, WAL mode, on a **Railway volume** mounted at `/data`,
  path from env `WEEB_DB_PATH=/data/weeb.db`.
- Driver: `modernc.org/sqlite` (pure Go) — keeps the distroless,
  single static binary build; no cgo, no extra service. This matters
  because the Railway plan is already at its service limit; Postgres would
  need a new service we don't have room for. If the app ever runs
  multi-instance, this choice is revisited then, not now.
- **Metadata only.** No page images, no cover binaries (cover *URLs* only).
  Expected size: tens of MB for a personally-used catalog.
- Backup = copy the one file. A nightly `VACUUM INTO` snapshot kept on the
  same volume is enough for a personal deployment.

### 6.3 Schema

```sql
CREATE TABLE sources (
    id          TEXT PRIMARY KEY,          -- 'weebcentral'
    name        TEXT NOT NULL,
    base_url    TEXT NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 1,
    priority    INTEGER NOT NULL           -- default preference order
);

-- The canonical (merged) series. IDs are ours, stable forever.
CREATE TABLE series (
    id            TEXT PRIMARY KEY,        -- ULID, generated by us
    display_title TEXT NOT NULL,           -- title from the preferred source
    author        TEXT, artist TEXT,
    year          INTEGER,
    status        TEXT, kind TEXT,
    description   TEXT,
    cover_url     TEXT,
    anilist_id    INTEGER,                 -- §7.3 bridge IDs, nullable
    mangaupdates_id TEXT,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

-- Every known title variant of a canonical series, from every source
-- and from the metadata bridge. Search indexes THIS table.
CREATE TABLE series_aliases (
    series_id   TEXT NOT NULL REFERENCES series(id),
    alias       TEXT NOT NULL,             -- as written, for display
    alias_norm  TEXT NOT NULL,             -- normalized (§7.2), for matching
    kind        TEXT NOT NULL,             -- english | romaji | native | synonym
    origin      TEXT NOT NULL,             -- source id or 'anilist' / 'manual'
    PRIMARY KEY (series_id, alias_norm)
);
CREATE INDEX idx_alias_norm ON series_aliases(alias_norm);

-- One row per (source, that source's copy of a series).
CREATE TABLE source_series (
    id               TEXT PRIMARY KEY,     -- ULID
    source_id        TEXT NOT NULL REFERENCES sources(id),
    source_series_id TEXT NOT NULL,        -- opaque native ID
    url              TEXT,
    title_raw        TEXT, author_raw TEXT, year INTEGER,
    series_id        TEXT REFERENCES series(id),  -- NULL = not yet matched
    match_state      TEXT NOT NULL,        -- auto | manual | unmatched | rejected
    match_score      REAL,                 -- score that produced the match
    last_synced_at   INTEGER,
    UNIQUE (source_id, source_series_id)
);

-- Canonical chapter: one per (series, merged chapter identity).
CREATE TABLE chapters (
    id          TEXT PRIMARY KEY,          -- ULID
    series_id   TEXT NOT NULL REFERENCES series(id),
    number      REAL,                      -- 12.5; NULL if unparseable
    number_key  TEXT NOT NULL,             -- normalized merge key (§8.1)
    volume      INTEGER,
    title       TEXT,                      -- from preferred variant
    sort_key    REAL NOT NULL,             -- ordering independent of number
    UNIQUE (series_id, number_key)
);

-- One row per source's version ("variant") of a canonical chapter.
CREATE TABLE chapter_variants (
    id                TEXT PRIMARY KEY,
    chapter_id        TEXT NOT NULL REFERENCES chapters(id),
    source_id         TEXT NOT NULL REFERENCES sources(id),
    source_chapter_id TEXT NOT NULL,       -- opaque native ID
    source_series_id  TEXT NOT NULL,
    label_raw         TEXT,
    page_count        INTEGER,
    published_at      INTEGER,
    last_synced_at    INTEGER,
    UNIQUE (source_id, source_chapter_id)
);
CREATE INDEX idx_variant_chapter ON chapter_variants(chapter_id);

-- Duplicate policy, series level (§9). Absence of a row = global default.
CREATE TABLE series_source_policy (
    series_id TEXT NOT NULL REFERENCES series(id),
    source_id TEXT NOT NULL REFERENCES sources(id),
    mode      TEXT NOT NULL,  -- prefer | fill | ignore
    PRIMARY KEY (series_id, source_id)
);

-- Duplicate policy, chapter level: an explicit winning variant.
CREATE TABLE chapter_choice (
    chapter_id TEXT PRIMARY KEY REFERENCES chapters(id),
    variant_id TEXT NOT NULL REFERENCES chapter_variants(id)
);

-- Matcher work queue + negative memory (§7.5).
CREATE TABLE match_candidates (
    id              TEXT PRIMARY KEY,
    source_series_a TEXT NOT NULL,         -- source_series.id
    source_series_b TEXT NOT NULL,
    score           REAL NOT NULL,
    breakdown       TEXT,                  -- JSON: per-signal scores
    state           TEXT NOT NULL,         -- pending | accepted | rejected
    created_at      INTEGER NOT NULL,
    decided_at      INTEGER,
    UNIQUE (source_series_a, source_series_b)
);

-- Freshness bookkeeping for lazy sync (§6.4).
CREATE TABLE sync_state (
    entity      TEXT NOT NULL,             -- 'series' | 'chapters' | 'hot' | 'latest'
    entity_id   TEXT NOT NULL,             -- canonical or source id, per entity
    fetched_at  INTEGER NOT NULL,
    last_error  TEXT,
    PRIMARY KEY (entity, entity_id)
);
```

### 6.4 Sync model: lazy, TTL'd, fail-soft

There is no crawler. Data enters the DB when someone asks for it:

1. Request arrives → read DB.
2. If the needed entity is missing or older than its TTL, fetch from the
   relevant adapters, run ingest/match, upsert, then serve. The first
   request pays the fetch cost; everyone after reads the DB.
3. TTLs (initial values, tunable): series detail **24 h**, chapter list
   **6 h**, hot/latest lists **30 min**. Reader page lists are fetched
   live per chapter open (they are cheap and must never be stale-wrong),
   then the variant's `page_count` is back-filled.
4. **Fail-soft:** if a refresh fails, serve the stale DB copy and record
   `sync_state.last_error`. A source being down must never take a merged
   series page down with it — the other sources' data is already stored.
5. A tiny in-process refresher re-fetches hot/latest on the list TTL so the
   home page is usually a pure DB read. No external scheduler, no cron
   service.

## 7. Series identity resolution

**The problem.** The same work appears under different titles on different
sources — English on one ("Attack on Titan"), romaji on another
("Shingeki no Kyojin"), native Japanese (進撃の巨人) or a synonym
("Demon Slayer" vs "Kimetsu no Yaiba") on a third. Title-string equality
therefore *cannot* be the identity test. Identity is established from
**several independent signals**, titles being only one.

### 7.1 Canonical identity, not title identity

A canonical `series` row is an abstract work. Titles are *attributes* of
it, stored in `series_aliases`. Two source copies are "the same series"
when the evidence says so — never because two strings happened to match,
and a title mismatch alone never blocks a merge when the other evidence
is strong.

### 7.2 Title normalization

Before any comparison, titles pass through one shared normalizer:

- Unicode-fold + lowercase; strip punctuation, brackets, and edition
  noise ("(Official)", "[Colored]", "- Digital Colored Comics", …).
- Collapse whitespace; drop a leading article ("the", "a").
- Romaji canonicalization: long vowels folded (`ō`→`o`, `ou`→`o`,
  `uu`→`u`), `wo`→`o` particle variant, `dzu`/`zu`, `ji`/`zi` variants —
  so "Shingeki no Kyojin" written three ways still normalizes to one key.
- Native-script titles are kept as their own alias kind; they match only
  exactly (post-normalization), never fuzzily against romaji.

### 7.3 The alias bridge: external metadata IDs

The strongest resolver of the romaji/English split is to stop guessing
and look the work up in a metadata database that already cross-references
all its titles:

- **AniList API** (GraphQL, no key required for public queries): a Media
  entry carries `title.romaji`, `title.english`, `title.native`, and
  `synonyms[]`, plus author/staff, year, and cover. Querying it with
  *either* source's title returns the *same* AniList ID and the full
  title set.
- **MangaUpdates API** is the fallback bridge (deep synonym coverage).

Flow: when a source series is ingested unmatched, query the bridge with
its title and each alt title. If a bridge entry is found, store
`anilist_id` on the canonical candidate and import **all** of its titles
into `series_aliases`. From then on, any source copy whose title matches
*any* alias — romaji, English, native, synonym — resolves to the same
canonical series. The bridge is an enrichment step, not a runtime
dependency: if it's unreachable, matching falls back to §7.4 signals and
the confirm queue. All bridge results are cached in the DB permanently;
each canonical series pays this lookup at most once.

### 7.4 Matching signals and score

Candidate generation: for an unmatched source series, search other
sources by each alias + by author, and take bridge co-members. Each
candidate pair is scored:

| Signal | Points | Notes |
|---|---|---|
| Any-alias exact match (normalized) | +50 | either direction, any kind |
| Bridge ID equal (AniList/MU) | +60 | effectively decisive |
| Author match (normalized) | +20 | artist +10 more |
| Year equal (±1) | +10 | both known |
| Chapter-number set overlap (Jaccard ≥ 0.7) | +20 | sets, not counts |
| Latest chapter number within ±2 | +10 | |
| Cover similarity (perceptual hash, §7.6) | +15 | editions differ → low weight |
| Kind equal | +5 | |

Thresholds (deliberately conservative — a wrong merge is far worse than
a missed one):

- **≥ 80:** auto-merge (`match_state = auto`).
- **40–79, with an author match:** `match_candidates` row, `pending` —
  a human confirms once. (Implementation note, 2026-10-26: at ingest
  time chapter sets are usually unfetched, so metadata-only signals cap
  at 45; the band starts at 40 and requires the author signal so that
  year+kind coincidences alone never queue junk.)
- **< 40:** not the same series; no row kept.

### 7.5 Confirm queue and negative memory

- Pending candidates surface in a small admin view (§10/§11): both
  covers, both title sets, author/year, score breakdown. One tap:
  **Merge** or **Not the same**.
- Both decisions are permanent. Rejection writes the pair with
  `state = rejected` so the matcher never re-suggests it; acceptance
  merges and **learns**: every title from both copies enters
  `series_aliases`, so future sources resolve instantly.
- Manual merges are also possible from any series page ("this is the
  same as…"), for cases the matcher never proposed.

### 7.6 Cover perceptual hash (optional signal)

Same cover art is strong evidence even across languages. A small dHash
over the cover image (via the existing `/img` proxy fetch) gives a
Hamming distance; near-zero distance adds points. Covers differ between
editions/colored versions, so this signal can only *add* confidence,
never veto.

### 7.7 Worked example

1. WeebCentral has "Attack on Titan" (no alt titles exposed).
2. MangaDot has "Shingeki no Kyojin", author "Isayama Hajime", 2013.
3. Ingest of the MangaDot copy: no alias match yet → bridge lookup for
   "Shingeki no Kyojin" returns AniList #16498 with titles
   {Shingeki no Kyojin, Attack on Titan, 進撃の巨人} → all imported as
   aliases → the WeebCentral copy's title now exact-matches an alias
   (+50), author matches after normalization (+20), year matches (+10)
   → score 80 → auto-merge. Both sources' chapters now union under one
   canonical series, and searching either title finds it.

## 8. Chapter merging

### 8.1 Merge key

Chapter identity within a series = `number_key`:

- Parse the number from the label ("Chapter 12.5", "Ch. 12", "Episode 12")
  → canonical decimal key (`12.5`). Volume-qualified labels normalize to
  the absolute number when the source also provides one; otherwise the
  volume becomes part of the key (`v2:7`) so volume-restart numbering
  doesn't collide.
- Extras/specials/oneshots get keys in a reserved range via label class
  (`extra:…`, `special:…`, `oneshot`) so they sort after numbered
  chapters instead of colliding with them.
- Unparseable labels fall back to a key from (title_norm, published date)
  and are treated as source-specific until a human links them.

### 8.2 Union, variants, and the fail-open rule

- The canonical chapter list is the **union** of all sources' chapters.
  A chapter present in exactly one source appears once, badged with that
  source — this is the gap-filling case.
- A chapter present in several sources is **one** canonical chapter with
  several `chapter_variants`. The list shows it once; the variants are a
  reader-level choice (§9), not list clutter.
- **Fail-open:** when two chapters *might* be the same but evidence is
  weak (numbers equal but titles/dates disagree wildly, split chapters
  like 12a/12b vs a combined 12), they stay as separate canonical
  chapters rather than being force-merged. Showing a possible duplicate
  is recoverable; hiding a distinct chapter inside a wrong merge is not.
  A human can link them later from the chapter list (stored as a manual
  variant grouping).

### 8.3 Ordering

`sort_key` is assigned at ingest from (volume, number, class) so merged
lists interleave sources correctly even when one source's numbering is
offset. Prev/next navigation in the reader operates on the **canonical**
list, then resolves to the chosen variant — crossing a source boundary
mid-series (ch. 40 from A, ch. 41 only in B) just works.

## 9. Duplicate policy

Three layers, most specific wins. This is the direct implementation of
"add missing ones; ignore or choose for duplicates — including per chapter."

### 9.1 Layer 1 — global default

- Sources have a priority order (`sources.priority`): WeebCentral first,
  MangaDot second, future sources after.
- Default behavior: the reader opens the **highest-priority variant** of
  a chapter; lower-priority sources **fill gaps only**. Series display
  metadata (title, cover, description) comes from the highest-priority
  source copy.

### 9.2 Layer 2 — per-series policy

For any (series, source) pair, the user can set:

- `prefer` — this source wins for this series (its variants open by
  default, its metadata displays).
- `fill` — the global default for that pair.
- `ignore` — this source is invisible for this series: its unique
  chapters do **not** appear and its variants are not offered. (For when
  a source's copy is a different translation group, a censored edition,
  or just noise the user doesn't want.)

Set from the series page ("Sources" section listing each source copy,
its chapter count, and its mode). Stored in `series_source_policy`.

### 9.3 Layer 3 — per-chapter choice

- On any chapter, the user can pick a specific variant ("read the
  MangaDot version of ch. 12"). Stored in `chapter_choice`; beats every
  other layer forever, until changed.
- The reader always shows a **variant switcher** (source name + page
  count per variant), because the per-chapter reasons are practical:
  one version has broken pages, better scans, or a translation the user
  prefers. Switching variants keeps the canonical chapter (and reading
  progress) — only the page source changes.

### 9.4 Precedence summary

```
chapter_choice  >  series_source_policy(prefer/ignore)  >  global priority
ignore (series level) removes a source from that series entirely,
including from the variant switcher, until set back to fill/prefer.
```

## 10. API changes

Design rule: **existing routes keep their shapes**; merging arrives as
additive fields so the current Vue app and Mihon extension keep working
through the transition. IDs in existing routes become **canonical** IDs.

| Route | Change |
|---|---|
| `GET /api/hot`, `/api/latest/{page}`, `/api/browse` | Served from DB (refreshed per TTL). Items gain `sources: ["weebcentral","mangadot"]` (which sources carry it). |
| `GET /api/search?q=` | Searches `series_aliases` — romaji, English, native, and synonym queries all hit the same canonical series. Response includes `matched_alias` when the hit came via a non-display title ("also known as …"). |
| `GET /api/series/{canonical_id}` | Gains `aliases[]`, `sources[]` (per-copy: source id, native id, chapter count, policy mode), and chapters become merged: each chapter gains `variants[]` and `origin` (`primary` / `fill`). |
| `GET /api/chapter/{variant_id}` | Reader endpoint is addressed by **variant** (a specific source's version). Response keeps today's shape (`pages`, `prev_id`, `next_id`) — but prev/next are canonical neighbors resolved to their chosen variants, plus a `variants[]` list for the switcher. |
| `GET /api/matches/pending` | New: confirm queue (§7.5) with score breakdowns. |
| `POST /api/matches/{id}/accept` · `/reject` | New: record the decision permanently. |
| `PUT /api/series/{id}/source-policy` | New: set per-series mode (`prefer`/`fill`/`ignore`) for one source. |
| `PUT /api/chapters/{id}/choice` | New: set/clear a per-chapter winning variant. |
| `POST /api/series/{id}/link` | New: manual merge — point a source copy at this canonical series. |

User library/bookmarks/progress in the frontend are keyed by series ID;
canonical IDs are new, so a one-time client migration maps stored
WeebCentral IDs → canonical IDs via `source_series` (the backend exposes
`GET /api/resolve?source=weebcentral&id=…` for exactly this).

## 11. Frontend changes

- **Series page:** title block shows display title + "also known as"
  aliases; a **Sources** section (per-source chapter counts, policy
  control); chapter rows show a source badge when a chapter is fill-only
  or multi-variant.
- **Reader:** variant switcher in the chapter controls (source name,
  page count); switching preserves scroll/page position by page index
  where page counts allow.
- **Search:** results note the matched alias for non-display-title hits.
- **Matches page** (simple, admin-only in practice): pending candidate
  pairs side by side with Accept / Not-the-same.
- Everything else — library, continue reading, recommendations — works
  unchanged on canonical IDs. The minimal Nordic design is untouched;
  badges and the switcher are the only new visual elements.

## 12. Mihon extension impact

Good news: merging makes the extension *simpler* conceptually — the
" WeebClone" source in Mihon presents one merged catalog instead of one
site's. Canonical series/chapter IDs are stable, and chapter lists the
extension fetches are already unioned server-side. Per-chapter variant
choice inside Mihon is limited to the server-side policy (Mihon's
extension API has no variant concept), which is acceptable: policies
set in the web UI apply to the extension automatically. An extension
rebuild (v7) is needed only for the ID migration in §10; until then the
resolve endpoint lets the old build keep working against WeebCentral-only
data because WeebCentral copies map 1:1 to canonical series in Phase 1.

## 13. Deployment

- Same Railway service, same container. Add a **volume** mounted at
  `/data`; env `WEEB_DB_PATH=/data/weeb.db`. No new service (plan limit).
- Dockerfile: binary gains the pure-Go SQLite driver — still one static
  binary, still distroless.
- Rollout safety: the DB file is additive. If the merged build misbehaves,
  redeploying the previous image restores today's stateless behavior;
  the DB can be deleted and re-lazily-built at any time (it is a cache
  with memory, not a source of truth — the upstreams are).

## 14. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Wrong auto-merge corrupts a series' chapter list | Conservative thresholds (§7.4); fail-open at chapter level (§8.2); every merge is reversible (mappings are rows, not destructive edits) and manual splits are supported by deleting a `source_series.series_id` link. |
| Source HTML changes break an adapter | Adapters are isolated per source; a broken adapter degrades to its last-synced DB data instead of erroring pages (§6.4). |
| Upstream rate-limiting from sync traffic | Lazy sync + TTLs bound fetch volume to what is actually read; the refresher touches only hot/latest. |
| Bridge (AniList) downtime or rate limits | Bridge is enrichment-only, cached forever per series; matching proceeds on other signals + queue. |
| DB file corruption on the volume | WAL mode + nightly snapshot (§6.2); worst case, delete and rebuild lazily. |
| Chapter numbering schemes differ wildly (volume restarts, splits) | `number_key` classes (§8.1) + fail-open; no forced merges. |

## 15. Phased plan

**Phase 0 — this document.** Decisions in §16 settled before code.

**Phase 1 — Storage + interface, no visible change.**
Refactor `scrape.go` into the WeebCentral adapter behind the `Source`
interface; add SQLite layer with the §6.3 schema; serve existing API
from the DB with lazy sync. Aliases table seeded from WeebCentral data
alone. *Acceptance:* web UI and Mihon behave identically; killing
upstream access still serves previously-viewed series from DB.

**Phase 2 — Second source.**
MangaDot adapter (the only other source verified reachable, 2026-10-12)
+ candidate generation, scoring, confirm queue API. Merging visible in
API responses; UI still shows single-source presentation.
*Note:* Kagane/Comix adapters are *not* in this phase — both returned
Cloudflare 403s from every network we control; they join only if a
working fetch path appears. *Acceptance:* a series carried by both
sources shows one canonical entry; a MangaDot-only series appears in
search; pending matches are reviewable.

**Phase 3 — Merge UI + policies.**
Chapter union in the series page, source badges, reader variant
switcher, per-series policy control, per-chapter choice, Matches page.
*Acceptance:* a gap chapter from MangaDot reads end-to-end; ignoring a
source for a series hides exactly its contributions.

**Phase 4 — Bridge enrichment + extras.**
AniList/MangaUpdates bridge (§7.3), cover dHash signal (§7.6), Mihon
extension v7 with ID migration. *Acceptance:* a romaji-only source copy
auto-merges with its English-titled counterpart in the §7.7 scenario.

## 16. Open decisions (owner: Rooks)

1. **Second source confirmation:** MangaDot first (only verified
   reachable) — or is there another source you want prioritized despite
   the Cloudflare problem?
2. **Auto-merge appetite:** thresholds as proposed (≥80 auto, 50–79
   human) — or human-confirm *everything* for the first weeks?
3. **Default priority order** if a third source joins later.
4. **TTLs:** 24 h / 6 h / 30 min as proposed, or fresher chapter lists
   (more upstream traffic)?

---

## Addendum 2026-11-04 — MangaPill (source #3, priority 2)

Added at Rooks's request for a Turnstile-free source from
theindex.moe's manga library, merged under the standing rule
(duplicates → user choice, missing → added). Candidates probed from
the sandbox: MangaDex's API bot-walls browser UAs (POWBlock) and its
English feed is hollow for flagship titles (JJK 5 external-only
chapters, Naruto 34, Solo Leveling 0); MangaHub serves a CF challenge
page; Kagane/Comix were already CF-blocked in 2026-10 probes.

**MangaPill** (mangapill.com, adapter `backend/mangapill.go`) is
plain server-rendered HTML — search, series page (metadata + full
chapter list) and chapter page (pages as `js-page` data-src) with no
Turnstile, no JS challenge, no account. Priorities are now
WeebCentral 1, **MangaPill 2** (promoted over Toonkotsu because it
can serve pages), Toonkotsu 3, MangaDot stub 4.

Quirks: images live on cdn.readdetectiveconan.com, which 403s
without `Referer: https://mangapill.com/` — the /img proxy sets it
for that host. Series pages have no author/alt titles, so matching
leans on exact title + year/kind/tags; romaji-only listings can sit
as separate canonicals until a bridge/review merges them.

Verified live 2026-11-04 (deployment 3a1b9c16): JJK union 286
chapters (WC 272 / MP 302 / TK 311 variant rows), JJK ch. 1 reads
58 pages via the MangaPill variant, /img serves MP pages at 200.

---

## Addendum 2026-11-04 (later) — Toonkotsu REMOVED; backend modularized

**Toonkotsu is removed entirely** (Rooks's call). Motive: the
per-series "ignore" policy never applied to prev/next chapter
navigation, so a Toonkotsu-only filler chapter (e.g. a 60.5 sitting
between 60 and 61) hijacked the Next button and landed the reader on
a captcha-walled link-out page. The adapter, its tests and its
registration are deleted; priorities are now WeebCentral 1,
MangaPill 2, MangaDot stub 3.

Removal is completed by a **boot-time prune**
(`Store.PruneUnregisteredSources`, run in main after registration):
sources not in the registered ∪ env-disabled set lose their chapter
variants, source-series copies, policies and source row, and
canonical chapters left with no variant and canonical series left
with no copy are deleted. That is what actually evicts a removed
source's already-ingested chapters from lists and navigation;
deleting the adapter alone would have left them behind. Verified on
a seeded DB (9 TK-only JJK chapters incl. 34.5/129.1/132.1/168.1/
262.5 deleted) and in production (JJK union 286 → 277 chapters,
deployment 1e9cfa82). The imgproxy keep the toonkotsu.com allowlist
entry as legacy: canonical covers stored from TK still point there.

**Backend modularized** the same day (Rooks's request: a mainstream
pattern, minimal change, verified per step). The flat `package main`
(~4,600 lines) is now a modular monolith — one binary, one deploy,
packages under `backend/internal/` along the existing seams:

- `internal/source` — the Source contract (types, interfaces, registry)
- `internal/sources/weebcentral|mangapill|mangadot` — the adapters
  (clients/callbacks injected via constructors)
- `internal/store` — the SQLite repository (methods exported; the
  `store` global is gone from its consumers' perspective — they hold
  a `*store.Store`)
- `internal/merge` — the merge engine + AniList bridge as an
  `Engine` built from (store, http client)
- `internal/imgproxy` — the image proxy as a `Proxy` built from a client
- `internal/httpapi` — routes + service layer as a `Server` built
  from (store, engine, weebcentral, img handler)
- `internal/textutil` — shared primitives that two packages need
  identically (title normalization, chapter keys, HTML unescape)

package main is wiring plus thin shims that keep its own tests on
the original names. Each step landed only with `go build` + full
`go test` + the fresh-DB smoke script (`scripts/smoke.py`) green;
final deployment ef24bb38 verified live with numbers identical to
the pre-refactor build.

## Addendum (2026-11-04): AniList bridge pass in counterpart discovery + MAL sync groundwork

Problem: series whose filler listing uses a different title (classically
romaji on MangaPill, whose pages carry no author/alt titles) never
linked, so the series showed WeebCentral only — about half the hot
list. Fix in `discoverCounterparts`: after the title-filtered pass,
sources still missing trigger ONE canonical-level AniList bridge
(`bridgeCanonical`, gated monthly per canonical, seeded with the
canonical title + aliases and its chapter count). Bridge titles are
persisted as aliases, then the missing sources are retried searching
by those titles. Verified live: My Dress-Up Darling and Frieren
gained MangaPill (romaji aliases "Sono Bisque Doll wa Koi wo Suru",
"Sousou no Frieren").

Bridge candidate selection (`pickBridge`) hardened after two live
traps: AniList search now returns up to 5 candidates; a candidate
must share a known title; NOVEL-format entries lose while any
non-novel match exists (The Dangers in My Heart's novel adaptation
was picked first); with a substantial local chapter count,
candidates whose known chapter count is a small fraction of it are
dropped (Smoking Behind the Supermarket's one-shot prequel
"…Hanashi" vs the serialized "…Futari"). Already-mis-bridged
canonicals heal on later cycles: the canonical bridge re-runs
monthly and overwrites anilist/mal ids.

The bridge query now also fetches `idMal`; canonicals persist it in
the new `series.mal_id` column (migration in store.Open), exposed as
`mal_id`/`anilist_id` in the series detail payload. This is the join
key for the proposed MyAnimeList library sync (MAL API v2, OAuth2 +
PKCE-plain, PATCH /manga/{id}/my_list_status) — design pending the
owner's scope decision.

## Addendum (2026-11-04): MyAnimeList library sync v1

Built (deployment 697cd74c): `internal/mal` holds OAuth2
(authorization code + PKCE plain — MAL supports no S256; client
secret required, so the exchange is server-side) with tokens in the
new `oauth_tokens` table; routes /api/mal/{status,login,callback,
unlink,list,update,resolve}. The frontend sync engine
(frontend/src/mal.js, UI in Library.vue) reconciles the localStorage
library with the MAL manga list: max progress wins in both
directions (never lowered), local-only series are created on MAL
(reading / plan_to_read), tracker-ahead progress pulls back into
read marks + the resume pointer, MAL-only series import into the
local library via the mal_id reverse map, and nothing is deleted on
either side. Series without a mal_id are skipped and counted in the
sync report. Activation needs the owner to register a MAL API app
(redirect https://cloned.up.railway.app/api/mal/callback) and set
MAL_CLIENT_ID / MAL_CLIENT_SECRET on the Railway service; until
then /api/mal/status reports configured:false and the Library shows
a "not configured" note.

Title-fallback addendum (same day): MAL->app imports no longer rely
on pre-stamped ids alone. /api/mal/resolve-titles takes each
unresolved entry's MAL title set (main + alternative_titles en/ja/
synonyms — the list endpoint now requests that field) and matches it
against the catalog: DB alias search first, then live source search
+ ingest, then a forced AniList bridge (Engine.Bridge). A match is
accepted ONLY when the candidate's mal_id equals the entry's —
titles find, the id proves. Live run over the owner's list: 56 of 72
id-unknown entries verified and stamped (16 remain: mostly titles
the sources don't carry, webtoons, and long light-novel-adaptation
names; they retry every sync). The sync strip UI was also rebuilt to
the Editorial band design (hairline rules, live step text, named
error line) at the owner's request.
