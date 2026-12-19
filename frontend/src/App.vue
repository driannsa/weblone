<template>
  <a class="skip" href="#main">Skip to main content</a>
  <div class="shell">
    <aside class="rail">
      <RouterLink class="logo" to="/" aria-label="weeb-clone home" translate="no">weeb&#8212;clone</RouterLink>
      <nav class="railnav" aria-label="Primary">
        <RouterLink to="/" :aria-current="nav === 'home' ? 'page' : undefined">Home</RouterLink>
        <RouterLink to="/browse" :aria-current="nav === 'browse' ? 'page' : undefined">Browse</RouterLink>
        <RouterLink to="/library" :aria-current="nav === 'library' ? 'page' : undefined">Library</RouterLink>
        <RouterLink
          v-if="store.advanced || store.advancedSession"
          to="/matches"
          :aria-current="nav === 'matches' ? 'page' : undefined"
          >Matches</RouterLink
        >
        <RouterLink
          v-if="store.advanced || store.advancedSession"
          to="/advanced"
          :aria-current="nav === 'advanced' ? 'page' : undefined"
          >Advanced</RouterLink
        >
      </nav>
      <div class="railfoot">
        <div class="rf-stats" aria-label="Your reading stats">
          <div>
            <b>{{ libCount }}</b
            ><span>in your library</span>
          </div>
          <div>
            <b>{{ readCount }}</b
            ><span>chapters read</span>
          </div>
        </div>
        <AccountRow />
      </div>
    </aside>

    <div class="shell-body">
      <header class="topbar">
        <div class="wrap">
          <div class="mast">
            <RouterLink class="logo" to="/" aria-label="weeb-clone home" translate="no">weeb&#8212;clone</RouterLink>
            <button class="profilebtn" type="button" @click="acctOpen = true" aria-label="Account">
              <img v-if="mal && mal.linked && mal.picture" :src="px(mal.picture, 96)" alt="" width="40" height="40" />
              <Icon v-else name="profile-circle" :size="22" />
            </button>
          </div>
        </div>
      </header>

      <div class="content-search">
        <div class="wrap">
          <form class="search" role="search" aria-label="Search manga" @submit.prevent="onSearch" autocomplete="off">
            <div class="searchbox">
              <label class="vh" for="q">Search manga titles</label>
              <input
                type="search"
                id="q"
                v-model="q"
                placeholder="Search titles"
                enterkeyhint="search"
                spellcheck="false"
                role="combobox"
                :aria-expanded="open"
                aria-autocomplete="list"
                aria-controls="search-suggest"
                :aria-activedescendant="activeId"
                @input="onInput"
                @keydown="onKey"
                @focus="onFocus"
                @blur="onBlur"
              />
              <ul v-if="open" id="search-suggest" class="suggest" role="listbox" aria-label="Suggestions">
                <li
                  v-for="(s, i) in suggestions"
                  :key="s.id"
                  role="option"
                  :id="`sug-${i}`"
                  :aria-selected="i === activeIdx"
                >
                  <RouterLink
                    :to="`/series/${s.id}`"
                    @mousedown.prevent="goSeries(s.id)"
                    :class="{ active: i === activeIdx }"
                  >
                    <img :src="px(s.cover, 120)" alt="" width="30" height="43" loading="lazy" />
                    <span>{{ s.title }}</span>
                  </RouterLink>
                </li>
                <li v-if="!suggestions.length && !suggestLoading" class="suggest-empty" aria-hidden="true">
                  No matches — press Enter to search all
                </li>
              </ul>
            </div>
            <button class="btn" type="submit">Search</button>
          </form>
        </div>
      </div>

      <div class="hero" v-if="showHero">
        <div class="wrap">
          <Transition name="heroquote" mode="out-in">
            <div :key="heroKey" class="heroswap">
              <h1 v-html="hero.title"></h1>
              <p>{{ hero.subtitle }}</p>
            </div>
          </Transition>
        </div>
      </div>

      <main id="main" class="wrap" tabindex="-1">
        <RouterView v-slot="{ Component }">
          <Transition name="view" mode="out-in">
            <!-- keyed by view family, not by full route: the
                 same view with new params (chapter to chapter,
                 series to series, home to its /hot tabs) keeps
                 its instance and its own in-view motion -->
            <div :key="viewKey" class="viewwrap">
              <component :is="Component" />
            </div>
          </Transition>
        </RouterView>
      </main>

      <footer class="site-footer">
        <div class="wrap">
          <b translate="no">weeb&#8212;clone</b> — a personal manga reader.
          <RouterLink to="/privacy">Privacy</RouterLink> · <RouterLink to="/terms">Terms</RouterLink>
        </div>
      </footer>
    </div>
  </div>

  <button v-if="showTop" class="totop" @click="scrollTop" aria-label="Back to top">
    <Icon name="arrow-up" :size="20" />
  </button>

  <nav class="tabbar" aria-label="Primary">
    <RouterLink to="/" :aria-current="nav === 'home' ? 'page' : undefined">
      <span class="ti" aria-hidden="true">Home</span><span class="tl">Index</span>
    </RouterLink>
    <RouterLink to="/browse" :aria-current="nav === 'browse' ? 'page' : undefined">
      <span class="ti" aria-hidden="true">Browse</span><span class="tl">Archive</span>
    </RouterLink>
    <RouterLink to="/library" :aria-current="nav === 'library' ? 'page' : undefined">
      <span class="ti" aria-hidden="true">Library</span><span class="tl">Saved</span>
    </RouterLink>
  </nav>

  <AccountModal :open="acctOpen" @close="acctOpen = false" />
