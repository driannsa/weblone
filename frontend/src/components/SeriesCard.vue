<template>
  <li :class="{ 'has-overlays': hasOverlays }">
    <template v-if="hasOverlays">
      <span class="covwrap">
        <RouterLink
          class="covlink"
          :to="to || `/series/${s.id}`"
          @pointerenter="arm"
          @pointerleave="disarm"
          @focus="fire"
          @pointerdown="fire"
        >
          <span class="cov"
            ><span class="covz"
              ><img
                v-if="s.cover && !coverFailed"
                :src="px(s.cover, 360)"
                alt=""
                width="180"
                height="258"
                loading="lazy"
                decoding="async"
                @error="coverFailed = true"
              /><span v-else class="plate" role="img" :aria-label="s.title"
                ><span class="plateframe"
                  ><span class="platelabel">No cover</span><span class="platetitle">{{ s.title }}</span></span
                ></span
              ></span
            ></span
          >
        </RouterLink>
        <slot name="overlay-tl" />
        <slot name="overlay-tr" />
        <slot name="overlay-bl" />
        <span v-if="progress != null" class="cardbar" aria-hidden="true"
          ><i :style="{ width: `${Math.min(1, Math.max(0, progress)) * 100}%` }"></i
        ></span>
      </span>
      <RouterLink
        class="txtlink"
        :to="to || `/series/${s.id}`"
        @pointerenter="arm"
        @pointerleave="disarm"
        @focus="fire"
        @pointerdown="fire"
      >
        <span class="t">{{ s.title }}</span>
        <span class="m">
          <template v-if="s.kind"
            ><b class="type">{{ s.kind }}</b> · </template
          >{{ s.status }}<template v-if="s.year"> · {{ s.year }}</template>
        </span>
        <span v-if="s.tags && s.tags.length" class="tagrow">
          <i v-for="t in s.tags.slice(0, 3)" :key="t">{{ t }}</i>
        </span>
        <span v-if="meta2" class="m m2">{{ meta2 }}</span>
      </RouterLink>
    </template>
    <RouterLink
      v-else
      :to="to || `/series/${s.id}`"
      @pointerenter="arm"
      @pointerleave="disarm"
      @focus="fire"
      @pointerdown="fire"
    >
      <span class="cov"
        ><span class="covz"
          ><img
            v-if="s.cover && !coverFailed"
            :src="px(s.cover, 360)"
            alt=""
            width="180"
            height="258"
            loading="lazy"
            decoding="async"
            @error="coverFailed = true"
          /><span v-else class="plate" role="img" :aria-label="s.title"
            ><span class="plateframe"
              ><span class="platelabel">No cover</span><span class="platetitle">{{ s.title }}</span></span
            ></span
          ></span
        ></span
      >
      <span class="t">{{ s.title }}</span>
      <span class="m">
        <template v-if="s.kind"
          ><b class="type">{{ s.kind }}</b> · </template
        >{{ s.status }}<template v-if="s.year"> · {{ s.year }}</template>
      </span>
      <span v-if="s.tags && s.tags.length" class="tagrow">
        <i v-for="t in s.tags.slice(0, 3)" :key="t">{{ t }}</i>
      </span>
      <span v-if="meta2" class="m m2">{{ meta2 }}</span>
    </RouterLink>
  </li>
</template>

<script setup>
import { computed, ref, useSlots, watch } from 'vue'
import { px, prefetchSeries, prefetchChapter } from '../api.js'

// The one card (card-unification): Home, Browse and Library all
// render through this component so the cover, title, meta and
// tags can never drift apart again. Default rendering is the
// plain linked card, unchanged. A consumer that needs controls
// on the cover (the Library: a remove button, a resume chip, a
// progress pill) passes the overlay-tl / overlay-tr / overlay-bl
// slots; the cover then gets its own link so the controls stay
// real, separate elements instead of nesting inside the card
// link. meta2 renders one extra meta line under the tags;
// unset, nothing renders. progress (0..1) draws the read
// fraction as a hairline bar at the cover's bottom edge;
// unset, no bar. A cover that is missing or fails to load is
// replaced by the paper plate (M1): the series title set in
// serif on the paper surface, framed by a hairline.
const props = defineProps({
  s: { type: Object, required: true },
  to: { type: String, default: '' },
  meta2: { type: String, default: '' },
  progress: { type: Number, default: null },
})

