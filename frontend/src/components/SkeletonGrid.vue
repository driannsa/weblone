<template>
  <ul class="grid" aria-hidden="true">
    <li v-for="n in count" :key="n" class="skel-card">
      <span class="skel-cover"></span>
      <span class="skel-line"></span>
      <span class="skel-line short"></span>
    </li>
  </ul>
</template>

<script setup>
defineProps({ count: { type: Number, default: 10 } })
</script>
