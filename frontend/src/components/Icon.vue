<template>
  <svg
    class="icon"
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.5"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    v-html="ICONS[name]"
  ></svg>
</template>

<script setup>
import { ICONS } from '../icons.js'

// One icon component for the whole app: the vendored Iconoir
// glyph named by `name`, drawn at `size` px in currentColor.
defineProps({
  name: { type: String, required: true },
  size: { type: [Number, String], default: 18 },
})
</script>
