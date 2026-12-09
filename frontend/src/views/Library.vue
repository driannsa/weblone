<template>
  <section class="block" aria-labelledby="lib-h">
    <div class="kicker">
      <span class="tag">Saved</span>
      <h2 id="lib-h">Library</h2>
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

      <ul v-if="ids.length" class="grid libgrid">
        <SeriesCard v-for="id in ids" :key="id" :s="cardOf(id)" :progress="barFraction(id)">
          <template #overlay-tl>
            <button class="premove" type="button" :aria-label="`Remove ${store.library[id].title}`" @click="remove(id)">
              <Icon name="xmark" :size="13" />
            </button>
          </template>
          <template v-if="store.progress[id]" #overlay-bl>
            <RouterLink class="presume" :to="`/chapter/${store.progress[id].chapterId}`">Resume{{ resumeFigure(id) }}</RouterLink>
          </template>
          <template v-if="pill(id)" #overlay-tr>
            <span class="ppill"
              ><Icon v-if="pillCaught(id)" name="check" :size="12" style="margin-right: 0.3em" />{{ pill(id) }}</span
            >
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
      message="Open any series and hit Bookmark to keep it here."
    />
  </section>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { store } from '../store.js'
import Icon from '../components/Icon.vue'
import StateBlock from '../components/StateBlock.vue'
import SeriesCard from '../components/SeriesCard.vue'
import { libraryAvailability } from '../api.js'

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
// from the map has unknown availability and shows no pill.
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
    applyCovers(fresh)
    try {
      localStorage.setItem(AVAIL_KEY, JSON.stringify({ t: Date.now(), data: avail.value }))
    } catch {
      /* cache is best-effort; the in-memory copy still works */
    }
  } catch {
    /* availability is decorative; cards simply show no pill */
  }
}

// Availability also carries the catalog's current cover.
// Entries saved at import time can hold a stale (or empty)
// URL while the catalog's cover loads fine, so a differing
// catalog cover replaces the stored one — the store watcher
// persists the fix. An empty catalog cover never downgrades
// a stored one.
function applyCovers(map) {
  for (const [id, a] of Object.entries(map)) {
    const e = store.library[id]
    if (e && a.cover && a.cover !== e.cover) e.cover = a.cover
  }
}

// ---------- per-card state ----------

// One entry's reading state and counts. With availability, the
// local read set and the resume pointer are placed against the
// catalog's chapter list for exact counts; without it, the
// counts are unknown (unread -1, no total) and the card shows
// no progress pill — numbers are never fabricated.
function info(id) {
  const p = store.progress[id]
  const a = avail.value[id]
  if (!a || !a.total) {
    return { state: p ? 'reading' : 'new', unread: -1 }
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
    return { state: 'new', unread: a.total, read: 0, total: a.total }
  }
  const unread = a.total - 1 - furthest
  if (unread <= 0) {
    return { state: 'caught', unread: 0, read: furthest + 1, total: a.total }
  }
  return { state: 'reading', unread, read: furthest + 1, total: a.total }
}

const infos = computed(() => {
  const out = {}
  for (const id of Object.keys(store.library)) out[id] = info(id)
  return out
})

// The cover pill: read / available as one glanceable count.
// Caught up collapses to a check + total; unknown availability
// shows nothing.
function pill(id) {
  const i = infos.value[id]
  if (!i || i.total == null) return ''
  if (i.state === 'caught') return `${i.total}`
  return `${i.read} / ${i.total}`
}

// Caught-up pills carry a check icon next to the total.
function pillCaught(id) {
  const i = infos.value[id]
  return !!i && i.total != null && i.state === 'caught'
}

// The Resume chip carries its figure when the progress entry
// knows a real chapter label ("Resume · Chapter 12"). The
// generic 'Next chapter' / 'Last chapter' placeholders the
// progress writers store add nothing, so the chip stays plain
// for them — and a label is never fabricated.
function resumeFigure(id) {
  const label = store.progress[id]?.label
  if (!label || label === 'Next chapter' || label === 'Last chapter') return ''
  return ` · ${label}`
}

// The progress hairline's fill fraction (A3): read / total
// from the same counts as the pill — caught up is a full bar,
// not started an empty track, unknown availability no bar.
function barFraction(id) {
  const i = infos.value[id]
  if (!i || i.total == null || !i.total) return null
  return i.read / i.total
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

onMounted(() => {
  applyCovers(avail.value)
  refreshAvail()
})
</script>

<style scoped>
/* Library covers sit dimmer than Home/Browse so the Resume
   chip and the progress pill — solid ink blocks both — carry
   contrast against any cover art. Library grid only; the
   shared card is untouched. */
.libgrid :deep(.covz img) {
  filter: brightness(0.84);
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

/* Small screens (~360px): the controls row takes the full
   width and the sort/search pair shares it without crushing —
   each label may grow, neither keeps a min-width that forces
   overflow, and the fields fill their label. The .seg filter
   group below already wraps (global rule), so every filter
   stays reachable. */
@media (max-width: 43.99rem) {
  .lib-controls .frow {
    flex-basis: 100%;
  }
  .lib-controls .frow label {
    flex: 1 1 9rem;
    min-width: 0;
  }
  .lib-controls .frow select,
  .lib-controls .frow input[type='search'] {
    width: 100%;
  }
}
</style>
