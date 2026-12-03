<script setup lang="ts">
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardHeader } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import type { Campaign, CampaignStatus } from '../api/contract';
import { formatNumber, toPercent } from '../format';

const props = defineProps<{ campaign: Campaign | null; doneSteps: number; totalSteps: number }>();

const STATUS_LABELS: Record<CampaignStatus, string> = {
  draft: 'Taslak',
  audience_ready: 'Kitle hazır',
  content_ready: 'Onay bekliyor',
  sending: 'Gönderiliyor',
  completed: 'Tamamlandı',
  failed: 'Başarısız',
};

const rows = computed(() => {
  const { campaign } = props;
  if (campaign === null) {
    return [];
  }
  const { delivery } = campaign;
  const count = (value: number | null) => (value === null ? '-' : formatNumber(value));
  return [
    { label: 'Kampanya no', value: `${campaign.id}` },
    { label: 'Kitle', value: count(campaign.matched) },
    { label: 'SMS alıcısı', value: count(delivery?.sms.total ?? campaign.sms_eligible) },
    { label: 'Email alıcısı', value: count(delivery?.email.total ?? campaign.email_eligible) },
    { label: 'İçerik', value: campaign.content === null ? '-' : 'Hazır' },
  ];
});

const stepsText = computed(() => `${props.doneSteps} / ${props.totalSteps} adım tamam`);
</script>

<template>
  <aside class="summary" aria-labelledby="summary-title">
    <Card class="summary__card gap-5 py-6 text-base">
      <CardHeader class="summary__header px-6">
        <h2 id="summary-title">Özet</h2>
        <Badge
          v-if="props.campaign !== null"
          variant="secondary"
          class="summary__status"
          :class="`summary__status--${props.campaign.status}`"
        >
          {{ STATUS_LABELS[props.campaign.status] }}
        </Badge>
      </CardHeader>
      <CardContent class="summary__body px-6">
        <div class="summary__steps">
          <p class="hint">{{ stepsText }}</p>
          <Progress
            :model-value="toPercent(props.doneSteps, props.totalSteps)"
            :aria-label="`Adım ilerlemesi: ${stepsText}`"
          />
        </div>
        <p v-if="props.campaign === null" class="hint">
          Brief gönderilince kitle, alıcı sayıları ve durum burada görünür.
        </p>
        <dl v-else>
          <div v-for="row in rows" :key="row.label" class="summary__row">
            <dt>{{ row.label }}</dt>
            <dd>{{ row.value }}</dd>
          </div>
        </dl>
      </CardContent>
    </Card>
  </aside>
</template>

<style scoped>
.summary__card {
  box-shadow: var(--panel-shadow);
}

.summary__header {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

h2 {
  font-size: 1.125rem;
  font-weight: 600;
}

.summary__status {
  height: auto;
  padding: 4px 12px;
  font-size: 0.8125rem;
  font-weight: 600;
}

.summary__status--completed {
  background: var(--panel-positive-surface);
  color: var(--brand-positive);
}

.summary__status--failed {
  background: var(--panel-danger-surface);
  color: var(--panel-danger);
}

.summary__body {
  display: grid;
  gap: 20px;
}

.summary__steps {
  display: grid;
  gap: 8px;
}

.summary__row {
  display: flex;
  gap: 16px;
  justify-content: space-between;
  padding: 10px 0;
  border-top: 1px solid var(--brand-line);
}

dt {
  color: var(--brand-muted);
}

dd {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
</style>
