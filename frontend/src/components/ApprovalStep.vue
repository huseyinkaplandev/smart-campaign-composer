<script setup lang="ts">
import { CircleCheck, Send } from '@lucide/vue';
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import type { Campaign } from '../api/contract';
import { formatNumber } from '../format';

const props = defineProps<{ campaign: Campaign; isBusy: boolean }>();
const emit = defineEmits<{ approve: [] }>();

const isApproved = computed(() => props.campaign.status !== 'content_ready');
</script>

<template>
  <p v-if="isApproved" class="approved">
    <CircleCheck aria-hidden="true" />
    Kampanya onaylandı.
  </p>
  <template v-else>
    <p>
      {{ formatNumber(props.campaign.sms_eligible ?? 0) }} kişiye SMS,
      {{ formatNumber(props.campaign.email_eligible ?? 0) }} kişiye email gönderilecek. Kesin alıcı
      listesi onay anında alınır; onay geri alınamaz.
    </p>
    <div class="actions">
      <Button type="button" :disabled="props.isBusy" @click="emit('approve')">
        <Send aria-hidden="true" />
        Onayla ve gönder
      </Button>
    </div>
  </template>
</template>

<style scoped>
.approved {
  display: flex;
  gap: 8px;
  align-items: center;
  color: var(--brand-positive);
  font-weight: 600;
}

.approved svg {
  flex: none;
  width: 20px;
  height: 20px;
}
</style>
