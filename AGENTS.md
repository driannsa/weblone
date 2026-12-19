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
  Atsumaru gated Phase D. Since: 1.0.25 Suki Latest merged into Latest
  page 1 (Owner yes 2026-12-15; Hot still WeebCentral-only), 1.0.26
  all-lowercase display titles title-cased, 1.0.27 scraper ID fallback
  can no longer poison display_title (6/7 ULID rows restored, 1 unnamed
  row remains). Known gaps: Hot WeebCentral-only, no adult-content
  filtering for Suki catalog, Mihon extension source list not updated
  (extension stays 1.7.4 at Owner order 2026-12-15).
- Phase C wiring: ProjectSuki (see above).
- Phase D Atsumaru: DONE 2026-12-19, live 1.0.28 (Owner pick
  priority 2, above MangaPill 3 / ProjectSuki 4 / MangaDot stub 5).
  No Latest/Hot wiring (recentlyUpdated has no chapter info, home
  feed links to a chapter).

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
- 2026-12-19 Owner opened Phase D: add atsu.moe seamlessly; rule "if
  chapter from atsu has more use atsu, if both exists at same time use
  the one available first". Fresh recon (brief
  docs/ATSUMARU-PHASE-D-BRIEF-2026-12-19.md): Go client from hermes
  passes Cloudflare on Typesense search (python urllib 403s, TLS
  fingerprint); /api/manga/page?id= metadata+anilistId+scanlators,
  /api/manga/allChapters?mangaId= full list with pageCount but
  multi-scanlator duplicates per number (Solo Leveling 1405 rows/201
  distinct/7 scanlators), /api/read/chapter pages AVIF on
  cdn.atsu.moe, /api/home2/recentlyUpdated 40 items no chapter info.
  Catalog 41,940; comic 38,034; comic+non-adult 28,099. Search docs
  carry weebCentralId.
- 2026-12-19 planner gate: DeepSeek via Token Lab HTTP 503 twice;
  Nemotron via NVIDIA NIM fallback wrote Phase D plan (priority 4,
  mangadot stub to 5, OrderedVariants page-count promotion,
  isAdult search filter, svcLatest wiring). Muse corrections
  ("point B", planner to readjust at review gate): adapter lives in
  backend/internal/sources/atsumaru/ per existing layout (not
  internal/source/atsu.go, no new id/search files); imgproxy MUST
  add cdn.atsu.moe allowlist (planner said unchanged — wrong);
  promotion = ChooseVariant winner first generally (formula
  pageCount > winner+max(2,20% of winner)), not an Atsu-only scan;
  adult filter + Latest wiring are Owner-visible choices, not
  settled. Awaiting Owner approval/priority pick before build.
- 2026-12-19 Owner pick: Atsu priority 2 (preferred over
  MangaPill/Suki), fuller copy wins. Token Lab DeepSeek-V4.1-Flash
  503 is load (Owner note: use another DeepSeek model) — review
  gate ran DeepSeek-V4-Flash via Token Lab: ship-with-fixes, all
  items verified non-issues (published_at never updated on sync,
  threshold is the agreed silent-merge formula, Latest gap known).
  Built adapter backend/internal/sources/atsumaru/ (Typesense
  search comic-only, page/allChapters/read JSON, dedupe per number:
  substantially-thinner copies dropped first — renumbered side
  stories — then scanlator score/chapterCount/pageCount),
  OrderedVariants puts ChooseVariant fuller-copy winner first with
  unknown-count guard (Atsu counts known up front must not steamroll
  WeebCentral unknown), store preserves learned page_count on sync,
  cdn.atsu.moe imgproxy allowlist, breaker hosts. Live 1.0.28
  verified: Vagabond merged WC+MangaPill+Atsu+Suki 327ch, WC chosen
  (unknown count), Atsu variant 19p reads, page via public /i/
  200 image/webp; Solo Leveling 201ch, Atsu ch200 = 49p main
  chapter after dedupe fix. Old container weebclone-1.0.27-old kept.
- 2026-12-19 Owner approved top-3 improvements, then dropped adult
  filter ("not necessary"): build (1) Atsu Latest merge, (2)
  duplicate-copy cleanup only. Planner gate DeepSeek-V4-Flash via
  Token Lab (503 once, retry ok): plan proposed new cache/audit
  tables + is_preferred/is_active columns + auto-unmerge queue.
  Muse corrections ("point B"): no new tables/columns (response
  cache/sync_state exist), no destructive cleanup — prod audit: 57
  (canonical,source) multi-copy groups, only 11 same-title true
  duplicates, rest distinct editions (colored/official/Volume) or
  possible wrong merges (JJK Modulo) which must not be auto-folded.
  Cleanup = display dedupe (one source entry per source, best
  copy), sync dedupe for same source+same normalized title copies
  only, PreferredCopy tie-break exact-title/variant-count. Latest:
  adapter ListSource (recentlyUpdated, 5-min cache), svcLatest
  order Suki > Atsu > WeebCentral page 1, Atsu chapter link
  resolved from merged DB newest chapter, unknown series kicked
  to background sync (bounded) and skipped until synced, fail-soft.
