<template>
  <div v-if="error" class="error" role="alert">
    <template v-if="errorMsg"
      >{{ errorMsg
      }}<a v-if="errLink" :href="errLink" target="_blank" rel="noopener">
        Open it there <Icon name="arrow-up-right" :size="14" /></a
      ></template
    >
    <template v-else>Could not load. Check your connection and try again.</template>
  </div>
  <template v-else-if="ch">
    <RouterLink class="back" :to="`/series/${ch.series_id}`">
      <Icon name="nav-arrow-left" /> {{ ch.label || 'Chapters' }}
    </RouterLink>
    <h1 class="vh">{{ ch.label || 'Chapter' }}</h1>

    <details class="settings">
      <summary>Reader settings</summary>
      <div class="sbody">
        <fieldset>
          <legend>Reading mode</legend>
          <div class="seg" role="group" aria-label="Reading mode">
            <button
              v-for="[v, l] in modes"
              :key="v"
              type="button"
              :aria-pressed="store.readMode === v"
              @click="store.readMode = v"
            >
              {{ l }}
            </button>
          </div>
          <p class="hint">Paged shows one page at a time — swipe, tap the edges, or use ← →.</p>
        </fieldset>
        <fieldset v-if="store.readMode === 'paged'">
          <legend>Direction</legend>
          <div class="seg" role="group" aria-label="Reading direction">
            <button type="button" :aria-pressed="!store.rtl" @click="store.rtl = false">Left to right</button>
            <button type="button" :aria-pressed="store.rtl" @click="store.rtl = true">Right to left</button>
          </div>
          <p class="hint">Right-to-left flips page turns, arrow keys and tap zones (manga order).</p>
        </fieldset>
        <fieldset>
          <legend>Keyboard</legend>
          <button class="btn btn-ghost btn-sm" type="button" @click="showHelp = true">Keyboard shortcuts (?)</button>
        </fieldset>
        <fieldset>
          <legend>Image quality</legend>
          <div class="seg" role="group" aria-label="Image quality">
            <button
              v-for="[v, l] in qualities"
              :key="v"
              type="button"
              :aria-pressed="store.quality === v"
              :title="qdesc[v]"
              @click="setQuality(v)"
            >
              {{ l }}
            </button>
          </div>
          <p class="hint">Lower quality loads faster on slow connections.</p>
        </fieldset>
        <fieldset v-if="advanced && ch.variants && ch.variants.length > 1">
          <legend>Chapter source</legend>
          <div class="seg" role="group" aria-label="Chapter source">
            <button
              v-for="v in ch.variants"
              :key="v.id"
              type="button"
              :aria-pressed="v.id === ch.id"
              @click="switchVariant(v)"
            >
              {{ v.source_name }}<span v-if="v.page_count"> · {{ v.page_count }}p</span>
            </button>
          </div>
          <p class="hint">The same chapter from another source. Your choice is remembered for this chapter.</p>
        </fieldset>
        <fieldset v-if="store.readMode === 'strip'">
          <legend>Parallel downloads</legend>
          <div class="seg" role="group" aria-label="Parallel downloads">
            <button
              v-for="n in [1, 2, 4, 6]"
              :key="n"
              type="button"
              :aria-pressed="store.parallel === n"
              @click="store.parallel = n"
            >
              {{ n }}
            </button>
          </div>
          <p class="hint">How many pages download at once. Higher is faster on good Wi-Fi.</p>
        </fieldset>
      </div>
    </details>

    <div v-if="showHelp" class="help-overlay" role="dialog" aria-modal="true" aria-labelledby="kh-h">
      <div class="help-card">
        <h2 id="kh-h">Keyboard shortcuts</h2>
        <ul>
          <li><kbd>←</kbd> / <kbd>→</kbd> — previous / next page (paged) or chapter (strip)</li>
          <li><kbd>A</kbd> / <kbd>D</kbd> — same as <kbd>←</kbd> / <kbd>→</kbd></li>
          <li><kbd>W</kbd> / <kbd>S</kbd> — scroll up / down (strip) or turn the page (paged)</li>
          <li><kbd>?</kbd> — this help</li>
          <li><kbd>Esc</kbd> — close help</li>
        </ul>
        <button class="btn" type="button" @click="showHelp = false">Close</button>
      </div>
    </div>

    <div
      v-if="store.readMode === 'strip'"
      class="pbar"
      role="progressbar"
      aria-label="Pages loaded"
      :aria-valuemin="0"
      :aria-valuemax="total"
      :aria-valuenow="loaded"
    >
      <i :style="{ width: (total ? (loaded / total) * 100 : 0) + '%' }"></i>
    </div>
    <!-- paged mode -->
    <div
      v-if="store.readMode === 'paged' && total"
      :key="ch.id"
      class="paged"
      :class="{ zen: zenMode }"
      @touchstart.passive="tsX = $event.touches[0].clientX"
      @touchend="onSwipe"
    >
      <img
        :key="pageIdx"
        class="ppage"
        :src="pageSrc(pageIdx)"
        :alt="`Page ${pageIdx + 1} of ${total}`"
        decoding="async"
        fetchpriority="high"
        @load="onPageShown"
        @error="onPagedError"
      />
      <button class="tapzone left" type="button" aria-label="Previous page" @click="dirPrev"></button>
      <button class="tapzone mid" type="button" aria-label="Toggle controls" @click="toggleChrome"></button>
      <button class="tapzone right" type="button" aria-label="Next page" @click="dirNext"></button>
      <Transition name="zfade">
        <div v-if="zenMode && chromeVisible" class="zen-top">
          <RouterLink class="zbtn" :to="`/series/${ch.series_id}`" aria-label="Back to series"
            ><Icon name="nav-arrow-left"
          /></RouterLink>
          <span class="ztitle">{{ ch.label }}</span>
          <span class="zcount mono">{{ pageIdx + 1 }} / {{ total }}</span>
          <button class="zbtn" type="button" @click="exitZen" aria-label="Exit fullscreen">
            <Icon name="xmark" />
          </button>
        </div>
      </Transition>
      <Transition name="zfade">
        <nav v-if="zenMode && chromeVisible" class="zen-bottom" aria-label="Chapter navigation">
          <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
            ><Icon name="nav-arrow-left" /> Prev ch</RouterLink
          >
          <button v-else class="btn btn-ghost btn-sm" disabled>Prev ch</button>
          <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch <Icon name="nav-arrow-right" /></RouterLink>
          <button v-else class="btn btn-sm" disabled>Next ch</button>
        </nav>
      </Transition>
      <div v-if="!zenMode" class="pagebar" role="status">
        <button class="btn btn-ghost btn-sm" :disabled="pageIdx <= 0" @click="prevPage" aria-label="Previous page">
          <Icon name="nav-arrow-left" />
        </button>
        <span class="mono">{{ pageIdx + 1 }} / {{ total }}</span>
        <input
          class="scrub"
          type="range"
          min="0"
          :max="total - 1"
          step="1"
          :value="pageIdx"
          aria-label="Jump to page"
          @input="pageIdx = Number($event.target.value)"
        />
        <button
          class="btn btn-ghost btn-sm"
          :disabled="pageIdx >= total - 1"
          @click="nextPage"
          aria-label="Next page"
        >
          <Icon name="nav-arrow-right" />
        </button>
      </div>
    </div>

    <!-- long strip mode -->
    <div v-else-if="store.readMode === 'strip'" :key="ch.id" class="reader" :class="{ zen: zenMode }" @click="onStripTap">
      <template v-for="(p, i) in ch.pages" :key="p">
        <img
          class="page"
          :class="{ 'page-failed': failed[i] }"
          :data-src="px(p, qWidth())"
          :data-pending="pending[i] ? '1' : undefined"
          :alt="`Page ${i + 1} of ${total}`"
          :width="pageDim(i) ? pageDim(i)[0] : 800"
          :height="pageDim(i) ? pageDim(i)[1] : undefined"
          :style="dimStyle(i)"
          decoding="async"
          :ref="(el) => (imgEls[i] = el)"
        />
        <button
          v-if="failed[i]"
          type="button"
          class="pageplate"
          :class="{ 'has-dim': !!pageDim(i) }"
          :style="dimStyle(i)"
          :aria-label="`Retry page ${i + 1}`"
          @click.stop="retryPage(i)"
        >
          <span class="pageplate-frame">
            <span class="pageplate-label">Tap to retry</span>
            <span class="pageplate-title">Page {{ i + 1 }}</span>
          </span>
        </button>
      </template>
      <div class="endcard" ref="endcardEl">
        <span class="endlabel">End of {{ ch.label }}</span>
        <div class="endnav">
          <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
            ><Icon name="nav-arrow-left" /> Prev ch</RouterLink
          >
          <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch <Icon name="nav-arrow-right" /></RouterLink>
        </div>
        <span v-if="ch.next_id" class="endhint">Keep scrolling to continue</span>
      </div>
    </div>

    <!-- strip zen chrome: viewport-fixed (NOT inside the scrolling
         strip, where absolute bars would stay with page 1) -->
    <Transition name="zfade">
      <div v-if="store.readMode === 'strip' && zenMode && chromeVisible" class="zen-top szen">
        <RouterLink class="zbtn" :to="`/series/${ch.series_id}`" aria-label="Back to series"
          ><Icon name="nav-arrow-left"
        /></RouterLink>
        <span class="ztitle">{{ ch.label }}</span>
        <span class="zcount mono">{{ maxSeen + 1 }} / {{ total }}</span>
        <button class="zbtn" type="button" @click="exitZen" aria-label="Exit fullscreen">
          <Icon name="xmark" />
        </button>
      </div>
    </Transition>
    <Transition name="zfade">
      <nav v-if="store.readMode === 'strip' && zenMode && chromeVisible" class="zen-bottom szen" aria-label="Chapter navigation">
        <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
          ><Icon name="nav-arrow-left" /> Prev ch</RouterLink
        >
        <button v-else class="btn btn-ghost btn-sm" disabled>Prev ch</button>
        <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch <Icon name="nav-arrow-right" /></RouterLink>
        <button v-else class="btn btn-sm" disabled>Next ch</button>
      </nav>
    </Transition>

    <!-- strip mode: loaded count in a fixed bottom bar,
         reachable while scrolling the strip. (The page
         scrubber that used to sit here is the vertical
         progress rail below now — the horizontal slider was
         squeezed by the bar and tracked the wrong scroll.) -->
    <Transition name="stripbar">
      <div v-if="store.readMode === 'strip' && !zenMode" class="stripbar">
        <span class="pcount" role="status">{{ loaded }} / {{ total }} pages</span>
      </div>
    </Transition>

    <!-- strip mode: vertical progress rail on the right edge.
         Driven by currentPage — the topmost page on screen,
         tracked by the scroll anchor in both directions — so
         the fill follows where the reader actually is, not
         the furthest page ever reached. Dragging it scrubs
         through scrubStrip, so the preload window sweeps the
         pages it passes — the force-load gesture the old
         slider allowed. Decorative-plus-control: the stripbar
         count stays the accessible position readout. -->
    <div
      v-if="store.readMode === 'strip' && total > 1"
      class="prail"
      :class="{ zen: zenMode }"
      aria-hidden="true"
      @pointerdown="onRailDown"
      @pointermove="onRailMove"
      @pointerup="onRailEnd"
      @pointercancel="onRailEnd"
    >
      <span class="prail-track"></span>
      <i :style="{ height: railPct + '%' }"></i>
      <span class="prail-thumb" :style="{ top: railPct + '%' }"></span>
    </div>

    <button v-if="resumePage > 0 && store.readMode === 'strip' && !zenMode" class="resume-fab" type="button" @click="resumeStrip">
      Resume · {{ resumePage + 1 }} / {{ total }}
    </button>

    <nav class="rnav" aria-label="Chapter navigation">
      <div class="wrap">
        <RouterLink v-if="ch.prev_id" class="btn btn-ghost" :to="`/chapter/${ch.prev_id}`"><Icon name="nav-arrow-left" /> Prev</RouterLink>
        <button v-else class="btn btn-ghost" disabled>Prev</button>
        <RouterLink v-if="ch.next_id" class="btn" :to="`/chapter/${ch.next_id}`">Next <Icon name="nav-arrow-right" /></RouterLink>
        <button v-else class="btn" disabled>Next</button>
      </div>
    </nav>
  </template>
  <template v-else>
    <p class="vh" role="status">Loading chapter…</p>
    <div class="skel-reader" aria-hidden="true">
      <span class="skel-line skel-title"></span>
      <span class="skel-page"></span>
      <span class="skel-page"></span>
      <span class="skel-page"></span>
    </div>
  </template>
