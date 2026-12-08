<template>
  <section class="block" aria-labelledby="lib-h">
    <div class="kicker">
      <span class="tag">Saved</span>
      <h2 id="lib-h">Library</h2>
    </div>

    <div v-if="mal" class="sync">
      <template v-if="!mal.configured">
        <div class="sync-id">
          <span class="sync-kicker">MyAnimeList</span>
          <span class="sync-dim">Sync isn't configured on the server yet.</span>
        </div>
      </template>

      <template v-else-if="!mal.unlocked">
        <div class="sync-id">
          <span class="sync-kicker">MyAnimeList</span>
          <span class="sync-dim">Log in with your MAL account to sync this library across your devices.</span>
        </div>
        <div class="sync-actions">
          <a class="btn" href="/api/mal/login">Log in with MyAnimeList</a>
        </div>
      </template>

      <template v-else-if="!mal.linked">
        <div class="sync-id">
          <span class="sync-kicker">MyAnimeList</span>
          <span class="sync-dim">Keep this library in sync with your MAL manga list.</span>
        </div>
        <div class="sync-actions">
          <a class="btn" href="/api/mal/login">Connect MyAnimeList</a>
        </div>
      </template>

      <template v-else>
        <div class="sync-id">
          <span class="sync-kicker">MyAnimeList</span>
          <span class="sync-account">{{ mal.account || 'linked' }}</span>
          <span class="sync-when">{{ syncing ? 'Syncing…' : lastSyncLabel }}</span>
        </div>
        <template v-if="syncing">
          <div class="sync-track"><i></i></div>
          <p class="sync-step" role="status" aria-live="polite">{{ step || 'Contacting MyAnimeList…' }}</p>
        </template>
        <div class="sync-actions">
          <button class="btn" :disabled="syncing" @click="runSync">Sync now</button>
          <button class="btn btn-ghost" :disabled="syncing" @click="unlink">Disconnect</button>
          <button class="btn btn-ghost" :disabled="syncing" @click="logout">Log out</button>
        </div>
        <p v-if="parts.length" class="sync-report" role="status" aria-live="polite">
          <b>{{ parts[0] }}</b><span v-if="parts.length > 1"> · {{ parts.slice(1).join(' · ') }}</span>
        </p>
        <p v-if="errLine" class="sync-error">{{ errLine }}</p>
      </template>

      <p v-if="malError" class="sync-error">{{ malError }}</p>
    </div>

    <template v-if="allIds.length">
      <div class="lib-controls">
        <div class="frow">
          <label
            >Sort
            <select v-model="sortKey" aria-label="Sort library">
              <option value="added">Recently added</option>
              <option value="read">Recently read</option>
              <option value="title">Title A–Z</option>
              <option value="unread">Most unread</option>
            </select>
          </label>
          <label class="grow"
            >Search
            <input
              v-model="query"
              type="search"
              placeholder="Filter by title…"
              autocomplete="off"
              spellcheck="false"
              aria-label="Filter library by title"
            />
          </label>
        </div>
        <div class="seg" role="group" aria-label="Filter library">
          <button
            v-for="f in FILTERS"
            :key="f[0]"
            type="button"
            :aria-pressed="filterKey === f[0]"
            @click="filterKey = f[0]"
          >
            {{ f[1] }}
          </button>
        </div>
      </div>

      <ul v-if="ids.length" class="grid">
        <SeriesCard v-for="id in ids" :key="id" :s="cardOf(id)" :meta2="caption(id)">
          <template #overlay-tr>
            <button class="premove" type="button" :aria-label="`Remove ${store.library[id].title}`" @click="remove(id)">
              ×
            </button>
          </template>
          <template v-if="store.progress[id]" #overlay-bl>
            <RouterLink class="presume" :to="`/chapter/${store.progress[id].chapterId}`">Resume</RouterLink>
          </template>
        </SeriesCard>
      </ul>
      <StateBlock
        v-else
        kind="empty"
        title="No entries match this filter"
        message="Try a different filter, or clear the search to see the whole library."
        action-label="Clear filter"
        @action="clearFilter"
      />
    </template>
    <StateBlock
      v-else
      kind="empty"
      title="Your library is empty"
      message="Open any series and hit ＋ Bookmark to keep it here."
    />
  </section>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { store } from '../store.js'
import StateBlock from '../components/StateBlock.vue'
import SeriesCard from '../components/SeriesCard.vue'
import { malStatus, malUnlink, malLogout, libraryAvailability } from '../api.js'
import { syncMal, reportParts, errorText } from '../mal.js'

// ---------- library controls (sort / filter / search) ----------

const FILTERS = [
  ['all', 'All'],
  ['reading', 'Reading'],
  ['new', 'Not started'],
  ['caught', 'Caught up'],
]
const SORTS = ['added', 'read', 'title', 'unread']

