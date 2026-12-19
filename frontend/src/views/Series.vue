<template>
  <StateBlock v-if="error" kind="error" title="Could not load" message="Check your connection and try again." />
  <template v-else-if="s">
    <RouterLink class="back" to="/"><Icon name="nav-arrow-left" /> All manga</RouterLink>
    <div class="shead">
      <img
        class="cover"
        :src="px(s.cover, 420)"
        :alt="`Cover of ${s.title}`"
        width="160"
        height="229"
        decoding="async"
        fetchpriority="high"
      />
      <div class="shead-main">
        <h1>{{ s.title }}</h1>
        <p v-if="otherAliases.length" class="aka">Also known as: {{ otherAliases.join(' · ') }}</p>
        <dl class="meta">
          <div v-if="s.author">
            <dt>Author</dt>
            <dd>{{ s.author }}</dd>
          </div>
          <div>
            <dt>Chapters</dt>
            <dd>{{ chapterTotal }}</dd>
          </div>
        </dl>
        <ul v-if="s.tags.length" class="tags" aria-label="Genres">
          <li v-for="t in shownTags" :key="t">
            <RouterLink :to="{ path: '/browse', query: { tags: t } }">{{ t }}</RouterLink>
          </li>
          <li v-if="s.tags.length > tagLimit" class="tagmore">
            <button type="button" class="linkbtn" @click="tagsExpanded = !tagsExpanded" :aria-expanded="tagsExpanded">
              {{ tagsExpanded ? 'Show less' : `+${s.tags.length - tagLimit} more` }}
            </button>
          </li>
        </ul>
        <div class="actions">
          <RouterLink
            v-if="cont"
            class="btn btn-sm"
            :to="`/chapter/${cont.chapterId}`"
            @pointerenter="armChapter(cont.chapterId)"
            @pointerleave="disarmChapter"
            @focus="prefetchChapter(cont.chapterId)"
            @pointerdown="prefetchChapter(cont.chapterId)"
          >
            <Icon name="play" /> {{ contText }}
          </RouterLink>
          <RouterLink
            v-else-if="firstChapter"
            class="btn btn-sm"
            :to="`/chapter/${firstChapter.id}`"
            @pointerenter="armChapter(firstChapter.id)"
            @pointerleave="disarmChapter"
            @focus="prefetchChapter(firstChapter.id)"
            @pointerdown="prefetchChapter(firstChapter.id)"
          >
            <Icon name="play" /> Start reading
          </RouterLink>
          <button class="btn btn-sm" :class="marked ? 'btn-ghost' : ''" :aria-pressed="marked" @click="toggleBM">
            <template v-if="marked"><Icon name="check" /> Saved</template>
            <template v-else><Icon name="bookmark" /> Bookmark</template>
          </button>
        </div>
      </div>
    </div>
    <p v-if="s.description" class="desc">{{ s.description }}</p>

    <section v-if="advanced && s.sources && s.sources.length" class="block" aria-labelledby="src-h">
      <div class="kicker">
        <span class="tag">Sources</span>
        <h2 id="src-h">Where chapters come from</h2>
      </div>
      <ul class="srclist">
        <li v-for="src in s.sources" :key="src.source">
          <span class="srcname">{{ src.name }}</span>
          <span class="srcmeta">{{ src.chapter_count }} chapters</span>
          <label class="srcpol"
            >Use
            <select
              :value="src.policy"
              :aria-label="`How to use ${src.name} for this series`"
              @change="changePolicy(src, $event.target.value)"
            >
              <option value="fill">Fill gaps</option>
              <option value="prefer">Prefer</option>
              <option value="ignore">Ignore</option>
            </select>
          </label>
        </li>
      </ul>
    </section>

    <section v-if="advanced" class="block" aria-labelledby="dbg-h">
      <div class="kicker">
        <span class="tag">Advanced</span>
        <h2 id="dbg-h">Merge debug</h2>
      </div>
      <p v-if="debugErr" class="dim">Sign in with MyAnimeList to see merge internals.</p>
      <template v-else-if="debug">
        <p class="mono">
          canonical: {{ debug.canonical_id }} · anilist: {{ debug.anilist_id || '—' }} · mal: {{ debug.mal_id || '—' }}
        </p>
        <p v-if="debug.aliases && debug.aliases.length" class="dim">aliases: {{ debug.aliases.join(' · ') }}</p>
        <ul class="srclist">
          <li v-for="cp in debug.copies" :key="cp.source">
            <span class="srcname">{{ cp.source }}</span>
            <span class="srcmeta"
              >{{ cp.source_series_id }} · {{ cp.state }} · sync {{ cp.sync_ok ? 'ok' : 'pending/error' }}</span
            >
          </li>
        </ul>
        <p v-if="debug.variant_health && debug.variant_health.length" class="dim">
          failing variants: {{ debug.variant_health.map((h) => h.source + ' ×' + h.consecutive_failures).join(', ') }}
        </p>
        <button class="btn btn-ghost btn-sm" type="button" @click="forceResync">Force re-sync</button>
      </template>
      <p v-else class="dim">Loading debug info…</p>
    </section>

    <div class="chaphead">
      <h2>Chapters</h2>
      <p>{{ chapterTotal }} total</p>
      <div class="tools tools-compact">
        <button @click="toggleOrder" :aria-pressed="asc" :title="asc ? 'Newest first' : 'Oldest first'">
          <template v-if="asc"><Icon name="arrow-down" /> New</template>
          <template v-else><Icon name="arrow-up" /> Old</template>
        </button>
        <label class="perpage"
          >Per page
          <select v-model.number="chapPerPage" @change="onChapPerPage">
            <option :value="20">20</option>
            <option :value="50">50</option>
            <option :value="100">100</option>
            <option :value="500">500</option>
          </select></label
        >
      </div>
    </div>
    <ol class="chapters">
      <li v-for="(c, i) in pagedChapters" :key="c.id">
        <RouterLink
          :to="`/chapter/${c.id}`"
          :class="{ read: store.read[c.id] }"
          @pointerenter="armChapter(c.id)"
          @pointerleave="disarmChapter"
          @focus="prefetchChapter(c.id)"
          @pointerdown="prefetchChapter(c.id)"
        >
          <span class="idx">{{
            String(asc ? chapOffset + i + 1 : chapterTotal - (chapOffset + i)).padStart(2, '0')
          }}</span>
          {{ c.label || `Chapter ${asc ? chapOffset + i + 1 : chapterTotal - (chapOffset + i)}` }}
          <span v-if="advanced && c.origin === 'fill'" class="srcbadge">{{ chosenSourceName(c) }} only</span>
          <span v-else-if="advanced && c.variants && c.variants.length > 1" class="srcbadge"
            >{{ c.variants.length }} sources</span
          >
          <span v-if="chosenPageCount(c)" class="pgcount">{{ chosenPageCount(c) }} pages</span>
          <span v-if="store.read[c.id]" class="done" aria-label="read"><Icon name="check" :size="14" /></span>
        </RouterLink>
      </li>
    </ol>
    <nav v-if="chapPageCount > 1" class="pager" aria-label="Chapter pages">
      <button class="btn btn-ghost btn-sm" :disabled="chapPage <= 1" @click="goChapPage(chapPage - 1)">
        <Icon name="nav-arrow-left" /> Prev
      </button>
      <span class="pginfo" role="status">{{ chapPage }} / {{ chapPageCount }}</span>
      <button class="btn btn-ghost btn-sm" :disabled="chapPage >= chapPageCount" @click="goChapPage(chapPage + 1)">
        Next <Icon name="nav-arrow-right" />
      </button>
    </nav>

    <section v-if="simLoading || similarList.length" class="block" aria-labelledby="sim-h">
      <div class="kicker">
        <span class="tag">Related</span>
        <h2 id="sim-h">You may also like</h2>
      </div>
      <p v-if="simLoading" class="status" role="status">Finding similar manga…</p>
      <ul v-else class="grid">
        <SeriesCard v-for="(c, i) in similarList" :key="c.id" :s="c" :viewport-prefetch="i < 12" />
      </ul>
    </section>
  </template>
  <template v-else>
    <p class="vh" role="status">Loading series…</p>
    <div class="skel-detail" aria-hidden="true">
      <span class="skel-cover"></span>
      <span class="skel-line skel-title"></span>
      <span class="skel-line skel-meta"></span>
      <span class="skel-line"></span>
      <span class="skel-line short"></span>
    </div>
  </template>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import {
  seriesDetail,
  seriesChapters,
  invalidateSeries,
  prefetchChapter,
  px,
  similar,
  clearPicksCache,
  setSourcePolicy,
  seriesDebug,
  resyncSeries,
} from '../api.js'
import { store, toggleBookmark, advancedMode } from '../store.js'
import Icon from '../components/Icon.vue'
import SeriesCard from '../components/SeriesCard.vue'
import StateBlock from '../components/StateBlock.vue'

