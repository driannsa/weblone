# Scaling — single-instance assumptions and the path past them

The service is built and deployed as **one instance**. That is
a deliberate fit for its size, not an accident. This document
records every place that assumes it, so the ceiling is known
before it is hit (revision plan §4.8).

| Assumption | Where | Breaks when | Replacement |
|---|---|---|---|
| SQLite is the store, one writer (`SetMaxOpenConns(1)`, WAL) | `internal/store` | Write throughput or a second instance appears | Postgres behind the same repository methods (the store's method surface is the seam); or keep SQLite and scale reads only |
| In-process API response cache (L1) + SQLite response cache (L2) | `internal/httpapi` `cachedJSON` | A second instance would hold divergent L1s (L2 is shared and stays correct) | Redis, or a CDN in front of the public GETs |
| In-memory OAuth `pendingAuth` map (login state between `/api/mal/login` and the callback) | `internal/mal` | Login starts on one instance and the callback lands on another | Signed, stateless OAuth state token, or Redis |
| Image-proxy LRU caches (encoded + decoded) are per-process | `internal/imgproxy` | Minor: a second instance just has a colder cache | External cache / object storage if egress cost becomes the problem |
| Background jobs (6h re-discovery, nightly probe) run in every process | `internal/httpapi/jobs.go` | A second instance doubles upstream discovery traffic | Leader election or a separate worker process |
| Rate limiting is per-process, per-IP | `internal/ratelimit` | Limits effectively multiply by instance count | Redis-backed limiter |
| Session cookies are stateless HMAC | `internal/mal` | Nothing — this one scales as-is | — |

## Practical ceiling

On one small instance the binding constraints are upstream
latency (search/browse cold paths) and the image proxy's CPU
(resizing), not the DB. The load envelope measured locally is in
`docs/PERFORMANCE.md`. Vertical scaling (a bigger instance)
covers a long way; the first horizontal step should be a CDN in
front of `/img` and the cacheable GETs, which removes most
traffic without touching any assumption above.

## Guardrail

There is no supported multi-instance mode today. If the service
is ever run with more than one replica, expect the OAuth-login
and background-job rows above to misbehave first.
