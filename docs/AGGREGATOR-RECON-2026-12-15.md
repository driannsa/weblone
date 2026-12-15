# Aggregator recon — 2026-12-15

Owner idea: mine theindex.moe + wotaku.wiki aggregator lists, dynamic-analyze
where series/images come from, find a fetchable scanlation API/backend to add as
a WeebClone source. Bar: fetchable from hermes (Tokyo VPS) without Turnstile,
English catalog plausibly > WeebCentral's ~50k (or notably fresher), real page
images, stable IDs, API or clean HTML. Read-only probing, browser UA, a handful
of requests per site, all from hermes unless noted.

Excluded up front (already probed/rejected): MangaDex, Toonkotsu, MangaBall,
MangaDot, WeebCentral, MangaPill, MangaBat.

## Source lists

- **wotaku.wiki/websites** (fetched): Manga/Online, ranked-ish order:
  MangaDot, Weeb Central, **Atsumaru (atsu.moe)**, Comix (comix.li),
  Toonkotsu, **MangaFire (mangafire.to)**, OniSaga, MangaK (mangak.io),
  XComic (xcomic.me), MangaBall, MKissa (mkissa.to), MangaKatana,
  Mangahub, Dynasty Reader, MangaGo, MangaVyVy, Yaoi.me, ZinManga.
- **theindex.moe/library/manga** (browser tool blocked the domain; fetched
  from hermes, HTTP 200, Next.js): outbound links visible in SSR HTML include
  allmanga.to, comix.to, asurascans.com, animedex.fun/manga, akuma.moe,
  assortedscans.com, aidoku.app, dlraw.net, arc-relight.com, anidream.to.
  Entry metadata is client-rendered; full annotated list not extracted.

## Ranked results