</template>

<script setup>
import { ref, reactive, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import {
  chapterDetail,
  invalidateChapter,
  prefetchChapter,
  px,
  QUALITY_WIDTH,
  clearPicksCache,
  setChapterChoice,
  pageAlternates,
} from '../api.js'
import Icon from '../components/Icon.vue'
import { store, markChapterRead, savePageProgress, advancedMode } from '../store.js'
import { useRouter, useRoute } from 'vue-router'

const router = useRouter()
const route = useRoute()

const props = defineProps({ id: { type: String, required: true } })
const ch = ref(null)
const error = ref(false)
const errorMsg = ref('')
const advanced = computed(() => advancedMode())
const errLink = computed(() => (errorMsg.value.match(/https?:\/\/\S+/) || [''])[0].replace(/\/$/, ''))
const loaded = ref(0)
const pending = ref([])
const imgEls = ref([])
const pageIdx = ref(0)
const tsX = ref(0)
const zenMode = ref(false)
const chromeVisible = ref(true)
const resumePage = ref(0)
let chromeTimer = null
const maxSeen = ref(0)
// The page at the reader's current position (strip mode),
// mirrored from the scroll anchor in updateAnchor: it moves
// in both directions, unlike maxSeen. Drives the progress rail.
const currentPage = ref(0)

const isMobileView = () => window.matchMedia('(max-width: 43.99rem)').matches

function pokeChrome() {
  chromeVisible.value = true
  clearTimeout(chromeTimer)
  chromeTimer = setTimeout(() => {
    chromeVisible.value = false
  }, 2800)
}
function toggleChrome() {
  if (chromeVisible.value) {
    chromeVisible.value = false
    clearTimeout(chromeTimer)
  } else pokeChrome()
}
function enterZen() {
  if (!isMobileView()) return
  if (!zenMode.value) {
    zenMode.value = true
    document.body.style.overflow = 'hidden'
  }
  pokeChrome()
}
function exitZen() {
  zenMode.value = false
  clearTimeout(chromeTimer)
  chromeVisible.value = true
  document.body.style.overflow = ''
}
function onStripTap() {
  // In strip zen a tap toggles the chrome, like paged's middle
  // tap zone; outside zen taps do nothing.
  if (zenMode.value) toggleChrome()
}

// ---- strip end-of-chapter: keep scrolling past the end to flow
// into the next chapter (the end card also carries the buttons) ----
const endcardEl = ref(null)
let advancedOnce = false
function endVisible() {
  const el = endcardEl.value
  if (!el) return false
  const r = el.getBoundingClientRect()
  return r.top < window.innerHeight && r.bottom <= window.innerHeight + 80
}
function goNextChapter() {
  if (advancedOnce || !ch.value || !ch.value.next_id) return
  if (store.readMode !== 'strip') return
  advancedOnce = true
  router.push(`/chapter/${ch.value.next_id}`)
}
function onWheelIntent(e) {
  if (e.deltaY > 0 && endVisible()) goNextChapter()
}
let touchStartY = null
function onTouchStart(e) {
  touchStartY = e.touches[0].clientY
}
function onTouchMove(e) {
  if (touchStartY === null) return
  if (touchStartY - e.touches[0].clientY > 30 && endVisible()) goNextChapter()
}

const modes = [
  ['strip', 'Long strip'],
  ['paged', 'Paged'],
]
const qualities = [
  ['low', 'Low'],
  ['med', 'Medium'],
  ['high', 'High'],
  ['orig', 'Original'],
]
const qdesc = { low: '600px — fastest', med: '900px — balanced', high: '1200px — sharp', orig: 'full size — slowest' }
const total = computed(() => (ch.value ? ch.value.pages.length : 0))
const qWidth = () => QUALITY_WIDTH[store.quality] ?? 900
// Silent page swaps (silent-merge A4/D4): when a page image
// fails, its alternate (same page, another variant) replaces it
// invisibly. altSrc maps page index -> swapped raw URL; each
// page gets exactly one swap attempt.
const altSrc = reactive({})
const altTried = new Set()
const pageSrc = (i) => (ch.value ? px(altSrc[i] ?? ch.value.pages[i], qWidth()) : '')

// Pages that failed even after the alternate swap (item 3):
// their strip box becomes a tap-to-retry plate instead of a
// silent hole.
const failed = reactive({})

// Server-sent page dimensions (item 2): when pageDims has an
// entry for a page, its strip box is reserved at that aspect
// ratio before the image arrives — no layout shift.
const pageDim = (i) => (ch.value && ch.value.pageDims ? ch.value.pageDims[i] : null)
const dimStyle = (i) => {
  const d = pageDim(i)
  return d ? { aspectRatio: `${d[0]} / ${d[1]}` } : undefined
}

async function swapAlternate(i) {
  if (!ch.value || altTried.has(i)) return false
  altTried.add(i)
  try {
    const r = await pageAlternates(ch.value.chapter_id || props.id, i)
    const cur = ch.value.pages[i]
    const alt = (r.alternates || []).find((u) => u && u !== cur)
    if (!alt) return false
    altSrc[i] = alt
    return true
  } catch {
    return false
  }
}

let queue = []
let active = 0
let cancelled = false
let seenObserver = null
let stripEls = []
const queuedIdx = new Set()
const counted = new Set()

// Strip preload window (item 4): only pages from WINDOW_BEHIND
// behind to WINDOW_AHEAD ahead of the current page are queued;
// everything else waits until reading reaches it. Concurrency
// stays store.parallel, enforced by pump().
const WINDOW_BEHIND = 2
const WINDOW_AHEAD = 6

// ---- strip load stability: hand-rolled scroll anchoring ----
// A page without server dimensions renders at the 55vh
// placeholder until its image lands, then takes its real
// height. When such a page sits ABOVE the reading position,
// the height change shoves everything below it and the
// reader loses their place — the snap the preload slider
// workaround masked by force-loading every page up front.
// Native scroll anchoring does not cover this reliably
// (the zen scroller is an inner overflow container full of
// content-visibility pages), so the strip anchors by hand:
// the topmost visible page and how far into it the reader
// has scrolled are tracked continuously, and whenever a
// page above that anchor settles (load, alternate swap,
// retry plate), the scroll position is re-pinned to the
// anchor. Pages at or below the anchor never move its top,
// so they need no compensation.
let anchor = null // { i, off } — off: px scrolled past the anchor page's top
function stripScroller() {
  return document.querySelector('.reader.zen')
}
function scrollTopNow() {
  const el = stripScroller()
  return el ? el.scrollTop : window.scrollY
}
function setScrollTop(v) {
  const el = stripScroller()
  if (el) el.scrollTop = v
  else window.scrollTo(window.scrollX, v)
}
function pageContentTop(img) {
  const el = stripScroller()
  const r = img.getBoundingClientRect()
  return el ? r.top - el.getBoundingClientRect().top + el.scrollTop : r.top + window.scrollY
}
function updateAnchor() {
  if (!stripEls.length) return
  const st = scrollTopNow()
  for (let i = 0; i < stripEls.length; i++) {
    const img = stripEls[i]
    if (!img) continue
    const top = pageContentTop(img)
    if (top + img.getBoundingClientRect().height > st + 1) {
      anchor = { i, off: st - top }
      currentPage.value = i
      return
    }
  }
  anchor = { i: stripEls.length - 1, off: 0 }
  currentPage.value = anchor.i
}
function restoreAnchor(changedIdx) {
  if (!anchor || changedIdx >= anchor.i) return
  const img = stripEls[anchor.i]
  if (!img) return
  const want = pageContentTop(img) + anchor.off
  if (Math.abs(want - scrollTopNow()) > 0.5) setScrollTop(want)
}
let anchorRaf = 0
function onScrollCapture() {
  if (anchorRaf) return
  anchorRaf = requestAnimationFrame(() => {
    anchorRaf = 0
    if (store.readMode === 'strip') updateAnchor()
  })
}

function fillWindow(center) {
  if (!stripEls.length || cancelled) return
  const lo = Math.max(0, center - WINDOW_BEHIND)
  const hi = Math.min(total.value - 1, center + WINDOW_AHEAD)
  const order = []
  for (let i = center; i <= hi; i++) order.push(i)
  for (let i = center - 1; i >= lo; i--) order.push(i)
  for (const i of order) {
    const img = stripEls[i]
    if (!img || img.dataset.done || queuedIdx.has(i)) continue
    queuedIdx.add(i)
    queue.push(img)
  }
  pump()
}

// Read state and progress are keyed by the CANONICAL chapter id so a
// chapter read via any source variant shows as read everywhere.
const progKey = () => (ch.value && ch.value.chapter_id) || props.id

async function switchVariant(v) {
  if (!ch.value || v.id === ch.value.id) return
  try {
    await setChapterChoice(ch.value.chapter_id, v.id)
  } catch {
    /* switch anyway */
  }
  invalidateChapter(props.id)
  invalidateChapter(ch.value.chapter_id)
  router.push(`/chapter/${v.id}`)
}

function markReadDone() {
  if (ch.value && !store.read[progKey()]) {
    markChapterRead({ ...ch.value, id: progKey() })
    clearPicksCache()
  }
  if (seenObserver) {
    seenObserver.disconnect()
    seenObserver = null
  }
}

function pump() {
  const par = store.parallel
  while (active < par && queue.length && !cancelled) {
    const img = queue.shift()
    if (!img || img.dataset.done) continue
    img.dataset.done = '1'
    active++
    const done = (_ok) => {
      active--
      if (cancelled) return
      const i = Number(img.dataset.idx)
      pending.value[i] = false
      // The settled page may have changed height (placeholder
      // → real size, or the retry plate swapping in on the
      // next tick): re-pin to the reading anchor if it sits
      // above it, now and again after Vue's flush.
      restoreAnchor(i)
      nextTick(() => restoreAnchor(i))
      // Count each page once, however many attempts it took
      // (alternate swap, retry plate) to settle.
      if (!counted.has(i)) {
        counted.add(i)
        loaded.value++
      }
      // Fallback for no-IntersectionObserver: all downloaded = read.
      // With IO available, read-state comes from actually seeing pages.
      if (loaded.value >= total.value && !seenObserver) markReadDone()
      pump()
    }
    img.addEventListener(
      'load',
      () => {
        // image settle: the page fades in via the loaded class
        img.classList.add('loaded')
        done(true)
      },
      { once: true },
    )
    img.addEventListener(
      'error',
      async () => {
        const i = Number(img.dataset.idx)
        if (await swapAlternate(i)) {
          img.addEventListener(
            'load',
            () => {
              img.classList.add('loaded')
              done(true)
            },
            { once: true },
          )
          img.addEventListener(
            'error',
            () => {
              failed[i] = true
              done(false)
            },
            { once: true },
          )
          img.src = pageSrc(i)
        } else {
          failed[i] = true
          done(false)
        }
      },
      { once: true },
    )
    img.src = img.dataset.src
  }
}

function setQuality(v) {
  if (store.quality === v) return
  store.quality = v
  load() // reload chapter with new width
}

// ---- paged mode ----
function prevPage() {
  if (pageIdx.value > 0) pageIdx.value--
  else if (ch.value?.prev_id) router.push(`/chapter/${ch.value.prev_id}`)
}
function nextPage() {
  if (pageIdx.value < total.value - 1) pageIdx.value++
  else if (ch.value?.next_id) router.push(`/chapter/${ch.value.next_id}`)
}
function onSwipe(e) {
  const dx = e.changedTouches[0].clientX - tsX.value
  if (Math.abs(dx) < 48) return
  if (dx < 0) dirNext()
  else dirPrev()
}
async function onPagedError() {
  if (await swapAlternate(pageIdx.value)) return // src swaps reactively
  onPageShown()
}

let nextPreloadedFor = ''
function preloadNextChapter() {
  const nx = ch.value && ch.value.next_id
  if (!nx || nextPreloadedFor === nx) return
  nextPreloadedFor = nx
  prefetchChapter(nx)
}

function onPageShown() {
  // preload neighbors
  for (const i of [pageIdx.value - 1, pageIdx.value + 1]) {
    if (i >= 0 && i < total.value) {
      const im = new Image()
      im.src = pageSrc(i)
    }
  }
  // Within 2 pages of the end: warm the next chapter (P2.6).
  if (pageIdx.value >= total.value - 3) preloadNextChapter()
  if (pageIdx.value >= total.value - 1) markReadDone()
}

async function initStrip() {
  pending.value = ch.value.pages.map(() => true)
  loaded.value = 0
  active = 0
  queue = []
  stripEls = []
  queuedIdx.clear()
  counted.clear()
  maxSeen.value = resumePage.value
  currentPage.value = resumePage.value
  if (seenObserver) {
    seenObserver.disconnect()
    seenObserver = null
  }
  await nextTick()
  cancelled = false
  // Query DOM directly: Vue template-ref timing is unreliable here
  // (refs may not be populated yet when elements are reused across renders).
  const els = Array.from(document.querySelectorAll('.reader img.page'))
  els.forEach((img, i) => {
    img.dataset.idx = i
  })
  stripEls = els
  // Track the furthest page actually seen: marks read at the end and
  // saves resume progress continuously.
  if ('IntersectionObserver' in window && els.length) {
    seenObserver = new IntersectionObserver((entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue
        const i = Number(e.target.dataset.idx)
        updateAnchor()
        // The preload window follows whatever is on screen.
        fillWindow(i)
        if (i > maxSeen.value) {
          maxSeen.value = i
          if (total.value - i <= 3) preloadNextChapter()
          savePageProgress(progKey(), i)
          followPage(i)
          if (i >= resumePage.value) resumePage.value = 0
        }
        if (i >= total.value - 1) markReadDone()
      }
    })
    els.forEach((img) => seenObserver.observe(img))
  }
  // Queue only the preload window around the resume point so
  // jumping back in is fast (item 4); the window follows from
  // there via the observer and the scrubber.
  fillWindow(resumePage.value || 0)
  updateAnchor()
}