const props = defineProps({ id: { type: String, required: true } })

// Silent-merge plan D1/D2: source attribution (Sources section,
// per-source badges, policies) is hidden by default — the merge
// is invisible. Advanced mode (wc_advanced=1, or ?advanced=1)
// restores it.
const advanced = computed(() => advancedMode())
const s = ref(null)
const error = ref(false)
function storedOrder() {
  try {
    return localStorage.getItem('wc_chap_order') === 'asc'
  } catch {
    return false
  }
}
// Chapter sort order persists across visits (same idiom as
// the Library's wc_lib_sort / wc_lib_filter).
const asc = ref(storedOrder())
const chapPage = ref(1)
const tagsExpanded = ref(false)
const tagLimit = 6
const similarList = ref([])
const simLoading = ref(false)

const marked = computed(() => !!store.library[props.id])
const cont = computed(() => store.progress[props.id])
// The continue button carries its figure — "Resume — Chapter 12
// of 40" — when the continue chapter's real label can be found
// in the chapter list on this page and the total is known.
// Otherwise it keeps the stored label verbatim; a label or a
// total is never fabricated.
const contText = computed(() => {
  if (!cont.value) return ''
  const c = (s.value?.chapters || []).find(
    (x) => x.id === cont.value.chapterId || x.chosen_variant_id === cont.value.chapterId,
  )
  if (c && chapterTotal.value > 0) return `Resume — ${c.label} of ${chapterTotal.value}`
  return `Continue: ${cont.value.label}`
})
const chapPerPage = computed({
  get: () => store.chapPerPage,
  set: (v) => {
    store.chapPerPage = v
  },
})
const shownTags = computed(() => (tagsExpanded.value ? s.value.tags : s.value.tags.slice(0, tagLimit)))
// Perf plan P5.1: chapters arrive one server-side page at a
// time, already in display order; chapter_total is the full
// count and first_chapter_id the oldest chapter.
const chapterTotal = computed(() => (s.value ? (s.value.chapter_total ?? s.value.chapters.length) : 0))
const firstChapter = computed(() => (s.value && s.value.first_chapter_id ? { id: s.value.first_chapter_id } : null))
const ordered = computed(() => (s.value ? s.value.chapters : []))
const chapPageCount = computed(() => Math.max(1, Math.ceil(chapterTotal.value / chapPerPage.value)))
const chapOffset = computed(() => (chapPage.value - 1) * chapPerPage.value)
const pagedChapters = computed(() => ordered.value)

