# Secrets

Every secret the deployment uses, where it lives, and how to
rotate it. Secrets live in the Railway dashboard (production) or
an uncommitted local `.env`. **Never commit a filled `.env`.**

| Secret | Purpose | Set where | Rotation |
|---|---|---|---|
| `MAL_CLIENT_ID` / `MAL_CLIENT_SECRET` | MyAnimeList OAuth app | Railway env; MAL developer console | Regenerate in the MAL console, update Railway, redeploy. Existing tokens keep working until they expire. |
| `WEEB_SESSION_SECRET` | Signs session cookies (HMAC). Min 32 bytes. Required when MAL is configured. | Railway env | See "Session secret rotation" below. |
| `WEEB_SESSION_SECRET_PREV` | Previous session secret during a rotation window | Railway env, temporarily | Remove after one session TTL (90 days). |
| `WEEB_TOKEN_ENC_KEY` | AES-256-GCM key encrypting MAL tokens at rest. Base64, 32 bytes: `openssl rand -base64 32` | Railway env | See "Token key rotation" below. |
| `WEEB_MAL_OWNER` | Not a secret — the owner's MAL username (`gotthea`). Listed here because it is security-relevant: it is the owner gate for all MAL routes. | Railway env | Change only if the owner changes MAL accounts; old-account tokens should be unlinked first. |
| `WEEB_METRICS_TOKEN` | Bearer token for `GET /metrics` | Railway env | Replace and redeploy; scrapers pick up the new token from their own config. |
| Backup credentials | Whatever `WEEB_BACKUP_UPLOAD_CMD` uses (e.g. rclone config) | The backup job's environment, not the app's | Per the storage provider. |

## Session secret rotation

1. Generate a new secret: `openssl rand -base64 48`.
2. Set `WEEB_SESSION_SECRET_PREV` to the *current* secret and
   `WEEB_SESSION_SECRET` to the new one. Redeploy.
   Sessions signed with either secret verify; new sessions are
   issued with the new secret only.
3. After one session TTL (90 days) — or immediately, if you accept
   forcing the owner to log in again — clear
   `WEEB_SESSION_SECRET_PREV` and redeploy.

## Token key rotation

There is no one-shot re-encryption subcommand yet. Procedure:

1. Stop the service (or accept a brief window where token reads
   may fail).
2. With the *old* key still set, take a `--backup-now` snapshot.
3. Set `WEEB_TOKEN_ENC_KEY` to the new key and start the service
   against a copy of the DB where tokens were first decrypted —
   in practice: unlink MAL in the UI (deletes the tokens), swap
   the key, redeploy, and log in again as the owner. For a
   single-user site this is the pragmatic path: one fresh login
   re-creates the only token row that matters, encrypted under
   the new key.

## Owner gate expectation

Production **must** set `WEEB_MAL_OWNER=gotthea`. Without it the
boot log prints a prominent WARN and any MAL account could link —
that state is for local development only.