function resumeStrip() {
  fillWindow(resumePage.value)
  const els = imgEls.value.filter(Boolean)
  const img = els[resumePage.value]
  if (img) img.scrollIntoView({ block: 'start', behavior: 'smooth' })
  resumePage.value = 0
  requestAnimationFrame(updateAnchor)
}

// Item 1: the URL names the page — #/chapter/<id>?p=<n>
// (1-based). An explicit ?p= beats saved progress on load;
// while reading, the URL follows the current page. The write
// goes through history.replaceState, NOT router.replace:
// the router's scroll handling answers every query-only
// navigation with window.scrollTo({ top: 0 }), which yanks
// a window-scrolled strip back to page 1 on every page turn
// (invisible in zen, where the window never scrolls).
// replaceState rewrites the hash with no navigation at all —
// nothing scrolls, no route watcher fires.
let followedP = null
// The current ?p= lives in location.hash, NOT route.query:
// followPage writes it via replaceState, which the router
// never sees, so route.query keeps whatever value the last
// real navigation carried. Both readers below parse the hash.
function hashPageParam() {
  const qs = window.location.hash.split('?')[1] || ''
  return new URLSearchParams(qs).get('p')
}
function urlPageIdx() {
  const n = Number(hashPageParam())
  if (!Number.isInteger(n) || n < 1) return -1
  return n - 1
}
function followPage(idx) {
  if (!ch.value || route.params.id !== props.id) return
  const p = String(idx + 1)
  if (hashPageParam() === p || followedP === p) return
  followedP = p
  const [path, qs] = window.location.hash.slice(1).split('?')
  const params = new URLSearchParams(qs || '')
  params.set('p', p)
  history.replaceState(history.state, '', `#${path}?${params.toString()}`)
}

