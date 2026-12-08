<template>
  <div>
    <div class="kicker">
      <span class="tag">Merge</span>
      <h2>Possible duplicate series</h2>
    </div>
    <p class="hint">
      These source copies scored as likely the same series but not enough to merge automatically. Your decision is
      remembered — you will not be asked again.
    </p>

    <p class="dim">
      Duplicate review — advanced mode only.
      <button class="btn btn-ghost btn-sm" type="button" @click="runDiscovery">Run discovery now</button>
    </p>
    <p v-if="loading" class="status" role="status">Checking…</p>
    <p v-else-if="error" class="error" role="alert">Could not load match candidates.</p>
    <p v-else-if="!items.length" class="status" role="status">No pending matches. The catalog is consistent.</p>

    <article v-for="m in items" :key="m.id" class="matchcard">
      <div class="matchside">
        <img
          v-if="m.a.cover"
          :src="px(m.a.cover, 200)"
          :alt="`Cover of ${m.a.title}`"
          width="80"
          height="115"
          loading="lazy"
          decoding="async"
        />
        <div>
          <h3>{{ m.a.title }}</h3>
          <p class="srcmeta">
            {{ m.a.source_name }}<span v-if="m.a.author"> · {{ m.a.author }}</span
            ><span v-if="m.a.year"> · {{ m.a.year }}</span>
          </p>
          <p v-if="m.a.canonical_title && m.a.canonical_title !== m.a.title" class="srcmeta">
            In catalog as: {{ m.a.canonical_title }}
          </p>
        </div>
      </div>
      <div class="matchmid">
        <span class="score mono">{{ Math.round(m.score) }}</span>
        <span class="srcmeta">match score</span>
      </div>
      <div class="matchside">
        <img
          v-if="m.b.cover"
          :src="px(m.b.cover, 200)"
          :alt="`Cover of ${m.b.title}`"
          width="80"
          height="115"
          loading="lazy"
          decoding="async"
        />
        <div>
          <h3>{{ m.b.title }}</h3>
          <p class="srcmeta">
            {{ m.b.source_name }}<span v-if="m.b.author"> · {{ m.b.author }}</span
            ><span v-if="m.b.year"> · {{ m.b.year }}</span>
          </p>
          <p v-if="m.b.canonical_title && m.b.canonical_title !== m.b.title" class="srcmeta">
            In catalog as: {{ m.b.canonical_title }}
          </p>
        </div>
      </div>
      <div class="matchactions">
        <button class="btn btn-sm" @click="decide(m, true)">Same series — merge</button>
        <button class="btn btn-ghost btn-sm" @click="decide(m, false)">Not the same</button>
      </div>
    </article>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { pendingMatches, acceptMatch, rejectMatch, px, runDiscoveryNow } from '../api.js'

const items = ref([])
const loading = ref(true)
const error = ref(false)

async function load() {
  loading.value = true
  error.value = false
  try {
    items.value = await pendingMatches()
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}

async function decide(m, accept) {
  try {
    if (accept) await acceptMatch(m.id)
    else await rejectMatch(m.id)
    items.value = items.value.filter((x) => x.id !== m.id)
  } catch {
    /* leave the card in place on failure */
  }
}

async function runDiscovery() {
  try {
    await runDiscoveryNow()
  } catch {
    /* ignore */
  }
  setTimeout(load, 1500)
}

onMounted(load)
</script>
