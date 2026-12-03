<script setup lang="ts">
import AppIcon from './AppIcon.vue';

const props = defineProps<{ text: string }>();
</script>

<template>
  <p class="working">
    <AppIcon class="spinner" name="circle-notch" size="md" />
    <span class="working__text">{{ props.text }}</span>
  </p>
</template>

<style scoped>
/* Takes the room left beside the button and no more height than the button, so
   the page does not move when it appears. */
.working {
  display: flex;
  flex: 1 1 0;
  gap: 8px;
  align-items: center;
  min-width: 0;
  max-height: 40px;
  font-weight: 600;
}

.working svg {
  flex-shrink: 0;
  color: var(--brand-action);
}

.working__text {
  display: -webkit-box;
  overflow: hidden;
  line-height: 1.25;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}

@media (max-width: 639px) {
  .working {
    font-size: 0.875rem;
  }
}
</style>