async function load() {
  // Fresh chapter: no page has a swapped alternate or an attempt.
  for (const k of Object.keys(altSrc)) delete altSrc[k]
  for (const k of Object.keys(failed)) delete failed[k]
  altTried.clear()
  stripEls = []
  queuedIdx.clear()
  counted.clear()
  cancelled = true
  if (seenObserver) {
    seenObserver.disconnect()
    seenObserver = null
  }
  ch.value = null
  error.value = false
  errorMsg.value = ''
  loaded.value = 0
  active = 0
  queue = []
  imgEls.value = []
  pageIdx.value = 0
  resumePage.value = 0
  maxSeen.value = 0
  currentPage.value = 0
  followedP = null
  anchor = null
  advancedOnce = false
  try {
    ch.value = await chapterDetail(props.id)
    // Restore position: an explicit ?p= in the URL wins over
    // saved per-page progress (a shared or refreshed link lands
    // where it says); otherwise saved progress applies (cleared
    // once the chapter is marked read). Landing on ?p= feeds
    // back into saved progress through the usual save paths
    // (the paged watcher, the strip observer).
    const urlIdx = urlPageIdx()
    const fromURL = urlIdx >= 0 && urlIdx < ch.value.pages.length
    const saved = fromURL ? urlIdx : store.pageProg[progKey()] || store.pageProg[props.id] || 0
    if (saved > 0 && (fromURL || saved < ch.value.pages.length - 1)) {
      if (store.readMode === 'paged') {
        pageIdx.value = saved
        maxSeen.value = saved
      } else {
        resumePage.value = saved
      }
    }
    if (store.readMode === 'strip') {
      await initStrip()
      // A shared link names its page: go straight to it instead
      // of parking on the Resume button.
      if (fromURL && saved > 0) scrubStrip(saved)
      enterZen()
    } else if (store.readMode === 'paged') enterZen()
  } catch (e) {
    error.value = true
    // Server-supplied explanations (e.g. a source whose pages are
    // gated) are shown verbatim; transport failures stay generic.
    if (e && e.message && !e.message.startsWith('request failed')) errorMsg.value = e.message
  }
}

