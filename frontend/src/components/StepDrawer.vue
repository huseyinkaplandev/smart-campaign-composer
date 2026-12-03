<script setup lang="ts">
import { useTemplateRef } from 'vue';
import { Button } from '@/components/ui/button';
import AppIcon from './AppIcon.vue';
import StepMenu from './StepMenu.vue';
import type { StepMenuItem } from './StepMenu.vue';

const props = defineProps<{ items: StepMenuItem[] }>();

const dialog = useTemplateRef('dialog');

function open() {
  dialog.value?.showModal();
}

function close() {
  dialog.value?.close();
}

defineExpose({ open });
</script>

<template>
  <dialog ref="dialog" class="drawer" aria-label="Adım menüsü" @click.self="close">
    <div class="drawer__panel">
      <Button
        type="button"
        variant="ghost"
        size="icon"
        class="drawer__close"
        aria-label="Menüyü kapat"
        @click="close"
      >
        <AppIcon name="x" size="md" />
      </Button>
      <StepMenu :items="props.items" @navigate="close" />
    </div>
  </dialog>
</template>

<style scoped>
.drawer {
  position: fixed;
  inset: 0 auto 0 0;
  width: min(304px, calc(100vw - 56px));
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
  padding-top: env(safe-area-inset-top);
}

.drawer__close {
  position: absolute;
  top: calc(16px + env(safe-area-inset-top));
  right: 12px;
  color: var(--brand-canvas);
}

.drawer__close:hover {
  background: rgb(239 235 228 / 12%);
  color: var(--brand-canvas);
}

.drawer__close:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}
</style>
