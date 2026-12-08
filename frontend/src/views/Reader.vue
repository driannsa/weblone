<template>
  <div v-if="error" class="error" role="alert">
    <template v-if="errorMsg"
      >{{ errorMsg }}<a v-if="errLink" :href="errLink" target="_blank" rel="noopener"> Open it there ↗</a></template
    >
    <template v-else>Could not load. Check your connection and try again.</template>
  </div>
  <template v-else-if="ch">
    <RouterLink class="back" :to="`/series/${ch.series_id}`"> &larr; {{ ch.label || 'Chapters' }} </RouterLink>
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
          <RouterLink class="zbtn" :to="`/series/${ch.series_id}`" aria-label="Back to series">&larr;</RouterLink>
          <span class="ztitle">{{ ch.label }}</span>
          <span class="zcount mono">{{ pageIdx + 1 }} / {{ total }}</span>
          <button class="zbtn" type="button" @click="exitZen" aria-label="Exit fullscreen">&#215;</button>
        </div>
      </Transition>
      <Transition name="zfade">
        <nav v-if="zenMode && chromeVisible" class="zen-bottom" aria-label="Chapter navigation">
          <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
            >&larr; Prev ch.</RouterLink
          >
          <button v-else class="btn btn-ghost btn-sm" disabled>Prev ch.</button>
          <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch. &rarr;</RouterLink>
          <button v-else class="btn btn-sm" disabled>Next ch.</button>
        </nav>
      </Transition>
      <div v-if="!zenMode" class="pagebar" role="status">
        <button class="btn btn-ghost btn-sm" :disabled="pageIdx <= 0" @click="prevPage">←</button>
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
        <button class="btn btn-ghost btn-sm" :disabled="pageIdx >= total - 1" @click="nextPage">→</button>
      </div>
    </div>

    <!-- long strip mode -->
    <div v-else-if="store.readMode === 'strip'" :key="ch.id" class="reader" :class="{ zen: zenMode }" @click="onStripTap">
      <img
        v-for="(p, i) in ch.pages"
        :key="p"
        class="page"
        :data-src="px(p, qWidth())"
        :data-pending="pending[i] ? '1' : undefined"
        :alt="`Page ${i + 1} of ${total}`"
        width="800"
        decoding="async"
        :ref="(el) => (imgEls[i] = el)"
      />
      <div class="endcard" ref="endcardEl">
        <span class="endlabel">End of {{ ch.label }}</span>
        <div class="endnav">
          <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
            >&larr; Prev ch.</RouterLink
          >
          <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch. &rarr;</RouterLink>
        </div>
        <span v-if="ch.next_id" class="endhint">Keep scrolling to continue</span>
      </div>
    </div>

    <!-- strip zen chrome: viewport-fixed (NOT inside the scrolling
         strip, where absolute bars would stay with page 1) -->
    <Transition name="zfade">
      <div v-if="store.readMode === 'strip' && zenMode && chromeVisible" class="zen-top szen">
        <RouterLink class="zbtn" :to="`/series/${ch.series_id}`" aria-label="Back to series">&larr;</RouterLink>
        <span class="ztitle">{{ ch.label }}</span>
        <span class="zcount mono">{{ maxSeen + 1 }} / {{ total }}</span>
        <button class="zbtn" type="button" @click="exitZen" aria-label="Exit fullscreen">&#215;</button>
      </div>
    </Transition>
    <Transition name="zfade">
      <nav v-if="store.readMode === 'strip' && zenMode && chromeVisible" class="zen-bottom szen" aria-label="Chapter navigation">
        <RouterLink v-if="ch.prev_id" class="btn btn-ghost btn-sm" :to="`/chapter/${ch.prev_id}`"
          >&larr; Prev ch.</RouterLink
        >
        <button v-else class="btn btn-ghost btn-sm" disabled>Prev ch.</button>
        <RouterLink v-if="ch.next_id" class="btn btn-sm" :to="`/chapter/${ch.next_id}`">Next ch. &rarr;</RouterLink>
        <button v-else class="btn btn-sm" disabled>Next ch.</button>
      </nav>
    </Transition>

    <!-- strip mode: page scrubber + loaded count in a fixed
         bottom bar, reachable while scrolling the strip -->
    <div v-if="store.readMode === 'strip' && !zenMode" class="stripbar">
      <span class="pcount" role="status">{{ loaded }} / {{ total }} pages</span>
      <input
        v-if="total > 1"
        class="scrub"
        type="range"
        min="0"
        :max="total - 1"
        step="1"
        :value="maxSeen"
        aria-label="Jump to page"
        @input="scrubStrip(Number($event.target.value))"
      />
    </div>

    <button v-if="resumePage > 0 && store.readMode === 'strip' && !zenMode" class="resume-fab" type="button" @click="resumeStrip">
      Resume · {{ resumePage + 1 }} / {{ total }}
    </button>

    <nav class="rnav" aria-label="Chapter navigation">
      <div class="wrap">
        <RouterLink v-if="ch.prev_id" class="btn btn-ghost" :to="`/chapter/${ch.prev_id}`">&larr; Prev</RouterLink>
        <button v-else class="btn btn-ghost" disabled>Prev</button>
        <RouterLink v-if="ch.next_id" class="btn" :to="`/chapter/${ch.next_id}`">Next &rarr;</RouterLink>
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
import { store, markChapterRead, savePageProgress, advancedMode } from '../store.js'
import { useRouter } from 'vue-router'

