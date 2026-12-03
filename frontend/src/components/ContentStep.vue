<script setup lang="ts">
import { Mail, MessageSquare, RefreshCw, Sparkles } from '@lucide/vue';
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import type { CampaignContent } from '../api/contract';
import { describeSms } from '../sms-info';
import EmptyState from './EmptyState.vue';
import StepSkeleton from './StepSkeleton.vue';

const props = defineProps<{
  content: CampaignContent | null;
  canGenerate: boolean;
  isBusy: boolean;
  isGenerating: boolean;
}>();

const emit = defineEmits<{ generate: [] }>();

const smsInfo = computed(() => (props.content === null ? null : describeSms(props.content.sms.body)));
</script>

<template>
  <div v-if="props.content !== null" class="previews">
    <article class="preview">
      <h3>
        <MessageSquare aria-hidden="true" />
        SMS
      </h3>
      <div class="phone">
        <span class="phone__speaker" aria-hidden="true" />
        <p class="phone__bubble text">{{ props.content.sms.body }}</p>
      </div>
      <Badge v-if="smsInfo !== null" variant="secondary" class="preview__info">
        Şablon: {{ smsInfo.characters }} karakter, {{ smsInfo.encoding }}, {{ smsInfo.segments }} SMS
      </Badge>
    </article>
    <article class="preview">
      <h3>
        <Mail aria-hidden="true" />
        Email
      </h3>
      <dl class="mail">
        <div class="mail__row">
          <dt class="sr-only">Konu</dt>
          <dd class="mail__subject">{{ props.content.email.subject }}</dd>
          <dt class="sr-only">Ön başlık</dt>
          <dd class="mail__preheader">{{ props.content.email.preheader }}</dd>
        </div>
        <div class="mail__open">
          <dt class="sr-only">Gövde</dt>
          <dd class="text">{{ props.content.email.body }}</dd>
        </div>
      </dl>
    </article>
  </div>
  <StepSkeleton v-else-if="props.isGenerating" :blocks="2" height="220px" />
  <EmptyState
    v-else
    text="Kitle hazır. SMS ve email önizlemesi içerik üretilince burada görünür."
  />
  <div v-if="props.canGenerate" class="actions">
    <Button
      type="button"
      :variant="props.content === null ? 'default' : 'outline'"
      :disabled="props.isBusy"
      @click="emit('generate')"
    >
      <Sparkles v-if="props.content === null" aria-hidden="true" />
      <RefreshCw v-else aria-hidden="true" />
      {{ props.content === null ? 'İçerik üret' : 'İçeriği yeniden üret' }}
    </Button>
  </div>
</template>

<style scoped>
.previews {
  display: grid;
  grid-template-columns: minmax(0, 272px) minmax(0, 1fr);
  gap: 24px;
  align-items: start;
}

.preview {
  display: grid;
  gap: 12px;
  min-width: 0;
}

h3 {
  display: flex;
  gap: 8px;
  align-items: center;
}

h3 svg {
  width: 18px;
  height: 18px;
  color: var(--brand-muted);
}

.phone {
  display: grid;
  gap: 20px;
  align-content: start;
  min-height: 260px;
  padding: 12px 14px 24px;
  border: 6px solid var(--brand-ink);
  border-radius: 32px;
  background: #fff;
}

.phone__speaker {
  justify-self: center;
  width: 56px;
  height: 6px;
  border-radius: 3px;
  background: var(--muted);
}

.phone__bubble {
  justify-self: start;
  max-width: 94%;
  padding: 10px 14px;
  border-radius: 18px 18px 18px 4px;
  background: var(--muted);
  font-size: 0.9375rem;
  line-height: 1.4;
}

.preview__info {
  justify-self: start;
  height: auto;
  padding: 4px 12px;
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  white-space: normal;
}

.mail {
  overflow: hidden;
  border: 1px solid var(--brand-line);
  border-radius: 12px;
  background: #fff;
  overflow-wrap: anywhere;
}

.mail__row {
  position: relative;
  padding: 14px 16px 14px 36px;
  border-bottom: 1px solid var(--brand-line);
  background: var(--panel-sunken);
}

.mail__row::before {
  position: absolute;
  top: 22px;
  left: 16px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--brand-accent);
  content: '';
}

.mail__subject {
  font-weight: 600;
}

.mail__preheader {
  color: var(--brand-muted);
  font-size: 0.9375rem;
}

.mail__open {
  padding: 20px 20px 24px 36px;
}

@media (max-width: 767px) {
  .previews {
    grid-template-columns: minmax(0, 1fr);
  }

  .phone {
    width: min(100%, 288px);
    min-height: 0;
    justify-self: center;
  }
}
</style>
