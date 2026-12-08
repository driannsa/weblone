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

    <ul v-if="ids.length" class="pgrid">
      <li v-for="id in ids" :key="id" class="pcard">
        <div class="pcovwrap">
          <RouterLink class="pcov" :to="`/series/${id}`" :aria-label="store.library[id].title">
            <img
              :src="px(store.library[id].cover, 300)"
              alt=""
              width="150"
              height="215"
              loading="lazy"
              decoding="async"
            />
          </RouterLink>
          <button class="premove" type="button" :aria-label="`Remove ${store.library[id].title}`" @click="remove(id)">
            ×
          </button>
          <RouterLink v-if="store.progress[id]" class="presume" :to="`/chapter/${store.progress[id].chapterId}`"
            >Resume</RouterLink
          >
        </div>
        <RouterLink class="pt" :to="`/series/${id}`">{{ store.library[id].title }}</RouterLink>
        <span class="pm">{{ contLabel(id) }}</span>
      </li>
    </ul>
    <StateBlock
      v-else
      kind="empty"
      title="Your library is empty"
      message="Open any series and hit ＋ Bookmark to keep it here."
    />
  </section>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { store } from '../store.js'
import StateBlock from '../components/StateBlock.vue'
import { px, malStatus, malUnlink, malLogout } from '../api.js'
import { syncMal, reportParts, errorText } from '../mal.js'

const ids = computed(() =>
  Object.keys(store.library).sort((a, b) => (store.library[b].addedAt || 0) - (store.library[a].addedAt || 0)),
)

function contLabel(id) {
  const p = store.progress[id]
  return p ? p.label : 'Not started'
}
function remove(id) {
  delete store.library[id]
}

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
  font-weight: 700;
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

/* Compact Grid library (approved prototype, 2026-11-05): cover
   cards, Editorial rules — serif rest-weight titles, slow cover
   zoom, ink-block Resume, hairlines, square corners. */
.pgrid {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 14px;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
}
.pcard {
  position: relative;
  border: 1px solid var(--line);
  padding: 6px 6px 8px;
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}
.pcovwrap {
  position: relative;
}
.pcov {
  display: block;
  aspect-ratio: 3 / 4.3;
  overflow: hidden;
  background: var(--surface-2, var(--line));
}
.pcov img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
  will-change: transform;
  backface-visibility: hidden;
  transform: translateZ(0);
  transition: transform 1s cubic-bezier(0.22, 0.61, 0.36, 1);
}
.pcard:hover .pcov img,
.pcard:focus-within .pcov img {
  transform: translateZ(0) scale(1.05);
}
.pt {
  display: block;
  font-family: Georgia, 'Times New Roman', Times, serif;
  font-weight: 400;
  font-size: 0.98rem;
  letter-spacing: -0.01em;
  color: var(--text);
  text-decoration: none;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pcard:hover .pt,
.pcard:focus-within .pt {
  font-style: italic;
}
.pm {
  display: block;
  font-size: 0.76rem;
  color: var(--faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.presume {
  position: absolute;
  left: 4px;
  bottom: 4px;
  font-size: 0.66rem;
  font-weight: 600;
  letter-spacing: 0.2em;
  text-transform: uppercase;
  text-decoration: none;
  color: var(--bg);
  background: var(--fg);
  border: 0;
  padding: 0.5em 0.9em;
}
.presume:hover {
  background: color-mix(in srgb, var(--fg) 84%, var(--bg));
}
.premove {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 22px;
  height: 22px;
  padding: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
  line-height: 1;
  color: var(--text);
  background: var(--bg);
  border: 1px solid var(--line);
  border-radius: 0;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s ease;
}
.pcard:hover .premove,
.pcard:focus-within .premove {
  opacity: 1;
}
@media (hover: none) {
  .premove {
    opacity: 0.85;
  }
}
@media (max-width: 560px) {
  .pgrid {
    gap: 10px;
    grid-template-columns: repeat(auto-fill, minmax(102px, 1fr));
  }
}
</style>
