<script setup lang="ts">
import { computed } from 'vue';
import type { Failure, FailureResolution } from '../failure';

const props = defineProps<{ failure: Failure; isBusy: boolean }>();
const emit = defineEmits<{ resolve: [resolution: FailureResolution] }>();

const RESOLUTION_LABELS: Record<Exclude<FailureResolution, 'none'>, string> = {
  'edit-brief': 'Brief\'i değiştir',
  retry: 'Tekrar dene',
  'regenerate-content': 'İçeriği yeniden üret',
  'new-campaign': 'Yeni kampanya başlat',
};

const actionLabel = computed(() =>
  props.failure.resolution === 'none' ? null : RESOLUTION_LABELS[props.failure.resolution]
);
</script>

<template>
  <div class="notice" :class="`notice--${props.failure.kind}`" role="alert">
    <p class="notice__title">{{ props.failure.title }}</p>
    <p>{{ props.failure.message }}</p>
    <ul v-if="props.failure.issues.length > 0">
      <li v-for="(issue, index) in props.failure.issues" :key="index">
        <code>{{ issue.path }}</code> {{ issue.message }} <code>{{ issue.code }}</code>
      </li>
    </ul>
    <template v-if="props.failure.unsupportedCriteria.length > 0">
      <p>Desteklenmeyen kriterler:</p>
      <ul>
        <li v-for="criterion in props.failure.unsupportedCriteria" :key="criterion">
          {{ criterion }}
        </li>
      </ul>
    </template>
    <button
      v-if="actionLabel !== null"
      type="button"
      class="button"
      :disabled="props.isBusy"
      @click="emit('resolve', props.failure.resolution)"
    >
      {{ actionLabel }}
    </button>
  </div>
</template>

<style scoped>
.notice {
  display: grid;
  gap: 0.625rem;
  justify-items: start;
  padding: 1rem 1.25rem;
  border-radius: var(--radius);
  background: var(--danger-surface);
  color: var(--danger);
  overflow-wrap: anywhere;
}

.notice--criteria {
  background: var(--warning-surface);
  color: var(--warning);
}

.notice__title {
  font-weight: 650;
}

ul {
  margin: 0;
  padding-left: 1.25rem;
}
</style>
