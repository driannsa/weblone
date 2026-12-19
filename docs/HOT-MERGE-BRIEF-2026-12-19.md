# Hot merge + chapter-title guard — brief (2026-12-19)

Status: prepped, not built. Planner gate runs after owner pick, per protocol.
Context: 1.0.28 Atsumaru priority 2, 1.0.29 Atsu Latest + duplicate-copy
cleanup, 1.0.30 live-search merge. This is the leftover half of improvement
item 1 ("Hot is WeebCentral-only") plus the small item-6 title bug.

## Verified in 1.0.30 code / live

- `svcHot` (backend/internal/httpapi/svc.go) calls only
  `source.Get("weebcentral").Hot(ctx, sort)`. Frontend Home.vue slices the
  result to 12, with Weekly / Monthly / All-time tabs
  (`weekly_views` / `monthly_views` / `total_views`).
- Atsumaru `Hot()` already exists (atsumaru.go): `GET /api/home2/popular`,
  parsed by the same `atParseHome` as Latest (comics only, deduped).
  Verified live 2026-12-19: 40 items, e.g. Witch Hat Atelier,
  The Knight Only Lives Today, Blue Lock. No sort parameter upstream —
  one popularity list regardless of tab.
- ProjectSuki `Hot()` also exists but is just its Latest feed standing in;
  merging that into Hot would duplicate the Latest section. Exclude Suki.
- Chapter titles are last-sync-wins: store.go chapter upsert does
  `UPDATE chapters SET title=?` for any non-empty title from whichever
  source synced last. Atsu chapter titles carry a scanlator suffix
  (`atChapterTitle`), Suki titles carry the group too, so a real chapter
  title from WeebCentral can be replaced by "… (Scanlator)" after an
  Atsu/Suki sync, and flip back on the next WeebCentral sync.

## Proposed design

### Hot merge (main)

- In `svcHot`, after the WeebCentral list, also fetch Atsumaru `Hot()`
  fail-soft (down source contributes nothing, same as Latest merge).
- Ingest + dedupe by canonical series ID, exactly like svcLatest.
- Ordering is the owner-visible choice, because Home slices to 12 —
  appending Atsu after WeebCentral would be invisible:
  - **A. Interleave** (recommended): alternate WC / Atsu by rank
    (WC#1, Atsu#1, WC#2, Atsu#2, …), deduped. Top 12 becomes ~6+6;
    Atsu-only popular series (manhwa-heavy list) actually surface.
  - **B. WC-first, Atsu fills**: keep WC order, insert Atsu-only titles
    after WC's top 8. Hot stays mostly WeebCentral.
- Tabs: Atsu has no weekly/monthly split. Merge only on the default
  Weekly tab; Monthly / All-time stay pure WeebCentral (their sort is
  the point of those tabs). Alternative: merge on all tabs with the
  same Atsu list — simpler, but the tabs stop meaning what they say.
- No frontend change needed for A/B (same listItem shape, slice stays 12).
  `hot2:` cache key already includes sort; keep 5-min TTL.

### Chapter-title guard (small, same ship)

- In the store chapter upsert, only overwrite an existing title when the
  incoming source outranks (or equals) the source that set it — simplest
  version needing no schema change: never overwrite a non-empty title
  with one that ends in a parenthesised scanlator/group suffix; and
  strip that suffix comparison before deciding. If a schema touch is
  acceptable, `chapters.title_source` + priority compare is cleaner.
- Existing polluted titles self-heal on next sync from a cleaner source;
  no backfill migration.

## Out of scope

- Adult filter (owner dropped it 2026-12-19).
- Mihon extension source list (stays 1.7.4 at owner order).
- College-WiFi image test (needs owner's campus result first).
- The one unnamed ULID series row (needs a targeted prod look, separate).

## Verification when built

- `/api/hot?sort=weekly_views` live: interleaved sources present, no
  duplicate canonical IDs, Atsu-only title in top 12; monthly unchanged.
- Sync a series with Atsu + WeebCentral copies; chapter title stable
  across sync order.
- Full Go suite green; planner plan + review named (Token Lab DeepSeek,
  V4-Flash while V4.1-Flash 503s under load; NIM Nemotron fallback only).