</template>

<script setup>
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { store } from './store.js'
import { px, quickSearch, liveSearch, fullSearch } from './api.js'
import { mal } from './account.js'
import AccountRow from './components/AccountRow.vue'
import AccountModal from './components/AccountModal.vue'
import Icon from './components/Icon.vue'
import { timeQuotes, wildcards } from './quotes.js'

const route = useRoute()
const router = useRouter()

// Silent-merge D2: ?advanced=1 turns source attribution on for
// this session only (documented in the README).
try {
  if (new URLSearchParams(location.search).get('advanced') === '1') {
    store.advancedSession = true
  }
} catch {
  /* no URL to parse */
}
const q = ref('')
const suggestions = ref([])
const suggestLoading = ref(false)
const open = ref(false)
const activeIdx = ref(-1)
let debounce = null
let suggestAbort = null
let blurTimer = null

const showHero = computed(() => route.name === 'home' || route.name === 'hot')
const libCount = computed(() => Object.keys(store.library).length)
const readCount = computed(() => Object.keys(store.read).length)
// The mobile account modal: opened from the topbar profile
// button (the topbar is mobile-only, so the modal is too).
const acctOpen = ref(false)

// Dynamic hero: time-aware, reading-aware, occasionally unhinged.
// The pool rebuilds when your library/stats change; a timer rotates the
// pick every few seconds so the quote actively changes while you browse.
const heroPool = computed(() => {
  const h = new Date().getHours()
  const lib = Object.values(store.library)
  const reads = readCount.value
  const timeOfDay =
    h >= 5 && h < 11 ? 'morning' : h >= 11 && h < 17 ? 'afternoon' : h >= 17 && h < 22 ? 'evening' : 'night'

  const pool = []

  // Time-based flavour (content lives in quotes.js, refreshed daily)
  pool.push(...(timeQuotes[timeOfDay] || []))

  // Reading-based
  if (lib.length > 0) {
    const titles = lib
      .slice(0, 2)
      .map((b) => b.title)
      .filter(Boolean)
    if (titles.length) {
      pool.push({ t: 'Back for <span class="grad">more?</span>', s: `${titles.join(' and ')} missed you. Probably.` })
    }
    if (lib.length >= 10) {
      pool.push({
        t: 'Certified <span class="grad">hoarder.</span>',
        s: `${lib.length} titles in your library. No regrets detected.`,
      })
    }
  }
  if (reads >= 50) {
    pool.push({
      t: '<span class="grad">Grinder</span> status.',
      s: `${reads} chapters deep. Touch grass? Never heard of it.`,
    })
  } else if (reads > 0) {
    pool.push({ t: 'The pile <span class="grad">grows.</span>', s: `${reads} chapters down. The backlog fears you.` })
  } else {
    pool.push({
      t: 'Find your next <span class="grad">obsession.</span>',
      s: 'Hot series and fresh chapters, in a reader that stays out of the way.',
    })
  }

  // Hilarious wildcards (also from quotes.js)
  pool.push(...wildcards)

  return pool
})

const heroIdx = ref(0)
heroIdx.value = Math.floor(Math.random() * Math.max(1, heroPool.value.length))
const hero = computed(() => {
  const pool = heroPool.value
  if (!pool.length) return { title: '', subtitle: '' }
  const pick = pool[heroIdx.value % pool.length]
  return { title: pick.t, subtitle: pick.s }
})
const heroKey = computed(() => `${heroIdx.value}:${hero.value.title}`)

const HERO_ROTATE_MS = 7000
const heroReduceMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches
let heroTimer = null
function nextHero() {
  const n = heroPool.value.length
  if (n < 2) return
  const current = heroIdx.value % n
  let next = Math.floor(Math.random() * (n - 1))
  if (next >= current) next += 1
  heroIdx.value = next
}
function startHeroRotation() {
  stopHeroRotation()
  if (heroReduceMotion || !showHero.value || document.hidden) return
  heroTimer = setInterval(nextHero, HERO_ROTATE_MS)
}
function stopHeroRotation() {
  if (heroTimer) {
    clearInterval(heroTimer)
    heroTimer = null
  }
}
watch(showHero, startHeroRotation)
document.addEventListener('visibilitychange', startHeroRotation)
startHeroRotation()
onBeforeUnmount(() => {
  stopHeroRotation()
  document.removeEventListener('visibilitychange', startHeroRotation)
})
const activeId = computed(() => (activeIdx.value >= 0 ? `sug-${activeIdx.value}` : undefined))
// The view transition keys on the view family: 'hot' is the
// home view under another name, and param-only changes within
// a view must not remount it.
const viewKey = computed(() => (route.name === 'hot' ? 'home' : route.name) || '')
const nav = computed(() => {
  if (route.name === 'home' || route.name === 'hot') return 'home'
  if (route.name === 'browse') return 'browse'
  if (route.name === 'library') return 'library'
  return ''
})
const showTop = ref(false)

