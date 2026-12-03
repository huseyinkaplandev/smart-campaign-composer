<script setup lang="ts">
import { computed } from 'vue';
import type { Campaign } from '../api/contract';
import { formatNumber } from '../format';

const props = defineProps<{ campaign: Campaign; isBusy: boolean }>();
const emit = defineEmits<{ restart: [] }>();

const statusText = computed(() => {
  switch (props.campaign.status) {
    case 'completed':
      return 'Gönderim tamamlandı.';
    case 'failed':
      return 'Gönderim başarısız: hiçbir mesaj gönderilemedi.';
    default:
      return 'Gönderiliyor. Sayılar 2 saniyede bir yenilenir.';
  }
});

const rows = computed(() => {
  const { delivery } = props.campaign;
  return delivery === null
    ? []
    : [
        { label: 'SMS', counts: delivery.sms },
        { label: 'Email', counts: delivery.email },
      ];
});

const isFinished = computed(
  () => props.campaign.status === 'completed' || props.campaign.status === 'failed'
);
</script>

<template>
  <p class="status" :class="{ 'status--failed': props.campaign.status === 'failed' }" role="status">
    {{ statusText }}
  </p>
  <div v-if="rows.length > 0" class="table">
    <table>
      <caption class="visually-hidden">Kanal bazında gönderim durumu</caption>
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
          <td>{{ formatNumber(row.counts.failed) }}</td>
        </tr>
      </tbody>
    </table>
  </div>
  <div v-if="isFinished" class="actions">
    <button type="button" class="button" :disabled="props.isBusy" @click="emit('restart')">
      Yeni kampanya
    </button>
  </div>
</template>

<style scoped>
.status {
  font-weight: 600;
}

.status--failed {
  color: var(--danger);
}

.table {
  overflow-x: auto;
}

table {
  width: 100%;
  border-collapse: collapse;
}

th,
td {
  padding: 0.75rem 1rem 0.75rem 0;
  border-bottom: 1px solid var(--line);
  text-align: right;
  white-space: nowrap;
}

th:first-child {
  text-align: left;
}

thead th {
  color: var(--muted);
  font-weight: 400;
}

td {
  font-family: var(--font-number);
  font-size: 1.125rem;
  font-variant-numeric: tabular-nums;
}
</style>
