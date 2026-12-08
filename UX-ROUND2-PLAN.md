# Library / Detail UX Round 2 — Build Plan

Plan written by Muse from the owner's feedback on the shipped Library
rebuild (2026-12-09). DeepSeek has produced zero output on every plan and
review call today; per the owner's standing fallback ("if deepseek died
plan on ur own behafl") Muse plans, and DeepSeek gets one bounded review
chance on the finished build.

## Owner's feedback, translated into work items

### 1. Library card: progress becomes a cover pill; covers dimmed

The meta2 caption line under the title mixes "chapter read" and "chapter
available" in one truncated line. Remove it.

- Delete the `meta2` caption from Library cards (SeriesCard's `meta2`
  prop may stay for compat or be removed — Library stops passing it).
- New pill overlay on the cover, bottom-right (Resume chip stays
  bottom-left): content is read count / available total from the same
  `info()` data the sort already uses:
  - in progress: `12 / 44`
  - caught up: `✓ 44`
  - not started, total known: `0 / 44`
  - availability unknown: no pill (never fabricate numbers).
- Pill style: ink block (`var(--fg)` background, `var(--bg)` text),
  small tabular numerals. The owner explicitly asked for a pill:
  `border-radius: 999px` on the pill ONLY — a deliberate, owner-ordered
  exception to the square-corners rule; do not round anything else.
- Dim Library covers so the pill and Resume chip carry contrast: in the
  Library grid only, cover images get `filter: brightness(0.84)` plus a
  soft dark gradient at the cover's bottom edge (overlay div or
  box-shadow inset — no drop shadows). Home/Browse covers unchanged.
  Implement via a Library-scoped class on the grid or a SeriesCard prop;
  keep the default card path untouched.
- Sort/filter/search behaviour from the previous build stays identical
  ("Most unread" keeps using the same counts).

### 2. MAL account moves to the rail; Library band deleted

Current state: the MAL band lives at the top of Library.vue (account
name, sync button, connect/disconnect); the rail (App.vue) has a stats
block, a source-attribution toggle row, and a theme toggle row.

- Rail foot gains ONE account row, at the theme toggle's level:
  `[MAL avatar] [name] [Logout] [Sync] [theme toggle]`.
  - Linked: avatar = MAL profile picture (small square, Editorial
    style), name = MAL username, Logout = existing disconnect call,
    Sync = existing `syncMal()` from `src/mal.js` with the button
    showing progress and the result summary (`reportParts`/`errorText`)
    as a small line under the row.
  - Not linked: the row shows a `Connect MAL` button (→ `/api/mal/login`)
    and the theme toggle; no avatar/name/logout/sync.
  - The theme toggle moves INTO this row (icon button, same
    aria-label behaviour); delete the standalone theme `themerow`.
- Backend: the row needs name + picture. Check what `/api/mal/status`
  already returns; MAL's `/users/@me` provides `name` and `picture`.
  If status lacks them, extend the status payload server-side (fetch
  @me with the stored token, cache it in memory per account; failures
  leave the fields empty and the row falls back to the username /
  an initial block). No token values ever reach the frontend beyond
  what status already exposes.
- Library.vue: delete the entire MAL band (markup, state, styles).
  The OAuth result handling (`?mal=connected` / `?mal=error`, currently
  in Library.vue ~line 404) moves to App.vue: show the outcome as a
  small dismissible note in the rail under the account row. The OAuth
  callback redirect target stays whatever the backend uses today —
  App.vue is mounted on every route, so the note works regardless.
- MAL sync behaviour itself (push/pull/import, isolation) is untouched.

### 3. MAL cover fallback for manga missing from our sources

Owner: some manga he reads aren't in WeebCentral/MangaPill, so their
library covers are blank. Fall back to MAL's own cover art.

- Backend `internal/mal/mal.go`: the mangalist request (~line 247)
  currently asks for `list_status,num_chapters,alternative_titles`.
  Add `main_picture` to the fields and carry the picture URL through
  the `/api/mal/list` payload to the frontend (follow the existing
  field plumbing).
