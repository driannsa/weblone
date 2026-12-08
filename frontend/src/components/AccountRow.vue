<template>
  <div class="acct">
    <div class="acctid">
      <template v-if="mal && mal.linked">
        <img
          v-if="mal.picture"
          class="acctava"
          :src="px(mal.picture, 96)"
          alt=""
          width="30"
          height="30"
          loading="lazy"
        />
        <span v-else class="acctava acctava-init" aria-hidden="true">{{
          (mal.account || 'M').charAt(0).toUpperCase()
        }}</span>
        <span class="acctname">{{ mal.account }}</span>
      </template>
      <template v-else-if="mal && mal.configured">
        <span class="acctava acctava-init" aria-hidden="true">M</span>
        <span class="acctname">MyAnimeList</span>
      </template>
      <span v-else-if="mal" class="acctdim">MAL not configured</span>
    </div>
    <div class="acctstrip">
      <template v-if="mal && mal.linked">
        <button class="acctcell" type="button" :disabled="syncing" @click="runSync">
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M21 12a9 9 0 1 1-2.6-6.3" />
            <path d="M21 4v5h-5" />
          </svg>
          <span>{{ syncing ? 'Syncing' : 'Sync' }}</span>
        </button>
        <button class="acctcell" type="button" :disabled="syncing" @click="logoutMal">
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
            <path d="M16 17l5-5-5-5" />
            <path d="M21 12H9" />
          </svg>
          <span>Logout</span>
        </button>
      </template>
      <a v-else-if="mal && mal.configured" class="acctcell" href="/api/mal/login">
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4" />
          <path d="M10 17l5-5-5-5" />
          <path d="M15 12H3" />
        </svg>
        <span>Connect</span>
      </a>
      <button class="acctcell" type="button" @click="toggleTheme" :aria-label="themeLabel" :title="themeLabel">
        <svg
          v-if="isDark"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path d="M21 12.8A9 9 0 1 1 11.2 3 7 7 0 0 0 21 12.8z" />
        </svg>
        <svg
          v-else
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v2" />
          <path d="M12 20v2" />
          <path d="M4.93 4.93l1.41 1.41" />
          <path d="M17.66 17.66l1.41 1.41" />
          <path d="M2 12h2" />
          <path d="M20 12h2" />
          <path d="M6.34 17.66l-1.41 1.41" />
          <path d="M19.07 4.93l-1.41 1.41" />
        </svg>
        <span>Theme</span>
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
      <button class="acctdismiss" type="button" aria-label="Dismiss" @click="oauthNote = ''">×</button>
    </div>
  </div>
</template>

<script>
import { ref } from 'vue'

// The account block renders twice — in the desktop rail and
// in the mobile surface under the topbar — from this one
// component, and the state lives at module level so both
// instances share it and can never drift apart. Only one
// instance is visible per viewport; the OAuth outcome is
// claimed by whichever mounts first (oauthClaimed) so the
// callback's auto-sync can never fire twice.
const sharedMal = ref(null)
const sharedSyncing = ref(false)
const sharedSyncStep = ref('')
const sharedSyncParts = ref([])
const sharedSyncErr = ref('')
const sharedOauthNote = ref('')
let oauthClaimed = false
</script>

<script setup>
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { store, toggleTheme, effectiveTheme } from '../store.js'
import { px, malStatus, malLogout } from '../api.js'
import { syncMal, reportParts, errorText } from '../mal.js'

// ---------- MAL account (rail row + mobile surface) ----------
//
// The account block: an identity line (avatar, name) over an
// icon strip — Sync · Logout · Theme, or Connect · Theme when
// unlinked (R3). Sync itself is mal.js, unchanged — this is
// only its home. The OAuth callback redirects to
// /library?mal=connected|error; the block is mounted on every
// route, so the outcome is handled here and the params are
// stripped so a refresh or back-navigation can't retrigger it.
const route = useRoute()
const router = useRouter()

const mal = sharedMal
const syncing = sharedSyncing
const syncStep = sharedSyncStep
const syncParts = sharedSyncParts
const syncErr = sharedSyncErr
const oauthNote = sharedOauthNote

const isDark = computed(() => {
  // track store.theme for reactivity
  void store.theme
  return effectiveTheme() === 'dark'
})
const themeLabel = computed(() => (isDark.value ? 'Switch to light theme' : 'Switch to dark theme'))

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
  if (oauthClaimed) return
  const q = route.query
  if (q.mal !== 'connected' && q.mal !== 'error') return
  oauthClaimed = true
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
</script>
