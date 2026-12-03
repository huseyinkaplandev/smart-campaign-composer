<script setup lang="ts">
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import type { Campaign, ChannelDelivery } from '../api/contract';
import { formatNumber, toPercent } from '../format';
import AppIcon from './AppIcon.vue';
import InfoHint from './InfoHint.vue';
import StatusIcon from './StatusIcon.vue';
import type { Status } from './StatusIcon.vue';
import StepSkeleton from './StepSkeleton.vue';

const props = defineProps<{ campaign: Campaign; isBusy: boolean }>();
const emit = defineEmits<{ restart: [] }>();

const statusText = computed(() => {
  switch (props.campaign.status) {
    case 'completed':
      return 'Gönderim tamamlandı.';
    case 'failed':
      return 'Gönderim başarısız: hiçbir mesaj gönderilemedi.';
    default:
      return 'Gönderiliyor.';
  }
});

function channelStatus(counts: ChannelDelivery, processed: number): Status {
  if (processed === 0) {
    return 'waiting';
  }
  if (processed < counts.total) {
    return 'active';
  }
  return counts.sent === 0 ? 'failed' : 'done';
}

const rows = computed(() => {
  const { delivery } = props.campaign;
  const channels =
    delivery === null
      ? []
      : [
          { label: 'SMS', counts: delivery.sms },
          { label: 'Email', counts: delivery.email },
        ];
  return channels.map((channel) => {
    const processed = channel.counts.sent + channel.counts.failed;
    return {
      ...channel,
      processed,
      percent: toPercent(processed, channel.counts.total),
      status: channelStatus(channel.counts, processed),
    };
  });
});

const isFinished = computed(
  () => props.campaign.status === 'completed' || props.campaign.status === 'failed'
);
</script>

<template>
  <div class="status-line">
    <p class="status" :class="`status--${props.campaign.status}`" role="status">
      <StatusIcon v-if="props.campaign.status === 'completed'" status="done" />
      <StatusIcon v-else-if="props.campaign.status === 'failed'" status="failed" />
      <AppIcon v-else class="spinner" name="circle-notch" size="md" />
      {{ statusText }}
    </p>
    <InfoHint
      v-if="!isFinished"
      label="Yenilenme sıklığı"
      text="Sayılar 2 saniyede bir yenilenir."
    />
  </div>
  <template v-if="rows.length > 0">
    <div class="channels">
      <div v-for="row in rows" :key="row.label" class="channel">
        <p class="channel__line">
          <span class="channel__label">
            <StatusIcon :status="row.status" />
            {{ row.label }}
          </span>
          <span class="hint">
            {{
              row.counts.total === 0
                ? 'Alıcı yok'
                : `${formatNumber(row.processed)} / ${formatNumber(row.counts.total)} işlendi`
            }}
          </span>
        </p>
        <Progress
          :model-value="row.percent"
          class="channel__bar"
          :class="{ 'channel__bar--failed': props.campaign.status === 'failed' }"
          :aria-label="`${row.label} gönderim ilerlemesi`"
        />
      </div>
    </div>
    <div class="counts">
      <table>
        <caption class="sr-only">Kanal bazında gönderim durumu</caption>
        <thead>
          <tr>
            <th scope="col">Kanal</th>
            <th scope="col">Toplam</th>
            <th scope="col">Kuyrukta</th>
            <th scope="col">Gönderildi</th>
            <th scope="col">Başarısız</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.label">
            <th scope="row">{{ row.label }}</th>
            <td>{{ formatNumber(row.counts.total) }}</td>
            <td>{{ formatNumber(row.counts.queued) }}</td>
            <td>{{ formatNumber(row.counts.sent) }}</td>
            <td :class="{ 'cell--failed': row.counts.failed > 0 }">
              {{ formatNumber(row.counts.failed) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </template>
  <StepSkeleton v-else :blocks="2" height="72px" />
  <div v-if="isFinished" class="actions">
    <Button type="button" :disabled="props.isBusy" @click="emit('restart')">
      <AppIcon name="plus" />
      Yeni kampanya
    </Button>
  </div>
</template>

<style scoped>
.status-line {
  display: flex;
  gap: 8px;
  align-items: center;
}

.status {
  display: flex;
  gap: 8px;
  align-items: center;
  font-weight: 600;
}

.status--completed {
  color: var(--brand-positive);
}

.status--failed {
  color: var(--panel-danger);
}

.channels {
  display: grid;
  gap: 20px;
}

.channel {
  display: grid;
  gap: 8px;
}

.channel__line {
  max-width: none;
  display: flex;
  gap: 16px;
  justify-content: space-between;
  font-variant-numeric: tabular-nums;
}

.channel__label {
  display: flex;
  gap: 8px;
  align-items: center;
  font-weight: 600;
}

.channel__bar {
  --progress-color: var(--brand-positive);

  height: 10px;
}

.channel__bar--failed {
  --progress-color: var(--panel-danger);
}

.counts {
  overflow-x: auto;
  border: 1px solid var(--brand-line);
  border-radius: 12px;
  background: #fff;
}

table {
  width: 100%;
  border-collapse: collapse;
}

th,
td {
  padding: 12px 16px;
  text-align: right;
  white-space: nowrap;
}

th:first-child {
  text-align: left;
}

thead th {
  border-bottom: 1px solid var(--brand-line);
  background: var(--panel-sunken);
  color: var(--brand-muted);
  font-size: 0.875rem;
  font-weight: 500;
}

tbody th {
  font-weight: 600;
}

tbody tr + tr > * {
  border-top: 1px solid var(--brand-line);
}

td {
  font-variant-numeric: tabular-nums;
}

.cell--failed {
  color: var(--panel-danger);
  font-weight: 600;
}

@media (max-width: 639px) {
  th,
  td {
    padding: 12px 6px;
    font-size: 0.875rem;
  }

  thead th {
    font-size: 0.75rem;
  }

  th:first-child {
    padding-left: 12px;
  }

  td:last-child,
  th:last-child:not(:first-child) {
    padding-right: 12px;
  }
}

@media (max-width: 359px) {
  .counts {
    margin-inline: -16px;
  }

  th,
  td {
    padding-inline: 3px;
  }

  th:first-child {
    padding-left: 8px;
  }

  td:last-child,
  th:last-child:not(:first-child) {
    padding-right: 8px;
  }
}
</style>