function pageParams(page) {
  return {
    offset: (page - 1) * chapPerPage.value,
    limit: chapPerPage.value,
    order: asc.value ? 'asc' : 'desc',
  }
}

async function loadChapterPage() {
  if (!s.value) return
  try {
    const page = await seriesChapters(props.id, pageParams(chapPage.value))
    s.value = { ...s.value, chapters: page.chapters, chapter_total: page.total }
  } catch {
    /* keep the current page on failure */
  }
}

function toggleOrder() {
  asc.value = !asc.value
  chapPage.value = 1
  loadChapterPage()
}

function goChapPage(n) {
  chapPage.value = Math.min(Math.max(1, n), chapPageCount.value)
  loadChapterPage()
}

function onChapPerPage() {
  chapPage.value = 1
  loadChapterPage()
}

const otherAliases = computed(() => (s.value?.aliases || []).filter((a) => a !== s.value.title).slice(0, 4))

// Chapter metadata prefetch on hover intent (90ms dwell), same as the cards.
let chTimer = null
function armChapter(id) {
  clearTimeout(chTimer)
  chTimer = setTimeout(() => prefetchChapter(id), 90)
}
function disarmChapter() {
  clearTimeout(chTimer)
}

function chosenSourceName(c) {
  const v = (c.variants || []).find((v) => v.id === c.chosen_variant_id)
  return v ? v.source_name : ''
}

// Silent-merge plan D3: a chapter row shows the preferred
// variant's page count (when known) — no source attribution in
// the default UI.
function chosenPageCount(c) {
  const v = (c.variants || []).find((v) => v.id === c.chosen_variant_id)
  return v && v.page_count ? v.page_count : 0
}

async function changePolicy(src, mode) {
  try {
    await setSourcePolicy(props.id, src.source, mode)
    invalidateSeries(props.id)
    chapPage.value = 1
    s.value = await seriesDetail(props.id, pageParams(1))
  } catch {
    /* keep the old rendering on failure */
  }
}

function toggleBM() {
  toggleBookmark({ id: s.value.id, title: s.value.title, cover: s.value.cover, tags: s.value.tags })
  clearPicksCache()
}

const debug = ref(null)
const debugErr = ref(false)

async function loadDebug() {
  debug.value = null
  debugErr.value = false
  if (!advancedMode()) return
  try {
    debug.value = await seriesDebug(props.id)
  } catch {
    debugErr.value = true
  }
}

async function forceResync() {
  try {
    await resyncSeries(props.id)
  } catch {
    /* best effort */
  }
}

async function load() {
  s.value = null
  error.value = false
  chapPage.value = 1
  tagsExpanded.value = false
  similarList.value = []
  loadDebug()
  try {
    s.value = await seriesDetail(props.id, pageParams(1))
    // Stale-while-revalidate: server is syncing in the
    // background; silently refetch once to swap in fresh
    // chapters without a loading state.
    if (s.value.refreshing) {
      const forId = props.id
      setTimeout(async () => {
        if (props.id !== forId) return
        try {
          const fresh = await seriesDetail(forId, pageParams(chapPage.value))
          if (props.id === forId && fresh) s.value = fresh
        } catch {
          /* keep the stale rendering */
        }
      }, 3500)
    }
    simLoading.value = true
    try {
      similarList.value = await similar(s.value)
    } finally {
      simLoading.value = false
    }
  } catch {
    error.value = true
  }
}

watch(() => props.id, load, { immediate: true })
watch(chapPerPage, () => {
  chapPage.value = 1
})
watch(asc, (v) => {
  chapPage.value = 1
  try {
    localStorage.setItem('wc_chap_order', v ? 'asc' : 'desc')
  } catch {
    /* private mode: the choice just doesn't persist */
  }
})
</script>
