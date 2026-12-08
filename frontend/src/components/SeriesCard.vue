<template>
  <li>
    <RouterLink
      :to="to || `/series/${s.id}`"
      @pointerenter="arm"
      @pointerleave="disarm"
      @focus="fire"
      @pointerdown="fire"
    >
      <span class="cov"
        ><span class="covz"
          ><img :src="px(s.cover, 360)" alt="" width="180" height="258" loading="lazy" decoding="async" /></span
      ></span>
      <span class="t">{{ s.title }}</span>
      <span class="m">
        <template v-if="s.kind"
          ><b class="type">{{ s.kind }}</b> · </template
        >{{ s.status }}<template v-if="s.year"> · {{ s.year }}</template>
      </span>
      <span v-if="s.tags && s.tags.length" class="tagrow">
        <i v-for="t in s.tags.slice(0, 3)" :key="t">{{ t }}</i>
      </span>
    </RouterLink>
  </li>
</template>

<script setup>
import { px, prefetchSeries, prefetchChapter } from '../api.js'
const props = defineProps({ s: { type: Object, required: true }, to: { type: String, default: '' } })

// Warm the target's metadata once the pointer shows intent (90ms dwell),
// immediately on keyboard focus or tap. Click then renders from cache.
let timer = null
function fire() {
  clearTimeout(timer)
  if (props.to && props.to.startsWith('/chapter/')) prefetchChapter(props.to.slice(9))
  else prefetchSeries(props.s.id)
}
function arm() {
  clearTimeout(timer)
  timer = setTimeout(fire, 90)
}
function disarm() {
  clearTimeout(timer)
}
</script>
