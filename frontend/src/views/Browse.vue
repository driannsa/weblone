<template>
  <section class="block" aria-labelledby="br-h">
    <div class="kicker">
      <span class="tag">Catalog</span>
      <h2 id="br-h">Browse</h2>
      <span v-if="!loading && !error" class="count" role="status">
        {{ results.length }} result{{ results.length === 1 ? '' : 's' }}
      </span>
    </div>

    <div class="filters-toggle-row">
      <button
        class="filter-toggle"
        type="button"
        @click="toggleFilters"
        :aria-expanded="filtersOpen"
        aria-controls="filters-panel"
      >
        <span>Filters</span>
        <span v-if="activeCount" class="fcount">{{ activeCount }} active</span>
        <span class="chev" aria-hidden="true"><Icon name="nav-arrow-down" :size="14" /></span>
      </button>
      <button
        class="btn btn-ghost btn-sm surprise"
        :class="{ rolling }"
        type="button"
        :disabled="rolling || loading"
        @click="surprise"
        aria-label="Surprise me"
        title="Surprise me"
      >
        <Icon name="dice-five" />
      </button>
    </div>

    <div id="filters-panel" class="filters-collapse" :class="{ open: filtersOpen }">
      <div class="filters-inner">
        <form class="filters" aria-label="Filter manga" @submit.prevent="apply">
          <div class="frow" style="margin-bottom: 1rem">
            <label class="grow"
              >Search text
              <input type="search" v-model="text" placeholder="Title" autocomplete="off" spellcheck="false"
            /></label>
            <label
              >Sort by
              <select v-model="sort">
                <option v-for="s in sortList" :key="s">{{ s }}</option>
              </select></label
            >
            <label
              >Order
              <select v-model="order">
                <option>Descending</option>
                <option>Ascending</option>
              </select></label
            >
          </div>

          <fieldset class="genrefield">
            <legend>Genres</legend>
            <div class="dd" :class="{ open: genreOpen }">
              <button
                type="button"
                class="dd-btn"
                @click="genreOpen = !genreOpen"
                aria-haspopup="true"
                :aria-expanded="genreOpen"
              >
                <span>{{ genreLabel }}</span>
                <span class="chev" aria-hidden="true"><Icon name="nav-arrow-down" :size="14" /></span>
              </button>
              <div v-if="genreOpen" class="dd-panel">
                <input
                  type="search"
                  v-model="genreQ"
                  placeholder="Filter genres"
                  aria-label="Filter genres"
                  autocomplete="off"
                />
                <p class="dd-hint">Tap a genre to cycle: include → exclude → off. Include uses AND, exclude uses OR.</p>
                <ul>
                  <li v-for="g in filteredGenres" :key="g">
                    <button type="button" class="dd-item" :data-state="tagState(g)" @click="cycleTag(g)">
                      <span class="gname">{{ g }}</span>
                      <span class="gstate" aria-hidden="true">{{
                        tagState(g) === 'include' ? '+ include' : tagState(g) === 'exclude' ? '− exclude' : ''
                      }}</span>
                    </button>
                  </li>
                </ul>
                <div class="dd-foot">
                  <button type="button" class="linkbtn" @click="clearTags">Clear genres</button>
                  <button type="button" class="btn btn-sm" @click="genreOpen = false">Done</button>
                </div>
              </div>
            </div>
            <div v-if="genreOpen" class="dd-backdrop" @click="genreOpen = false" aria-hidden="true"></div>
          </fieldset>

          <div class="fcols">
            <fieldset>
              <legend>Status</legend>
              <div class="chips" role="group" aria-label="Publication status">
                <button
                  v-for="s in statusList"
                  :key="s"
                  type="button"
                  :aria-pressed="statuses.includes(s)"
                  @click="toggle(statuses, s)"
                >
                  {{ s }}
                </button>
              </div>
            </fieldset>
            <fieldset>
              <legend>Type</legend>
              <div class="chips" role="group" aria-label="Series type">
                <button
                  v-for="t in typeList"
                  :key="t"
                  type="button"
                  :aria-pressed="types.includes(t)"
                  @click="toggle(types, t)"
                >
                  {{ t }}
                </button>
              </div>
            </fieldset>
            <fieldset>
              <legend>Flags</legend>
              <div class="frow">
                <label
                  >Official
                  <select v-model="official">
                    <option>Any</option>
                    <option>Yes</option>
                    <option>No</option>
                  </select></label
                >
                <label
                  >Anime
                  <select v-model="anime">
                    <option>Any</option>
                    <option>Yes</option>
                    <option>No</option>
                  </select></label
                >
                <label
                  >Adult
                  <select v-model="adult">
                    <option>Any</option>
                    <option>Yes</option>
                    <option>No</option>
                  </select></label
                >
              </div>
            </fieldset>
          </div>

          <div class="factions">
            <button class="btn" type="submit">Apply</button>
            <button class="btn btn-ghost" type="button" @click="reset" :disabled="!dirty">Clear all</button>
          </div>
        </form>
      </div>
    </div>

    <StateBlock
      v-if="error"
      kind="error"
      title="Could not load results"
      message="Check your connection and try again."
      action-label="Try again"
      @action="run"
    />
    <template v-else-if="loading">
      <p class="vh" role="status">Loading results…</p>
      <SkeletonGrid :count="12" />
    </template>
    <template v-else>
      <template v-if="results.length">
        <div class="pager-top">
          <span class="count" role="status">Page {{ page }} of {{ pageCount }}</span>
          <label class="perpage"
            >Per page
            <select v-model.number="perPage">
              <option :value="12">12</option>
              <option :value="24">24</option>
              <option :value="48">48</option>
            </select></label
          >
        </div>
        <ul class="grid">
          <SeriesCard v-for="(s, i) in paged" :key="s.id" :s="s" :viewport-prefetch="i < 12" :style="{ '--i': i }" />
        </ul>
        <nav v-if="pageCount > 1" class="pager" aria-label="Result pages">
          <button class="btn btn-ghost btn-sm" :disabled="page <= 1" @click="goPage(page - 1)">
            <Icon name="nav-arrow-left" /> Prev
          </button>
          <button
            v-for="p in pageNums"
            :key="p"
            class="pgnum"
            :aria-current="p === page ? 'page' : undefined"
            :disabled="p === '…'"
            @click="goPage(p)"
          >
            {{ p }}
          </button>
          <button class="btn btn-ghost btn-sm" :disabled="page >= pageCount" @click="goPage(page + 1)">
            Next <Icon name="nav-arrow-right" />
          </button>
        </nav>
      </template>
      <StateBlock
        v-else
        kind="empty"
        :title="`No results${text ? ` for “${text}”` : ''}.`"
        message="Try a different title, or clear some filters."
        action-label="Clear all filters"
        @action="reset"
      />
    </template>
  </section>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { browse, genres } from '../api.js'
