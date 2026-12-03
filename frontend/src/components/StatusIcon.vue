<script lang="ts">
import type { IconName } from '../icons';

export type Status = 'done' | 'active' | 'waiting' | 'locked' | 'failed';

const STATUS_ICONS: Record<Status, IconName> = {
  done: 'check-circle-fill',
  active: 'circle-fill',
  waiting: 'circle',
  locked: 'lock',
  failed: 'x-circle-fill',
};
</script>

<script setup lang="ts">
import { computed } from 'vue';
import AppIcon from './AppIcon.vue';
import type { IconSize } from './AppIcon.vue';

const props = withDefaults(defineProps<{ status: Status; size?: IconSize; number?: number }>(), {
  size: 'md',
  number: undefined,
});

// The lock fills its box while the circles do not: one step down looks equal.
const glyphSize = computed(() =>
  props.status === 'locked' && props.size === 'lg' ? 'md' : props.size
);
</script>

<template>
  <span
    class="status-icon"
    :class="[`status-icon--${props.status}`, `status-icon--${props.size}`]"
    aria-hidden="true"
  >
    <AppIcon :name="STATUS_ICONS[props.status]" :size="glyphSize" />
    <span v-if="props.status === 'active' && props.number !== undefined" class="number">
      {{ props.number }}
    </span>
  </span>
</template>

<style scoped>
.status-icon {
  position: relative;
  display: inline-grid;
  flex: none;
  place-items: center;
}

.status-icon > * {
  grid-area: 1 / 1;
}

.status-icon--lg {
  width: var(--icon-lg);
  height: var(--icon-lg);
}

.status-icon--done {
  color: var(--status-done);
}

.status-icon--active {
  color: var(--status-active);
}

.status-icon--waiting {
  color: var(--status-waiting);
}

.status-icon--locked {
  color: var(--status-locked);
}

.status-icon--failed {
  color: var(--status-failed);
}

.number {
  color: var(--status-number);
  font-size: 0.875rem;
  font-weight: 600;
  line-height: 1;
}
</style>
