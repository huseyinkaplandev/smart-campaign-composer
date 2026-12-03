<script setup lang="ts">
import { computed } from 'vue';
import type { Campaign } from '../api/contract';
import { formatNumber } from '../format';

const props = defineProps<{ campaign: Campaign; isBusy: boolean }>();
const emit = defineEmits<{ approve: [] }>();

const isApproved = computed(() => props.campaign.status !== 'content_ready');
</script>

<template>
  <p v-if="isApproved">Kampanya onaylandı.</p>
  <template v-else>
    <p>
      {{ formatNumber(props.campaign.sms_eligible ?? 0) }} kişiye SMS,
      {{ formatNumber(props.campaign.email_eligible ?? 0) }} kişiye email gönderilecek. Kesin alıcı
      listesi onay anında alınır; onay geri alınamaz.
    </p>
    <div class="actions">
      <button
        type="button"
        class="button button--primary"
        :disabled="props.isBusy"
        @click="emit('approve')"
      >
        Onayla ve gönder
      </button>
    </div>
  </template>
</template>
