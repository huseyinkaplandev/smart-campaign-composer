<script setup lang="ts">
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import type { Campaign } from '../api/contract';
import { formatNumber } from '../format';
import AppIcon from './AppIcon.vue';
import InfoHint from './InfoHint.vue';
import StatusIcon from './StatusIcon.vue';
import StepProgress from './StepProgress.vue';

const props = defineProps<{ campaign: Campaign; isBusy: boolean; progressText: string | null }>();
const emit = defineEmits<{ approve: [] }>();

const isApproved = computed(() => props.campaign.status !== 'content_ready');
</script>

<template>
  <p v-if="isApproved" class="approved">
    <StatusIcon status="done" />
    Kampanya onaylandı.
  </p>
  <template v-else>
    <p>
      {{ formatNumber(props.campaign.sms_eligible ?? 0) }} kişiye SMS,
      {{ formatNumber(props.campaign.email_eligible ?? 0) }} kişiye email gönderilecek.
      <InfoHint
        label="Alıcı sayısı hakkında"
        text="Kesin alıcı listesi onay anında alınır."
      />
      Onay geri alınamaz.
    </p>
    <div class="actions">
      <Button type="button" :disabled="props.isBusy" @click="emit('approve')">
        <AppIcon name="paper-plane-tilt" />
        Onayla ve gönder
      </Button>
      <StepProgress v-if="props.progressText !== null" :text="props.progressText" />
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
</style>
