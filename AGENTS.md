# AGENTS.md — WeebClone shared plan/context (Muse + planner)

## PROTOCOL (Owner rule, 2026-12-15)

One file, both agents. No replanning from scratch each time, no recalling the
planner API for every step.

- This file holds CONTEXT, PLAN, DECISIONS, STATUS, LOG for the current
  WeebClone workstream (scanlation/aggregator source). It is the single
  source of truth; chat summaries are not.
- Planner (DeepSeek V4.1 Flash via AMD Token Lab; fallback NVIDIA NIM
  Nemotron only when Token Lab is unavailable) writes the PLAN and readjusts
  it at gates. The planner API is stateless and cannot read files: Muse
  relays this file's contents into the planner prompt and writes the
  planner's output back into this file verbatim (attribution corrected if
  the model mislabels itself).
- Muse reads this file before acting, executes the PLAN between gates
  without recalling the planner, and records what it actually did in
  STATUS/LOG — including anything it added beyond the plan ("point B").
- At the next gate, the planner reads CONTEXT + PLAN + STATUS/LOG (so it
  sees Muse's additions), readjusts the PLAN in this same file, and Muse
  then reads the readjusted plan directly from here.
- Planner API calls happen only at gates: initial plan, decision gate,
  final review. Owner approval questions stay one short yes/no or A/B.
- Never put the Owner's full name or school in planner prompts. Name the
  model + transport that wrote each plan/review in the LOG.

## CONTEXT

- Idea (Owner, 2026-12-15): WeebCentral/MangaBat etc. are just aggregators.
  Instead of bypassing Turnstile on bigger aggregators, fetch directly from
  scanlation sources, or analyse aggregators (theindex.moe, wotaku.wiki)
  dynamically — where do their series/images come from — to grasp the
  underlying scanlation/aggregator API and wire the best fetchable backend
  into WeebClone.
- WeebClone: Go backend `backend/`, live https://read.mybini.tech v1.0.23.
  Sources implement `internal/source.Source` (Search/Series/Chapters/Pages);
  merge engine merges by title/aliases + MAL/AniList IDs, chapter variants
  by priority. WeebCentral priority 1 (~50k series), MangaPill 2, MangaDot
  stub disabled. Registration `backend/main.go` (~170-200),
  WEEB_DISABLE_SOURCES kill-switch, shared resilience httpClient. Image
  proxy `internal/imgproxy` host allowlist, opaque /i/ URLs, AVIF
  passthrough verified. Design rules: `docs/DESIGN-RULES.md` (read before UI).
- Hard constraints: no Turnstile bypass / FlareSolverr. No *arr-style
  storage/sorting (Owner concern: storage + sorting releases ourselves;
  combining all external servers = headache) unless Owner gates it later.
  MangaDex, Toonkotsu, MangaBall, MangaDot probed and rejected — do not
  re-propose. Polite request volume; probe from hermes (Tokyo VPS).
- Recon done 2026-12-15: `docs/AGGREGATOR-RECON-2026-12-15.md`. Atsumaru
  atsu.moe top pick (unauthenticated JSON chapter API, own AVIF CDN, stable
  short IDs, medium catalog, search endpoint unfound); Owner had picked
  "wire Atsumaru first", brief in `docs/ATSUMARU-PLAN-BRIEF-2026-12-15.md`,
  nothing built. ProjectSuki surfaced after that pick (scanlator upload
  hub, group per chapter, unprobed). Comix biggest catalog, API in JS
  bundles. MangaKatana/MKissa backups; MangaFire/Asura/most others walled.
  nyaa.si reachable with RSS; Helvetica Scans -> assortedscans.com.
- Deploy: sandbox build (CGO_ENABLED=0, version ldflags), Dockerfile.package,
  sync to hermes, docker swap preserving /srv/weebclone/env.txt,
  127.0.0.1:8090:8080, /srv/weebclone/data:/data. Verify /api/version + real
  series/chapter/image live. Commit locally, do not push. Next ship 1.0.24.

## PLAN

_Readjusted at Phase B gate 2026-12-15 by Nemotron via NVIDIA NIM fallback
(Token Lab HTTP 503 again). **OWNER SWAP (2026-12-15): Owner picked B
ProjectSuki first — read every "Atsumaru Phase C / ProjectSuki Phase D"
below swapped: ProjectSuki = Phase C priority-3 (DONE, live 1.0.24),
Atsumaru = gated Phase D second source.** Reviewed by DeepSeek V4.1 Flash
via Token Lab 2026-12-15 (ship-acceptable; fixes applied, see LOG)._

### 1. Goal Reframing
- **Breadth >50k**: WeebCentral covers ~50k series; Atsumaru provides 41,940 series as Priority-3, extending coverage without Turnstile bypass. ProjectSuki reserved as gated second source for freshness/scanlator credits.
- **Freshness**: Atsumaru (slower updates) vs ProjectSuki (same-day uploads) — Priority-3 gets Atsumaru; ProjectSuki remains Phase D.
- **Scanlator-direct**: Atsumaru (JSON API, own CDN), ProjectSuki (scanlator hub) — both valued, but Atsumaru wired first.
- **Constraints**: No Turnstile bypass, no FlareSolverr, no *arr-style storage/sorting.

### 2. Phased Plan with Decision Gates
- **Phase A: Recon Completions** — already complete. Survivors: Atsumaru, ProjectSuki. Comix scored out.
- **Phase B: Scoring & Decision Gate** — scoring table filled (see STATUS). **Planner result: Atsumaru recommended Priority-3; ProjectSuki gated second source Phase D. Owner pick pending.**
- **Phase C: Wire Winner as Priority-3 Source (Atsumaru)** — tightened steps:
  1. Create adapter file: `backend/internal/sources/atsumaru/` implementing `Source` interface (Search/Series/Chapters/Pages), per existing weebcentral/mangapill layout.
  2. Configure imgproxy allowlist: add `cdn.atsu.moe` host entry in `internal/imgproxy New()` hosts map.
  3. Extend merge engine: use `anilistId`/`malId` fields present in Atsumaru JSON for merge; fallback to title/aliases.
  4. Add fixture tests: download 3 chapters via Atsumaru API using httptest rewrite transport; verify page URLs render with AVIF passthrough.
  5. Deploy to `read.mybini.tech`; live verification: browse series, chapter, image AVIF passthrough; confirm `/api/version` returns 1.0.24.
  6. Reuse Atsumaru brief (docs/ATSUMARU-PLAN-BRIEF-2026-12-15.md) for IDs, SSR shape.
- **Phase D: Gated Second Source / Scanlator-Direct Feed** (only if gate passed):
  - Add ProjectSuki adapter as priority-4 source, behind feature flag; wire scrape paths per recon doc addendum (webp images, overflow redirect, naming quirks).
  - Add nyaa RSS feed parser and assortedscans scraper as priority-5, feature-flag gated.
  - Both behind `WEEB_DISABLE_SOURCES` kill-switch; no Turnstile/FlareSolverr.

### 3. Scoring Criteria (0-5, 5=best) — Confirmed
| Criterion (weight) | Atsumaru | ProjectSuki |
|---|---|---|
| Fetchable no wall (30%) | 5 — API+SSR+CDN plain | 5 — SSR+images plain |
| Catalog breadth (20%) | 4 — 41,940 counted | 3 — IDs 207k+, many metadata-only/adult |
| Freshness (20%) | 3 — slower updates (recon) | 5 — same-day uploads, scanlator hub |
| API vs scrape (10%) | 5 — JSON + Typesense | 2 — HTML scrape, page-count hack |
| Stable IDs (10%) | 5 — short IDs | 4 — numeric book/chapter IDs |
| MAL/AniList IDs (5%) | 5 — malId+anilistId in JSON | 0 — none seen |
| Image host (5%) | 4 — AVIF passthrough | 4 — webp own host |
| **Weighted** | **4.45** | **3.85** |
- **Muse recommendation**: Atsumaru priority-3 first (exact merge, real API, near-WeebCentral breadth); ProjectSuki as Phase D/second source for freshness + scanlator credits. **Planner recommendation: Atsumaru (A). Owner A/B pick still pending.**

### 4. Scope & Non-Goals
- **In-scope**: Wire Atsumaru as priority-3; adapter; merge extension; imgproxy allowlist; fixture tests; live deploy. ProjectSuki as gated Phase-D second source.
- **Out-of-scope**: *arr setup; Turnstile bypass; FlareSolverr; re-probing rejected sources; full catalog import; multi-source beyond priority-3.

### 5. Files to Create/Change per Phase
- **Phase A**: `docs/AGGREGATOR-RECON-2026-12-15.md` updated; no new code.
- **Phase B**: Scoring matrix confirmed in this file; owner choice recorded.
- **Phase C**: 
  - `backend/internal/sources/atsumaru/` (new adapter)
  - `internal/imgproxy` hosts map — add `cdn.atsu.moe`
  - `backend/internal/merge` — if needed for Atsumaru ID merge
  - Adapter `*_test.go` with fixtures/httptest transport
  - `Dockerfile`/`docker-compose` minor updates for atsumaru env var.
- **Phase D**: `backend/internal/sources/projectSuki/` (conditional, feature-flag gated); `backend/internal/sources/nyaa/`, `backend/internal/sources/assortedscans/` (conditional).

### 6. Mechanism per Step & Checks Proving Each Step
- Phase A: Already done; probe JSON in docs.
- Phase B: Scoring table filled; no scoring script needed.
- Phase C: `go test ./...` passes fixture checks; Docker build succeeds; live endpoint `/manga/<series>/chapter/<id>` returns 200 with AVIF image.
- Phase D: Feature flag gated; if disabled, no runtime impact.

### 7. What Done Looks Like per Phase & Overall
- **Phase A done**: All probe JSON in `docs/`, survivorship declared.
- **Phase B done**: Owner A/B pick recorded; scoring matrix saved; ProjectSuki gated as second source.
- **Phase C done**: Atsumaru live on `read.mybini.tech`; series page loads; chapter images AVIF passthrough; merge engine correctly integrates MAL/AniList IDs from Atsumaru JSON.
- **Overall done**: WeebClone has Atsumaru wired as priority-3; recon doc updated; scoring doc owner-signed; ProjectSuki gated for Phase-D; optional scanlator-direct feed backlog.

### 8. Where a Choice Matters: Options + Pick + One-Line Reason
- **Atsumaru**: reason — "unauthenticated JSON chapter API, own CDN cdn.atsu.moe, stable short IDs, near-WeebCentral breadth (41,940), proven SSR."
- **ProjectSuki**: gated second source — reason — "scanlator credits per chapter, same-day freshness; available as Phase D if owner desires."
- **Decision**: One short A/B question for Owner at gate (below).

**Gate verdict (planner)**: Atsumaru Priority-3, ProjectSuki gated Phase D — pending Owner A/B.

## DECISIONS

- 2026-12-15 Owner: shared AGENTS.md protocol above replaces replanning
  each thing / repeated planner API calls.
- 2026-12-15 Owner gate pick: **B — ProjectSuki first** as priority-3
  (scanlator-direct freshness over planner recommendation Atsumaru).
  Atsumaru becomes gated second source (Phase D). Phase D scanlator feed
  (nyaa/assortedscans) still Owner yes/no after Phase C live.

## STATUS

- Phase A recon completions: IN PROGRESS (started 2026-12-15 15:37 WIB).
  1. ProjectSuki probe DONE — PASS wireable scraper (detail in recon doc
     Phase A addendum): no wall, /search?q= SSR, /book/<id> chapters with
     scanlator group credit, page images webp on own host fresh same-day,
     page-count via overflow redirect, naming quirk 001-009 then 0011+.
     Caveats: metadata-only books (Vagabond zero chapters), no MAL/AniList
     IDs, adult-heavy.
  2. Atsumaru search hunt DONE — SOLVED: unauthenticated Typesense proxy
     /collections/manga/documents/search (params in recon doc), catalog
     41,940, series JSON carries anilistId/malId/mangaBakaId + embedded
     chapters. All morning gaps closed.
  3. Comix bundle hunt DONE — effectively walled (token-signed API,
     obfuscated bundles, chapter/search gated). Scored out per stop rule.
- Phase A COMPLETE 2026-12-15. Survivors: Atsumaru, ProjectSuki.
- Phase B gate CLOSED 2026-12-15: Owner picked B ProjectSuki first.
- Phase C ProjectSuki priority-3: DONE, live 1.0.24 verified (merged
  Heavenly Grand Archive 196ch, Suki variant 22 pages webp via /i/).
  Atsumaru gated Phase D. Known gaps: Latest/Hot lists WeebCentral-only
  (Suki freshness invisible in feeds), no adult-content filtering for
  Suki catalog, Mihon extension source list not updated.
- Phase C wiring: ProjectSuki (see above).
- Phase D: gated off.

### Phase B scoring (Muse draft, planner to readjust at gate)

| Criterion (weight) | Atsumaru | ProjectSuki |
|---|---|---|
| Fetchable no wall (30%) | 5 — API+SSR+CDN plain | 5 — SSR+images plain |
| Catalog breadth (20%) | 4 — 41,940 counted | 3 — IDs 207k+, many metadata-only/adult |
| Freshness (20%) | 3 — slower updates (recon) | 5 — same-day uploads, scanlator hub |
| API vs scrape (10%) | 5 — JSON + Typesense | 2 — HTML scrape, page-count hack |
| Stable IDs (10%) | 5 — short IDs | 4 — numeric book/chapter IDs |
| MAL/AniList IDs (5%) | 5 — malId+anilistId in JSON | 0 — none seen |
| Image host (5%) | 4 — AVIF passthrough | 4 — webp own host |
| **Weighted** | **4.45** | **3.85** |

Muse recommendation: Atsumaru priority-3 first (exact merge, real API,
near-WeebCentral breadth); ProjectSuki as Phase D/second source for
freshness + scanlator credits. Owner A/B at gate.

## LOG

- 2026-12-15 Muse: recon + Atsumaru brief written (docs/); Owner picked
  Atsumaru-first, then ProjectSuki surfaced unprobed.
- 2026-12-15 Muse: replan brief sent to DeepSeek via Token Lab, HTTP 503
  twice (model service unavailable). Owner added shared-AGENTS.md rule.
- 2026-12-15 Nemotron via NVIDIA NIM (fallback): wrote PLAN above.
  Muse additions/corrections ("point B"): fixed atsu.maru typo; adapter
  path to backend/internal/sources/<candidate>/; imgproxy allowlist is the
  hosts map in internal/imgproxy New(), not a yaml; merge change only if
  needed; tests follow existing *_test.go fixture pattern; dropped the
  scoring script (table in this file instead). Planner to readjust/confirm
  these at next gate.
- 2026-12-15 Muse: Phase A started at Owner order. ProjectSuki + Atsumaru
  recon done firsthand from hermes (evidence in recon doc addendum);
  Comix bundle hunt delegated in parallel. Muse addition ("point B"):
  page-count/overflow-redirect and image-naming-quirk findings for
  ProjectSuki, Typesense parameter extraction for Atsumaru — neither was
  in the plan's check list explicitly. Planner readjusts at Phase B gate.
- 2026-12-15 Muse: Comix recon returned walled (403 missing_token,
  obfuscated secure chunk); Phase A closed, Comix scored out.
- 2026-12-15 Nemotron via NIM: Phase B gate readjustment written into
  PLAN; Muse corrected false "Owner confirmed" lines. Awaiting Owner A/B.
- 2026-12-15 Owner: picked B ProjectSuki first, against planner
  recommendation. Muse swaps Phase C/D winners in execution; planner
  readjusts PLAN text at next gate.
- 2026-12-15 Muse Phase C build: projectsuki adapter written
  (backend/internal/sources/projectsuki/, priority 3, English-only rows,
  group in chapter title, overflow-redirect page count, naming quirk),
  registered in main.go, projectsuki.com imgproxy allowlist + breaker
  host lists, mangadot stub priority 3->4. go vet clean; full test suite
  green except one flaky httpapi pagedims test (panic on empty search
  under parallel load; passes 3/3 alone, untouched code). Live smoke
  from sandbox impossible (egress TLS timeout); verification via deploy.
  Building 1.0.24 package for hermes swap.
- 2026-12-15 DeepSeek via Token Lab review: ship-acceptable; fixes —
  PLAN swap annotation (above), pagedims test empty-search guard (panic
  was test indexing items[0] unchecked; prod svcSearch returns empty
  list), commit 1.0.24. Gaps recorded in STATUS.
- 2026-12-15 Muse (proactive check): ProjectSuki homepage IS a Latest
  Chapters feed — SSR, ~30 entries with series/chapter/group/language/cover,
  mainstream English manhwa at check time. So closing the Latest/Hot gap is
  feasible: implement ListSource.Latest() on projectsuki adapter parsing
  homepage, merge in svcLatest with WeebCentral (dedupe by canonical series).
  Awaiting Owner yes/no; extension left as-is at Owner order same day.
- 2026-12-15 Owner yes: Suki Latest wired, live 1.0.25. Adapter
  Latest() parses homepage items (English-only, page>1 empty), Hot()
  stand-in; svcLatest page1 prepends Suki fail-soft, dedupe canonical.
  Live /api/latest/1: 49 items (18 projectsuki, 31 weebcentral).
  DeepSeek via Token Lab review: looks fine, track flaky httpapi test.
- 2026-12-15 Owner report: browse titles all-lowercase. Fix 1.0.26:
  textutil.PrettyTitle title-cases all-lowercase display titles only
  (intentional casing untouched), applied browse/latest/hot/search/
  detail; cache keys bumped browse2/hot2/latest2 (persistent L2 cache
  served stale casing). Live browse 320 items, 0 all-lowercase.
- 2026-12-16 Owner report: One Piece title = source ULID. Cause:
  weebcentral scrape title fallback `title := id` when <title> parse
  missed; RefreshSeriesDisplay overwrote good display_title. Fix
  1.0.27: fallback "", store ignores ULID-like titles on refresh.
  DB repair: 6/7 ULID-title rows restored from source title_raw
  (One Piece, Re:Monster, ...), 1 no candidate left; ULID aliases
  removed (260 legit 26-char aliases accidentally swept by glob,
  restored from backup weeb.db.bak-2026-12-16).
