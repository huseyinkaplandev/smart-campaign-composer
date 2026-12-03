<script setup lang="ts">
import { CircleAlert } from '@lucide/vue';
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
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
    <p class="notice__title">
      <CircleAlert aria-hidden="true" />
      {{ props.failure.title }}
    </p>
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
    <Button
      v-if="actionLabel !== null"
      type="button"
      variant="outline"
      :disabled="props.isBusy"
      @click="emit('resolve', props.failure.resolution)"
    >
      {{ actionLabel }}
    </Button>
  </div>
</template>

<style scoped>
.notice {
  display: grid;
  gap: 8px;
  justify-items: start;
  padding: 16px;
  border-radius: 12px;
  background: var(--panel-danger-surface);
  color: var(--panel-danger);
  overflow-wrap: anywhere;
}

.notice--criteria {
  background: var(--panel-warning-surface);
  color: var(--panel-warning);
}

.notice__title {
  display: flex;
  gap: 8px;
  align-items: center;
  font-weight: 600;
}

.notice__title svg {
  flex: none;
  width: 20px;
  height: 20px;
}

code {
  font-family: var(--panel-font-mono);
  font-size: 0.875rem;
}
</style>
