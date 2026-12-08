<template>
  <div class="wrap adv">
    <h1>Advanced</h1>
    <p class="dim">
      Merge decisions, discovery runs, breaker states and variant health. This view exists for advanced mode only — the
      default UI never mentions any of it.
    </p>

    <section class="block">
      <h2>Source attribution</h2>
      <p>
        Whether the rest of the UI names the sources chapters come from — Sources sections, per-source badges and the
        reader's chapter-source switcher. This toggle is the only place it can be changed; the default is off.
      </p>
      <button class="btn btn-ghost" type="button" :aria-pressed="store.advanced" @click="store.advanced = !store.advanced">
        Source attribution {{ store.advanced ? 'on' : 'off' }}
      </button>
    </section>

    <p v-if="loading" class="status" role="status">Loading…</p>
    <p v-else-if="forbidden" class="status" role="status">Sign in with MyAnimeList to view merge internals.</p>
    <p v-else-if="error" class="error" role="alert">Could not load the overview.</p>

    <template v-else-if="ov">
      <section class="block">
        <h2>Discovery</h2>
        <p>
          Pending candidates: <b>{{ ov.pending_candidates }}</b> · Batch size: {{ ov.discovery.batch_size }} · Last
          probe: {{ fmtTime(ov.discovery.last_probe_at) }}
        </p>
        <button class="btn" type="button" @click="runDiscovery" :disabled="running">
          {{ running ? 'Running…' : 'Run discovery now' }}
        </button>
      </section>

      <section class="block">
        <h2>Circuit breakers</h2>
        <ul>
          <li v-for="(open, host) in ov.breakers" :key="host">
            {{ host }} — <b>{{ open ? 'OPEN (source deprioritized)' : 'closed' }}</b>
          </li>
        </ul>
      </section>

      <section class="block">
        <h2>Recent merge decisions</h2>
        <p v-if="!ov.recent_decisions || !ov.recent_decisions.length" class="dim">No candidates yet.</p>
        <ul v-else>
          <li v-for="d in ov.recent_decisions" :key="d.id">
            <b>{{ d.state }}</b> · score {{ Math.round(d.score) }} · {{ d.a_title || '?' }} ⇄ {{ d.b_title || '?' }}
          </li>
        </ul>
      </section>
    </template>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { advancedOverview, runDiscoveryNow } from '../api.js'
import { store } from '../store.js'

const ov = ref(null)
const loading = ref(true)
const error = ref(false)
const forbidden = ref(false)
const running = ref(false)

function fmtTime(unix) {
  if (!unix) return 'never'
  return new Date(unix * 1000).toLocaleString()
}

async function load() {
  loading.value = true
  error.value = false
  forbidden.value = false
  try {
    ov.value = await advancedOverview()
  } catch (e) {
    if (e && e.status === 403) forbidden.value = true
    else error.value = true
  } finally {
    loading.value = false
  }
}

async function runDiscovery() {
  running.value = true
  try {
    await runDiscoveryNow()
  } catch {
    /* surfaced on reload */
  }
  setTimeout(async () => {
    running.value = false
    await load()
  }, 1500)
}

onMounted(load)
</script>
