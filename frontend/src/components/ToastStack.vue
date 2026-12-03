<script setup lang="ts">
import { CircleAlert, CircleCheck } from '@lucide/vue';
import type { Toast } from '../composables/use-toasts';

const props = defineProps<{ toasts: readonly Toast[] }>();
</script>

<template>
  <TransitionGroup tag="div" name="toast" class="toasts" aria-live="polite">
    <div
      v-for="toast in props.toasts"
      :key="toast.id"
      class="toast"
      :class="`toast--${toast.kind}`"
      :aria-hidden="toast.isAnnounced ? undefined : true"
    >
      <CircleAlert v-if="toast.kind === 'error'" class="toast__icon" aria-hidden="true" />
      <CircleCheck v-else class="toast__icon" aria-hidden="true" />
      <div>
        <p class="toast__title">{{ toast.title }}</p>
        <p v-if="toast.message !== ''" class="toast__message">{{ toast.message }}</p>
      </div>
    </div>
  </TransitionGroup>
</template>

<style scoped>
.toasts {
  position: fixed;
  right: 24px;
  bottom: calc(24px + env(safe-area-inset-bottom));
  z-index: 40;
  display: grid;
  gap: 12px;
  width: min(360px, calc(100vw - 32px));
  pointer-events: none;
}

.toast {
  display: flex;
  gap: 12px;
  padding: 16px;
  border-radius: var(--brand-radius);
  background: var(--brand-ink);
  color: var(--brand-canvas);
  box-shadow: 0 12px 32px -8px rgb(38 26 40 / 35%);
}

.toast__icon {
  flex: none;
  width: 20px;
  height: 20px;
  margin-top: 2px;
  color: var(--brand-mint);
}

.toast--error {
  background: var(--panel-danger);
  color: #fff;
}

.toast--error .toast__icon {
  color: #fff;
}

.toast__title {
  font-weight: 600;
}

.toast__message {
  font-size: 0.875rem;
}

.toast-enter-active {
  transition:
    opacity var(--panel-duration) var(--panel-ease),
    transform var(--panel-duration) var(--panel-ease);
}

.toast-leave-active {
  transition: opacity 120ms ease-in;
}

.toast-enter-from {
  opacity: 0;
  transform: translateY(12px);
}

.toast-leave-to {
  opacity: 0;
}

@media (max-width: 639px) {
  .toasts {
    right: 16px;
    bottom: calc(16px + env(safe-area-inset-bottom));
  }
}
</style>
