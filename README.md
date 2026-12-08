# weeb-clone v2

Manga reader cloning weebcentral.com — rebuilt from scratch:

- **Backend: Go** (`backend/`) — scrapes weebcentral's htmx fragments, serves JSON.
  Image proxy with byte-capped LRU cache, singleflight fetch dedup, and
  on-the-fly downscale (`?w=`) via Lanczos → JPEG. Immutable cache headers.
- **Frontend: Vue 3 + Vite, built with bun** (`frontend/`) — Swiss/Bauhaus skin.

## API

| Endpoint | Description |
|---|---|
| `GET /api/hot?sort=` | Hot series (`weekly_views`, `monthly_views`, `total_views`) |
| `GET /api/latest/{page}` | Latest chapter updates |
| `GET /api/search?q=` | Quick text search |
| `GET /api/browse?text=&tag=&sort=&order=` | Filtered browse (32 genres, 6 sorts) |
| `GET /api/genres` | Genre + sort lists |
| `GET /api/series/{id}` | Detail + full chapter list |
| `GET /api/chapter/{id}` | Page images + prev/next nav |
| `GET /img?u=&w=` | Image proxy (`w` = downscale width px) |

Run locally: `go run ./backend` (serves `./frontend/dist`, build it first with `bun run build`).

## Merge sources

Multiple upstream sources merge into one canonical catalog, backed by a
SQLite metadata DB (design: `docs/MERGE-SOURCE-DESIGN.md`).

- Sources are adapters behind one Go interface (`backend/source.go`):
  WeebCentral (priority 1), Toonkotsu (priority 2, metadata-only —
  its chapter pages are gated behind a human check, so merged
  chapters read through a readable variant and Toonkotsu-only
  chapters link out), MangaDot (priority 3, stub).
- The DB stores metadata only (series, aliases, chapter index, source
  mappings, duplicate policies, match candidates). Page images are never
  stored — they still flow through `/img` from the original source.
- Series identity is resolved by alias matching + a scoring engine +
  an AniList bridge (romaji/English/native title sets), with a human
  confirm queue at `/matches` for uncertain pairs.
- Chapter lists are the union of all sources; duplicates resolve by
  policy: global priority → per-series prefer/fill/ignore → per-chapter
  variant choice (reader source switcher).

New endpoints: `GET /api/matches/pending`, `POST /api/matches/{id}/accept|reject`,
`PUT /api/series/{id}/source-policy`, `PUT /api/chapters/{id}/choice`,
`GET /api/resolve?source=&id=`. Existing endpoints keep their shapes;
series/chapter ids are now canonical (source-native ids still resolve).

Env: `WEEB_DB_PATH` (default `./weeb.db`; production: `/data/weeb.db`),
`WEEB_NO_BRIDGE=1` disables the AniList bridge.

**Deploy (Railway):** add a volume mounted at `/data` to the existing
service and set `WEEB_DB_PATH=/data/weeb.db`. The DB rebuilds lazily if
lost — it is a cache with memory, not a source of truth.