function storedChoice(key, allowed, fallback) {
  try {
    const v = localStorage.getItem(key)
    return allowed.includes(v) ? v : fallback
  } catch {
    return fallback
  }
}
// Sort and filter persist across visits; the title search does not.
const sortKey = ref(storedChoice('wc_lib_sort', SORTS, 'added'))
const filterKey = ref(storedChoice('wc_lib_filter', FILTERS.map((f) => f[0]), 'all'))
const query = ref('')
watch(sortKey, (v) => {
  try {
    localStorage.setItem('wc_lib_sort', v)
  } catch {
    /* private mode: the choice just doesn't persist */
  }
})
watch(filterKey, (v) => {
  try {
    localStorage.setItem('wc_lib_filter', v)
  } catch {
    /* private mode: the choice just doesn't persist */
  }
})

function clearFilter() {
  filterKey.value = 'all'
  query.value = ''
}

function remove(id) {
  delete store.library[id]
}

// ---------- availability ----------

// Chapter data per series from /api/library-availability,
// cached in localStorage for six hours so reopening the Library
// doesn't refetch the whole catalog slice. A series missing
// from the map has unknown availability and falls back to
// progress-only captions.
const AVAIL_KEY = 'wc_lib_avail'
const AVAIL_TTL = 6 * 60 * 60 * 1000

function readAvailCache() {
  try {
    const raw = JSON.parse(localStorage.getItem(AVAIL_KEY) || 'null')
    if (raw && raw.data && typeof raw.t === 'number') return raw
  } catch {
    /* fall through */
  }
  return null
}
const cachedAvail = readAvailCache()
const avail = ref(cachedAvail ? cachedAvail.data : {})
const availFresh = !!cachedAvail && Date.now() - cachedAvail.t < AVAIL_TTL

async function refreshAvail() {
  const wanted = Object.keys(store.library)
  if (!wanted.length) return
  // A fresh cache only fetches the ids it doesn't know yet.
  const missing = availFresh ? wanted.filter((id) => !avail.value[id]) : wanted
  if (!missing.length) return
  try {
    const fresh = await libraryAvailability(missing)
    avail.value = { ...avail.value, ...fresh }
    try {
      localStorage.setItem(AVAIL_KEY, JSON.stringify({ t: Date.now(), data: avail.value }))
    } catch {
      /* cache is best-effort; the in-memory copy still works */
    }
  } catch {
    /* availability is decorative; progress-only captions remain */
  }
}

// ---------- per-card state ----------

// One entry's reading state and caption. With availability, the
// local read set and the resume pointer are placed against the
// catalog's chapter list for exact counts; without it, the
// caption is the progress label alone, as the old card showed.
function info(id) {
  const p = store.progress[id]
  const a = avail.value[id]
  if (!a || !a.total) {
    return { state: p ? 'reading' : 'new', caption: p ? p.label : 'Not started', unread: -1 }
  }
  const chs = [...a.chapters].reverse() // oldest first
  const idxOf = new Map()
  chs.forEach((c, i) => {
    idxOf.set(c.id, i)
    if (c.chosen_variant_id) idxOf.set(c.chosen_variant_id, i)
  })
  let furthest = -1
  for (const c of chs) {
    if (store.read[c.id]) furthest = Math.max(furthest, idxOf.get(c.id))
  }
  if (p && idxOf.has(p.chapterId)) {
    const j = idxOf.get(p.chapterId)
    // The pointer names the next chapter to read — except in
    // its last-chapter form, where it names a chapter already
    // read (the one just finished). A pointed-at chapter that
    // is itself in the read set is that form.
    const pointsAtRead = p.label === 'Last chapter' || !!store.read[chs[j].id]
    furthest = Math.max(furthest, pointsAtRead ? j : j - 1)
  }
  if (furthest < 0) {
    return { state: 'new', caption: `Not started · ${a.total} chapters`, unread: a.total }
  }
  const unread = a.total - 1 - furthest
  if (unread <= 0) {
    return { state: 'caught', caption: `Caught up · ${a.total} chapters`, unread: 0 }
  }
  return {
    state: 'reading',
    caption: `Read to ${chs[furthest].label} · next ${chs[furthest + 1].label} · ${unread} new of ${a.total}`,
    unread,
  }
}

const infos = computed(() => {
  const out = {}
  for (const id of Object.keys(store.library)) out[id] = info(id)
  return out
})

function caption(id) {
  return infos.value[id]?.caption || 'Not started'
}

// The card takes only what the library entry itself knows —
// never a fabricated kind/status/year the entry doesn't carry.
function cardOf(id) {
  const e = store.library[id]
  return { id, title: e.title, cover: e.cover, tags: e.tags || [] }
}

