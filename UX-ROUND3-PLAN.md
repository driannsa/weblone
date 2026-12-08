# Library Revision Round 3 — Build Plan (owner-picked prototypes)

The owner reviewed the shipped round-2 Library, rejected the layout
("what is this mess?"), asked for prototypes, and picked on 2026-12-09:
**A3** (card overlay), **R3** (rail account row), **M1** (missing-cover
plate). Build exactly those — nothing else is redesigned. All styling
follows `docs/DESIGN-RULES.md` (the canonical Editorial spec): labels
12px / 500 / 0.2em uppercase, hairlines, no shadows, no gradients,
square corners except the progress pill (owner's recorded exception).

## 1. Card overlay — A3 (Library only)

Current state: Resume chip bottom-left + progress pill bottom-right
(round 2); the remove × sits top-right on hover.

- Progress pill moves to the **top-right** of the cover. Content
  unchanged: `414 / 422` in progress, `✓ 44` caught up, `0 / 44` not
  started, absent when availability is unknown.
- The remove × moves to the **top-left** (the pill owns top-right now).
  Hover reveal + touch fallback behaviour unchanged.
- New **progress hairline** at the very bottom edge of the cover: a
  3px track in translucent paper (`rgba(249,248,246,.35)`) with the
  read fraction filled in solid paper — fraction = (furthest-read
  index + 1) / total from the same `info()` data. Caught up = full
  bar. Not started = empty track only (or no bar — builder's call,
  but be consistent). Availability unknown = no bar.
- The bottom-right pill (`overlay-br` usage from round 2) is removed
  from Library. Resume chip stays bottom-left, unchanged.
- Implement via SeriesCard slots/props as before; Home/Browse default
  rendering must stay byte-identical.

## 2. Rail account row — R3 (App.vue)

Replace the round-2 single-line row (avatar + name + text buttons —
it overflowed: name truncated, theme toggle clipped).

- **Identity line:** avatar (30px square, object-fit cover; initial
  block fallback as today) + MAL username (flexible width, ellipsis).
- **Icon strip** under it, separated by a hairline: three equal cells,
  each an icon (inline SVG, currentColor) over a 9–10px uppercase
  micro-label (0.18em tracking, graphite/muted):
  **Sync · Logout · Theme**.
  - Sync cell triggers the existing `syncMal()`; while syncing, the
    cell shows a busy state (label "Syncing"); the result summary
    line under the row stays as round 2 built it.
  - Logout cell = existing session logout (`malLogout`).
  - Theme cell = the existing theme toggle (icon swaps moon/sun).
- **Unlinked state:** identity line shows the initial block + the
  text "MyAnimeList"; the strip has two cells: **Connect** (→
  `/api/mal/login`) and **Theme**. Unconfigured state keeps round 2's
  dim "MAL not configured" treatment + Theme cell.
- OAuth result note (`?mal=connected/error`) stays where round 2 put
  it (App.vue, under the row).
- No text buttons remain in the account row. Rail stats block above
  is untouched.

## 3. Missing cover — M1 paper plate (SeriesCard)

- When a card's cover URL is empty OR the cover image fails to load
  (img `error` event), the cover area shows the **paper plate**:
  paper background (`var(--bg)`), 1px hairline frame inset, centered
  serif series title, and a small "NO COVER" micro-label above it
  (10px, 0.22em, muted). Overlays (Resume, pill, ×, progress bar)
  still render on top of the plate.
- Build it into SeriesCard's cover rendering so every grid benefits;
  when the image loads normally, rendering is unchanged. The plate
  title uses the card's own title (no new data).
- Dark theme: the plate inverts with the existing theme tokens (paper
  plate = the theme's `--bg` surface, ink = `--fg`).

## 4. Stale-cover auto-refresh (backend + Library)

Owner's blank covers are stale URLs stored in localStorage at import
time; the catalog's current covers load fine (verified: Vagabond).

- Extend `GET /api/library-availability` to include the catalog's
  current `cover` per series id (same store-only lookup; update the
  OpenAPI schema + the existing availability tests).
- Library: when applying availability results, if the returned cover
  differs from the stored entry cover, update `store.library[id]`
  (persisted via the existing store save) — including replacing an
  empty cover. Never downgrade: if the catalog cover is empty, keep
  the stored one.

## Non-goals

- No other layout changes. Sort/filter/search, captions data, MAL
  sync semantics, Reader, Series page: untouched.
- No new dependencies.

## Verification

- `cd backend && ~/workspace/system/go-fresh/bin/go build ./... &&
  go vet ./... && go test ./...` (availability tests updated for the
  new `cover` field).
- `cd frontend && npm run build && npm run lint`.
- Grep proofs: no `overlay-br` pill usage remains in Library.vue;
  the account row contains no text buttons (Sync/Logout/Theme are
  icon-strip cells); plate markup exists in SeriesCard.
- Report: files changed, test results, deviations with reasons.
