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
        <div class="acctrow">
          <template v-if="mal && mal.linked">
            <img
              v-if="mal.picture"
              class="acctava"
              :src="px(mal.picture, 96)"
              alt=""
              width="28"
              height="28"
              loading="lazy"
            />
            <span v-else class="acctava acctava-init" aria-hidden="true">{{
              (mal.account || 'M').charAt(0).toUpperCase()
            }}</span>
            <span class="acctname">{{ mal.account }}</span>
            <button class="acctbtn" type="button" :disabled="syncing" @click="logoutMal">Logout</button>
            <button class="acctbtn" type="button" :disabled="syncing" @click="runSync">
              {{ syncing ? 'Syncing…' : 'Sync' }}
            </button>
          </template>
          <a v-else-if="mal && mal.configured" class="acctbtn" href="/api/mal/login">Connect MAL</a>
          <span v-else-if="mal" class="acctdim">MAL not configured</span>
          <button class="accttheme" type="button" @click="toggleTheme" :aria-label="themeLabel" :title="themeLabel">
            <span aria-hidden="true">{{ isDark ? '☾' : '☀' }}</span>
          </button>
        </div>
        <p v-if="syncStep" class="acctnote" role="status" aria-live="polite">{{ syncStep }}</p>
        <p v-else-if="syncParts.length" class="acctnote" role="status" aria-live="polite">
          <b>{{ syncParts[0] }}</b
          ><span v-if="syncParts.length > 1"> · {{ syncParts.slice(1).join(' · ') }}</span>
        </p>
        <p v-if="syncErr" class="accterr">{{ syncErr }}</p>
        <div v-if="oauthNote" class="acctnote acctalert">
          <span>{{ oauthNote }}</span>
          <button class="acctbtn" type="button" @click="oauthNote = ''">Dismiss</button>
        </div>
      </div>
    </aside>

    <div class="shell-body">
      <header class="topbar">
        <div class="wrap">
          <div class="mast">
            <RouterLink class="logo" to="/" aria-label="weeb-clone home" translate="no">weeb&#8212;clone</RouterLink>
            <button class="themebtn" type="button" @click="toggleTheme" :aria-label="themeLabel" :title="themeLabel">
              <span aria-hidden="true">{{ isDark ? '☾' : '☀' }}</span>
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
                placeholder="Search manga titles…"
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
        <RouterView />
      </main>

      <footer class="site-footer">
        <div class="wrap">
          <b translate="no">weeb&#8212;clone</b> — a personal manga reader.
          <RouterLink to="/privacy">Privacy</RouterLink> · <RouterLink to="/terms">Terms</RouterLink>
        </div>
      </footer>
    </div>
  </div>

  <button v-if="showTop" class="totop" @click="scrollTop" aria-label="Back to top">↑</button>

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
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { store, toggleTheme, effectiveTheme } from './store.js'
import { px, quickSearch, malStatus, malLogout } from './api.js'
import { syncMal, reportParts, errorText } from './mal.js'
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
const isDark = computed(() => {
  // track store.theme for reactivity
  void store.theme
  return effectiveTheme() === 'dark'
})
const themeLabel = computed(() => (isDark.value ? 'Switch to light theme' : 'Switch to dark theme'))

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

// ---------- MAL account (rail row) ----------
//
// The account row lives in the rail: avatar, name, logout,
// sync, theme. Sync itself is mal.js, unchanged — this is only
// its new home. The OAuth callback redirects to
// /library?mal=connected|error; App.vue is mounted on every
// route, so the outcome is handled here and the params are
// stripped so a refresh or back-navigation can't retrigger it.
const mal = ref(null)
const syncing = ref(false)
const syncStep = ref('')
const syncParts = ref([])
const syncErr = ref('')
const oauthNote = ref('')

async function refreshMalStatus() {
  try {
    mal.value = await malStatus()
  } catch {
    mal.value = null
  }
}

async function logoutMal() {
  try {
    await malLogout()
  } catch {
    /* session may already be gone */
  }
  syncParts.value = []
  syncErr.value = ''
  await refreshMalStatus()
}

async function runSync() {
  if (syncing.value) return
  syncing.value = true
  syncStep.value = ''
  syncParts.value = []
  syncErr.value = ''
  try {
    const r = await syncMal((t) => {
      syncStep.value = t
    })
    syncParts.value = reportParts(r)
    syncErr.value = errorText(r)
  } catch (e) {
    syncErr.value = `Sync failed: ${e.message}`
  } finally {
    syncing.value = false
    syncStep.value = ''
  }
}

onMounted(async () => {
  await refreshMalStatus()
  const q = route.query
  if (q.mal !== 'connected' && q.mal !== 'error') return
  const rest = { ...q }
  delete rest.mal
  delete rest.reason
  router.replace({ path: route.path, query: rest })
  if (q.mal === 'error') {
    oauthNote.value = `MyAnimeList connect failed: ${q.reason || 'unknown error'}`
  } else if (mal.value?.linked) {
    runSync()
  }
})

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
      suggestions.value = (await quickSearch(query, ctl.signal)).slice(0, 8)
      open.value = true
    } catch {
      suggestions.value = []
      open.value = false
    } finally {
      suggestLoading.value = false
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
