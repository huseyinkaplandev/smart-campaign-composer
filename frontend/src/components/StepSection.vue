<script setup lang="ts">
export type StepState = 'locked' | 'active' | 'done';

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
    <header class="step__header">
      <span class="step__number" aria-hidden="true">{{ props.number }}</span>
      <h2 :id="`step-${props.number}-title`">{{ props.title }}</h2>
    </header>
    <p v-if="props.state === 'locked'" class="step__hint">{{ props.lockedHint }}</p>
    <div v-else class="step__body">
      <slot />
    </div>
  </section>
</template>

<style scoped>
.step {
  display: grid;
  gap: 1.25rem;
  padding: 2rem 0 2.5rem;
  border-top: 1px solid var(--line);
}

.step--active {
  border-top: 3px solid var(--ink);
}

.step__header {
  display: flex;
  align-items: baseline;
  gap: 0.875rem;
}

.step__number {
  font-family: var(--font-number);
  font-size: 1rem;
  color: var(--accent);
}

.step--locked h2,
.step--locked .step__number {
  color: var(--muted);
}

.step__hint {
  color: var(--muted);
}

.step__body {
  display: grid;
  gap: 1.5rem;
  min-width: 0;
}
</style>
