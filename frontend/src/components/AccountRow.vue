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
          <Icon name="refresh" />
          <span>{{ syncing ? 'Syncing' : 'Sync' }}</span>
        </button>
        <button class="acctcell" type="button" :disabled="syncing" @click="logoutMal">
          <Icon name="log-out" />
          <span>Logout</span>
        </button>
      </template>
      <a v-else-if="mal && mal.configured" class="acctcell" href="/api/mal/login">
        <Icon name="link" />
        <span>Connect</span>
      </a>
      <button class="acctcell" type="button" @click="toggleTheme" :aria-label="themeLabel" :title="themeLabel">
        <Icon :name="isDark ? 'half-moon' : 'sun-light'" />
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
      <button class="acctdismiss" type="button" aria-label="Dismiss" @click="oauthNote = ''">
        <Icon name="xmark" :size="14" />
      </button>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
  handleOauthReturn,
} from '../account.js'

// ---------- MAL account (rail block) ----------
//
// The account block: an identity line (avatar, name) over an
// icon strip — Sync · Logout · Theme, or Connect · Theme when
// unlinked (R3). All state and actions live in account.js,
// shared with the mobile account modal, so the two surfaces
// can never drift apart. This component only renders them and
// claims the OAuth return on mount (see account.js).
const route = useRoute()
const router = useRouter()

const isDark = computed(() => {
  // track store.theme for reactivity
  void store.theme
  return effectiveTheme() === 'dark'
})
const themeLabel = computed(() => (isDark.value ? 'Switch to light theme' : 'Switch to dark theme'))

onMounted(async () => {
  await refreshMalStatus()
  handleOauthReturn(route, router)
})
</script>
