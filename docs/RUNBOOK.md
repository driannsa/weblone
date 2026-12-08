# Runbook

Common failure modes, how to recognize them, and what to do.
Every entry assumes you can read the structured logs and grep by
`request_id` (see `docs/OPERATIONS.md`).

## A source's circuit breaker is open

**Symptoms:** a source contributes nothing (search/browse results
only from the other source); `/readyz` stays 200 but its JSON
names the source under `circuit_breakers_open`.

**Why:** the resilience transport opened the breaker after
repeated upstream failures (site down, blocking, or changed).

**Do:** check the source site in a browser. If it is up, the
breaker half-opens on its own after the cooldown and closes on
the first success — no action needed. If the site changed its
markup, parser tests in that source's package will fail in CI;
fix the parser, do not disable the breaker.

## AniList returns 429 (bridge throttled)

**Symptoms:** new series stop gaining alt titles / MAL ids;
logs show bridge errors; everything else works.

**Do:** nothing urgent — the bridge is fail-soft and retries on
its monthly throttle per series. If it persists for days, the
egress IP is likely rate-limited; wait it out rather than adding
credentials or proxies.

## MAL token refresh failure

**Symptoms:** a logged-in user's sync fails with a reconnect
message; `/api/mal/status` still shows the account.

**Why:** the refresh token was revoked or expired on MAL's side.

**Do:** the user disconnects (Library → Disconnect) and logs in
again. If it happens for every account at once, check
`WEEB_TOKEN_ENC_KEY` was not changed without re-login (tokens
encrypted under the old key cannot be read — see
`docs/SECRETS.md`, token key rotation).

## MAL login returns 400 at the callback

**Symptoms:** after approving on MAL, the user lands back with
`?mal=error`.

**Do:** read the server log line `mal callback: token exchange
failed: ...` — the exact MAL error body is logged there (never
sent to the client). Known historical cause: PKCE verifier /
state charset (both are strictly alphanumeric now). Do not guess
a new cause; work from the logged error.

## Disk full on the volume

**Symptoms:** `/readyz` 503 (store ping fails), writes erroring,
backups failing.

**Do:** check `WEEB_BACKUP_DIR` first (snapshots are capped at
30, but each is a full DB copy), then the DB size itself. The
catalog is rebuildable: policies, choices, candidates and MAL
tokens are the precious tables — take a `--backup-now` snapshot
before deleting anything.

## Search returns nothing for a known title

**Symptoms:** a title that exists upstream is absent.

**Do:** try the romaji/English variant (the alias bridge may not
have run yet), then open the series via any source-native id
(`/api/resolve`). Check the discovery job summary in the logs —
counterpart discovery is throttled to 24h per (series, source);
an admin can force it from the Advanced view ("Run discovery
now", MAL login required).

## Image proxy 502s for one CDN host

**Symptoms:** covers/pages from one host family fail while
others load; logs show repeated upstream failures for the host.

**Why:** the imgproxy retries once on 5xx/transport errors, then
deprioritizes a host after 3 failures in 5 minutes (it is never
removed from the allowlist).

**Do:** check the host directly. If the CDN moved, the learned-
host flow picks up the new host from fresh source pages on its
own.
