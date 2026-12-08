// Persistent client state: library, reading progress, read chapters, reader prefs.
import { reactive, watch } from 'vue'

function load(key, fallback) {
  try {
    const v = localStorage.getItem(key)
    return v == null ? fallback : JSON.parse(v)
  } catch {
    return fallback
  }
}
function save(key, val) {
  try {
    localStorage.setItem(key, JSON.stringify(val))
  } catch {}
}

export const store = reactive({
  library: load('wc_lib', {}), // id -> {title, cover, addedAt}
  progress: load('wc_prog', {}), // seriesId -> {chapterId, label, at}
  read: load('wc_read', {}), // chapterId -> 1
  pageProg: load('wc_page', {}), // chapterId -> last seen page index (0-based)
  quality: load('wc_q', 'med'), // low|med|high|orig
  parallel: load('wc_pre', 4), // 1|2|4|6
  readMode: load('wc_rmode', 'strip'), // strip|paged
  chapPerPage: load('wc_cpp', 50), // chapters per page on detail
  browsePerPage: load('wc_bpp', 24), // results per page on browse
  theme: load('wc_theme', null), // null = follow system, 'light'|'dark' = override
  advanced: load('wc_advanced', false), // silent-merge D2: show source attribution
  rtl: load('wc_rtl', false), // reader direction: right-to-left (manga)
  advancedSession: false, // ?advanced=1 session override (not persisted)
})

watch(
  () => store.library,
  (v) => save('wc_lib', v),
  { deep: true },
)
watch(
  () => store.progress,
  (v) => save('wc_prog', v),
  { deep: true },
)
watch(
  () => store.read,
  (v) => save('wc_read', v),
  { deep: true },
)
watch(
  () => store.pageProg,
  (v) => save('wc_page', v),
  { deep: true },
)
watch(
  () => store.quality,
  (v) => save('wc_q', v),
)
watch(
  () => store.parallel,
  (v) => save('wc_pre', v),
)
watch(
  () => store.readMode,
  (v) => save('wc_rmode', v),
)
watch(
  () => store.chapPerPage,
  (v) => save('wc_cpp', v),
)
watch(
  () => store.browsePerPage,
  (v) => save('wc_bpp', v),
)
watch(
  () => store.theme,
  (v) => save('wc_theme', v),
)
watch(
  () => store.advanced,
  (v) => save('wc_advanced', v),
)
watch(
  () => store.rtl,
  (v) => save('wc_rtl', v),
)

// advancedMode is the single gate for every source-attribution
// surface (Sources section, variant switcher, badges, Matches
// nav, debug panels). Default OFF: the merge is invisible.
export function advancedMode() {
  return !!(store.advanced || store.advancedSession)
}

export function effectiveTheme() {
  if (store.theme) return store.theme
  return window.matchMedia?.('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
}

export function applyTheme() {
  document.documentElement.dataset.theme = effectiveTheme()
}

export function toggleTheme() {
  store.theme = effectiveTheme() === 'dark' ? 'light' : 'dark'
  applyTheme()
}

// apply on load
applyTheme()
// follow system changes when no manual override
window.matchMedia?.('(prefers-color-scheme: light)').addEventListener?.('change', () => {
  if (!store.theme) applyTheme()
})

export function toggleBookmark(s) {
  if (store.library[s.id]) delete store.library[s.id]
  else store.library[s.id] = { title: s.title, cover: s.cover, tags: s.tags || [], addedAt: Date.now() }
}

export function markChapterRead(ch) {
  store.read[ch.id] = 1
  delete store.pageProg[ch.id]
  if (ch.series_id) {
    store.progress[ch.series_id] = {
      chapterId: ch.next_id || ch.id,
      label: ch.next_id ? 'Next chapter' : ch.label || 'Last chapter',
      // When this progress was written; the Library's
      // "recently read" sort reads it. Older entries predate
      // the field and sort as 0.
      at: Date.now(),
    }
  }
}

export function savePageProgress(chapterId, idx) {
  if (!chapterId) return
  if (idx > 0) store.pageProg[chapterId] = idx
  else delete store.pageProg[chapterId]
}
