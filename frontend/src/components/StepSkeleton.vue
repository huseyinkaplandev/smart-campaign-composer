<script setup lang="ts">
const props = defineProps<{ blocks: number; height: string }>();
</script>

<template>
  <div class="skeleton" aria-hidden="true">
    <span
      v-for="block in props.blocks"
      :key="block"
      class="skeleton__block"
      :style="{ height: props.height }"
    />
  </div>
</template>

<style scoped>
.skeleton {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 160px), 1fr));
  gap: 16px;
}

.skeleton__block {
  border-radius: 12px;
  background: var(--muted);
  animation: skeleton 1.4s ease-in-out infinite;
}

@keyframes skeleton {
  50% {
    opacity: 0.5;
  }
}
</style>
