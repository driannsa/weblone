<template>
  <StateBlock v-if="error" kind="error" title="Could not load" message="Check your connection and try again." />
  <template v-else>
    <section class="block" aria-labelledby="hot-h">
      <div class="kicker">
        <span class="tag">Trending</span>
        <h2 id="hot-h">Hot series</h2>
        <RouterLink class="more" to="/browse?sort=Popularity">More <Icon name="nav-arrow-right" /></RouterLink>
      </div>
      <div class="tabs" role="tablist" aria-label="Hot series time range">
        <button v-for="t in tabs" :key="t[0]" role="tab" :aria-selected="sort === t[0]" @click="goSort(t[0])">
          {{ t[1] }}
        </button>
      </div>
      <template v-if="loading">
        <p class="vh" role="status">Loading hot series…</p>
        <SkeletonGrid :count="10" />
      </template>
      <ul v-else class="grid">
        <SeriesCard v-for="(s, i) in hotList" :key="s.id" :s="s" :viewport-prefetch="i < 12" :style="{ '--i': i }" />
      </ul>
    </section>

    <section v-if="picksLoading || picks.length" class="block" aria-labelledby="picks-h">
      <div class="kicker">
        <span class="tag">For you</span>
        <h2 id="picks-h">Best Pick For You</h2>
      </div>
      <template v-if="picksLoading">
        <p class="vh" role="status">Reading your taste…</p>
        <SkeletonGrid :count="5" />
      </template>
      <ul v-else class="grid">
        <SeriesCard v-for="(s, i) in picks" :key="s.id" :s="s" :viewport-prefetch="i < 12" :style="{ '--i': i }" />
      </ul>
    </section>

    <section class="block" aria-labelledby="latest-h">
      <div class="kicker">
        <span class="tag">Fresh</span>
        <h2 id="latest-h">Latest updates</h2>
      </div>
      <template v-if="loading">
        <p class="vh" role="status">Loading latest updates…</p>
        <SkeletonGrid :count="10" />
      </template>
      <ul v-else-if="updates.length" class="grid">
        <SeriesCard
          v-for="(c, i) in updates"
          :key="c.chapter_id"
          :s="{ id: c.series_id, title: c.series_title, cover: c.cover }"
          :to="`/chapter/${c.chapter_id}`"
          :style="{ '--i': i }"
        />
      </ul>
    </section>
  </template>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { hot, latest, bestPicks } from '../api.js'
import Icon from '../components/Icon.vue'
import SeriesCard from '../components/SeriesCard.vue'
import StateBlock from '../components/StateBlock.vue'
import SkeletonGrid from '../components/SkeletonGrid.vue'

const route = useRoute()
const router = useRouter()
const tabs = [
  ['weekly_views', 'Weekly'],
  ['monthly_views', 'Monthly'],
  ['total_views', 'All time'],
]
const sort = ref('weekly_views')
const hotList = ref([])
const updates = ref([])
const picks = ref([])
const picksLoading = ref(false)
const loading = ref(true)
const error = ref(false)

async function load() {
  loading.value = true
  error.value = false
  try {
    const [h, u] = await Promise.all([hot(sort.value), latest(1)])
    hotList.value = (h || []).slice(0, 12)
    updates.value = (u || []).slice(0, 12)
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function loadPicks() {
  picksLoading.value = true
  try {
    picks.value = await bestPicks()
  } catch {
    picks.value = []
  } finally {
    picksLoading.value = false
  }
}

function goSort(s) {
  router.push(s === 'weekly_views' ? '/' : `/hot/${s}`)
}

watch(
  () => route.params.sort,
  (s) => {
    sort.value = ['weekly_views', 'monthly_views', 'total_views'].includes(s) ? s : 'weekly_views'
    load()
  },
  { immediate: true },
)
loadPicks()
</script>