function onScroll() {
  showTop.value = window.scrollY > 900
}
function scrollTop() {
  window.scrollTo({ top: 0, behavior: 'smooth' })
}
window.addEventListener('scroll', onScroll, { passive: true })
onBeforeUnmount(() => window.removeEventListener('scroll', onScroll))

// Bottom-fixed bars (tab bar, back-to-top) anchor to the LAYOUT viewport,
// but mobile browser chrome (URL/tool bars) eats into the VISIBLE one, so a
// bar at bottom:0 can start out partly hidden until the chrome collapses on
// scroll. Track the gap and lift the bars by it.
function syncTabLift() {
  const vv = window.visualViewport
  if (!vv) return
  const lift = Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop))
  document.documentElement.style.setProperty('--tablift', lift + 'px')
}
if (window.visualViewport) {
  window.visualViewport.addEventListener('resize', syncTabLift)
  window.visualViewport.addEventListener('scroll', syncTabLift)
  syncTabLift()
  onBeforeUnmount(() => {
    window.visualViewport.removeEventListener('resize', syncTabLift)
    window.visualViewport.removeEventListener('scroll', syncTabLift)
  })
}
const reading = computed(() => route.name === 'chapter')

watch(
  reading,
  (on) => {
    document.body.classList.toggle('reading', on)
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', on ? '#0a0a0a' : '#F9F8F6')
  },
  { immediate: true },
)

function onSearch() {
  closeSuggest()
  const query = q.value.trim()
  router.push({ path: '/browse', query: query.length >= 1 ? { text: query } : {} })
}

function onInput() {
  activeIdx.value = -1
  clearTimeout(debounce)
  const query = q.value.trim()
  if (query.length < 2) {
    suggestions.value = []
    open.value = false
    return
  }
  suggestLoading.value = true
  // P7: a newer keystroke aborts the in-flight suggestion fetch.
  if (suggestAbort) suggestAbort.abort()
  const ctl = new AbortController()
  suggestAbort = ctl
  debounce = setTimeout(async () => {
    try {
      const db = await quickSearch(query, ctl.signal)
      if (!db || !db.length) {
        // Total DB miss: all-source fan-out grows the index.
        suggestions.value = (await fullSearch(query, ctl.signal)).slice(0, 8)
        open.value = true
        return
      }
      // Phase 1 paints instantly; phase 2 appends Atsu-only hits
      // (cap 10, so at least 2 live slots survive a full list).
      // Append-only: shown order and activeIdx never move.
      suggestions.value = db.slice(0, 8)
      open.value = true
      if (query.length >= 3) {
        const live = await liveSearch(query, ctl.signal).catch(() => [])
        const seen = new Set(suggestions.value.map((s) => s.id))
        const fresh = (live || []).filter((s) => !seen.has(s.id))
        if (fresh.length && !ctl.signal.aborted) {
          suggestions.value = [...suggestions.value, ...fresh].slice(0, 10)
        }
      }
    } catch {
      if (!ctl.signal.aborted) {
        suggestions.value = []
        open.value = false
      }
    } finally {
      if (!ctl.signal.aborted) suggestLoading.value = false
    }
  }, 250)
}

function onFocus() {
  if (suggestions.value.length) open.value = true
}

function onBlur() {
  // let mousedown on a suggestion fire first
  blurTimer = setTimeout(closeSuggest, 150)
}

function closeSuggest() {
  open.value = false
  activeIdx.value = -1
  clearTimeout(debounce)
}

function onKey(e) {
  if (!open.value || !suggestions.value.length) {
    if (e.key === 'Escape') closeSuggest()
    return
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    activeIdx.value = (activeIdx.value + 1) % suggestions.value.length
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    activeIdx.value = (activeIdx.value - 1 + suggestions.value.length) % suggestions.value.length
  } else if (e.key === 'Enter' && activeIdx.value >= 0) {
    e.preventDefault()
    goSeries(suggestions.value[activeIdx.value].id)
  } else if (e.key === 'Escape') {
    closeSuggest()
  }
}

function goSeries(id) {
  closeSuggest()
  q.value = ''
  suggestions.value = []
  router.push(`/series/${id}`)
}

onBeforeUnmount(() => {
  clearTimeout(debounce)
  clearTimeout(blurTimer)
})
</script>
