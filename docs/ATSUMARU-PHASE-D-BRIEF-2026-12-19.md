Owner order (2026-12-19): add atsu.moe (Atsumaru) as another WeebClone
source, seamless like the ProjectSuki add. Owner rule, verbatim intent:
"if chapter from atsu has more use atsu, if both exists at same time use
the one available first."

You are the planner (DeepSeek V4.1 Flash via AMD Token Lab; NVIDIA NIM
Nemotron fallback only). Write the PLAN as agent instructions for the
builder, not prose for the Owner. This is the Phase D gate readjustment
for the shared AGENTS.md protocol: Atsumaru was gated Phase D on
2026-12-15 after Owner picked ProjectSuki first; Owner has now opened it.

Current state (verified 2026-12-19):
- Live v1.0.27 read.mybini.tech. Sources: weebcentral priority 1,
  mangapill 2, projectsuki 3, mangadot stub 4 (disabled-ish). Adapter
  interface internal/source.Source: ID/Name/Priority/Search/Series/
  Chapters/Pages; optional ListSource Hot/Latest. Registration in
  backend/main.go with WEEB_DISABLE_SOURCES kill-switch. Series struct
  has AnilistID (no MalID field). Chapter struct has Number *float64,
  PageCount int, PublishedAt.
- Merge: series merged by title/aliases + AniList ID; chapter list is
  the union across sources keyed by number_key, one variant per source.
  Read path readChapterVariants tries OrderedVariants sequentially
  (explicit choice > per-series prefer > global priority, unhealthy
  demoted), probes pages, first variant that actually loads wins,
  falls through silently. ChooseVariant additionally promotes a copy
  with substantially more pages (more than max(2, 20% of winner)) but
  OrderedVariants does NOT apply that page-count rule, so the read
  path currently ignores fuller copies. Silent-merge defaults already
  agreed: more-pages-wins within tolerance, exact chapter-number keys.
- imgproxy host allowlist map in internal/imgproxy New(); opaque /i/
  URLs; AVIF passthrough verified (resize decode fails -> original
  body, disk cache maps image/avif; data-saver widths ignored).

Fresh Atsumaru recon (2026-12-19, polite, from sandbox + hermes):
- No auth/Turnstile. Go http client from hermes gets 200 on search
  (python urllib gets Cloudflare 403 on /collections — TLS fingerprint;
  curl and Go pass). Production runs on hermes, so adapter must use a
  Go client like projectsuki's (browser UA, ForceAttemptHTTP2).
- Search: GET /collections/manga/documents/search (Typesense proxy)
  q, query_by=title,englishTitle,otherNames,authors,acronyms,
  query_by_weights=4,3,2,2,1, filter_by, page, per_page,
  infix=off,off,fallback,off,off. Doc fields: id (short, e.g. 1y53s),
  title, otherNames[], authors[], chapterCount, poster
  (/static/posters/<hash>.jpg), status, type (Manga/Manhwa/...),
  medium (Comic/Novel), isAdult, hidden, year, tags[], synopsis,
  weebCentralId (exact WeebCentral series id when known!).
  Catalog: 41,940 total; hidden!=true && medium:=Comic = 38,034;
  + isAdult:=false = 28,099.
- Series: GET /api/manga/page?id=<id> -> {mangaPage:{id,title,
  englishTitle,otherNames,synopsis,anilistId (string),malId,authors[]
  {name,type Author/Artist},genres[{name}],status,type,medium,
  isAdult,poster{image,smallImage,...},released (ms),scanlators[]
  {id,name,score,chapterCount},chapters[20 latest],totalChapterCount,
  distinctChapterCount,hasMoreChapters}}.
- All chapters: GET /api/manga/allChapters?mangaId=<id> ->
  {chapters:[{id,scanlationMangaId,title,number (float, e.g. 271.5),
  createdAt (ms),index,pageCount}]} descending. DUPLICATES: multiple
  scanlators per number (Solo Leveling: 1,405 rows / 201 distinct /
  7 scanlators; One Piece 1,508/1,202/8). Same-number rows can be
  side stories with distinct titles. Scanlator score exists on the
  series page (Solo Leveling: Asura score 26, others 9/1/0...).
  Page counts differ by slicing (manhwa ch100: 48 vs 43 vs 21 pages).
- Pages: GET /api/read/chapter?mangaId=<id>&chapterId=<id> ->
  {readChapter:{id,number,title,pages:[{image:"/static/pages/<chap>/
  <hash>.avif",width,height}]}}; images on https://cdn.atsu.moe.
  Covers also cdn.atsu.moe/static/posters/... (poster path from API
  is /static/posters/... or posters/... — normalize).
- Latest: GET /api/home2/recentlyUpdated -> 40 items {id,title,image,
  isAdult,type,medium,updatedAt} but NO chapter info. svcLatest merges
  ProjectSuki Latest (with chapter) ahead of WeebCentral on page 1,
  dedupes by canonical series; updateOut carries ChapterID (may be
  empty?). Hot is WeebCentral-only today.

Builder interpretation of the Owner rule to validate or correct:
1. Union chapter list already gives "Atsu has chapters others don't ->
   they show and read from Atsu".
2. Same chapter, Atsu copy has substantially more pages -> Atsu copy
   should be read first: fix OrderedVariants to put the ChooseVariant
   winner (page-count rule) first, rest in priority order. Applies to
   all sources, not just Atsu.
3. Same chapter, comparable pages -> first available wins: existing
   sequential attempt + page probe + silent fallthrough, in priority
   order. No parallel racing (load + nondeterministic quality).
4. Atsu priority 4 (below ProjectSuki 3), mangadot stub bumped to 5.
   Atsu fills gaps and wins only via rule 2 or availability.
5. Within-Atsu duplicate numbers: one variant per number; pick by
   scanlator score, then scanlator chapterCount, then pageCount.
   Chapters() may need the series page for scanlator ranking.
6. Search filter: hidden!=true && medium:=Comic; adult handling —
   Suki catalog has no adult filtering today (known gap); decide
   isAdult filter for Atsu search (merge discovery vs catalog pollu-
   tion) and state it.
7. SourceChapterID encodes "mangaId/chapterId" (projectsuki pattern).
8. Latest: wire Atsu recentlyUpdated into svcLatest page 1 like Suki,
   or skip in v1 — decide, with ChapterID-empty handling checked.

Plan must contain: concrete ordered steps; scope/non-goals; files to
create/change; mechanism per step; checks proving each step (fixture
tests, go vet/test, live verify on read.mybini.tech: merged series
with Atsu variant, gap chapter only Atsu has, fuller-pages promotion,
AVIF page through /i/, /api/version 1.0.28); deploy path (sandbox
build CGO_ENABLED=0 ldflags version, Dockerfile.package, tar to
hermes via ts-ssh, docker swap preserving /srv/weebclone/env.txt,
127.0.0.1:8090:8080, /srv/weebclone/data:/data, commit locally, do
not push); where a choice matters, options + pick + one-line reason;
the one short Owner yes/no approval question at the end. Hard
constraints: no Turnstile bypass, no *arr storage, polite volume,
never Owner name/school in prompts, Mihon extension stays 1.7.4
(server-side merge only, no rebuild).
