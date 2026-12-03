<script setup lang="ts">
import { useTemplateRef } from 'vue';
import { Button } from '@/components/ui/button';
import AppIcon from './AppIcon.vue';
import StepMenu from './StepMenu.vue';
import type { StepMenuItem } from './StepMenu.vue';

const props = defineProps<{ items: StepMenuItem[]; announcement: string }>();
const emit = defineEmits<{ navigate: [stepName: string] }>();

const dialog = useTemplateRef('dialog');

// The dialog gives the focus back to the element that had it. Safari does not
// focus a clicked button.
function open(opener: EventTarget | null) {
  if (opener instanceof HTMLElement) {
    opener.focus();
  }
  dialog.value?.showModal();
}

function close() {
  dialog.value?.close();
}

function navigate(stepName: string) {
  close();
  emit('navigate', stepName);
}

// Without this, Tab goes on to the browser's own bars after the last link.
function keepFocusInside(event: KeyboardEvent) {
  const focusable = [
    ...(dialog.value?.querySelectorAll<HTMLElement>('a[href], button, [tabindex="0"]') ?? []),
  ];
  const [from, to] = event.shiftKey
    ? [focusable.at(0), focusable.at(-1)]
    : [focusable.at(-1), focusable.at(0)];
  if (document.activeElement === from) {
    event.preventDefault();
    to?.focus();
  }
}

defineExpose({ open, close });
</script>

<template>
  <dialog
    ref="dialog"
    class="drawer"
    aria-label="Adım menüsü"
    @click.self="close"
    @keydown.tab="keepFocusInside"
  >
    <div class="drawer__panel">
      <StepMenu :items="props.items" @navigate="navigate">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          class="drawer__close"
          aria-label="Menüyü kapat"
          autofocus
          @click="close"
        >
          <AppIcon name="x" size="md" />
        </Button>
        <template #history><slot name="history" /></template>
      </StepMenu>
      <!-- A modal dialog makes the live regions of the page silent. -->
      <p class="sr-only" aria-live="polite">{{ props.announcement }}</p>
    </div>
  </dialog>
</template>

<style scoped>
.drawer {
  position: fixed;
  inset: 0 auto 0 0;
  width: min(304px + env(safe-area-inset-left), 100vw - 56px);
  max-width: none;
  height: 100dvh;
  max-height: none;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--brand-ink);
  transform: translateX(-100%);
  transition:
    transform 240ms var(--panel-ease),
    display 240ms allow-discrete,
    overlay 240ms allow-discrete;
}

.drawer[open] {
  transform: none;
}

@starting-style {
  .drawer[open] {
    transform: translateX(-100%);
  }
}

.drawer::backdrop {
  background: rgb(38 26 40 / 55%);
}

.drawer__panel {
  min-height: 100%;
  padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom) env(safe-area-inset-left);
}

.drawer__close {
  margin: 0 0 0 auto;
  color: var(--brand-canvas);
}

@media (hover: hover) {
  .drawer__close:hover {
    background: rgb(239 235 228 / 12%);
    color: var(--brand-canvas);
  }
}

.drawer__close:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}
</style>
