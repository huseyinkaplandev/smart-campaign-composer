<script setup lang="ts">
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { describeIssue } from '../failure';
import type { Failure, FailureResolution } from '../failure';
import AppIcon from './AppIcon.vue';
import StatusIcon from './StatusIcon.vue';

const props = defineProps<{ id: string; failure: Failure; isBusy: boolean }>();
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
  <div :id="props.id" class="notice" :class="`notice--${props.failure.kind}`" role="alert">
    <p class="notice__title">
      <AppIcon v-if="props.failure.kind === 'criteria'" name="warning" size="md" />
      <StatusIcon v-else status="failed" />
      {{ props.failure.title }}
    </p>
    <p>{{ props.failure.message }}</p>
    <ul v-if="props.failure.issues.length > 0">
      <li v-for="(issue, index) in props.failure.issues" :key="index">
        <code>{{ issue.path }}</code> {{ describeIssue(issue.code) }} <code>{{ issue.code }}</code>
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

code {
  font-family: var(--panel-font-mono);
  font-size: 0.875rem;
}
</style>
