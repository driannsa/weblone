# Disk Image Cache (P4.5) — Build Plan

Plan written by Muse. DeepSeek (opencode/deepseek-v4.1-flash-free, plan agent)
was given this brief on 2026-12-09 and produced zero output before the
240-second timeout — the same failure as the Library plan and the hardening
reviews. The owner pre-authorized this fallback ("if deepseek died plan on
ur own behafl"). DeepSeek gets one bounded chance to review the finished
build; if it hangs again, Muse's review is the review of record, as with
the Library build.

## Context (verified from the code)

- `backend/internal/imgproxy/imgproxy.go` (328 lines): `Proxy.Handler`
  serves `/img`. It checks an in-memory byte-capped LRU (96 MB) holding
  FINAL resized output bytes, keyed by the request (URL + width). On miss
  it calls `fetchAndResize`, then `cache.add`. `serveImg` sets
  `Cache-Control: public, max-age=31536000, immutable` (URLs are
  content-addressed) and `X-Cache: HIT|MISS`.
- `decodecache.go` is a separate in-memory decoded-image LRU used inside
  resize. Out of scope.
- Config is env-driven (`WEEB_*`), validated at startup; there is a
  `--check-config` mode and `.env.example` documents every var.
- Production (hermes): container mounts `/data`; `WEEB_DB_PATH=/data/weeb.db`;
  31 GB free disk. The Railway 500 MB volume cap that killed P4.5 is gone.

## Design

### Tier order

Memory LRU (unchanged) → **disk cache (new)** → `fetchAndResize`.

- Disk hit: read the file, serve it, promote the bytes into the memory LRU.
- Full miss: fetch/resize as today, add to memory LRU, write to disk.
- The disk tier stores the same final resized bytes the memory LRU stores,
  under the same cache key the memory LRU uses.

### On-disk layout

- Root: one directory (see config). Filename: hex SHA-256 of the cache
  key, sharded by the first 2 hex chars (`<root>/<ab>/<abcdef...>.<ext>`),
  256 shard dirs created lazily.
- `<ext>` encodes the content type: `image/jpeg`→`jpg`, `image/png`→`png`,
  `image/webp`→`webp`, `image/gif`→`gif`, `image/avif`→`avif`. Any other
  content type is not disk-cached (memory only). On read, the content type
  is derived back from the extension.
- No sidecar files, no index file. File mtime is the LRU clock: a disk hit
  refreshes mtime (`os.Chtimes`, best-effort).

### Config (follow the existing WEEB_* conventions)

- `WEEB_IMG_CACHE_DIR`: default empty = derive
  `<dir of WEEB_DB_PATH>/imgcache` (on hermes: `/data/imgcache`, inside
  the existing volume mount, persists across deploys). An explicit path
  overrides.
- `WEEB_IMG_CACHE_MAX_MB`: default `2048`. `0` disables the disk tier.
  Validation: non-negative integer; invalid values fail `--check-config`
  like other bad values.
- Document both in `.env.example` and the config docs pattern used by
  neighbouring vars.
- Fail-soft at runtime: if the dir cannot be created/written at proxy
  construction, log ONE warning and run with the tier disabled. The cache
  must never block boot or fail an image request.

### Eviction

- Cap = `WEEB_IMG_CACHE_MAX_MB` total bytes across the tree.
- At startup, walk the tree once: sum sizes, keep an in-memory
  map path→size guarded by a mutex, total-bytes counter. (Tens of
  thousands of small files walk in well under a second; log the scan
  result at info level.)
- On each write: after adding the new file's size, while over cap, evict
  the oldest-mtime file (find via the map + mtimes; re-stat is acceptable
  at this scale) until under cap. Best-effort: eviction errors are logged
  and ignored.
- Single items larger than 8 MB are not disk-cached (mirrors the memory
  LRU's "no item larger than the budget" idea, scaled for disk).
- No TTL: keys are content-addressed and responses already ship
  `immutable`; staleness is not a dimension here.

### Concurrency / atomicity

- Writes: write to `<file>.tmp-<random>` in the same shard dir, then
  `os.Rename` into place (atomic on the same filesystem). Concurrent
  writes of the same key are both valid (same key ⇒ same content);
  last rename wins.
- Reads racing an eviction delete get ENOENT → treat as a miss, never
  an error response.
- A short/corrupt file (size 0, or unreadable) is treated as a miss and
  deleted opportunistically.

### Observability

- `X-Cache`: memory hit stays `HIT`; disk hit reports `DISK`; full miss
  stays `MISS`. First check nothing in the repo consumes `X-Cache`
  (grep frontend + backend); if something does, keep `HIT` for disk too
  and say so in the report.
- Metrics: if `imgproxy/metrics.go` exposes a cheap counter pattern,
  add disk hit/miss/write/eviction counters in that style; if it would
  need new plumbing, skip and say so.

## Steps

1. Read `imgproxy.go` fully; find the exact cache-key construction and
   reuse it verbatim for the disk key.
2. Add config vars + validation + `.env.example` entries.
3. Implement `diskcache.go` in `internal/imgproxy`: construct (derive
   dir, mkdirall, startup scan), `get(key)`, `put(key, body, ctype)`,
   eviction, all fail-soft. Keep it in the package's existing style.
4. Wire into `Proxy.Handler`: memory → disk → fetch; promote on disk
   hit; put on miss. Extend `serveImg`/equivalent for the `DISK` value.
5. Tests in the existing test style:
   - put/get roundtrip incl. content-type mapping;
   - unknown content type not stored;
   - eviction: tiny cap, oldest evicted first;
   - corrupt/zero file → miss;
   - unwritable dir → tier disabled, no error surfaces;
   - handler-level: with the disk tier on and memory LRU forced cold
     (fresh Proxy sharing the disk dir), second serve comes from disk
     (assert via X-Cache or a fetch counter, following existing test
     seams).
6. Docs: `docs/PERFORMANCE.md` — move P4.5 out of "Deliberately not
   done", describe the tier, defaults, and the hermes headroom;
   operations doc note: location + safe clearing (`rm -rf` the cache
   dir at any time; it rebuilds itself).

## Non-goals

- No changes to `decodecache.go`, upstream fetching, or resize logic.
- No frontend changes. No cache warming/preload. No TTL, no per-host
  rules. No new dependencies.

## Verification

- `cd backend && ~/workspace/system/go-fresh/bin/go build ./... &&
  go vet ./... && go test ./...` (same toolchain as always).
- Live smoke after deploy: fetch one `/img` URL twice across a container
  restart — second fetch after restart must report `X-Cache: DISK`
  (proves persistence), and the cache dir on hermes must show files
  under `/srv/weebclone/data/imgcache`.
- Report: files changed, test results, X-Cache consumer check result,
  metrics decision, deviations with reasons.
