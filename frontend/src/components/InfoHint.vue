<script setup lang="ts">
import { useEventListener } from '@vueuse/core';
import { onMounted, ref, useTemplateRef } from 'vue';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import AppIcon from './AppIcon.vue';

const props = defineProps<{ label: string; text: string; isOnDark?: boolean }>();

const isOpen = ref(false);
const anchor = useTemplateRef('anchor');
const portalTarget = ref<HTMLElement>();

// A modal dialog is in the top layer: a tooltip in the body would be under it.
onMounted(() => {
  portalTarget.value = anchor.value?.closest('dialog') ?? undefined;
});

// The trigger is not a <button>: the buttons are disabled during a request, and
// an explanation must stay readable.
function open() {
  isOpen.value = true;
}

// Reka ignores touch: a tap opens the tooltip here, the next tap closes it.
let isClosingTap = false;

function startPress(event: PointerEvent) {
  isClosingTap = event.pointerType === 'touch' && isOpen.value;
}

function finishPress() {
  isOpen.value = !isClosingTap;
  isClosingTap = false;
}

const openDocument = () => (isOpen.value ? document : null);

// Before the other listeners, so one press of Escape closes the tooltip only,
// not the drawer or a toast under it.
useEventListener(
  openDocument,
  'keydown',
  (event: KeyboardEvent) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      isOpen.value = false;
    }
  },
  { capture: true }
);

// iOS sends no click for a tap on plain text, which Reka waits for.
useEventListener(
  openDocument,
  'pointerdown',
  ({ target }: PointerEvent) => {
    if (target instanceof Node && !anchor.value?.contains(target)) {
      isOpen.value = false;
    }
  },
  { capture: true }
);
</script>

<template>
  <span ref="anchor" class="anchor">
    <TooltipProvider>
      <Tooltip v-model:open="isOpen" disable-closing-trigger>
        <TooltipTrigger as-child>
          <span
            class="trigger"
            :class="{ 'trigger--on-dark': props.isOnDark }"
            role="button"
            tabindex="0"
            @pointerdown="startPress"
            @click="finishPress"
            @keydown.enter.prevent="open"
            @keydown.space.prevent="open"
          >
            <span class="sr-only">{{ props.label }}</span>
            <slot><AppIcon name="info" size="md" /></slot>
          </span>
        </TooltipTrigger>
        <TooltipContent
          :to="portalTarget"
          :side-offset="4"
          :collision-padding="8"
          class="enter max-w-[min(20rem,calc(100vw-1rem))]"
          :class="{ 'tooltip--on-dark': props.isOnDark }"
        >
          {{ props.text }}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  </span>
</template>

<style scoped>
.anchor {
  position: relative;
  display: inline-flex;
  flex: none;
  vertical-align: middle;
}

/* The touch target is 44px, the footprint in the line is 20px. */
.trigger {
  position: relative;
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  margin: -12px;
  border-radius: 50%;
  color: var(--brand-muted);
  cursor: help;
  touch-action: manipulation;
}

.trigger--on-dark {
  color: var(--panel-on-dark-muted);
}

@media (hover: hover) {
  .trigger:hover {
    color: var(--brand-ink);
  }

  .trigger--on-dark:hover {
    color: var(--brand-canvas);
  }
}

.trigger:focus-visible {
  outline-offset: -8px;
}

.trigger--on-dark:focus-visible {
  outline-color: var(--brand-mint);
}
</style>

<style>
.tooltip--on-dark {
  --foreground: var(--brand-canvas);
  --background: var(--brand-ink);
}
</style>
