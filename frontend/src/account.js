import { ref } from 'vue'
import { malStatus, malLogout } from './api.js'
import { syncMal, reportParts, errorText } from './mal.js'

// ---------- Shared MAL account state ----------
//
// The account surfaces — the desktop rail block
// (components/AccountRow.vue) and the mobile account modal
// (components/AccountModal.vue, opened from the topbar profile
// button) — read and drive this one module, so the MAL status,
// sync progress and OAuth outcome can never drift apart
// between them. Sync itself is mal.js, unchanged — this module
// is only its home.
//
// The OAuth callback redirects to /library?mal=connected|error;
// handleOauthReturn is called by whichever surface mounts
// first (the rail block is mounted on every route) and the
// oauthClaimed flag makes sure the outcome — and the callback's
// auto-sync — is handled exactly once. The params are stripped
// so a refresh or back-navigation can't retrigger it.
export const mal = ref(null)
export const syncing = ref(false)
export const syncStep = ref('')
export const syncParts = ref([])
export const syncErr = ref('')
export const oauthNote = ref('')
let oauthClaimed = false

export async function refreshMalStatus() {
  try {
    mal.value = await malStatus()
  } catch {
    mal.value = null
  }
}

export async function logoutMal() {
  try {
    await malLogout()
  } catch {
    /* session may already be gone */
  }
  syncParts.value = []
  syncErr.value = ''
  await refreshMalStatus()
}

export async function runSync() {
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

export function handleOauthReturn(route, router) {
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
}
