<script setup lang="ts">
import { Inbox } from '@lucide/vue';

const props = defineProps<{ text: string }>();
</script>

<template>
  <div class="empty">
    <Inbox aria-hidden="true" />
    <p>{{ props.text }}</p>
  </div>
</template>

<style scoped>
.empty {
  display: grid;
  gap: 8px;
  justify-items: center;
  padding: 32px 24px;
  border: 1px dashed var(--panel-field-line);
  border-radius: 12px;
  color: var(--brand-muted);
  text-align: center;
  text-wrap: balance;
}
</style>
