<script lang="ts">
import { ICONS } from '../icons';
import type { IconName } from '../icons';

export type IconSize = 'sm' | 'md' | 'lg';

function pathsOf(name: IconName) {
  return ICONS[name].replace(/^<svg[^>]*>/, '').replace(/<\/svg>\s*$/, '');
}
</script>

<script setup lang="ts">
const props = withDefaults(defineProps<{ name: IconName; size?: IconSize }>(), { size: 'sm' });
</script>

<template>
  <svg
    class="icon"
    :class="`icon--${props.size}`"
    viewBox="0 0 256 256"
    aria-hidden="true"
    v-html="pathsOf(props.name)"
  />
</template>

<style scoped>
.icon {
  display: block;
  flex: none;
}

.icon--sm {
  width: var(--icon-sm);
  height: var(--icon-sm);
}

.icon--md {
  width: var(--icon-md);
  height: var(--icon-md);
}

.icon--lg {
  width: var(--icon-lg);
  height: var(--icon-lg);
}
</style>
