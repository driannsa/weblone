# Operations

How to run, back up, restore, and debug the weebclone service.

## Owner-only MAL (owner directive 2026-12-08)

WeebClone is a **single-user** site. MAL integration exists only
so the owner can sync his own reading with his own MAL account
(`gotthea`). This supersedes the revision plan's per-account
multi-user principle (plan §1 principle 6) and its §2.5/§4
assumptions:

- `WEEB_MAL_OWNER` (production: `gotthea`) gates everything MAL:
  the OAuth callback rejects any other MAL account (no tokens
  stored, no session issued), and sessions naming any other
  account are refused on all gated routes (status, list, update,
  resolve, matches, policies, choices, link).
- Token rows for non-owner accounts, if any ever exist in
  `oauth_tokens`, are unreachable: gated routes resolve the
  caller through the owner-checked session first.
- With `WEEB_MAL_OWNER` unset, the gate is open (local dev) and
  the boot log prints a prominent WARN. Production must never run
  unset.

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
policies, chapter choices, match candidates, and the owner's MAL
tokens. Back it up daily:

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

A restore is only "done" when `/readyz` is 200 and the owner's
MAL status shows linked after owner login. Record the measured
restore time here after each rehearsal: _not yet rehearsed
against a production snapshot (no backup destination credentials
configured yet)._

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
its own MAL app + redirect URI, its own session secret and
`WEEB_MAL_OWNER`) is documented in the revision plan §4.5 but
**not yet created** — creating it needs the owner's Railway
dashboard. Until then, changes are verified locally (build, vet,
tests, `--check-config`) before deploy.
