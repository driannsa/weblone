<template>
  <Transition name="acctmodal">
    <div v-if="open" class="acctmodal-backdrop" @click.self="emit('close')">
      <div class="acctmodal" role="dialog" aria-modal="true" aria-label="Account">
        <div class="acctmodal-head">
          <span class="acctmodal-title">Account</span>
          <button class="acctdismiss" type="button" aria-label="Close" @click="emit('close')">
            <Icon name="xmark" :size="16" />
          </button>
        </div>

        <div v-if="mal && mal.linked" class="acctid">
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
        </div>
        <div v-else-if="mal && mal.configured" class="acctid">
          <span class="acctava acctava-init" aria-hidden="true">M</span>
          <span class="acctname">MyAnimeList</span>
        </div>
        <p v-else-if="mal" class="acctdim">MAL not configured</p>

        <div class="acctmodal-actions">
          <template v-if="mal && mal.linked">
            <button class="btn btn-ghost" type="button" :disabled="syncing" @click="runSync">
              <Icon name="refresh" />
              <span>{{ syncing ? 'Syncing' : 'Sync' }}</span>
            </button>
            <button class="btn btn-ghost" type="button" :disabled="syncing" @click="logoutMal">
              <Icon name="log-out" />
              <span>Logout</span>
            </button>
          </template>
          <a v-else-if="mal && mal.configured" class="btn" href="/api/mal/login">
            <Icon name="link" />
            <span>Connect</span>
          </a>
          <button class="btn btn-ghost" type="button" @click="toggleTheme" :aria-label="themeLabel">
            <Icon :name="isDark ? 'half-moon' : 'sun-light'" />
            <span>Theme: {{ isDark ? 'Dark' : 'Light' }}</span>
          </button>
        </div>

        <p v-if="syncStep" class="acctnote" role="status" aria-live="polite">{{ syncStep }}</p>
        <p v-else-if="syncParts.length" class="acctnote" role="status" aria-live="polite">
          <b>{{ syncParts[0] }}</b><span v-if="syncParts.length > 1"> · {{ syncParts.slice(1).join(' · ') }}</span>
        </p>
        <p v-if="syncErr" class="accterr">{{ syncErr }}</p>
        <div v-if="oauthNote" class="acctnote acctalert">
          <span>{{ oauthNote }}</span>
          <button class="acctdismiss" type="button" aria-label="Dismiss" @click="oauthNote = ''">
            <Icon name="xmark" :size="14" />
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>

<script setup>
import { computed, watch, onBeforeUnmount } from 'vue'
import Icon from './Icon.vue'
import { store, toggleTheme, effectiveTheme } from '../store.js'
import { px } from '../api.js'
import {
  mal,
  syncing,
  syncStep,
  syncParts,
  syncErr,
  oauthNote,
  refreshMalStatus,
  logoutMal,
  runSync,
} from '../account.js'

// ---------- MAL account (mobile modal) ----------
//
// The mobile account surface: opened from the topbar profile
// button, it holds everything the old under-topbar block did —
// Connect, Sync, Logout, the theme toggle and the sync result
// lines — over the same shared state in account.js that the
// desktop rail block renders. Opening it re-checks the MAL
// status so the state it shows is fresh.
const props = defineProps({
  open: { type: Boolean, default: false },
})
const emit = defineEmits(['close'])

const isDark = computed(() => {
  // track store.theme for reactivity
  void store.theme
  return effectiveTheme() === 'dark'
})
const themeLabel = computed(() => (isDark.value ? 'Switch to light theme' : 'Switch to dark theme'))

function onKey(e) {
  if (e.key === 'Escape') emit('close')
}

watch(
  () => props.open,
  (on) => {
    if (on) {
      refreshMalStatus()
      window.addEventListener('keydown', onKey)
    } else {
      window.removeEventListener('keydown', onKey)
    }
  },
)
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>
