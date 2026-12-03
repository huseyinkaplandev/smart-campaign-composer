<script setup lang="ts">
import { Check, Lock, X } from '@lucide/vue';
import { Card, CardContent, CardHeader } from '@/components/ui/card';
import InfoHint from './InfoHint.vue';

export type StepState = 'locked' | 'active' | 'done' | 'failed';

const props = defineProps<{
  number: number;
  title: string;
  state: StepState;
  lockedHint: string;
  isBusy?: boolean;
}>();
</script>

<template>
  <section
    class="step"
    :class="`step--${props.state}`"
    :aria-labelledby="`step-${props.number}-title`"
    :aria-busy="props.isBusy"
  >
    <Card class="step__card gap-5 py-6 text-base">
      <CardHeader class="step__header px-6">
        <span class="step__number" aria-hidden="true">
          <Check v-if="props.state === 'done'" />
          <X v-else-if="props.state === 'failed'" />
          <Lock v-else-if="props.state === 'locked'" />
          <template v-else>{{ props.number }}</template>
        </span>
        <h2 :id="`step-${props.number}-title`">{{ props.title }}</h2>
        <InfoHint
          v-if="props.state === 'locked'"
          :label="`${props.title} adımı neden kilitli?`"
          :text="props.lockedHint"
        />
      </CardHeader>
      <CardContent v-if="props.state !== 'locked'" class="step__body px-6">
        <slot />
      </CardContent>
    </Card>
  </section>
</template>

<style scoped>
.step__card {
  box-shadow: var(--panel-shadow);
}

.step--locked .step__card {
  background: transparent;
  box-shadow: 0 0 0 1px var(--brand-line);
}

.step__header {
  display: flex;
  gap: 12px;
  align-items: center;
}

.step__number {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: var(--brand-ink);
  color: var(--brand-canvas);
  font-size: 0.875rem;
  font-weight: 600;
}

.step__number svg {
  width: 16px;
  height: 16px;
}

.step--done .step__number {
  background: var(--panel-positive-surface);
  color: var(--brand-positive);
}

.step--failed .step__number {
  background: var(--panel-danger-surface);
  color: var(--panel-danger);
}

.step--locked .step__number {
  background: transparent;
  box-shadow: inset 0 0 0 1px var(--panel-field-line);
  color: var(--brand-muted);
}

h2 {
  font-size: 1.25rem;
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.01em;
}

.step--locked h2 {
  color: var(--brand-muted);
  font-size: 1rem;
}

.step__body {
  display: grid;
  gap: 24px;
  min-width: 0;
}

@media (max-width: 639px) {
  .step__header,
  .step__body {
    padding-inline: 20px;
  }
}
</style>
