# Aggressive prefetch — brief (2026-12-19)

Status: prepped, not built. Planner gate runs after owner pick, per protocol.

## Correction to the chat answer

Touch/pointerdown prefetch already exists — it is not a build option.
`SeriesCard.vue` fires `prefetchSeries`/`prefetchChapter` on `@pointerdown`
(and `@focus`) on every card link variant, in addition to the 90ms
pointerenter dwell. So mobile taps already start the detail fetch at
touch-down, roughly 50–100ms before the click navigates. The only real
question left is viewport prefetch (warm cards before any touch).

## Current behavior (verified in code, 1.0.33)

- `prefetchSeries(id)` (`frontend/src/api.js`): warms the detail call into a
  60s TTL promise cache (LRU 64), then also warms the 420px header cover and
  the "You may also like" similar computation. One hover = up to 3 requests.
- Detail endpoint is stale-while-revalidate since 1.0.33: a prefetch of a
  stale series also kicks a background upstream sync server-side.
- Read limiter: 120/min, burst 40 (`limRead`), shared by all API reads.
  Images are separate since 1.0.32 (1200/min, burst 300).
- No `saveData`/`effectiveType`/`requestIdleCallback` usage in the frontend
  yet; IntersectionObserver exists only in the Reader.

## Why full aggressive (every visible card) is wrong here

- A grid page shows ~24 cards. Reusing `prefetchSeries` as-is = up to
  72 requests per page view (detail + cover + similar each), against a
  burst-40 read limiter — recreates the 1.0.32 429 class on API calls.
- Each stale detail prefetch kicks a background sync: up to 24 upstream
  syncs (WeebCentral/Atsu/etc.) for series never opened.
- Since 1.0.33 a detail open is 14–34ms server-side; the remaining tap
  latency is network round-trip + cover. Viewport prefetch saves that
  round-trip (~100–300ms on mobile), not seconds.

## Proposed build: viewport prefetch, detail-only

1. New `prefetchSeriesDetailOnly(id)` in `api.js`: warms only the detail
   promise cache — no cover warm, no similar. Hover/tap keep the full
   `prefetchSeries` (intent is proven there).
2. `SeriesCard` observes itself with IntersectionObserver; when visible and
   the browser is idle (`requestIdleCallback`, timeout fallback), enqueue.
   Only the first ~12 cards per grid (prop or index cap from parents:
   Home hot/picks/latest, Browse paged, Library, Series similar).
3. Queue with concurrency cap 3; dedupe by series id against the existing
   cache (warm() already dedupes within TTL).
4. Skip entirely when `navigator.connection.saveData` is true or
   `effectiveType` is `slow-2g`/`2g`. No-op where IntersectionObserver or
   connection API is missing (fail open to current behavior).
5. Abort/skip queued items when the route changes; in-flight requests just
   land in cache and expire (60s TTL).
6. Background-sync side effect is accepted but bounded: max 12 detail
   calls per page view, concurrency 3, so at most 12 syncs and only for
   stale series in the first screenful.

Budget check: 12 detail calls worst case per page view, well inside
burst 40 even with the page's own API calls; scrolling a long Browse grid
adds nothing beyond the first 12.

## Alternatives

- Keep current (hover + pointerdown + focus): zero cost, mobile tap pays
  one round-trip minus the pointerdown head start. Defensible.
- Full aggressive with existing prefetchSeries: rejected above (limiter +
  sync storm).
- Prefetch on scroll-stop for the next screenful: more code, marginal gain
  over first-12; skip unless owner asks.

## Verification when built

- Mobile viewport, cold cache: first-screen cards issue ≤12 detail calls,
  concurrency ≤3, no cover/similar calls from viewport path.
- Tap a warmed card: detail renders from cache, no new detail request.
- save-data on: zero viewport prefetches; hover/tap prefetch unchanged.
- Rapid route change: queued prefetches dropped, no error spam, no 429s.
- Live check on read.mybini.tech; keep previous container for rollback.