const allIds = computed(() => Object.keys(store.library))
const ids = computed(() => {
  const q = query.value.trim().toLowerCase()
  const list = allIds.value.filter((id) => {
    if (filterKey.value !== 'all' && infos.value[id].state !== filterKey.value) return false
    if (q && !(store.library[id].title || '').toLowerCase().includes(q)) return false
    return true
  })
  const byTitle = (a, b) => (store.library[a].title || '').localeCompare(store.library[b].title || '')
  switch (sortKey.value) {
    case 'title':
      list.sort(byTitle)
      break
    case 'read':
      list.sort(
        (a, b) =>
          (store.progress[b]?.at || 0) - (store.progress[a]?.at || 0) ||
          (store.library[b].addedAt || 0) - (store.library[a].addedAt || 0),
      )
      break
    case 'unread':
      // Unknown availability (-1) sinks below every known count.
      list.sort((a, b) => infos.value[b].unread - infos.value[a].unread || byTitle(a, b))
      break
    default:
      list.sort((a, b) => (store.library[b].addedAt || 0) - (store.library[a].addedAt || 0))
  }
  return list
})

// ---------- MAL sync band ----------

const route = useRoute()
const mal = ref(null)
const syncing = ref(false)
const step = ref('')
const parts = ref([])
const errLine = ref('')
const malError = ref('')

function readLastSync() {
  const raw = localStorage.getItem('wc_mal_last') || ''
  const n = Number(raw)
  if (n) return n
  const parsed = Date.parse(raw)
  return Number.isNaN(parsed) ? 0 : parsed
}
const lastSyncAt = ref(readLastSync())

const lastSyncLabel = computed(() => {
  if (!lastSyncAt.value) return 'Not synced yet'
  const d = new Date(lastSyncAt.value)
  const now = new Date()
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  const sameDay = d.toDateString() === now.toDateString()
  const yest = new Date(now)
  yest.setDate(now.getDate() - 1)
  if (sameDay) return `Last sync today, ${time}`
  if (d.toDateString() === yest.toDateString()) return `Last sync yesterday, ${time}`
  return `Last sync ${d.toLocaleDateString([], { month: 'short', day: 'numeric' })}, ${time}`
})

async function refreshStatus() {
  try {
    mal.value = await malStatus()
  } catch {
    mal.value = null
  }
}

async function logout() {
  try {
    await malLogout()
  } catch {
    /* session may already be gone */
  }
  parts.value = []
  errLine.value = ''
  await refreshStatus()
}

async function runSync() {
  if (syncing.value) return
  syncing.value = true
  step.value = ''
  parts.value = []
  errLine.value = ''
  malError.value = ''
  try {
    const r = await syncMal((t) => {
      step.value = t
    })
    parts.value = reportParts(r)
    errLine.value = errorText(r)
    lastSyncAt.value = Date.now()
    localStorage.setItem('wc_mal_last', String(lastSyncAt.value))
  } catch (e) {
    malError.value = `Sync failed: ${e.message}`
  } finally {
    syncing.value = false
    step.value = ''
  }
}

async function unlink() {
  try {
    await malUnlink()
    parts.value = []
    errLine.value = ''
    await refreshStatus()
  } catch (e) {
    malError.value = e.message
  }
}

onMounted(async () => {
  refreshAvail()
  await refreshStatus()
  if (route.query.mal === 'error') {
    malError.value = `MyAnimeList connect failed: ${route.query.reason || 'unknown error'}`
  } else if (route.query.mal === 'connected' && mal.value?.linked) {
    runSync()
  }
})
</script>

<style scoped>
.sync {
  border-top: 1px solid var(--line);
  border-bottom: 1px solid var(--line);
  padding: 12px 2px 11px;
  margin-bottom: 1rem;
}
.sync-id {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}
.sync-kicker {
  font-size: 11px;
  letter-spacing: 0.22em;
  text-transform: uppercase;
  color: var(--muted);
}
.sync-account {
  font-family: Georgia, 'Times New Roman', Times, serif;
  font-size: 17px;
  font-weight: 400;
  color: var(--text);
}
.sync-dim {
  color: var(--muted);
  font-size: 13px;
}
.sync-when {
  color: var(--muted);
  font-size: 13px;
  margin-left: auto;
}
.sync-actions {
  display: flex;
  gap: 8px;
  margin-top: 10px;
  align-items: center;
}
.sync-report {
  margin-top: 9px;
  font-size: 13px;
  color: var(--muted);
}
.sync-report b {
  color: var(--text);
  font-weight: 600;
}
.sync-error {
  margin-top: 9px;
  font-size: 13px;
  color: color-mix(in srgb, #c0562f 72%, var(--text));
}
.sync-track {
  height: 2px;
  background: var(--line);
  margin-top: 10px;
  position: relative;
  overflow: hidden;
}
.sync-track i {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 38%;
  background: var(--fg);
  display: block;
  animation: syncslide 1.15s ease-in-out infinite alternate;
}
@keyframes syncslide {
  from {
    left: -38%;
  }
  to {
    left: 100%;
  }
}
.sync-step {
  margin-top: 8px;
  font-size: 13px;
  color: var(--muted);
}
@media (max-width: 560px) {
  .sync-when {
    margin-left: 0;
    width: 100%;
  }
}

/* Library controls: the shared .frow / .seg patterns carry the
   styling; this is only the row glue. */
.lib-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: 0.8rem 1.4rem;
  margin-bottom: 1.1rem;
}
.lib-controls .frow {
  flex: 1 1 20rem;
  margin: 0;
}
</style>
