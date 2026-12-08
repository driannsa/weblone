# Operations

How to run, back up, restore, and debug the weebclone service.

## Per-account MAL and cross-account isolation

Anyone may log in with their own MyAnimeList account and sync
their own library (owner's final position 2026-12-08: per-account
MAL stands; no owner gate). Links are per-account: `oauth_tokens`
is keyed by MAL account, sessions name exactly one account, and
every gated route resolves the caller through that session and
acts on that account's link only.

**Hard invariant:** no user can ever access another user's MAL
library or tokens. This is enforced structurally (there is no
route that takes an account parameter; the account always comes
from the signed session) and proven by
`backend/internal/mal/isolation_test.go`.

## Health and readiness

- `GET /healthz` — process liveness; always 200 once listening.
- `GET /readyz` — 200 only when the store answers a ping, at
  least one source is registered, and the `sources` table has
  been seeded. The JSON body names each check. A circuit-broken
  upstream source does **not** fail readiness (fail-soft: it just
  contributes nothing).
- Railway's healthcheck is wired to `/readyz` via `railway.toml`.

## Logs

Structured logs (`log/slog`). `WEEB_LOG_FORMAT=json` in
production, text otherwise. Every HTTP request logs one line with
`request_id`, `method`, `path`, `route`, `status`, `bytes`,
`duration_ms`; the same id is returned in the `X-Request-ID`
header and in error bodies (`{"error", "request_id"}`), so a
user-visible failure can be traced with one grep:

```sh
grep 'request_id=req-0123abcd' app.log
```

Never logged: session secrets, MAL tokens, cookies, or full
image-proxy URLs (the proxy logs hosts only, via upstream errors).

## Backups and restore (§4.2)

The catalog DB is a rebuildable cache **except** per-series
policies, chapter choices, match candidates, and users' MAL tokens. Back it up daily:

```sh
weebclone --backup-now
```

This writes `weeb-<UTC timestamp>.db.gz` into `WEEB_BACKUP_DIR`
(default `./backups`, production `/data/backups`) using SQLite's
online-safe `VACUUM INTO`, prunes to the newest 30 snapshots, and
— when `WEEB_BACKUP_UPLOAD_CMD` is set — runs that shell command
with the snapshot path appended to push it to object storage
(e.g. `rclone copyto - remote:weebclone-backups`). Schedule it
with Railway cron or a systemd timer; the app does not schedule
its own backups.

**Restore rehearsal** (do this on staging/scratch, never first on
prod):

```sh
gunzip -c weeb-2026-01-01-000000.db.gz > /tmp/restore.db
WEEB_DB_PATH=/tmp/restore.db weebclone --migrate-only
WEEB_DB_PATH=/tmp/restore.db PORT=8079 weebclone &
curl localhost:8079/readyz   # expect 200
curl localhost:8079/api/search?q=naruto
```

A restore is only "done" when `/readyz` is 200 and a test
account's MAL status shows linked after login.

**Rehearsal record:** 2026-12-08, local scratch DB (no
production data): server ran on the scratch DB (`/readyz`
ready), `--backup-now` wrote a gzipped snapshot, the snapshot
was restored to a fresh path, `--migrate-only` passed, and the
restored server answered `/readyz` (all checks ok), a DB search,
and `/api/version`. Total wall time ~2 minutes, dominated by
manual steps. A rehearsal against a *production* snapshot is
still outstanding — it needs the backup destination credentials
that are not yet configured.

## Image cache (P4.5)

The image proxy's disk tier lives at `WEEB_IMG_CACHE_DIR`,
defaulting to `<dir of WEEB_DB_PATH>/imgcache` — production:
`/data/imgcache`, inside the existing volume mount, capped at
`WEEB_IMG_CACHE_MAX_MB` (default 2048). It holds only derived
data (resized covers/pages) keyed by content-addressed URLs.
It is always safe to clear: stop nothing, just
`rm -rf /data/imgcache` (or the configured dir) at any time —
the cache rebuilds itself from upstream on demand, and the
running server treats the missing files as ordinary misses.

## Service objectives and monitoring (§4.3)

Informal SLOs for the single production instance:

- **Availability:** 99.5% monthly on `/readyz` (external uptime
  check every minute; alert on 3 consecutive failures).
- **Latency:** p95 < 1 s for `/api/series/{id}` and
  `/api/chapter/{id}`; p95 < 1.5 s for cold `/api/search`.
  Evidence lives in the Prometheus histograms at `/metrics`
  (token-gated, `WEEB_METRICS_TOKEN`): `weeb_request_duration_seconds{route}`,
  `weeb_upstream_duration_seconds{source}`, `weeb_db_duration_seconds{op}`,
  `weeb_imgproxy_resize_seconds`.
- **Errors:** alert on burn rate (5xx share > 2% over an hour),
  not on individual errors — upstream flakes are fail-soft by
  design and self-heal.
- Error tracking is logs + metrics (structured logs carry
  `request_id`); Sentry is a documented deferral — see
  `docs/PERFORMANCE.md`.

## Deploys and rollback

- Releases are git tags (`vX.Y.Z`, see `CHANGELOG.md`). CI builds
  the Docker image from the tag.
- Rollback: redeploy the previous tag's image in Railway. Schema
  migrations are forward-only; a rollback across a migration must
  restore the pre-deploy backup instead (another reason backups
  precede deploys).

## Staging

`railway.toml` declares the `/readyz` healthcheck. A staging
environment (separate Railway environment with its own volume,
its own MAL app + redirect URI, and its own session secret) is
documented in the revision plan §4.5 but
**not yet created** — creating it needs the owner's Railway
dashboard. Until then, changes are verified locally (build, vet,
tests, `--check-config`) before deploy.
