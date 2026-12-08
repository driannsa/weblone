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
              ><img :src="px(s.cover, 360)" alt="" width="180" height="258" loading="lazy" decoding="async" /></span
          ></span>
        </RouterLink>
        <slot name="overlay-tr" />
        <slot name="overlay-bl" />
        <slot name="overlay-br" />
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
          ><img :src="px(s.cover, 360)" alt="" width="180" height="258" loading="lazy" decoding="async" /></span
      ></span>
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
import { computed, useSlots } from 'vue'
import { px, prefetchSeries, prefetchChapter } from '../api.js'

// The one card (card-unification): Home, Browse and Library all
// render through this component so the cover, title, meta and
// tags can never drift apart again. Default rendering is the
// plain linked card, unchanged. A consumer that needs controls
// on the cover (the Library: a remove button, a resume chip, a
// progress pill) passes the overlay-tr / overlay-bl / overlay-br
// slots; the cover then gets its own link so the controls stay
// real, separate elements instead of nesting inside the card
// link. meta2 renders one extra meta line under the tags;
// unset, nothing renders.
const props = defineProps({
  s: { type: Object, required: true },
  to: { type: String, default: '' },
  meta2: { type: String, default: '' },
})

const slots = useSlots()
const hasOverlays = computed(() => !!(slots['overlay-tr'] || slots['overlay-bl'] || slots['overlay-br']))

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
  color: var(--bg);
  background: var(--fg);
  border: 0;
  padding: 0.5em 0.9em;
}
:slotted(.presume:hover) {
  background: color-mix(in srgb, var(--fg) 84%, var(--bg));
}
/* The Library's progress pill: an ink block with tabular
   numerals. The round shape is a deliberate, owner-ordered
   exception to the square-corners rule (docs/DESIGN-RULES.md
   records it) — it applies to the pill only. */
:slotted(.ppill) {
  position: absolute;
  right: 4px;
  bottom: 4px;
  font-size: 0.72rem;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
  color: var(--bg);
  background: var(--fg);
  padding: 0.28em 0.75em;
  border-radius: 999px;
}
:slotted(.premove) {
  position: absolute;
  top: 4px;
  right: 4px;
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
</style>
