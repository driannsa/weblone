# Library + Design Consistency Rebuild — Plan

Planner: Muse (DeepSeek via OpenCode hung with zero output on 2026-12-09; the owner authorized planning on Muse's behalf in that case). Written as instructions for the building agent.

## Owner's complaints (the spec)

1. The Library view drifted from the app's Editorial design rules.
2. The Library card does not match the homepage card — inconsistent. Review EVERY view's design against the rules, not just the Library.
3. Library lacks basic UX: sort, filter, last chapter read, available chapters.

## The Editorial rules (authoritative; set 2026-10-26, reaffirmed 2026-11-05)

- Headings and card titles: Georgia, 'Times New Roman', Times, serif; weight 400; letter-spacing -0.02em. Card titles turn italic on hover/focus.
- Labels and buttons: uppercase, letter-spacing 0.2em, ~0.72rem, weight 600. Primary action = inverted ink block (var(--fg) background, var(--bg) text).
- Hairline borders (1px solid var(--line)) only where the pattern calls for them; square corners everywhere (border-radius: 0); NO shadows anywhere.
- Monochrome palette from the existing tokens: --bg paper #F9F8F6, --fg/--text ink #1C1C1C, --muted, --faint, --line, --surface-2; dark theme inverts via the existing [data-theme] system. No new colors except the existing muted error tone already used in the app.
- Covers: aspect-ratio 3/4.3, object-fit cover, slow 1s cubic-bezier(0.22,0.61,0.36,1) zoom to scale(1.05) on hover/focus.
- Meta lines: small (0.76rem), var(--faint) or var(--muted), single line with ellipsis where the existing pattern does that.
- Section headers: the .kicker pattern (small uppercase tracked tag + serif h2).

## Verified current state (audit baseline, from the code on 2026-12-09)

- Homepage/Browse card = components/SeriesCard.vue + global .grid/.cov/.covz/.t/.m/.tagrow styles in frontend/src/assets/style.css: NO border, NO padding; cover bare; serif title; meta line "kind · status · year"; up to 3 tags; grid is 3 cols mobile / 5 cols >=44rem, gap 1rem 0.9rem.
- Library card (views/Library.vue scoped .pcard): HAS a 1px border and 6px padding (boxed look the homepage card does not have); grid auto-fill minmax(150px,1fr) / 102px mobile; title letter-spacing -0.01em (rule: -0.02em); caption shows only the progress label or "Not started" — no totals, no unread count; sort is hard-coded addedAt desc; no sort/filter UI.
- Library MAL band: .sync-account is serif weight 700 (rule: 400). The MAL band's behaviour must not change; only style drift gets fixed.
- Library data: store.library (localStorage wc_lib): id -> {title, cover, tags, addedAt}; store.progress: id -> {chapterId, label, ...}; read-chapter sets live in the store (check store.js for the exact shape). Chapter availability (how many chapters a series has, what the next chapter is) is NOT in the local entry.

## Scope

### A. Full design audit (all views + components)

Audit Home, Browse, Series, Library, Matches, Reader, Advanced, Legal, plus components/SeriesCard.vue, SkeletonGrid.vue, StateBlock.vue, and the global style.css, against every Editorial rule above. Produce a short AUDIT list in the build report: each deviation found, file/line, and the fix applied. Fix every deviation that is a clear rule violation (weights, spacing, radii, shadows, stray colors, non-serif titles). Do NOT redesign anything that already complies; do not change layouts beyond what consistency requires. If a deviation looks intentional (e.g. Reader page ergonomics), leave it and flag it in the report instead of changing it.

### B. One card everywhere

Make the Library render through the same card as Home/Browse so consistency holds by construction:

- Extend components/SeriesCard.vue with optional slots/props for overlay content (top-right action, bottom-left chip) and an optional second meta line, keeping the default rendering byte-identical for Home/Browse.
- Library uses SeriesCard inside the same .grid list pattern as Home/Browse (same columns and gaps). Library-specific pieces, all in the existing visual language:
  - Resume chip: the existing ink-block style (as .presume today), positioned on the cover bottom-left, linking to the progress chapter.
  - Remove: the existing hover x at cover top-right (keep the touch fallback opacity).
  - Meta line 1: same format as homepage (kind · status · year) when the data is available locally; library entries may lack kind/status/year — degrade to what exists, never fabricate.
  - Meta line 2 (the caption, see C): progress/availability text in the same faint meta style.
- Delete the now-dead .pgrid/.pcard/.pcov/.pt/.pm scoped styles from Library.vue. Keep .presume/.premove only if still needed after the move (prefer moving them into the shared card's slot styling).

### C. Library UX: sort, filter, real captions

Controls row above the grid, styled as the app styles controls elsewhere (uppercase tracked small labels, hairline borders, square corners, ink-block for the active state):

- Sort (persist in localStorage key wc_lib_sort): Recently added (default, current behaviour), Recently read, Title A-Z, Most unread.
- Filter (persist in wc_lib_filter): All / Reading (has progress and unread remain) / Not started / Caught up. Plus a title text search (the app's existing input styling).
- Empty state for "no entries match this filter" via StateBlock, distinct from the empty-library state.
- Caption (meta line 2) per card, from local progress + server availability:
  - Not started: "Not started · N chapters" (N = available total when known).
  - In progress: "Read to {lastReadLabel} · {unread} new" or "· next {nextLabel}".
  - Caught up: "Caught up · {total} chapters".
  - If availability is unknown (fetch failed/pending): show progress only, exactly like today ("{label}" / "Not started"). Never block rendering on availability.

Availability data mechanism (pick this one): a batch endpoint in the Go backend, GET /api/library-availability?ids=<csv of series ids>, returning per id {total: number, latestLabel: string, nextAfter: {id,label} optional} computed from the catalog the server already holds. Frontend fetches once per Library mount for all ids (chunk at 100 ids if needed), caches in memory + localStorage (wc_lib_avail, 6h TTL), and computes unread = total - readCount where readCount derives from the local read set / progress position — the building agent must check how store.js represents read chapters and progress, and define unread precisely in the report (chapters after the furthest-read chapter that exist in the catalog). If the store cannot support an exact count for a series, fall back to total + last-read label only. Add a Go test for the endpoint (empty ids, unknown id, normal case) and register it in the OpenAPI doc like the other routes if the doc pattern requires it.

MAL band: behaviour untouched; fix the .sync-account weight to 400; check its other styles against the rules during the audit.

### D. Verification (all must pass before the build is called done)

- cd backend && go build ./... && go vet ./... && go test ./...
- cd frontend && npm run build (and npm run lint if configured).
- Grep proof: no "border-radius" other than 0 and no "box-shadow" in Library.vue and SeriesCard.vue; no font-weight 700 on serif elements introduced by this change.
- Serve the built app locally and screenshot the Library and Home at desktop + mobile widths; the cards must be visually indistinguishable in construction (same cover ratio, title treatment, meta style, grid rhythm).
- Functional checks by hand: each sort order reorders correctly; each filter hides/shows the right entries; a caught-up series shows the caught-up caption; killing the availability endpoint (or an unknown id) still renders cards with progress-only captions.

## Non-goals

- No backend changes beyond the availability endpoint. No MAL changes beyond the one style fix. No Reader changes beyond audit-flagged clear violations. No new dependencies. No comment-style changes (match each file's existing style).
- The Mihon extension and its hard-coded production baseUrl are out of scope.

## Done looks like

Library cards are the homepage cards (same component), wearing Resume/remove/caption extras in the same language; sort + filter + search work and persist; every caption tells last-read, next, total, and unread remaining or caught-up; the audit list shows every other view checked with deviations fixed or flagged; all builds/tests green with screenshot proof.