| Site | Catalog claim | Wall from hermes? | API? | Image CDN | Verdict |
|---|---|---|---|---|---|
| **Atsumaru** atsu.moe | Medium (EverythingMoe #5; "medium catalog, slower updates") | **No** — home/series/read/API all 200 | **Yes, JSON** (see below) | Own: cdn.atsu.moe (AVIF) | **Top pick to wire** |
| **Comix** comix.li (ex comix.to; mirrors comix.st/.ws) | "Biggest library" of current aggregators (EverythingMoe #2, Comick successor) | No on homepage (200, 424 KB SSR) | Not found in HTML; SPA, needs JS-bundle recon | Not identified yet; metadata links mangabaka/anilist/MAL/mangadex | Biggest prize, needs one deeper recon pass |
| **MangaKatana** mangakatana.com | Medium | No (200 SSR) | No; HTML scrape, page URLs obfuscated in JS token array | i1.mangakatana.com/token/… | Workable scraper, decode step needed |
| **MKissa** mkissa.to | AllManga-family, large | No (200; /manga 200, SSR search links) | Unknown; likely AllAnime-style GraphQL | cdn.mkissa.net | Plausible, unproven chapter path |
| **ZinManga** zinmanga.net | Old aggregator, medium | No (200) | No; dated HTML | img-r1/r2.2xstorage.com, cdn.zinmanga1.com | Fetchable but stale/dated |
| **MangaFire** mangafire.to | Large (EverythingMoe #3) | Homepage shell 200 (4.7 KB SPA); /ajax/manga/search returned HTML shell, not JSON | Known ajax + vrf token scheme; Maki lists it as "requires FlareSolverr" | s.mfcdn.nl | Effectively walled for plain curl |
| **Asura Scans** asurascans.com | Scanlator, manhwa-heavy, ~hundreds | Homepage 200 (790 KB SSR), **series page 403** | No | cdn.asurascans.com | Walled where it matters |
| OniSaga, XComic, MangaHub, MangaGo, MangaVyVy, Kagane, Manganato, Akuma | various | **403 Cloudflare "Just a moment"** | — | — | Dead for server-side fetch |
| MangaK mangak.io | — | 404 + Turnstile in page | — | — | Dead |

## Evidence — top candidates

### 1. Atsumaru (atsu.moe) — real unauthenticated JSON API

- `GET /` 200 (117 KB), series links `/manga/<shortId>` (e.g. `/manga/8zlR`),
  chapter links `/read/<mangaId>/<chapterId>` — stable short IDs.
- Series page SSR 200 (179 KB) with chapter list in HTML.
- **Chapter API** (leaked by the reader's own inline prefetch script):
  `GET https://atsu.moe/api/read/chapter?mangaId=8zlR&chapterId=Vi4B2g`
  → 200 JSON: `readChapter.pages[]` with `image`, `width`, `height`,
  `aspectRatio`; also `scanlationMangaId`. No auth, no cookies sent.
- Page image `https://cdn.atsu.moe/static/pages/Vi4B2g/d64f5ef459b80450.avif`
  → 200, 25,717 B, `image/avif`, plain curl, no Referer needed.
  (AVIF note: imgproxy resize path must handle or pass through AVIF.)
- Other API routes in bundle: `/api/home2/recommended`, `/api/home2/bingeWorthy`
  (returned `{"items":[]}` unauthenticated), `/api/rs/recs/next/{id}`.
  Search appears SSR/HTML-driven (`/explore?search=…` returned the SPA shell
  size, results not in HTML — search endpoint still to be found; series/chapter
  fetch is proven, search is the one gap).
- Dynamic origin: own CDN, own uploads (`/api/uploads/…/pages/{sha256}` in
  bundle), metadata cross-linked to MangaBaka (`api.mangabaka.org`) and
  comick.dev — i.e. a Comick-descendant catalog with self-hosted images, not
  hotlinking scanlator CDNs. Aidoku source exists ("data is public, page
  images are direct links").
- Weakness vs bar: catalog is **medium, not >50k**, updates slower. It wins on
  fetchability/API/freshness-per-series, not breadth.

### 2. Comix (comix.li) — biggest catalog, API not yet located

- Homepage 200 from hermes, 424 KB, no challenge markers. comix.to now
  redirects to a domain-move page; mirrors comix.st / comix.ws exist.
- Homepage HTML embeds rich external metadata links (mangabaka.org ×138,
  mangaupdates ×132, anilist ×124, MAL ×77, mangadex ×65) — series records
  carry cross-source IDs, great for merge matching.
- No `/api/` refs and no series hrefs in homepage HTML (SPA; data loaded by
  JS bundles under `/assets/build/…`). Third-party scrapers exist
  (itznan/comixapi FastAPI wrapper; Aidoku source), so a backend exists —
  it just needs a JS-bundle/network recon pass to locate. Aidoku notes
  "protected pages" sometimes need renderer backoff, so expect some
  anti-bot on chapter endpoints.
- Verdict: only candidate plausibly **bigger than WeebCentral**; worth one
  focused follow-up recon (bundle grep for fetch endpoints) before building.

### 3. MangaKatana — clean SSR scraper target

- Home 200 (136 KB), series `/manga/<slug>.<numericId>`, chapter
  `/manga/<slug>.<id>/c<number>` — stable numeric IDs.
- Chapter page 200 (75 KB); page image URLs are in an obfuscated JS array
  (`i1.mangakatana.com/token/<token>/0.jpg`, string-munging function present).
  Mihon extension exists, so the decode is known/reproducible, but it is a
  decode step that can break when they rotate the obfuscation.
- Own image host; hCaptcha script present on pages (not blocking curl reads).

### Others

- **MKissa**: home + `/manga` 200 SSR, `/search/manga?sortBy=Top&isManga=true`
  links present, images cdn.mkissa.net. Chapter path not probed. AllManga
  lineage suggests a GraphQL API (api.allanime.day style) — untested.
- **ZinManga**: 200, images on 2xstorage (Bato/MangaPark storage family),
  dated WordPress-era HTML. Fetchable, low value.
- **MangaFire**: 4.7 KB SPA shell; ajax search returned the shell. Known
  vrf-token + FlareSolverr requirement in other tools. Skip.
- **Asura**: homepage SSR 200 with cdn.asurascans.com images, but series
  page 403 from hermes. Skip unless IP reputation changes.
- **Walled (403 Just a moment)**: OniSaga, XComic, MangaHub, MangaGo,
  MangaVyVy, Kagane, Manganato (301→ww3 + challenge), Akuma. MangaK:
  404 + Turnstile.

## Recommendation

1. **Wire Atsumaru first** as priority-3 source: proven unauthenticated JSON
   chapter API + own-CDN images + stable IDs from hermes today. Remaining
   recon before building: find its search endpoint (bundle/network), confirm
   AVIF handling in imgproxy, estimate catalog size/overlap vs WeebCentral.
2. **One deeper Comix recon pass** (JS bundle endpoint hunt) — it's the only
   candidate that beats WeebCentral on breadth; if its chapter endpoint is
   plain-fetchable, it becomes the primary addition instead.
3. MangaKatana as fallback scraper if both above disappoint.

No sign-ups, no builds, ~35 polite read-only requests total.

## Addendum — 2026-12-15 afternoon (while planner quota-blocked)

### AVIF gap closed (code-read, no probe needed)
`imgproxy.fetchOnce` falls through to the original body when `tryResize`
fails, and Go's `imaging.Decode` cannot decode AVIF, so Atsumaru AVIF pages
pass through unresized with their original `image/avif` type. The disk cache
already maps `image/avif` <-> `.avif`. Consequence: `?w=` data-saver widths
are silently ignored for Atsumaru pages (full-size AVIF served; AVIF is
already small). Only missing piece to build: allowlist `cdn.atsu.moe` in
`imgproxy.New`. Search endpoint still unfound.

### Missed candidate: ProjectSuki (projectsuki.com)
Not in the wotaku/theindex lists extracted this morning; surfaced via
Mangarr's gateway source table, which lists it as aggregator, protection
**None**, English, 480 req/min, no Android solver — same class as Atsumaru
and WeebCentral (https://mangarr.github.io/wiki/gateway/sources/).
- Scanlator upload hub: chapters carry the scanlation group per chapter
  (e.g. Apotheosis ch.1301, English, ManhuaPlus) — closest match yet to the
  owner's "fetch from the scanlation, not the aggregator" idea.
- Catalog looks much larger than Atsumaru's medium: book IDs past 198,479,
  Drama genre alone paginates to page 246. (ID ceiling is not a series
  count; treat as breadth signal, not a number.)
- Plain SSR HTML: `/book/<numericId>` series pages with full chapter list,
  covers/pages on own host (`projectsuki.com/images/gallery/<id>/...`).
  Stable numeric IDs. Existing Go grabber (elboletaire/manga-downloader)
  proves the scrape path.
- Cons: search is clunky (no simple pagination per EverythingMoe-derived
  lists), HTML scrape not JSON API, freshness unproven — needs the same
  hermes probe (wall? chapter page images fetchable? latest-update recency?)
  before it can displace Atsumaru.

## Phase A addendum — 2026-12-15 15:37 WIB (per AGENTS.md plan)

### ProjectSuki probed from hermes — PASS, wireable scraper
- No wall: home/search/book/read all 200, no Turnstile markers.
- Search SSR: `GET /search?q=Vagabond` 200 with `/book/<numericId>` results.
  `/api/book/search` exists in main.js but returned empty 200 unauthenticated.
- Series: `/book/<id>` SSR; metadata (alt titles, author, status, genres,
  description) + full chapter list when uploads exist (235 KB page,
  `/read/<bookId>/<chapterId>/1` links, `/group/<id>` scanlator credit;
  chapter dropdown labels "196 - <title> - Asura Scans").
  Caveat: metadata-only books exist (Vagabond /book/387 has zero chapters).
- Pages: read page carries one image
  `https://projectsuki.com/images/gallery/<bookId>/<hash>/001` (webp,
  253 KB, plain fetch 200, last-modified same day = fresh). Page N image
  naming quirk: 001-009 then 0011/0015/0022 ("00"+N). Page count via
  overflow redirect: /read/<book>/<chapter>/999 -> 302 to last page (/22).
- Catalog: book IDs past 207,958; adult-heavy; no MAL/AniList IDs seen.
- Verdict: closest to scanlator-direct, fresh, but HTML scrape + page-count
  hack + metadata-only holes.

### Atsumaru search SOLVED — Typesense proxy, unauthenticated
- Bundle recon: quickSearch fetches
  `GET /collections/manga/documents/search?q=..&query_by=title,englishTitle,otherNames,authors,acronyms&query_by_weights=4,3,2,2,1&filter_by=hidden:!=true&page=1&per_page=12&infix=off,off,fallback,off,off`
  (Typesense params; include_fields carries id/title/poster/status/year).
  Verified live: q=Vagabond -> found 7, first hit id 1y53s.
- Catalog size: q=* found **41,940** series (vs WeebCentral ~50k).
- Series SSR embedded JSON: anilistId, malId, mangaBakaId, mangaUpdatesId,
  comickHid, synopsis; chapters embedded descending (Vagabond 327..1).
  Merge matching will be exact via MAL/AniList IDs.
- `/api/search/popular` also unauthenticated JSON.
- Verdict: every Atsumaru gap from the morning recon is now closed
  (search, metadata, chapters, catalog size). Strongest wire candidate.

### Comix bundle hunt DONE — effectively walled, scored out
- Homepage + series page SSR 200 with embedded JSON, AniList/MAL/MU/MangaBaka
  links, covers on comix.li itself fetchable.
- Chapter page is an 8 KB shell, no page images; search client-side only.
- API exists but token-signed: /api/v1/manga/<hid>, /api/v1/chapters/<id>
  -> 403 {"message":"Missing token.","code":"missing_token"}.
- Bundles obfuscated (string-array; secure-*.js mints token). Replicating
  token = reverse-engineering protection, fragile, out of scope.
- Verdict: fails Phase A stop rule. Atsumaru vs ProjectSuki decides.
