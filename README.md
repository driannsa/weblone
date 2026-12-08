# weebclone

A single-user manga reader that merges multiple upstream sources
into one canonical catalog.

- **Backend: Go** (`backend/`) — modular monolith: source adapters
  (`internal/sources/`), a merge engine (`internal/merge/`), a
  SQLite metadata store (`internal/store/`), an image proxy
  (`internal/imgproxy/`), and the HTTP layer (`internal/httpapi/`).
- **Frontend: Vue 3 + Vite, built with bun** (`frontend/`).
- **Extension: Mihon** (`extension/`) — a Mihon/Tachiyomi
  extension that reads from this backend.

## Sources and the merge rule

WeebCentral (priority 1) is the **base** source. MangaPill
(priority 2) only **fills** what WeebCentral lacks. MangaDot
(priority 3) is a stub pending recon. When sources duplicate a
series or chapter, the user-facing policy decides — the merge
never silently picks a winner:

- chapters merge by exact chapter key, never fuzzily;
- per-series source policies (`prefer` / `fill` / `ignore`) and
  per-chapter variant choices override the global priority;
- uncertain series matches go to a human confirm queue
  (`/matches`), never an automatic merge.

Design: `docs/MERGE-SOURCE-DESIGN.md`.

**Advanced mode:** source attribution (which source each chapter
came from, per-series policies, the merge debug surface) is
hidden by default — the merge is meant to be invisible. Turn it
on with the "Source attribution" toggle in the sidebar, or for
one session by appending `?advanced=1` to the site URL.

## MyAnimeList sync — per-account

Anyone who uses the site can log in with their own MyAnimeList
account and sync their own library (owner's final position,
2026-12-08: "community for community"). Links are **per-account**:
tokens are stored keyed by MAL account, and every sync route acts
only on the session account's own link. The hard invariant: no
user can ever access another user's MAL library or tokens —
covered by a dedicated isolation test
(`backend/internal/mal/isolation_test.go`).

## API

The contract is `backend/internal/httpapi/openapi.yaml`
(OpenAPI 3.1), served at `/api/openapi.yaml` with a small index
at `/api/docs`. Summary:

| Endpoint | Description |
|---|---|
| `GET /api/hot?sort=` | Hot series (`weekly_views`, `monthly_views`, `total_views`) |
| `GET /api/latest/{page}` | Latest chapter updates |
| `GET /api/search?q=` | Search (DB first, live sources on a miss) |
| `GET /api/browse?...` | Filtered browse (genres, sorts, statuses, types) |
| `GET /api/genres` | Filter vocabularies |
| `GET /api/series/{id}` | Series detail + merged chapter list |
| `GET /api/chapter/{id}` | Page images + prev/next nav |
| `GET /api/resolve?source=&id=` | Source-native id → canonical id |
| `GET /img?u=&w=` | Image proxy (`w` = downscale width px) |
| `GET /api/matches/pending`, `POST /api/matches/{id}/accept\|reject` | Merge confirm queue (MAL session) |
| `PUT /api/series/{id}/source-policy`, `PUT /api/chapters/{id}/choice` | Duplicate policies (MAL session) |
| `POST /api/series/{id}/link` | Manual source link (MAL session) |
| `GET /api/mal/status`, `GET /api/mal/login`, `GET /api/mal/callback`, `POST /api/mal/logout`, `POST /api/mal/unlink`, `GET /api/mal/list`, `POST /api/mal/update`, `POST /api/mal/resolve`, `POST /api/mal/resolve-titles` | MAL sync (per-account) |
| `GET /healthz`, `GET /readyz` | Liveness / readiness probes |
| `GET /api/version` | Build version, commit, build date |
| `GET /metrics` | Prometheus metrics (only when `WEEB_METRICS_TOKEN` is set) |

## Run locally

```sh
cd frontend && bun install && bun run build   # build the SPA once
cd ../backend && go run .                      # serves on :8078
```

Configuration is by environment variable; see `.env.example` for
the full table. `go run . --check-config` validates the
environment and exits; `--version` prints the build version.

Subcommands: `--backup-now` (snapshot the DB, §4.2 of the plan),
`--migrate-only`, `--migrate-dry-run`.

## Deploy (Railway)

Add a volume mounted at `/data`, set `WEEB_DB_PATH=/data/weeb.db`
and the secrets from `docs/SECRETS.md`. The catalog DB is a
rebuildable cache, except per-series policies, chapter choices,
match candidates and users' MAL tokens, which are precious:
back them up
(`docs/OPERATIONS.md`).

Operations: `docs/OPERATIONS.md` · Runbook: `docs/RUNBOOK.md` ·
Secrets: `docs/SECRETS.md` · Scaling limits: `docs/SCALING.md` ·
Legal posture: `docs/LEGAL.md` · Contributing: `CONTRIBUTING.md` ·
Security policy: `SECURITY.md`.