import { store } from '../store.js'
import Icon from '../components/Icon.vue'
import SeriesCard from '../components/SeriesCard.vue'
import StateBlock from '../components/StateBlock.vue'
import SkeletonGrid from '../components/SkeletonGrid.vue'

const route = useRoute()
const router = useRouter()

const genreList = ref([])
const sortList = ref([])
const statusList = ref([])
const typeList = ref([])

const text = ref('')
const genreOpen = ref(false)
const genreQ = ref('')
const incTags = ref([])
const excTags = ref([])
const statuses = ref([])
const types = ref([])
const official = ref('Any')
const anime = ref('Any')
const adult = ref('Any')
const sort = ref('Best Match')
const order = ref('Descending')

const results = ref([])
const loading = ref(true)
const error = ref(false)
const page = ref(1)
const rolling = ref(false)

async function surprise() {
  rolling.value = true
  try {
    let pool = results.value
    if (!pool.length) {
      // fresh pool: random sort for variety, same 4x fan-out as browse
      const sorts = ['Best Match', 'Popularity', 'Latest Updates', 'Recently Added', 'Alphabet']
      const s = sorts[Math.floor(Math.random() * sorts.length)]
      pool = (await browse({ sort: s, order: 'Descending' })) || []
    }
    if (pool.length) {
      const pick = pool[Math.floor(Math.random() * pool.length)]
      router.push(`/series/${pick.id}`)
    }
  } catch {
    /* stay put */
  } finally {
    rolling.value = false
  }
}
const perPage = computed({
  get: () => store.browsePerPage,
  set: (v) => {
    store.browsePerPage = v
  },
})
const pageCount = computed(() => Math.max(1, Math.ceil(results.value.length / perPage.value)))
const paged = computed(() => results.value.slice((page.value - 1) * perPage.value, page.value * perPage.value))
const pageNums = computed(() => {
  const n = pageCount.value,
    p = page.value,
    out = []
  for (let i = 1; i <= n; i++) {
    if (i === 1 || i === n || Math.abs(i - p) <= 1) out.push(i)
    else if (out[out.length - 1] !== '…') out.push('…')
  }
  return out
})
function goPage(p) {
  if (p === '…') return
  page.value = Math.min(Math.max(1, p), pageCount.value)
  // persist page in URL so back-navigation restores it
  const q = { ...route.query }
  if (page.value > 1) q.page = String(page.value)
  else delete q.page
  router.replace({ path: '/browse', query: q })
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

const filteredGenres = computed(() => {
  const q = genreQ.value.trim().toLowerCase()
  return q ? genreList.value.filter((g) => g.toLowerCase().includes(q)) : genreList.value
})
const genreLabel = computed(() => {
  const parts = []
  if (incTags.value.length) parts.push(`+${incTags.value.length} include`)
  if (excTags.value.length) parts.push(`−${excTags.value.length} exclude`)
  return parts.length ? `Genres (${parts.join(', ')})` : 'Genres'
})
function tagState(g) {
  if (incTags.value.includes(g)) return 'include'
  if (excTags.value.includes(g)) return 'exclude'
  return 'none'
}
function cycleTag(g) {
  const st = tagState(g)
  if (st === 'none') {
    incTags.value.push(g)
  } else if (st === 'include') {
    incTags.value.splice(incTags.value.indexOf(g), 1)
    excTags.value.push(g)
  } else {
    excTags.value.splice(excTags.value.indexOf(g), 1)
  }
}
function clearTags() {
  incTags.value = []
  excTags.value = []
}
function toggle(arr, v) {
  const i = arr.indexOf(v)
  if (i >= 0) arr.splice(i, 1)
  else arr.push(v)
}
const filtersOpen = ref(false)
let filtersTouched = false
function toggleFilters() {
  filtersTouched = true
  filtersOpen.value = !filtersOpen.value
}
const activeCount = computed(
  () =>
    incTags.value.length +
    excTags.value.length +
    statuses.value.length +
    types.value.length +
    Number(official.value !== 'Any') +
    Number(anime.value !== 'Any') +
    Number(adult.value !== 'Any'),
)
function autoOpenFilters() {
  if (!filtersTouched && (dirty.value || window.matchMedia('(min-width: 44rem)').matches)) {
    filtersOpen.value = true
  }
}

const dirty = computed(
  () =>
    text.value ||
    incTags.value.length ||
    excTags.value.length ||
    statuses.value.length ||
    types.value.length ||
    official.value !== 'Any' ||
    anime.value !== 'Any' ||
    adult.value !== 'Any' ||
    sort.value !== 'Best Match' ||
    order.value !== 'Descending',
)

const tri = (v) => (v === 'Yes' ? 'True' : v === 'No' ? 'False' : 'Any')
const untri = (v) => (v === 'True' ? 'Yes' : v === 'False' ? 'No' : 'Any')
const csv = (v) => (v ? String(v).split(',').filter(Boolean) : [])

function readQuery() {
  const qy = route.query
  text.value = qy.text || ''
  incTags.value = csv(qy.tags).filter((t) => genreList.value.includes(t))
  excTags.value = csv(qy.extags).filter((t) => genreList.value.includes(t))
  statuses.value = csv(qy.status).filter((s) => statusList.value.includes(s))
  types.value = csv(qy.type).filter((t) => typeList.value.includes(t))
  official.value = untri(qy.official)
  anime.value = untri(qy.anime)
  adult.value = untri(qy.adult)
  if (sortList.value.includes(qy.sort)) sort.value = qy.sort
  if (['Ascending', 'Descending'].includes(qy.order)) order.value = qy.order
  const qp = parseInt(qy.page, 10)
  page.value = qp > 0 ? qp : 1
}

function pushQuery(resetPage = true) {
  const q = {}
  if (text.value.trim()) q.text = text.value.trim()
  if (incTags.value.length) q.tags = incTags.value.join(',')
  if (excTags.value.length) q.extags = excTags.value.join(',')
  if (statuses.value.length) q.status = statuses.value.join(',')
  if (types.value.length) q.type = types.value.join(',')
  if (official.value !== 'Any') q.official = tri(official.value)
  if (anime.value !== 'Any') q.anime = tri(anime.value)
  if (adult.value !== 'Any') q.adult = tri(adult.value)
  q.sort = sort.value
  q.order = order.value
  if (!resetPage && page.value > 1) q.page = String(page.value)
  router.replace({ path: '/browse', query: q })
}

async function run() {
  loading.value = true
  error.value = false
  // page is managed via URL query (readQuery), not reset here —
  // filter changes push page=1 explicitly via pushQuery()
  try {
    results.value =
      (await browse({
        text: text.value.trim(),
        tags: incTags.value,
        exTags: excTags.value,
        statuses: statuses.value,
        types: types.value,
        sort: sort.value,
        order: order.value,
        official: tri(official.value),
        anime: tri(anime.value),
        adult: tri(adult.value),
      })) || []
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

function apply() {
  pushQuery() // watcher picks up the URL change and re-fetches
}

function reset() {
  text.value = ''
  incTags.value = []
  excTags.value = []
  statuses.value = []
  types.value = []
  official.value = 'Any'
  anime.value = 'Any'
  adult.value = 'Any'
  sort.value = 'Best Match'
  order.value = 'Descending'
  genreOpen.value = false
  genreQ.value = ''
  router.replace({ path: '/browse', query: {} })
  run()
}

async function init() {
  if (!genreList.value.length) {
    try {
      const g = await genres()
      genreList.value = g.genres
      sortList.value = g.sorts
      statusList.value = g.statuses || []
      typeList.value = g.types || []
    } catch {
      /* filters stay empty; search still works */
    }
  }
  readQuery()
  autoOpenFilters()
  run()
}

watch(
  () => route.fullPath,
  (to, from) => {
    // If only the page param changed, don't re-fetch — results are client-paginated
    const stripPage = (p) => {
      const [path, qs] = p.split('?')
      if (!qs) return path
      const params = new URLSearchParams(qs)
      params.delete('page')
      return path + '?' + params.toString()
    }
    if (stripPage(to) === stripPage(from)) {
      readQuery()
      return
    }
    readQuery()
    autoOpenFilters()
    run()
  },
)
init()
</script>
