# Live-search merge — prepared brief (2026-12-19, not yet owner-approved)

Next improvement after 1.0.29, from the owner's "what can our website be
improved on" list (item 4). Adult filter was explicitly dropped by the
owner; this is the remaining high-impact item that needs no campus test.
Nothing here is built. Planner gate (DeepSeek via Token Lab; V4.1-Flash
503s under load, use another DeepSeek model per owner note) runs only
after the owner picks it.

## Verified current behaviour (code, 1.0.29 / commit 3a3ef58)

- Frontend `quickSearch` (`frontend/src/api.js`): asks `wait=db` first;
  if the local index returns anything at all, it returns that and never
  asks live sources. Only a total DB miss refetches `wait=all`.
- Backend `svcSearch` (`backend/internal/httpapi/svc.go`): live fan-out
  to every source happens only when `len(rows) == 0 && !waitDB`, under a
  5s budget, gated by the per-source upstream limiter
  (`ratelimit.New(600, 20)`), fail-soft per source. Hits are ingested
  via `engine.IngestSeries`, then the DB is re-queried.
- Consequence: a series that exists on Atsumaru (priority 2, 38k comics)
  but is not yet in the local catalog stays invisible whenever any weaker
  local alias match exists for the query. Suggestions show the top 8
  (`App.vue`, 250ms debounce, abort on newer keystroke).

## Recommended design (smallest change that fixes the class)

Two-phase suggestions, instant paint preserved:

1. Phase 1 unchanged: `wait=db`, render immediately.
2. Phase 2 always (not only on miss): a new `wait=live` mode that
   live-searches only the fast sources and merges new canonicals into
   the already-shown list by series id, preserving existing order and
   appending genuinely new hits. No list replacement, no active-index
   reset while the user is arrowing through suggestions.
3. Fast-source set: Atsumaru first (Typesense JSON, per_page 24, AniList
   id in docs so ingest merges exactly). WeebCentral search is an HTML
   scrape; MangaPill/ProjectSuki likewise. Including them in phase 2 is
   the owner-visible choice — recommendation is Atsu-only phase 2, with
   the existing all-source fan-out kept for total DB misses, so upstream
   load grows by one cheap JSON call per settled query, still behind
   the existing per-source limiter and 5s budget.
4. Query hygiene: phase 2 only for queries of length >= 3, debounced
   behind phase 1, aborted on newer keystroke (existing AbortController
   pattern), and skipped if phase 1 already returned an exact-title
   match the user is likely to pick — planner to confirm this guard
   does not re-hide the Atsu-only series case (exact local match plus a
   different Atsu series with the same query substring is exactly the
   bug class; if in doubt, drop the guard).
5. Ingest side effects stay as today: `IngestSeries` upserts/links by
   AniList id, then alias match. No new tables, no schema change.
   Kick discovery for newly ingested canonicals as `svcSearch` already
   does for returned rows.

## Alternatives considered

- Remove the `len(rows) == 0` gate so `wait=all` always fans out to all
  four sources: simplest diff, but every settled query then scrapes
  three HTML sources and waits on the slowest within 5s; suggestion
  latency and upstream load both get worse for little gain over Atsu.
- Background-only ingest (return DB results, ingest live hits async for
  next time): zero latency cost, but the series the user is searching
  for right now still does not appear in this search — fixes the
  catalog, not the moment.

## Verification when built

- Query with a known weak local match plus an Atsu-only series: phase 1
  shows local, phase 2 appends the Atsu series without reordering.
- Query with exact local match: no flicker, no duplicate canonical.
- Atsu down / limiter exhausted: phase 1 results stand, fail-soft.
- Rapid typing: only the final query's phase 2 lands (abort works).
- Live check on read.mybini.tech after deploy; old container kept for
  rollback, per standing practice.
