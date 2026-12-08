# Contributing

Solo project, but the house rules are written down so any agent
(or future me) changes the code the same way.

## House style — do not violate

1. **Merge, not switch.** WeebCentral is the base source;
   others fill gaps; duplicates are resolved by policy, never
   by silently picking a winner.
2. **Fail-soft.** A broken source, bridge, or sync step
   contributes nothing and never fails a request.
3. **Chapters merge by exact key, never fuzzily.** A visible
   duplicate is acceptable; a hidden distinct chapter is not.
4. **The DB is a rebuildable cache** — except policies,
   choices, candidates, and MAL tokens. Treat those as
   precious: schema changes go through the numbered migration
   framework (`backend/internal/store/migrations.go`), never
   ad-hoc ALTERs.
5. **Never re-add Toonkotsu or MangaBall.** Do not change
   source priority order without the owner's sign-off.
6. **MAL is per-account.** Tokens are keyed by MAL account and
   a session only ever touches its own account's link. The
   cross-account isolation test must keep passing.

## Workflow

- Backend: `cd backend && go build ./... && go vet ./... && go test ./...`
  must be green before a commit. Frontend: `cd frontend && bun run build`.
- Commit per coherent change, with a message that names the
  plan item or the reason. Push to `main` on
  `github.com/driannsa/weblone`.
- New behavior ships with a test. Parser changes ship with
  fixture tests (no live network in tests, ever).
- Errors at the API boundary use the stable shape
  `{"error": string, "request_id": string}`; internal detail
  goes to the log, not the client.
- Logs are `log/slog` with a request id where one exists. Never
  log tokens, cookies, session secrets, or full image-proxy
  URLs (host only).

## Layout

- `backend/` — Go modular monolith: `internal/source` (adapter
  contract), `internal/sources/*` (adapters), `internal/merge`
  (engine), `internal/store` (SQLite), `internal/imgproxy`,
  `internal/httpapi` (routes + service layer), `internal/mal`.
- `frontend/` — Vue 3 + Vite SPA, built with bun.
- `extension/` — Mihon extension; Gradle properties are the
  version authority (see `extension/README.md`).
- `docs/` — operations, runbook, secrets, scaling, legal.
