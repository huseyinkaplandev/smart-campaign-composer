<script setup lang="ts">
import { Check, Lock, Send, X } from '@lucide/vue';
import { computed } from 'vue';
import {
  Stepper,
  StepperDescription,
  StepperIndicator,
  StepperItem,
  StepperSeparator,
  StepperTitle,
} from '@/components/ui/stepper';
import InfoHint from './InfoHint.vue';
import type { StepState } from './StepSection.vue';

export interface StepMenuItem {
  name: string;
  title: string;
  state: StepState;
}

const props = defineProps<{ items: StepMenuItem[] }>();
const emit = defineEmits<{ navigate: [] }>();

const STATE_LABELS: Record<StepState, string> = {
  locked: 'bekliyor',
  active: 'sırada',
  done: 'tamam',
  failed: 'başarısız',
};

// Past the last step when no step is active: the whole flow is over.
const currentStep = computed(() => {
  const index = props.items.findIndex((item) => item.state === 'active');
  return index === -1 ? props.items.length + 1 : index + 1;
});
</script>

<template>
  <div class="menu">
    <div class="menu__intro">
      <span class="menu__mark" aria-hidden="true"><Send /></span>
      <InfoHint
        is-on-dark
        label="Nasıl çalışır?"
        text="Claude önerir, kurallar denetler, siz onaylarsınız."
      />
    </div>
    <Stepper
      as="ol"
      role="list"
      class="rail"
      aria-label="Kampanya adımları"
      orientation="vertical"
      :linear="false"
      :announce="false"
      :model-value="currentStep"
    >
      <StepperItem
        v-for="(item, index) in props.items"
        :key="item.name"
        as="li"
        :step="index + 1"
        :completed="item.state === 'done'"
        :class="`rail__step rail__step--${item.state}`"
        :aria-current="item.state === 'active' ? 'step' : undefined"
      >
        <a class="rail__link" :href="`#step-${item.name}`" @click="emit('navigate')">
          <StepperIndicator as="span" class="rail__marker" aria-hidden="true">
            <Check v-if="item.state === 'done'" />
            <X v-else-if="item.state === 'failed'" />
            <Lock v-else-if="item.state === 'locked'" />
            <template v-else>{{ index + 1 }}</template>
          </StepperIndicator>
          <span class="rail__text">
            <StepperTitle as="span" class="rail__title">{{ item.title }}</StepperTitle>
            <StepperDescription as="span" class="rail__state">
              {{ STATE_LABELS[item.state] }}
            </StepperDescription>
          </span>
        </a>
        <StepperSeparator
          v-if="index < props.items.length - 1"
          class="rail__line"
          aria-hidden="true"
        />
      </StepperItem>
    </Stepper>
  </div>
</template>

<style scoped>
.menu {
  display: grid;
  gap: 32px;
  align-content: start;
  padding: 24px 16px;
  color: var(--brand-canvas);
}

.menu__intro {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 0 12px;
}

.menu__mark {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 12px;
  background: var(--brand-action);
  color: #fff;
}

.menu__mark svg {
  width: 20px;
  height: 20px;
}

.rail {
  display: grid;
  gap: 4px;
}

.rail__step {
  position: relative;
  display: block;
}

.rail__link {
  display: flex;
  gap: 12px;
  align-items: center;
  min-height: 56px;
  padding: 8px 12px;
  border-radius: 12px;
  transition: background-color var(--panel-duration) var(--panel-ease);
}

.rail__link:hover {
  background: rgb(239 235 228 / 6%);
}

.rail__link:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}

.rail__marker {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  border: 1px solid rgb(239 235 228 / 25%);
  border-radius: 50%;
  background: transparent;
  color: var(--panel-on-dark-muted);
  font-size: 0.875rem;
  font-weight: 600;
}

.rail__marker svg {
  width: 16px;
  height: 16px;
}

.rail__text {
  display: grid;
  line-height: 1.3;
}

.rail__title {
  font-size: 1rem;
  font-weight: 500;
  color: var(--panel-on-dark-muted);
}

.rail__state {
  font-size: 0.8125rem;
  color: var(--panel-on-dark-muted);
}

/* From this marker to the next one, across the gap between the two links. */
.rail__line {
  position: absolute;
  top: calc(50% + 20px);
  left: 27px;
  z-index: 1;
  width: 2px;
  height: calc(100% - 36px);
  border-radius: 1px;
  background: rgb(239 235 228 / 20%);
  pointer-events: none;
}

.rail__line::after {
  position: absolute;
  inset: 0;
  border-radius: inherit;
  background: var(--brand-mint);
  content: '';
  transform: scaleY(0);
  transform-origin: top;
}

.rail__step--done .rail__line::after {
  transform: none;
}

.rail__step--active .rail__link {
  background: rgb(239 235 228 / 12%);
}

.rail__step--active .rail__marker {
  border-color: transparent;
  background: var(--brand-canvas);
  color: var(--brand-ink);
  box-shadow: 0 0 0 4px rgb(239 235 228 / 18%);
}

.rail__step--active .rail__title,
.rail__step--done .rail__title,
.rail__step--failed .rail__title {
  color: var(--brand-canvas);
}

.rail__step--active .rail__title {
  font-weight: 600;
}

.rail__step--done .rail__marker {
  border-color: transparent;
  background: var(--brand-mint);
  color: var(--brand-ink);
}

.rail__step--failed .rail__marker {
  border-color: transparent;
  background: var(--panel-danger-surface);
  color: var(--panel-danger);
}

.rail__step--locked .rail__link {
  opacity: 0.75;
}
</style>
