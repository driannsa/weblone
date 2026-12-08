# Performance — what was done, measured, and deliberately not done

Numbers below were measured locally on 2026-12-08 (sandbox,
Go 1.27.3, test fixtures / synthetic images) unless stated.
They are engineering evidence, not production SLO proof;
production targets are in `docs/OPERATIONS.md`.

## Targets (perf plan)

| Path | Target | Status |
|---|---|---|
| Cold search p95 | < 1.5 s | Live pass is budgeted at 5 s worst case; DB-first paint is instant (`wait=db`) |
| Browse explicit sort | < 1 s | Fan-out is parallel + fail-soft; cached 5 min (L1) / persistent (L2) |
| Series detail cold / warm | < 800 ms / < 30 ms | Warm path is a DB read + cache hit |
| Chapter read | < 400 ms | Fallback load test: 50 concurrent reads with the preferred source forced to fail all succeeded in 0.13 s (local, fake sources) |
| `/img` cache miss | < 150 ms | Bounded by upstream fetch + resize; see benchmarks |
| Initial JS | < 150 KB gzip | **47.61 KB gzip** after route code splitting (was 58.95 KB) |

## Landed, with measurements

- **Transport tuning** (P1.1): shared client + MangaPill client
  (MaxIdleConns 200, per-host 32, MaxConnsPerHost 64, HTTP/2).
- **SQLite pragmas + indexes** (P1.2/P1.3): synchronous=NORMAL,
  64 MB cache, mmap, perf indexes in migration v3 + ANALYZE,
  proven by `store.TestPerfPragmasAndIndexes`.
- **Parallel search / browse / detail sync** (P2.1–P2.3):
  errgroup fan-out under a 5 s live budget; `?wait=db|all`;
  counterpart discovery searches run concurrently with
  serialized ingest (P2.4).
- **Compression + ETags** (P1.5/P1.6): gzip ≥ 1 KB (skips `/img`
  and MAL routes), weak ETag + `stale-while-revalidate` on
  cacheable GETs, 304 on If-None-Match.
- **goccy/go-json** (P1.4): series-detail marshal (500 chapters)
  1080 µs → 417 µs = **2.59×**, with a byte-for-byte equality
  test against the stdlib encoder.
- **imgproxy** (P4.1–P4.3): decoded-image LRU (~10 MB), filter
  by ratio — Lanczos vs CatmullRom measured 160.9 ms vs
  130.4 ms on a 1600×2200 → 360 px downscale = **1.23×, not the
  hoped 2×** (recorded as measured) — and JPEG quality tiers
  (75 / 82 / 85 by width).
- **Disk image cache** (P4.5): a disk tier behind the memory
  LRU storing the same final resized bytes under the same
  cache key (sha256-sharded files, extension-encoded content
  type, mtime LRU eviction). Disk hits report `X-Cache: DISK`
  and promote into memory, so a restart no longer refetches
  every cover from upstream. Defaults: directory
  `<dir of WEEB_DB_PATH>/imgcache` (production `/data/imgcache`,
  inside the existing volume mount), cap 2048 MB
  (`WEEB_IMG_CACHE_MAX_MB`; 0 disables). Fail-soft: an
  unusable directory logs one warning and the proxy runs
  memory-only. Production headroom: the hermes volume has
  ~31 GB free, so the 2 GB default cap is not a trade against
  backup space.
- **Persistent response cache** (P3.1): L1 in-process +
  L2 SQLite `response_cache` (migration v6), 50 MB cap,
  soonest-expiring evicted first.
- **Conditional upstream GETs** (P3.3): the shared resilience
  transport caches ETags (256 URLs, ≤ 1 MB bodies), revalidates
  with If-None-Match, and replays the cached body on a 304.
  `no-store` is honored. MangaPill's private client is *not*
  wrapped by this transport, so its traffic does not
  revalidate — noted, not hidden.
- **TTLs** (P3.4): counterpart 24 h; series detail 24 h
  (48 h only with `WEEB_ADAPTIVE_TTL=1`); chapter lists refresh
  after 6 h even inside the detail window.
- **Chapter pagination** (P5.1): `/api/series/{id}` takes
  `?offset=&limit=&order=` (default limit 100, max 500) and
  `/api/series/{id}/chapters` serves pages alone; the Series
  view pages server-side.
- **Reader** (P2.6/P5.3): next-chapter metadata + first-two-page
  preload within 2 pages of the end; paged neighbor preload;
  strip loader rootMargin prefetch; `content-visibility` was
  already in the reader CSS.
- **Histograms** (P6.1): request / upstream / DB / resize
  latency at the token-gated `/metrics`.
- **Web vitals** (P6.2): hand-rolled LCP/CLS/FCP/TTFB beacon to
  `/api/vitals`. Sentry was *not* integrated (see below).

## Deliberately not done, with reasons

- **P2.5 two-pool SQLite — deferred.** The store deliberately
  runs `MaxOpenConns(1)`: every write path assumes serialized
  access, and several read paths read their own just-written
  rows inside the same logical operation. A separate
  `query_only` reader pool risks stale reads and
  `SQLITE_BUSY` surprises under WAL for a gain that only
  matters under concurrent write load this service does not
  have. The perf plan's own risk note sanctions deferring this;
  revisit if a second writer or real read/write contention
  shows up in the `/metrics` DB histogram.
- **Sentry — deferred.** Error tracking stays: structured logs
  + request ids + Prometheus histograms. Adding the Sentry SDK
  (backend + frontend) for a single-operator service was judged
  dependency weight without a consumer; `/api/vitals` collects
  the frontend signal meanwhile. Revisit if the site gets
  regular outside users.

## Load testing

- `scripts/loadtest.js` (k6): the plan §4.7 mix — 100 concurrent
  series reads, 50 chapter reads, 200 image fetches, 20 cold
  searches — against staging. Not run against production.
- `scripts/perf.sh`: runs the Go benchmark suite
  (`go test -bench`) for the JSON marshal and imgproxy resize
  benchmarks; CI runs it warn-only.
- Local fallback evidence (silent-merge E3): 50 concurrent
  chapter reads with the preferred source forced to fail — all
  succeeded, 0.13 s total, fake sources.