- `src/mal.js`: when importing a MAL entry into the library, or when a
  sync refresh touches an existing entry, if the catalog cover is
  empty/missing use the MAL `main_picture` (medium or large) as the
  entry's cover. Never overwrite a non-empty catalog cover.
- Covers render through the existing `px()` /img proxy path — verify
  the proxy serves `cdn.myanimelist.net` URLs (check the host-allow
  logic in imgproxy; if hosts are learned/restricted, make sure MAL
  CDN hosts pass, following the existing mechanism — do not punch a
  general open-proxy hole beyond what the current design already
  allows for cover hosts).
- Scope: library entries only. No new search endpoint, no series-page
  changes.

### 4. Series page genres become browse links

- `Series.vue` renders `s.tags` as a tag list with a "+N more"
  expander. Make each tag a `RouterLink` to Browse with that genre
  pre-set as an INCLUDE filter, using Browse's existing query-param
  scheme (Browse.vue round-trips its filter state through
  `route.query` — read lines ~290–390 and use the exact keys it
  consumes on load; if Browse only writes but never reads the genre
  params, add the read side minimally).
- Keep the tag visuals (existing `.tag` style) and the expander; add
  the standard hover affordance used by other linked chips.

### 5. Fix the series description

Root cause, verified live 2026-12-09: the description served for
One Piece is literally `Read One Piece Manga online for free` —
WeebCentral's SEO boilerplate, not a synopsis.

- Backend, in the series-detail assembly (find where `description`
  is chosen/merged): treat boilerplate as missing. Boilerplate =
  matches `^Read .+ online for free` style patterns, or contains
  "online for free", or is a stub under ~60 chars with no sentence.
  When the primary description is boilerplate/missing, fill from the
  best alternate synopsis the merge already has access to (the other
  source's synopsis, or the AniList bridge description if the detail
  path carries it — check what is actually available and use it;
  AniList text needs `<br>`→newline and tag stripping, plus trimming
  a trailing "(Source: ...)" credit).
- Do not fabricate a synopsis when no source has one: empty stays
  empty (the template already hides an empty description).
- Frontend: `.desc` gets `white-space: pre-line` so paragraph breaks
  in real synopses render.
- Go test: a series whose primary description is the One Piece
  boilerplate string ends up with the alternate synopsis; a series
  with a real primary synopsis keeps it.

### 6. Source attribution: debug mode only

`store.advancedMode()` (persisted flag or `?advanced=1` session) is
the single gate. In normal mode NOTHING in the UI may name, count, or
offer sources.

- Reader.vue: the settings "Chapter source" switcher fieldset
  (~lines 59–71, renders variant `source_name`s) is currently ungated
  — gate the whole fieldset behind `advancedMode()`.
- App.vue rail: remove the "Source attribution on/off" toggle row.
  The persisted flag remains settable from the Advanced view (add the
  toggle there if it doesn't exist — Advanced.vue is reachable via
  `?advanced=1`, which is the debug entry point).
- Audit sweep (grep `source_name`, `srcbadge`, `sources` across
  frontend): Series.vue badges and Sources section are already gated
  — verify, don't assume. Anything else ungated gets gated. The
  Advanced and Matches views stay as they are (already debug-only).

## Non-goals

- No merge-logic changes beyond the description choice (§5).
- No MAL sync semantics changes; no token handling changes.
- Home/Browse cards unchanged; Reader behaviour unchanged apart from
  hiding the source switcher in normal mode.
- No new dependencies.

## Verification

- `cd backend && ~/workspace/system/go-fresh/bin/go build ./... &&
  go vet ./... && go test ./...`
- `cd frontend && npm run build && npm run lint`
- Grep proofs: no MAL band remains in Library.vue; Reader.vue's source
  fieldset is inside an `advancedMode()` gate; no `themerow` theme
  toggle remains in App.vue (theme lives in the account row).
- Hand-check (code-level): pill states for reading/caught-up/
  not-started/unknown; rail row in linked and unlinked states;
  genre link lands on Browse with the genre included; One Piece
  description test passes.
- Report: files changed, test results, how Browse's genre query keys
  worked out, what /api/mal/status already carried vs what was added,
  deviations with reasons.
