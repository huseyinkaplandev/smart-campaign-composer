<script setup lang="ts">
import { computed } from 'vue';
import type { CampaignContent } from '../api/contract';
import { describeSms } from '../sms-info';

const props = defineProps<{
  content: CampaignContent | null;
  canGenerate: boolean;
  isBusy: boolean;
}>();

const emit = defineEmits<{ generate: [] }>();

const smsInfo = computed(() => (props.content === null ? null : describeSms(props.content.sms.body)));
</script>

<template>
  <div v-if="props.content !== null" class="messages">
    <article class="message">
      <h3>SMS</h3>
      <p class="text">{{ props.content.sms.body }}</p>
      <p v-if="smsInfo !== null" class="info">
        Şablon: {{ smsInfo.characters }} karakter, {{ smsInfo.encoding }}, {{ smsInfo.segments }} SMS
      </p>
    </article>
    <article class="message">
      <h3>Email</h3>
      <dl>
        <dt>Konu</dt>
        <dd>{{ props.content.email.subject }}</dd>
        <dt>Ön başlık</dt>
        <dd>{{ props.content.email.preheader }}</dd>
        <dt>Gövde</dt>
        <dd class="text">{{ props.content.email.body }}</dd>
      </dl>
    </article>
  </div>
  <div v-if="props.canGenerate" class="actions">
    <button
      type="button"
      class="button"
      :class="{ 'button--primary': props.content === null }"
      :disabled="props.isBusy"
      @click="emit('generate')"
    >
      {{ props.content === null ? 'İçerik üret' : 'İçeriği yeniden üret' }}
    </button>
  </div>
</template>

<style scoped>
.messages {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
  gap: 1.25rem;
  align-items: start;
}

.message {
  display: grid;
  gap: 0.75rem;
  padding: 1.25rem;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  min-width: 0;
}

dl {
  display: grid;
  gap: 0.25rem;
  margin: 0;
}

dt {
  color: var(--muted);
  font-size: 0.875rem;
}

dd {
  margin: 0 0 0.625rem;
  overflow-wrap: anywhere;
}

.info {
  font-family: var(--font-number);
  font-size: 0.8125rem;
  color: var(--muted);
}
</style>
