<script setup lang="ts">
import { computed } from 'vue';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Progress } from '@/components/ui/progress';
import type { Campaign } from '../api/contract';
import { formatNumber, toPercent } from '../format';
import AppIcon from './AppIcon.vue';
import EmptyState from './EmptyState.vue';
import InfoHint from './InfoHint.vue';
import RuleSummary from './RuleSummary.vue';
import StepPlaceholder from './StepPlaceholder.vue';
import StepProgress from './StepProgress.vue';

const props = defineProps<{
  campaign: Campaign;
  canRegenerate: boolean;
  isBusy: boolean;
  progressText: string | null;
}>();
const emit = defineEmits<{ generate: [] }>();

const metrics = computed(() => {
  const { matched, sms_eligible: smsEligible, email_eligible: emailEligible } = props.campaign;
  return [
    { label: 'Eşleşen', value: matched, icon: 'users' as const, isTarget: true },
    { label: 'SMS\'e uygun', value: smsEligible, icon: 'chat-text' as const, isTarget: false },
    { label: 'Email\'e uygun', value: emailEligible, icon: 'envelope-simple' as const, isTarget: false },
  ].map((metric) => {
    const percent = toPercent(metric.value ?? 0, matched ?? 0);
    const isBelowOne = percent === 0 && (metric.value ?? 0) > 0;
    const ratio = isBelowOne ? '%1\'den az' : `%${percent}`;
    const hint = metric.isTarget ? 'Hedef kitlenin tamamı' : `Hedefe oranı ${ratio}`;
    return { ...metric, percent, hint: matched === 0 ? 'Eşleşen kişi yok' : hint };
  });
});
</script>

<template>
  <template v-if="props.campaign.rule !== null">
    <dl class="metrics">
      <Card v-for="metric in metrics" :key="metric.label" size="sm" class="metric">
        <dt>
          <AppIcon :name="metric.icon" size="md" />
          {{ metric.label }}
          <InfoHint
            v-if="!metric.isTarget"
            :label="`${metric.label} ne demek?`"
            text="Uygun sayılar, o kanalda izni ve iletişim bilgisi olan kişilerdir."
          />
        </dt>
        <dd class="metric__value">
          {{ metric.value === null ? '-' : formatNumber(metric.value) }}
        </dd>
        <dd class="metric__target">
          <Progress :model-value="metric.percent" :aria-label="`${metric.label}: ${metric.hint}`" />
          <span class="hint">{{ metric.hint }}</span>
        </dd>
      </Card>
    </dl>
    <div v-if="props.campaign.unsupported_criteria.length > 0" class="unsupported">
      <AppIcon name="warning" size="md" />
      <div>
        <h3>Desteklenmeyen kriterler</h3>
        <p>Brief'teki şu kriterler kurala girmedi:</p>
        <ul>
          <li v-for="criterion in props.campaign.unsupported_criteria" :key="criterion">
            {{ criterion }}
          </li>
        </ul>
      </div>
    </div>
    <RuleSummary :rule="props.campaign.rule" />
  </template>
  <StepPlaceholder v-else :blocks="3" :is-loading="props.progressText !== null">
    <EmptyState text="Bu brief için henüz bir kitle önerisi yok." />
  </StepPlaceholder>
  <div v-if="props.canRegenerate" class="actions">
    <Button
      type="button"
      :variant="props.campaign.rule === null ? 'default' : 'outline'"
      :disabled="props.isBusy"
      @click="emit('generate')"
    >
      <AppIcon :name="props.campaign.rule === null ? 'sparkle' : 'arrows-clockwise'" />
      {{ props.campaign.rule === null ? 'Kitle öner' : 'Kitleyi yeniden öner' }}
    </Button>
    <StepProgress v-if="props.progressText !== null" :text="props.progressText" />
    <p v-if="props.campaign.content !== null" class="hint replace">
      Kitle yeniden önerilirse üretilmiş içerik silinir.
    </p>
  </div>
</template>

<style scoped>
.metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
  gap: 16px;
}

.metric {
  gap: 8px;
  padding: 16px;
  border-radius: 12px;
  background: #fff;
}

dt {
  display: flex;
  gap: 8px;
  align-items: center;
  color: var(--brand-muted);
  font-size: 0.9375rem;
  font-weight: 500;
}

.metric__value {
  font-size: 2rem;
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}

.metric__target {
  display: grid;
  gap: 8px;
}

.unsupported {
  display: flex;
  gap: 12px;
  padding: 16px;
  border-radius: 12px;
  background: var(--panel-warning-surface);
  color: var(--panel-warning);
}

/* Its own line, so the progress text beside the button never moves it. */
.replace {
  flex-basis: 100%;
}

.unsupported > svg {
  margin-top: 2px;
}
</style>