const router = useRouter()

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
      loaded.value++
      // Fallback for no-IntersectionObserver: all downloaded = read.
      // With IO available, read-state comes from actually seeing pages.
      if (loaded.value >= total.value && !seenObserver) markReadDone()
      pump()
    }
    img.addEventListener('load', () => done(true), { once: true })
    img.addEventListener(
      'error',
      async () => {
        const i = Number(img.dataset.idx)
        if (await swapAlternate(i)) {
          img.addEventListener('load', () => done(true), { once: true })
          img.addEventListener('error', () => done(false), { once: true })
          img.src = pageSrc(i)
        } else done(false)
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
  maxSeen.value = resumePage.value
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
  // Prioritize loading from the resume point so jumping back in is fast.
  const start = resumePage.value || 0
  queue = [...els.slice(start), ...els.slice(0, start)]
  // Track the furthest page actually seen: marks read at the end and
  // saves resume progress continuously.
  if ('IntersectionObserver' in window && els.length) {
    seenObserver = new IntersectionObserver((entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue
        const i = Number(e.target.dataset.idx)
        if (i > maxSeen.value) {
          maxSeen.value = i
          if (total.value - i <= 3) preloadNextChapter()
          savePageProgress(progKey(), i)
          if (i >= resumePage.value) resumePage.value = 0
        }
        if (i >= total.value - 1) markReadDone()
      }
    })
    els.forEach((img) => seenObserver.observe(img))
  }
  pump()
}

function resumeStrip() {
  const els = imgEls.value.filter(Boolean)
  const img = els[resumePage.value]
  if (img) img.scrollIntoView({ block: 'start', behavior: 'smooth' })
  resumePage.value = 0
}

async function load() {
  // Fresh chapter: no page has a swapped alternate or an attempt.
  for (const k of Object.keys(altSrc)) delete altSrc[k]
  altTried.clear()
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
  advancedOnce = false
  try {
    ch.value = await chapterDetail(props.id)
    // Restore per-page progress (cleared once the chapter is marked read).
    const saved = store.pageProg[progKey()] || store.pageProg[props.id] || 0
    if (saved > 0 && saved < ch.value.pages.length - 1) {
      if (store.readMode === 'paged') {
        pageIdx.value = saved
        maxSeen.value = saved
      } else {
        resumePage.value = saved
      }
    }
    if (store.readMode === 'strip') {
      await initStrip()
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
  const els = document.querySelectorAll('.reader img.page')
  if (els[i]) els[i].scrollIntoView({ block: 'start' })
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
  if (store.readMode === 'paged' && ch.value) {
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      dirNext()
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      dirPrev()
    }
    return
  }
  if (e.key === 'ArrowRight' && ch.value?.next_id) router.push(`/chapter/${ch.value.next_id}`)
  if (e.key === 'ArrowLeft' && ch.value?.prev_id) router.push(`/chapter/${ch.value.prev_id}`)
}

watch(() => props.id, load, { immediate: true })
watch(
  () => store.parallel,
  () => {
    if (store.readMode === 'strip') pump()
  },
)
// Persist paged-mode position continuously.
watch(pageIdx, (v) => {
  if (ch.value) savePageProgress(progKey(), v)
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
window.addEventListener('wheel', onWheelIntent, { passive: true })
window.addEventListener('touchstart', onTouchStart, { passive: true })
window.addEventListener('touchmove', onTouchMove, { passive: true })
onBeforeUnmount(() => {
  cancelled = true
  clearTimeout(chromeTimer)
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
