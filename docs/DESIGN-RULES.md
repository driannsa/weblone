# Editorial — Style Reference (CANONICAL — owner-supplied 2026-12-09)

> This file is the owner's design spec, saved verbatim. It is the standing
> default for every WeebClone UI change: new UI is built to it, and reviews
> check against it. Where older code deliberately diverges (e.g. the
> Reader's always-dark palette), the divergence is flagged, not silently
> "fixed". The pill on Library covers (border-radius: 999px, owner-ordered
> 2026-12-09) is a recorded exception to the no-radius rule.

> A serif magazine spread on warm paper — order carried by whitespace and a single hairline, not by panels.

**Theme:** light

Editorial borrows its logic from print: the layout language of high-end magazines and newspapers. All expression sits in size steps, a serif headline face and the breathing room between blocks. Color retreats to one soft black on a warm cream canvas. Hierarchy is built from opacity (text at /60 and /40, borders at /10) and tracking (tight headlines, open labels), while depth comes from whitespace and 1px rules — no shadows, no radii, no gradients. A single warm accent is allowed as long as it stays under two percent of a viewport, for quote marks and selection states.

## Colors

| Name | Value | Token | Role |
|---|---|---|---|
| Ink | `#1c1c1c` | `--color-ink` | Body copy, headings, 1px rules and the fill of inverted bands. The only dark in the system; a softer black than #000 to keep the print feel from turning harsh. |
| Paper | `#f9f8f6` | `--color-paper` | The page canvas. Every default background uses it; warmer than white, closer to paper, easier to read for long stretches. |
| Graphite | `#6b7280` | `--color-graphite` | Secondary copy, captions, dates and supporting notes. Reach for it when hierarchy needs to recede instead of shrinking the type. |
| Mauve | `#816d70` | `--color-mauve` | The only warm accent. Restricted to quote marks and selection states, never more than two percent of a viewport. |

## Typography

### serif — Every heading, pull quote and figure. The serif is the identifying move; without it the page collapses into grey text on cream.

- **Substitute:** Georgia, 'Times New Roman', 'Songti SC', serif
- **Weights:** 400, 500
- **Sizes:** 28, 36, 48, 60, 72
- **Line height:** 1.05 (display), 1.15 (headings), 1.7 (body)
- **Letter spacing:** -0.02em on display, 0.2em on labels

### sans-serif — Body copy, buttons, labels and navigation. Always paired with the serif headline face; carries all functional text.

- **Substitute:** Inter, system-ui, -apple-system, sans-serif
- **Weights:** 400, 500, 700
- **Sizes:** 12, 14, 16
- **Line height:** 1.05 (display), 1.2 (headings), 1.7 (body)
- **Letter spacing:** -0.01em on display, 0.2em on labels

### Type Scale

| Role | Family | Weight | Size | Line Height | Letter Spacing | Token |
|---|---|---|---|---|---|---|
| display | serif | 400 | 72px | 1.05 | -0.02em | `--text-display` |
| heading-lg | serif | 400 | 48px | 1.1 | -0.02em | `--text-heading-lg` |
| heading | serif | 400 | 36px | 1.2 | -0.01em | `--text-heading` |
| subheading | serif | 400 | 28px | 1.3 | — | `--text-subheading` |
| body-lg | sans-serif | 400 | 16px | 1.7 | — | `--text-body-lg` |
| body | sans-serif | 400 | 14px | 1.7 | — | `--text-body` |
| label | sans-serif | 500 | 12px | 1.4 | 0.2em | `--text-label` |

## Spacing & Layout

**Base unit:** 8px
**Density:** airy

### Spacing Scale

| Name | Value | Token |
|---|---|---|
| 8 | 8px | `--spacing-8` |
| 16 | 16px | `--spacing-16` |
| 24 | 24px | `--spacing-24` |
| 32 | 32px | `--spacing-32` |
| 48 | 48px | `--spacing-48` |
| 64 | 64px | `--spacing-64` |
| 96 | 96px | `--spacing-96` |
| 128 | 128px | `--spacing-128` |
| 160 | 160px | `--spacing-160` |

### Border Radius

| Element | Value |
|---|---|
| cards | 0 |
| buttons | 0 |
| inputs | 0 |
| images | 0 |

- **Page max-width:** 1200px
- **Section gap:** 96px
- **Card padding:** 24px
- **Element gap:** 8px

## Components

### Contrast Lockup Button

**Role:** Primary action: Read Story, Subscribe

Ink fill, paper text, 1px ink border, square corners. Type at 12px / weight 500 / uppercase / 0.2em tracking; padding 16px 32px. On hover the fill and text swap, 200ms ease.

- **Sizes:** padding 16px 32px; label 12px
- **States:** rest: ink on paper inverted; hover: paper fill, ink text; focus-visible: 2px ink outline, 2px offset

### Underline Text Link

**Role:** Secondary action and navigation: View All

No fill, no border, 12px uppercase at 0.2em tracking. The underline is a 1px rule in the current color, parked at scale-x 0 from the right and sweeping in from the left on hover over 500ms with cubic-bezier(0.16, 1, 0.3, 1).

- **States:** hover: underline scale-x 0 to 1; focus-visible: 2px outline, no underline

### Hairline Card

**Role:** Article card and list row

A 1px ink rule at /10 across the top, 24px padding above the content, no radius, no shadow, no background. Hover deepens the rule to /40 over 500ms; the inner image scales to 1.02 over 600ms.

- **States:** hover: rule /10 to /40, image 1 to 1.02

### Section Label

**Role:** Section classification and column name

Uppercase at 12px, weight 500, 0.2em tracking, in graphite, preceded by a 24px long, 1px ink rule with 12px of air between rule and text. No decoration beyond the rule.

### Pull Quote

**Role:** Pull quote inside long-form copy

28 to 36px serif italic at 1.3 line height, indented 24px on both sides, hanging off a 2px ink rule on the left, 32px of air above and below. Quote marks take the mauve accent at 1.5x the body size.

## Do's and Don'ts

### Do

- Serif for headings, sans-serif for body — always as a pair
- Build greys from opacity: text at /60 and /40, borders at /10, instead of introducing new colors
- Keep section spacing at 96px or more, container padding between 24px and 48px
- Labels stay uppercase at 12px, weight 500, with 0.2em tracking
- Reserve italic for subtitles and pull quotes, never for inline emphasis
- Interaction is underline reveal or color inversion, around 500ms

### Don't

- Do not introduce any other chromatic accent. The sole exception is Mauve #816d70 for quote marks and selected states, under two percent of the viewport
- No shadows for depth — whitespace and 1px rules carry it
- Never use pure black #0a0a0a or cool white #fafafa as the base
- Headings must not fall back to sans-serif
- No border radius anywhere: cards, buttons, inputs, images
- No gradients, background patterns or decorative geometry
- Do not crowd; a spare screen beats a packed one

## Surfaces

| Level | Name | Value | Purpose |
|---|---|---|---|
| 0 | Paper | `#f9f8f6` | Page canvas |
| 1 | Ink Band | `#1c1c1c` | Inverted blocks: footer, CTA band, quote sections |

## Elevation

- **None:** `none`
- **Hairline:** `1px solid rgba(28,28,28,0.1)`

## Imagery

Photography first: low saturation, warm cast, full-bleed crops. People or still life both work as long as the image reads as a magazine spread. No illustration, no patterns, no icon system; when a diagram is needed, draw it in 1px ink rules so the page still reads as paper.

## Layout

Single column capped at 1200px over an eight-column grid. The hero splits 45/55 (text / image); body sections run one or two columns with a 48px gutter. Section rhythm is 96 to 128px, container padding 24px on mobile and 48px on desktop. Reading measure stays under 34em; break the line rather than adding a third column.

## Agent Prompt Guide

### Implementation Contract

- Use the requested page, user task and real content as the brief. Implement only the requested scope; identify missing business information instead of inventing data or capabilities.
- Inspect the current project, stack and components first. Reuse its structure, routes, dependencies and components; do not rebuild unrelated pages or features.
- Use the project's breakpoints to adapt columns and spacing for narrow and desktop screens. Preserve hierarchy and prevent accidental horizontal overflow.
- For interactions in scope, support keyboard focus and reduced motion, with applicable disabled, loading, empty and error states.
- Run the project's existing checks after implementation. Report only tests and visual checks actually run, and list unverified behavior.

QUICK COLOR REFERENCE:

- text: `#1c1c1c`
- background: `#f9f8f6`
- muted: `#6b7280`
- accent: `#816d70`
- border: `rgba(28,28,28,0.1)`

## Similar Brands

- **Kinfolk** — Same warm cream base, serif headings and deliberately low information density, almost no color
- **The Gentlewoman** — Turns magazine section names into 12px uppercase labels separated by a single hairline
- **Aesop** — Monochrome system with restrained italic quotes; depth from whitespace and rules rather than shadow

## Quick Start

```css
:root {
  /* Colors */
  --color-ink: #1c1c1c;
  --color-paper: #f9f8f6;
  --color-graphite: #6b7280;
  --color-mauve: #816d70;

  /* Typography — Scale */
  --text-display: 72px;
  --leading-display: 1.05;
  --tracking-display: -0.02em;
  --text-heading-lg: 48px;
  --leading-heading-lg: 1.1;
  --tracking-heading-lg: -0.02em;
  --text-heading: 36px;
  --leading-heading: 1.2;
  --tracking-heading: -0.01em;
  --text-subheading: 28px;
  --leading-subheading: 1.3;
  --text-body-lg: 16px;
  --leading-body-lg: 1.7;
  --text-body: 14px;
  --leading-body: 1.7;
  --text-label: 12px;
  --leading-label: 1.4;
  --tracking-label: 0.2em;

  /* Typography — Weights */
  --font-weight-regular: 400;
  --font-weight-medium: 500;
  --font-weight-bold: 700;

  /* Spacing */
  --spacing-unit: 8px;
  --spacing-8: 8px;
  --spacing-16: 16px;
  --spacing-24: 24px;
  --spacing-32: 32px;
  --spacing-48: 48px;
  --spacing-64: 64px;
  --spacing-96: 96px;
  --spacing-128: 128px;
  --spacing-160: 160px;

  /* Layout */
  --page-max-width: 1200px;
  --section-gap: 96px;
  --card-padding: 24px;
  --element-gap: 8px;
  --density: airy;

  /* Border Radius */
  --radius-cards: 0;
  --radius-buttons: 0;
  --radius-inputs: 0;
  --radius-images: 0;

  /* Surfaces */
  --surface-paper: #f9f8f6;
  --surface-ink-band: #1c1c1c;
}
```

## Owner amendments — 2026-12-09 unslop pass

**REVOKED — owner decision 2026-12-09 (pure Editorial restoration, see the entry at the foot of this document). The 8px control radius and sentence-case button labels recorded below no longer apply.**

Recorded so future work does not "fix" these back:

- **Buttons and controls** no longer follow the no-radius and uppercase-label rules above. They use an **8px border radius** and **sentence-case labels at weight 500** (standard button 0.875rem, small 0.8125rem, letter-spacing 0.01em). This covers `.btn` and the whole control family (chips, segmented controls, dropdown and pagination buttons, the filters toggle, theme and zen buttons, the account icon strip).
- The no-radius and uppercase-label rules **still apply** to cards, inputs, images and layout. The serif kicker / section-label system was left at 12px uppercase, 0.2em tracking by this pass — **superseded the same day by the stage-2 amendment below**, which retired the uppercase label treatment everywhere.
- **The colour theme is unchanged.** No colour value was altered by the pass; the ink/paper/graphite/mauve palette and every surface assignment stand as written above.
- The Hairline Card hover image scale is retired: covers now sit still on hover. The rest of the card treatment (hairline deepening, whitespace, no shadow) stands.

## Owner amendments — 2026-12-09 unslop stage 2 (labels)

**REVOKED — owner decision 2026-12-09 (pure Editorial restoration). The sentence-case label rule recorded below no longer applies; labels are 12px uppercase at 0.2em tracking again. The tabular-figures note in this section was not a styling amendment and stays in force.**

The owner picked the unslopped prototype, so the label treatment changed app-wide the same day:

- **Labels are sentence case now.** The 12px uppercase / 0.2em tracking label rule is retired. Every label — kickers and section labels, tabs, the wordmark, rail and tab-bar navigation, filter and settings legends, form-row labels, tag chips, the Resume chip, the NO COVER plate label, the reader's retry-plate and end-of-chapter micro-labels — is set sentence case at weight 500 maximum, 0.01em tracking, and never smaller than 12px (0.75rem). The canonical label descriptions above have been updated to match; new labels follow them, not the retired uppercase rule.
- **Figures are tabular.** Counts and meta that render numbers (result counts, chapter-row meta, rail and hero stats, card meta) use tabular numerals so columns of figures hold still.
- **The colour theme is unchanged** by this pass too: no colour value was altered, and colour roles stand as written above.

## Owner amendments — 2026-12-09 unslop stage 3 (inputs)

**REVOKED — owner decision 2026-12-09 (pure Editorial restoration). The 8px input radius recorded below no longer applies; inputs and selects are square again. The recorded control heights (2.5rem, 2rem in the small context) were box metrics, not a styling amendment, and remain as built. The retired borderless serif-underline search treatment stays retired.**

The owner extended the control family to the text inputs and selects the same day:

- **Inputs and selects are controls now.** Text/search inputs and selects (the app search, the Browse/Library filter fields, sort and per-page selects, the genre panel's filter field, the series source-policy select) use the control spec: **8px border radius**, **2.5rem (40px) height** — 2rem (32px) where a select already pairs with the small `.btn-sm` context — horizontal padding 0.75rem, 0.875rem sentence-case type, the hairline border as before, and a focus state of border `var(--fg)` under the global focus-visible outline. The app search's old borderless serif underline treatment is retired with this amendment.
- **Panels stay square.** Dropdown panels, suggestion lists, cards and images keep radius 0; only the controls themselves round, including a control that lives inside a panel.
- **The colour theme is unchanged** by this pass too: focus uses the existing `--fg` variable, and no colour value was altered.

## Owner amendment — 2026-12-09 rail exception

**REVOKED / MOOT — owner decision 2026-12-09 (pure Editorial restoration). The rail values this exception protected are now simply the app-wide Editorial values, and the account-block exception is revoked: the account cells are back on the R3 uppercase micro-label treatment (0.6rem, 0.18em tracking, weight 500).**

Later the same day the owner ordered the desktop rail/sidebar restored to its pre-unslop styling, with the unslop treatment kept ONLY on the rail's account block:

- **The rail is exempt from the stage-2 label rule.** The wordmark, `.railnav` items and the rail-foot stat labels keep the original treatment (uppercase, 0.2em tracking, original sizes and row rhythm: nav rows 2.75rem min-height, 0.7rem padding). This is a deliberate owner exception, not a missed conversion — do not re-convert the rail in future passes.
- **The account block keeps its unslop values** (the rhythm-pass spacing and the sentence-case icon-strip cells from stage 1). Everything outside the rail — tab bar, topbar, kickers, tabs, inputs — follows the stage 2/3 amendments as written.

## Owner amendment — 2026-12-09 Library unslop pass

**REVOKED in its styling amendments — owner decision 2026-12-09 (pure Editorial restoration). The Library's controls take the Editorial label treatment and square corners like everything else. The box metrics recorded below (the 2.5rem seg box, the 0.25rem form-label gap, the StateBlock spacing, the 2rem remove hit box) were not styling amendments and remain as built.**

A Library-scoped tidy-up the same day, bringing the Library's controls onto the exact control-family spec the earlier stages set:

- **Segmented controls match the standard control size.** `.seg button` is 2.5rem (40px) min-height with 0 1rem padding — the same box as `.btn` — and the `.seg` row gap is 0.5rem, so the Library filter row no longer renders taller than the sort/search row above it. The segmented pressed state has a single owning rule (the ink `var(--fg)` / `var(--bg)` one); the older shadowed accent-based declarations are removed, with no change to the rendered pressed state.
- **Form-row label gap is on the grid.** `.frow label` stacks its caption and field with a 0.25rem (4px) gap.
- **State blocks follow the caps.** The StateBlock title is weight 500 like everything else, its message uses the `--muted` token instead of an opacity fade, and its spacing sits on the 0.25rem grid (0.25rem message offset, 1rem above the action button). The error title keeps its accent colour.
- **The card remove button is a small control.** The Library card's remove (×) hit box is 2rem × 2rem like `.btn-sm`, with a 15px icon; it keeps its square corners, hairline border and hover/focus reveal.
- **The colour theme is unchanged** by this pass too: no colour value was altered, and the Library progress pill, Resume chip and cover dimming stand as the owner set them.

## Owner decision — 2026-12-09 pure Editorial restoration

The owner revoked the unslop amendments above (stages 1–3, the rail exception and the Library pass) on the same day they were made. **Pure Editorial, as written in the core sections of this document, applies app-wide again:**

- **Labels** are 12px, uppercase, 0.2em tracking, weight 500, never bold — kickers and section labels, tabs, legends and form labels, tag chips, card type meta, genre state labels, the per-page label, the Resume chip, the NO COVER plate label, the reader's plate and end-of-chapter micro-labels, rail and tab-bar navigation, and the account block's micro-labels (0.6rem at 0.18em tracking — the R3 treatment).
- **Buttons, controls, inputs and selects are square** (border-radius 0). The primary button is the Contrast Lockup Button from the core spec: ink fill, paper text, 1px ink border, hover inversion. Ghost buttons keep their pre-unslop surface fill and hairline border.
- **One definition per component.** The stylesheet's base + Editorial-override rule pairs were merged into single rules carrying the Editorial values, so no component is defined twice.
- **Exceptions that stand** (neither is an unslop amendment): the Library progress pill keeps its 999px radius (owner round-3 call), and the Reader keeps its always-dark palette, a deliberate divergence from the theme system.
- **Not styling amendments, kept as built:** the control heights and box metrics the passes normalized (2.5rem standard / 2rem small controls, the seg box, StateBlock spacing, the 2rem remove hit box) and the tabular-figures treatment of counts and meta.