const slots = useSlots()
const hasOverlays = computed(() => !!(slots['overlay-tl'] || slots['overlay-tr'] || slots['overlay-bl']))

const coverFailed = ref(false)
watch(
  () => props.s.cover,
  () => {
    coverFailed.value = false
  },
)

// Warm the target's metadata once the pointer shows intent (90ms dwell),
// immediately on keyboard focus or tap. Click then renders from cache.
let timer = null
function fire() {
  clearTimeout(timer)
  if (props.to && props.to.startsWith('/chapter/')) prefetchChapter(props.to.slice(9))
  else prefetchSeries(props.s.id)
}
function arm() {
  clearTimeout(timer)
  timer = setTimeout(fire, 90)
}
function disarm() {
  clearTimeout(timer)
}
</script>

<style scoped>
/* Overlay variant: the global .grid rules lay the card out as
   one flex link; with overlays the li stacks a cover block and
   a text link instead, and the cover zoom follows the whole
   card's hover, not just the cover link's. */
.covwrap {
  position: relative;
  display: block;
}
.covlink,
.txtlink {
  display: block;
  width: auto;
  height: auto;
  color: var(--text);
  text-decoration: none;
}
.txtlink {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.grid > li.has-overlays {
  display: block;
}
.has-overlays:hover .covz,
.has-overlays:focus-within .covz {
  transform: translateZ(0) scale(1.05);
}

/* Library overlay controls, styled here so the slot contract
   carries the treatment with it (the elements themselves are
   rendered by the consumer). */
:slotted(.presume) {
  position: absolute;
  left: 4px;
  bottom: 4px;
  font-size: 0.66rem;
  font-weight: 600;
  letter-spacing: 0.2em;
  text-transform: uppercase;
  text-decoration: none;
  /* Cover overlays are pinned to ink/paper in BOTH themes (owner's
     call, 2026-12-09): on top of cover art they must not invert
     with the theme the way page chrome does. */
  color: #f9f8f6;
  background: #1c1c1c;
  border: 0;
  padding: 0.5em 0.9em;
}
:slotted(.presume:hover) {
  background: color-mix(in srgb, #1c1c1c 84%, #f9f8f6);
}
/* The Library's progress pill: an ink block with tabular
   numerals, top-right of the cover (A3). The round shape is a
   deliberate, owner-ordered exception to the square-corners
   rule (docs/DESIGN-RULES.md records it) — it applies to the
   pill only. */
:slotted(.ppill) {
  position: absolute;
  top: 4px;
  right: 4px;
  font-size: 0.72rem;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
  /* Pinned ink/paper like .presume — see the note there. */
  color: #f9f8f6;
  background: #1c1c1c;
  padding: 0.28em 0.75em;
  border-radius: 999px;
}
:slotted(.premove) {
  position: absolute;
  top: 4px;
  left: 4px;
  width: 22px;
  height: 22px;
  padding: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
  line-height: 1;
  color: var(--text);
  background: var(--bg);
  border: 1px solid var(--line);
  border-radius: 0;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s ease;
}
.has-overlays:hover :slotted(.premove),
.has-overlays:focus-within :slotted(.premove) {
  opacity: 1;
}
@media (hover: none) {
  :slotted(.premove) {
    opacity: 0.85;
  }
}

/* Progress hairline (A3): a 3px translucent-paper track at the
   cover's bottom edge, the read fraction filled in solid
   paper. Rendered only when a consumer passes progress. */
.cardbar {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 3px;
  background: rgba(249, 248, 246, 0.35);
}
.cardbar i {
  display: block;
  height: 100%;
  background: #f9f8f6;
}

/* Paper plate (M1) for a missing or failed cover: the paper
   surface, an inset hairline frame, the series title in serif
   and a NO COVER micro-label. Theme tokens carry it, so the
   plate inverts with the theme like the page does. */
.plate {
  position: absolute;
  inset: 0;
  display: block;
  background: var(--bg);
}
.plateframe {
  position: absolute;
  inset: 8px;
  border: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  padding: 0.75rem;
  text-align: center;
}
.platelabel {
  font-size: 0.6rem;
  font-weight: 500;
  letter-spacing: 0.22em;
  text-transform: uppercase;
  color: var(--muted);
}
.platetitle {
  font-family: Georgia, 'Times New Roman', Times, serif;
  font-size: 0.95rem;
  line-height: 1.3;
  letter-spacing: -0.01em;
  color: var(--fg);
}
</style>