const showHelp = ref(false)

function dirNext() {
  store.rtl ? prevPage() : nextPage()
}
function dirPrev() {
  store.rtl ? nextPage() : prevPage()
}

function scrubStrip(i) {
  // The rail settles on the scrubbed-to page the moment the
  // drag ends, before the scroll itself settles.
  currentPage.value = i
  const els = document.querySelectorAll('.reader img.page')
  if (els[i]) els[i].scrollIntoView({ block: 'start' })
  // The preload window follows the jump (item 4).
  fillWindow(i)
  requestAnimationFrame(updateAnchor)
}

// ---- strip progress rail ----
// Fill = the reader's current page (currentPage) over the
// chapter length, so it tracks scrolling in both directions.
// (maxSeen still drives progress saving and ?p=; it only
// ever grows, which is why the rail no longer reads it.)
// While dragging, the fill follows the pointer instead, and
// every move scrubs — so a drag across the rail sweeps
// fillWindow across the chapter and force-loads the pages
// it passes, exactly like dragging the old stripbar slider did.
const railDragFrac = ref(null)
const railPct = computed(() => {
  const f = railDragFrac.value ?? (total.value ? (currentPage.value + 1) / total.value : 0)
  return Math.min(100, Math.max(0, f * 100))
})
function railFraction(e) {
  const r = e.currentTarget.getBoundingClientRect()
  if (!r.height) return 0
  return Math.min(1, Math.max(0, (e.clientY - r.top) / r.height))
}
function railScrub(e) {
  const f = railFraction(e)
  railDragFrac.value = f
  if (total.value > 1) scrubStrip(Math.round(f * (total.value - 1)))
}
function onRailDown(e) {
  e.currentTarget.setPointerCapture(e.pointerId)
  railScrub(e)
}
function onRailMove(e) {
  if (railDragFrac.value !== null) railScrub(e)
}
function onRailEnd() {
  railDragFrac.value = null
}