- 2026-12-19 shipped 1.0.29: Atsu Latest merged (Suki > Atsu >
  WeebCentral page 1; chapter link from merged DB newest chapter;
  unknown series background-sync bounded 5/call, skipped until
  synced) + duplicate-copy cleanup (display one entry per source
  best copy; sync only best same-title copy; PreferredCopy
  tie-break). Review DeepSeek-V4-Flash via Token Lab: SHIP.
  Verified live: Latest 51 items incl. 3 atsumaru with chapter
  links (more fill as background sync lands), Solo Leveling
  sources collapsed to WC/Atsu/Suki best copies. Old container
  weebclone-1.0.28-old kept. Adult filter dropped by Owner.
- 2026-12-19 Owner picked live-search merge Atsu-only phase 2.
  Planner gate: Token Lab DeepSeek-V4-Flash 503 twice, NIM
  Nemotron fallback plan. Muse corrections ("point B"): backend
  wait=live returns ONLY Atsu-ingested canonicals in Typesense
  order (frontend merges by id, append-only) rather than a
  server-merged full list; suggestion cap 8 -> phase1 8 + append
  to 10 so Atsu hits are not sliced off when DB fills the list
  (planner's slice(0,8) re-hid the bug class); ingest capped at
  first 10 Typesense hits per query; api.js gets separate
  liveSearch(), App.vue orchestrates phases, activeIdx untouched.
- 2026-12-19 shipped 1.0.30 live-search merge: wait=live
  Atsu-only phase 2, frontend appends new canonicals to phase-1
  suggestions (cap 10). Review DeepSeek-V4-Flash via Token Lab:
  SHIP. Verified live: "Witch Hat" db 2 -> live adds 2 new Atsu
  series; "Vagabond" live adds Saigo no Manga-ten etc (first
  call 4.75s ingest matching, phase-1 already painted). Old
  container weebclone-1.0.29-old kept.
- 2026-12-19 Owner picked Hot merge interleave Weekly + title
  guard. Planner DeepSeek-V4-Flash via Token Lab (503 once, retry
  ok). Muse corrections ("point B"): suffix is the actual
  scanlator name "(Asura)", not literal "(Scanlator)" — guard
  detects any trailing parenthesised suffix; backend does not cap
  at 12 (Home slices, full interleaved list returned); cache key
  hot2 -> hot3 to drop stale WC-only payload; WC failure behavior
  unchanged (Atsu fail-soft only); Atsu ingest capped 24.
- 2026-12-19 shipped 1.0.31 Hot merge + title guard: Weekly
  interleaves WC/Atsu popular by rank deduped (29 items, Atsu
  titles in top 12 verified live), Monthly/All-time pure WC;
  suffixed "(Scanlator)" chapter titles no longer overwrite clean
  titles. Review DeepSeek-V4-Flash via Token Lab: SHIP. Old
  container weebclone-1.0.30-old kept.
- 2026-12-19 shipped 1.0.32 cover 429 fix: rateLimit matched
  only legacy /img, opaque /i/ covers/pages fell on limRead
  120/min burst40 -> grids 429ed into "No cover" (22x in prod
  logs 11:32 WIB after Hot/Latest/live-search cover volume).
  /i/ now limImg 1200/min burst300; SeriesCard one 2s retry.
  Planner+review DeepSeek-V4-Flash Token Lab SHIP. httpapi suite
  flaky under parallel load (also fails on HEAD), passes alone.
  Old container weebclone-1.0.31-old kept.
- 2026-12-19 Owner: detail open feels slow. Verified inline
  SyncSeriesDetail on stale/pending (median 34ms, p90 1.86s).
  Planner DeepSeek-V4-Flash Token Lab; Muse correction: SWR only
  kicks background sync when engine.SyncNeeded, refreshing flag
  drives one silent frontend refetch; no-chapters first open
  stays inline.
- 2026-12-19 shipped 1.0.33 detail SWR: chapters in DB serve
  immediately (34ms/14ms verified on previously 1.9-2.6s series),
  background sync + refreshing flag + one silent frontend
  refetch; first open inline unchanged. Review DeepSeek-V4-Flash
  Token Lab SHIP. Old container weebclone-1.0.32-old kept.
- 2026-12-19 Owner picked viewport prefetch as briefed. Planner
  DeepSeek-V4-Flash Token Lab confirmed builder find: hover
  prefetch warmed unpaged key, Series.vue consumes paged key —
  never hit. Fix both: prefetch warms exact first-page key
  (chapPerPage + persisted order); viewport detail-only queue
  budget 12/route concurrency 3 idle, save-data/2g skip.
- 2026-12-19 shipped 1.0.34 viewport prefetch detail-only
  (budget 12/route, concurrency 3, idle, save-data/2g skip) +
  hover prefetch cache-key fix (paged key). Review DeepSeek-
  V4-Flash Token Lab SHIP. Old container weebclone-1.0.33-old.
