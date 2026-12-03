<script setup lang="ts">
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader } from '@/components/ui/card';
import { RECENT_CAMPAIGN_LIMIT } from '../api/contract';
import type { CampaignDelivery, RecentCampaign } from '../api/contract';
import { formatDateTime, formatNumber } from '../format';
import { STATUS_LABELS } from '../status-labels';

const props = defineProps<{
  campaigns: readonly RecentCampaign[];
  openId: number | null;
  isBusy: boolean;
  isUnavailable: boolean;
}>();
const emit = defineEmits<{ open: [campaignId: number]; close: [] }>();

function deliveryText(delivery: CampaignDelivery | null) {
  if (delivery === null) {
    return 'Henüz gönderilmedi';
  }
  const { sms, email } = delivery;
  const sent = [
    `SMS ${formatNumber(sms.sent)} / ${formatNumber(sms.total)}`,
    `Email ${formatNumber(email.sent)} / ${formatNumber(email.total)}`,
  ].join(', ');
  const failed = sms.failed + email.failed;
  return `${sent} gönderildi${failed > 0 ? `, ${formatNumber(failed)} başarısız` : ''}`;
}

const rows = computed(() =>
  props.campaigns.map((campaign) => ({
    ...campaign,
    createdText: formatDateTime(campaign.created_at),
    statusText: STATUS_LABELS[campaign.status],
    deliveryText: deliveryText(campaign.delivery),
  }))
);
</script>

<template>
  <section class="all" aria-labelledby="history-title">
    <Card class="all__card gap-5 py-6 text-base">
      <CardHeader class="all__header px-6">
        <h2 id="history-title">Geçmiş kampanyalar</h2>
        <Button type="button" variant="outline" @click="emit('close')">
          {{ props.openId === null ? 'Brief\'e dön' : 'Kampanyaya dön' }}
        </Button>
      </CardHeader>
      <CardContent class="all__body px-6">
        <p v-if="props.isUnavailable" class="hint">Liste şu an güncellenemiyor.</p>
        <p v-else-if="rows.length === 0" class="hint">Henüz kampanya yok.</p>
        <ul v-if="rows.length > 0" role="list">
          <li v-for="row in rows" :key="row.id">
            <button
              type="button"
              class="all__row"
              :data-campaign="row.id"
              :aria-current="row.id === props.openId ? 'true' : undefined"
              :disabled="props.isBusy"
              @click="emit('open', row.id)"
            >
              <span class="all__brief">{{ row.brief_start }}</span>
              <Badge
                variant="secondary"
                class="all__status"
                :class="`all__status--${row.status}`"
              >
                {{ row.statusText }}
              </Badge>
              <span class="all__detail">
                <span>No {{ row.id }}</span>
                <time :datetime="row.created_at">{{ row.createdText }}</time>
                <span>{{ row.deliveryText }}</span>
              </span>
            </button>
          </li>
        </ul>
        <p v-if="rows.length === RECENT_CAMPAIGN_LIMIT" class="hint">
          En yeni {{ RECENT_CAMPAIGN_LIMIT }} kampanya gösterilir.
        </p>
      </CardContent>
    </Card>
  </section>
</template>

<style scoped>
.all {
  min-width: 0;
}

.all__card {
  box-shadow: var(--panel-shadow);
}

h2 {
  font-size: 1.125rem;
  font-weight: 600;
}

.all__header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  align-items: center;
  justify-content: space-between;
}

.all__body {
  display: grid;
  gap: 12px;
}

ul {
  display: grid;
  padding: 0;
  list-style: none;
}

li + li {
  border-top: 1px solid var(--brand-line);
}

.all__row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 4px 12px;
  align-items: center;
  width: calc(100% + 24px);
  min-height: 44px;
  margin: 0 -12px;
  padding: 12px;
  border-radius: 12px;
  text-align: left;
  cursor: pointer;
}

.all__row:hover:not(:disabled),
.all__row[aria-current] {
  background: var(--panel-sunken);
}

.all__row:disabled {
  cursor: default;
}

.all__brief {
  overflow-wrap: anywhere;
  font-weight: 500;
}

.all__status {
  height: auto;
  padding: 4px 12px;
  font-size: 0.8125rem;
  font-weight: 600;
}

.all__status--completed {
  background: var(--panel-positive-surface);
  color: var(--brand-positive);
}

.all__status--failed {
  background: var(--panel-danger-surface);
  color: var(--panel-danger);
}

.all__detail {
  display: flex;
  flex-wrap: wrap;
  grid-column: 1 / -1;
  gap: 4px 12px;
  color: var(--brand-muted);
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
}

@media (max-width: 639px) {
  .all__row {
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
  }
}
</style>