// Retry plate tap (item 3): re-queue the page through the
// normal loader; success swaps the image back into its box.
function retryPage(i) {
  if (!failed[i]) return
  failed[i] = false
  const img = document.querySelectorAll('.reader img.page')[i]
  if (!img) return
  img.classList.remove('loaded')
  delete img.dataset.done
  pending.value[i] = true
  queue.unshift(img)
  pump()
}

// Strip step-scroll for W/S (item 5): in zen the strip element
// is the scroller; outside zen the window is.
function scrollStrip(dy) {
  const el = document.querySelector('.reader.zen')
  if (el) el.scrollBy({ top: dy, behavior: 'smooth' })
  else window.scrollBy({ top: dy, behavior: 'smooth' })
}

function onKey(e) {
  if (e.key === '?' || e.key === 'h') {
    showHelp.value = !showHelp.value
    return
  }
  if (e.key === 'Escape') {
    showHelp.value = false
    return
  }
  if (/INPUT|SELECT|TEXTAREA/.test(document.activeElement?.tagName || '')) return
  if (e.ctrlKey || e.metaKey || e.altKey) return
  const key = e.key.toLowerCase()
  if (store.readMode === 'paged' && ch.value) {
    if (e.key === 'ArrowRight' || key === 'd') {
      e.preventDefault()
      dirNext()
    } else if (e.key === 'ArrowLeft' || key === 'a') {
      e.preventDefault()
      dirPrev()
    } else if (key === 'w') {
      e.preventDefault()
      dirPrev()
    } else if (key === 's') {
      e.preventDefault()
      dirNext()
    }
    return
  }
  // Strip: W/S step-scroll; A/D and the arrows change chapter.
  if (key === 'w') {
    e.preventDefault()
    scrollStrip(-200)
  } else if (key === 's') {
    e.preventDefault()
    scrollStrip(200)
  } else if ((e.key === 'ArrowRight' || key === 'd') && ch.value?.next_id) router.push(`/chapter/${ch.value.next_id}`)
  else if ((e.key === 'ArrowLeft' || key === 'a') && ch.value?.prev_id) router.push(`/chapter/${ch.value.prev_id}`)
}

