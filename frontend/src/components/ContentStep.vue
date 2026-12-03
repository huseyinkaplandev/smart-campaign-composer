<script setup lang="ts">
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import type { CampaignContent } from '../api/contract';
import { previewContent } from '../content-preview';
import { describeSms } from '../sms-info';
import AppIcon from './AppIcon.vue';
import EmptyState from './EmptyState.vue';
import InfoHint from './InfoHint.vue';
import StepPlaceholder from './StepPlaceholder.vue';
import StepProgress from './StepProgress.vue';

const props = defineProps<{
  content: CampaignContent | null;
  canGenerate: boolean;
  isBusy: boolean;
  progressText: string | null;
}>();

const emit = defineEmits<{ generate: [] }>();

const smsInfo = computed(() => (props.content === null ? null : describeSms(props.content.sms.body)));
const preview = computed(() => (props.content === null ? null : previewContent(props.content)));
</script>

<template>
  <div v-if="preview !== null" class="previews">
    <article class="preview">
      <div class="preview__title">
        <AppIcon name="chat-text" size="md" />
        <h3>SMS</h3>
        <InfoHint
          v-if="preview.sms.hint !== null"
          label="SMS önizlemesindeki örnek bilgiler"
          :text="preview.sms.hint"
        />
      </div>
      <div class="phone">
        <span class="phone__speaker" aria-hidden="true" />
        <p class="phone__bubble text">{{ preview.sms.body }}</p>
      </div>
      <div v-if="smsInfo !== null" class="preview__count">
        <Badge variant="secondary" class="preview__info">
          Şablon: {{ smsInfo.characters }} karakter, {{ smsInfo.encoding }},
          {{ smsInfo.segments }} SMS
        </Badge>
        <InfoHint
          label="Karakter sayısı hakkında"
          text="Sayı şablona göredir, en uzun ada göre değil. Kanal sınırı onayda her alıcı için denetlenir."
        />
      </div>
    </article>
    <article class="preview">
      <div class="preview__title">
        <AppIcon name="envelope-simple" size="md" />
        <h3>Email</h3>
        <InfoHint
          v-if="preview.email.hint !== null"
          label="Email önizlemesindeki örnek bilgiler"
          :text="preview.email.hint"
        />
      </div>
      <dl class="mail">
        <div class="mail__row">
          <dt class="sr-only">Konu</dt>
          <dd class="mail__subject">{{ preview.email.subject }}</dd>
          <dt class="sr-only">Ön başlık</dt>
          <dd class="mail__preheader">{{ preview.email.preheader }}</dd>
        </div>
        <div class="mail__open">
          <dt class="sr-only">Gövde</dt>
          <dd class="text">{{ preview.email.body }}</dd>
        </div>
      </dl>
    </article>
  </div>
  <StepPlaceholder v-else :blocks="2" :is-loading="props.progressText !== null">
    <EmptyState text="Kitle hazır. SMS ve email önizlemesi içerik üretilince burada görünür." />
  </StepPlaceholder>
  <div v-if="props.canGenerate" class="actions">
    <Button
      type="button"
      :variant="props.content === null ? 'default' : 'outline'"
      :disabled="props.isBusy"
      @click="emit('generate')"
    >
      <AppIcon :name="props.content === null ? 'sparkle' : 'arrows-clockwise'" />
      {{ props.content === null ? 'İçerik üret' : 'İçeriği yeniden üret' }}
    </Button>
    <StepProgress v-if="props.progressText !== null" :text="props.progressText" />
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

.preview__title,
.preview__count {
  display: flex;
  gap: 8px;
  align-items: center;
}

.preview__title > svg {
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
  flex-shrink: 1;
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

.mail dd {
  max-width: 450px;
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
