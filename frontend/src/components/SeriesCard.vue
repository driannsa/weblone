<template>
  <li ref="rootEl" :class="{ 'has-overlays': hasOverlays }">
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
                ref="coverImg"
                :class="{ loaded: coverLoaded }"
                :src="coverSrc"
                alt=""
                width="180"
                height="258"
                loading="lazy"
                decoding="async"
                @load="coverLoaded = true"
                @error="onCoverError"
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
            ref="coverImg"
            :class="{ loaded: coverLoaded }"
            :src="coverSrc"
            alt=""
            width="180"
            height="258"
            loading="lazy"
            decoding="async"
            @load="coverLoaded = true"
            @error="onCoverError"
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
import { computed, onBeforeUnmount, onMounted, ref, useSlots, watch } from 'vue'
import { px, prefetchSeries, prefetchChapter, enqueueViewportPrefetch } from '../api.js'

// The one card (card-unification): Home, Browse and Library all
// render through this component so the cover, title, meta and
// tags can never drift apart again. Default rendering is the
// plain linked card, unchanged. A consumer that needs controls
// on the cover (the Library: a remove button, a resume chip, a
// progress pill) passes the overlay-tl / overlay-tr / overlay-bl
// slots; the cover then gets its own link so the controls stay
// real, separate elements instead of nesting inside the card
// link. meta2 renders one extra meta line under the tags;
// unset, nothing renders. A cover that is missing or fails to
// load is replaced by the paper plate (M1): the series title
// set in serif on the paper surface, framed by a hairline.
const props = defineProps({
  s: { type: Object, required: true },
  to: { type: String, default: '' },
  meta2: { type: String, default: '' },
  // Parents flag the first screenful; viewport prefetch warms
  // the detail (only) once the card is visible and idle.
  viewportPrefetch: { type: Boolean, default: false },
})

const rootEl = ref(null)
let vpObserver = null
onMounted(() => {
  if (!props.viewportPrefetch || (props.to && props.to.startsWith('/chapter/'))) return
  if (typeof IntersectionObserver === 'undefined' || !rootEl.value) return
  vpObserver = new IntersectionObserver(
    (entries) => {
      if (!entries.some((e) => e.isIntersecting)) return
      vpObserver.disconnect()
      const enqueue = () => enqueueViewportPrefetch(props.s.id)
      if (typeof requestIdleCallback === 'function') {
        requestIdleCallback(enqueue, { timeout: 2000 })
      } else {
        setTimeout(enqueue, 300)
      }
    },
    { rootMargin: '200px' },
  )
  vpObserver.observe(rootEl.value)
})
onBeforeUnmount(() => {
  if (vpObserver) vpObserver.disconnect()
})

const slots = useSlots()
const hasOverlays = computed(() => !!(slots['overlay-tl'] || slots['overlay-tr'] || slots['overlay-bl']))

const coverFailed = ref(false)
// One delayed retry before the No-cover plate: a transient 429
// or network blip must not blank the cover for the session.
const coverRetry = ref(0)
const coverSrc = computed(() =>
  props.s.cover ? px(props.s.cover, 360) + (coverRetry.value === 2 ? '&r=1' : '') : '',
)
function onCoverError() {
  if (coverRetry.value === 0) {
    coverRetry.value = 1
    setTimeout(() => {
      coverLoaded.value = false
      coverRetry.value = 2
    }, 2000)
  } else if (coverRetry.value === 2) {
    coverFailed.value = true
  }
}
// Image settle: the cover fades in once it has actually loaded
// (the .covz rule in the scoped styles). A cover served from
// cache can finish before the load listener lands, so mount
// and cover changes also check the element directly.
const coverLoaded = ref(false)
const coverImg = ref(null)
function syncCoverLoaded() {
  const el = coverImg.value
  if (el && el.complete && el.naturalWidth > 0) coverLoaded.value = true
}
onMounted(syncCoverLoaded)
watch(
  () => props.s.cover,
  () => {
    coverFailed.value = false
    coverLoaded.value = false
    coverRetry.value = 0
  },
)
watch(coverImg, syncCoverLoaded)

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
/* Grid entrance (MOTION-PLAN item 2): cards fade-rise once on
   mount, staggered by the index the grid passes inline as
   --i (24ms per item, the delay capped at 600ms). Mount-only:
   a CSS animation runs once per element, so re-sorts and
   re-renders of an existing card never replay it. */
li {
  animation: card-in var(--dur-page) var(--ease-out) both;
  animation-delay: min(calc(var(--i, 0) * 24ms), 600ms);
}
@keyframes card-in {
  from {
    opacity: 0;
    transform: translateY(8px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
/* Image settle (item 4): the cover fades in when it loads
   instead of popping; the fixed-ratio frame means nothing
   moves while it does. */
.covz img {
  opacity: 0;
  transition: opacity 300ms var(--ease-out);
}
.covz img.loaded {
  opacity: 1;
}
@media (prefers-reduced-motion: reduce) {
  li {
    animation: none;
  }
  .covz img {
    transition: none;
    opacity: 1;
  }
}
/* Overlay variant: the global .grid rules lay the card out as
   one flex link; with overlays the li stacks a cover block and
   a text link instead, so the controls stay separate elements. */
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
/* Library overlay controls, styled here so the slot contract
   carries the treatment with it (the elements themselves are
   rendered by the consumer). */
:slotted(.presume) {
  position: absolute;
  left: 4px;
  bottom: 4px;
  font-size: 0.75rem;
  font-weight: 500;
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
  width: 2rem;
  height: 2rem;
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
  transition: opacity var(--dur-micro) var(--ease-out);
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
  font-size: 0.75rem;
  font-weight: 500;
  letter-spacing: 0.2em;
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