watch(() => props.id, load, { immediate: true })
watch(
  () => store.parallel,
  () => {
    if (store.readMode === 'strip') pump()
  },
)
// Persist paged-mode position continuously, and let the URL
// follow it (item 1).
watch(pageIdx, (v) => {
  if (ch.value) {
    savePageProgress(progKey(), v)
    if (store.readMode === 'paged') followPage(v)
  }
})
watch(
  () => store.readMode,
  (m) => {
    if (m === 'strip' && ch.value) {
      initStrip()
      enterZen()
    } else if (m === 'paged' && ch.value) enterZen()
    else cancelled = true
  },
)
document.addEventListener('keydown', onKey)
// Capture-phase: catches scrolls from the zen container and
// the window alike, keeping the load-stability anchor fresh.
document.addEventListener('scroll', onScrollCapture, { capture: true, passive: true })
window.addEventListener('wheel', onWheelIntent, { passive: true })
window.addEventListener('touchstart', onTouchStart, { passive: true })
window.addEventListener('touchmove', onTouchMove, { passive: true })
onBeforeUnmount(() => {
  cancelled = true
  clearTimeout(chromeTimer)
  cancelAnimationFrame(anchorRaf)
  document.removeEventListener('scroll', onScrollCapture, { capture: true })
  window.removeEventListener('wheel', onWheelIntent)
  window.removeEventListener('touchstart', onTouchStart)
  window.removeEventListener('touchmove', onTouchMove)
  if (seenObserver) {
    seenObserver.disconnect()
    seenObserver = null
  }
  document.body.style.overflow = ''
  document.removeEventListener('keydown', onKey)
})
</script>
