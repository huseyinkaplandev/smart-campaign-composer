<script setup lang="ts">
const props = defineProps<{ blocks: number; isLoading: boolean }>();
</script>

<template>
  <!-- The blocks cover the hidden content, so loading does not change the height. -->
  <div class="placeholder">
    <div :class="{ placeholder__hidden: props.isLoading }">
      <slot />
    </div>
    <div v-if="props.isLoading" class="placeholder__cover" aria-hidden="true">
      <span v-for="block in props.blocks" :key="block" class="placeholder__block" />
    </div>
  </div>
</template>

<style scoped>
.placeholder {
  position: relative;
}

.placeholder__hidden {
  visibility: hidden;
}

.placeholder__cover {
  position: absolute;
  inset: 0;
  display: grid;
  grid-auto-columns: minmax(0, 1fr);
  grid-auto-flow: column;
  gap: 16px;
}

.placeholder__block {
  border-radius: 12px;
  background: var(--muted);
  animation: placeholder 1.4s ease-in-out infinite;
}

@keyframes placeholder {
  50% {
    opacity: 0.5;
  }
}
</style>
