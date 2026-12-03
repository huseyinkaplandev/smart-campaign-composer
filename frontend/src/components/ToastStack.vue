<script setup lang="ts">
import type { Toast } from '../composables/use-toasts';
import StatusIcon from './StatusIcon.vue';

const props = defineProps<{ toasts: readonly Toast[] }>();
</script>

<template>
  <TransitionGroup tag="div" name="toast" class="toasts" aria-live="polite">
    <div
      v-for="toast in props.toasts"
      :key="toast.id"
      class="toast on-dark"
      :class="`toast--${toast.kind}`"
      :aria-hidden="toast.isAnnounced ? undefined : true"
    >
      <StatusIcon class="toast__icon" :status="toast.kind === 'error' ? 'failed' : 'done'" />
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
  right: max(24px, env(safe-area-inset-right));
  bottom: calc(24px + max(env(safe-area-inset-bottom), var(--keyboard-inset)));
  z-index: 40;
  display: grid;
  gap: 12px;
  width: min(360px, calc(100vw - 32px));
  pointer-events: none;
}

/* Above the submit button, which is above the keyboard. In landscape there is no
   room for that, and the toast is beside the button. */
html[data-keyboard-open] .toasts {
  margin-bottom: clamp(0px, 100dvh - var(--keyboard-inset) - 160px, 68px);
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
  align-self: start;
  margin-top: 2px;
}

.toast--error {
  background: var(--panel-danger);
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
    right: max(16px, env(safe-area-inset-right));
    bottom: calc(16px + max(env(safe-area-inset-bottom), var(--keyboard-inset)));
  }
}
</style>
