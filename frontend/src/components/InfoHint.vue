<script setup lang="ts">
import { Info } from '@lucide/vue';
import { onMounted, ref, useTemplateRef } from 'vue';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

const props = defineProps<{ label: string; text: string; isOnDark?: boolean }>();

const isOpen = ref(false);
const anchor = useTemplateRef('anchor');
const portalTarget = ref<HTMLElement>();

// A modal dialog is in the top layer: a tooltip in the body would be under it.
onMounted(() => {
  portalTarget.value = anchor.value?.closest('dialog') ?? undefined;
});

// The trigger is not a <button>: the buttons are disabled during a request, and
// an explanation must stay readable. Reka ignores touch, so a tap opens it here.
function open() {
  isOpen.value = true;
}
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
            @click="open"
            @keydown.enter.prevent="open"
            @keydown.space.prevent="open"
          >
            <span class="sr-only">{{ props.label }}</span>
            <slot><Info class="trigger__icon" aria-hidden="true" /></slot>
          </span>
        </TooltipTrigger>
        <TooltipContent
          :to="portalTarget"
          :side-offset="4"
          :collision-padding="8"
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

.trigger:hover {
  color: var(--brand-ink);
}

.trigger:focus-visible {
  outline-offset: -8px;
}

.trigger--on-dark {
  color: var(--panel-on-dark-muted);
}

.trigger--on-dark:hover {
  color: var(--brand-canvas);
}

.trigger--on-dark:focus-visible {
  outline-color: var(--brand-mint);
}

.trigger__icon {
  width: 18px;
  height: 18px;
}
</style>

<style>
.tooltip--on-dark {
  --foreground: var(--brand-canvas);
  --background: var(--brand-ink);
}
</style>
