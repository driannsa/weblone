<template>
  <div :class="['stateblock', kind]" :role="kind === 'error' ? 'alert' : 'status'">
    <p class="sb-title">{{ title }}</p>
    <p v-if="message" class="sb-msg">{{ message }}</p>
    <button v-if="actionLabel" class="btn btn-ghost btn-sm" type="button" @click="$emit('action')">
      {{ actionLabel }}
    </button>
  </div>
</template>

<script setup>
// Shared empty/error presentation (§2.2): every view renders its
// empty and error states through this block so wording, spacing
// and semantics stay consistent.
defineProps({
  kind: { type: String, default: 'empty' }, // 'empty' | 'error'
  title: { type: String, required: true },
  message: { type: String, default: '' },
  actionLabel: { type: String, default: '' },
})
defineEmits(['action'])
</script>
