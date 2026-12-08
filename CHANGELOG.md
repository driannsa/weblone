# Changelog

All notable changes to weebclone. Versions are git tags
(`vX.Y.Z`); the running build reports its version at
`/api/version` and via `--version`.

## [1.0.0] — 2026-12-08

First tagged release: the industrial-hardening + performance +
silent-merge program.

### Added
- Security: CORS allowlist, security headers/CSP, per-IP and
  per-source rate limiting, input validation with a stable
  `{error, request_id}` shape, AES-256-GCM encryption of MAL
  tokens at rest, dual session-secret rotation.
- Reliability: versioned schema migrations, structured logging
  with request ids, `/healthz` + `/readyz`, graceful shutdown,
  upstream retry/backoff/circuit breaker, `--backup-now`
  snapshots, token-gated Prometheus `/metrics` (incl. latency
  histograms), OpenAPI spec at `/api/openapi.yaml`.
- Silent merge: page-count-aware variant choice, pre-flight page
  probes, variant health tracking, background re-discovery,
  chapter-title/count/cover scoring signals, page-level silent
  alternate swaps, advanced mode with merge debug surface.
- Performance: transport tuning, SQLite pragmas + indexes,
  route code splitting, gzip + ETag caching, parallel search /
  browse / detail sync, imgproxy decode cache and quality tiers,
  goccy/go-json.
- UX: PWA (offline shell, network-only API), reader RTL mode,
  keyboard help, page scrubbers, next-chapter preload,
  consistent empty/error states, accessibility pass.

### Notes
- MAL live-login retest (plan Phase 0.2) is still pending the
  owner's real login; token encryption is unit-tested.
- Staging environment creation and the production backup
  destination need the owner's Railway dashboard / credentials.
