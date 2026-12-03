<script setup lang="ts">
import { Card, CardContent, CardHeader } from '@/components/ui/card';
import InfoHint from './InfoHint.vue';
import StatusIcon from './StatusIcon.vue';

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
        <StatusIcon :status="props.state" size="lg" :number="props.number" />
        <h2 :id="`step-${props.number}-title`">{{ props.title }}</h2>
        <InfoHint
          v-if="props.state === 'locked'"
          :label="`${props.title} adımı neden kilitli?`"
          :text="props.lockedHint"
        />
      </CardHeader>
      <CardContent v-if="props.state !== 'locked'" class="step__body enter-children px-6">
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
