<script setup lang="ts">
import { computed } from 'vue';
import type { Campaign } from '../api/contract';
import { formatNumber } from '../format';

const props = defineProps<{ campaign: Campaign; canRegenerate: boolean; isBusy: boolean }>();
const emit = defineEmits<{ generate: [] }>();

const counts = computed(() => [
  { label: 'Eşleşen', value: props.campaign.matched },
  { label: 'SMS\'e uygun', value: props.campaign.sms_eligible },
  { label: 'Email\'e uygun', value: props.campaign.email_eligible },
]);

const formattedRule = computed(() => JSON.stringify(props.campaign.rule, null, 2));
</script>

<template>
  <template v-if="props.campaign.rule !== null">
    <dl class="counts">
      <div v-for="count in counts" :key="count.label">
        <dt>{{ count.label }}</dt>
        <dd>{{ count.value === null ? '-' : formatNumber(count.value) }}</dd>
      </div>
    </dl>
    <p class="muted">Uygun sayılar, o kanalda izni ve iletişim bilgisi olan kişilerdir.</p>
    <div v-if="props.campaign.unsupported_criteria.length > 0" class="unsupported">
      <h3>Desteklenmeyen kriterler</h3>
      <p>Brief'teki şu kriterler kurala girmedi:</p>
      <ul>
        <li v-for="criterion in props.campaign.unsupported_criteria" :key="criterion">
          {{ criterion }}
        </li>
      </ul>
    </div>
    <div class="rule">
      <h3 id="rule-title">Kitle kuralı</h3>
      <pre tabindex="0" aria-labelledby="rule-title">{{ formattedRule }}</pre>
    </div>
  </template>
  <div v-if="props.canRegenerate" class="actions">
    <button
      type="button"
      class="button"
      :class="{ 'button--primary': props.campaign.rule === null }"
      :disabled="props.isBusy"
      @click="emit('generate')"
    >
      {{ props.campaign.rule === null ? 'Kitle öner' : 'Kitleyi yeniden öner' }}
    </button>
    <p v-if="props.campaign.content !== null" class="muted">
      Kitle yeniden önerilirse üretilmiş içerik silinir.
    </p>
  </div>
</template>

<style scoped>
.counts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr));
  gap: 1rem 2rem;
  margin: 0;
}

dt {
  color: var(--muted);
}

dd {
  margin: 0;
  font-family: var(--font-number);
  font-size: 2.25rem;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.unsupported {
  display: grid;
  gap: 0.375rem;
  padding: 1rem 1.25rem;
  border-radius: var(--radius);
  background: var(--warning-surface);
  color: var(--warning);
}

.unsupported ul {
  margin: 0;
  padding-left: 1.25rem;
}

.rule {
  display: grid;
  gap: 0.5rem;
  min-width: 0;
}

pre {
  max-height: 22rem;
  margin: 0;
  padding: 1rem 1.25rem;
  overflow: auto;
  border-radius: var(--radius);
  background: var(--ink);
  color: var(--code);
  font-family: var(--font-number);
  font-size: 0.8125rem;
  line-height: 1.6;
}
</style>
