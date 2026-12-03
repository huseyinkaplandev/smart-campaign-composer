<script setup lang="ts">
import { CalendarClock, MapPin } from '@lucide/vue';
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import type { SegmentRule } from '../api/contract';
import { describeRule } from '../segment-rule';

const props = defineProps<{ rule: SegmentRule }>();

const description = computed(() => describeRule(props.rule));
const formattedRule = computed(() => JSON.stringify(props.rule, null, 2));
</script>

<template>
  <div class="rule">
    <h3 id="rule-title">Kitle kuralı</h3>
    <template v-if="description !== null">
      <p v-if="description.conditions.length > 1" class="hint">
        {{
          description.match === 'all'
            ? 'Şu koşulların hepsini sağlayanlar:'
            : 'Şu koşullardan en az birini sağlayanlar:'
        }}
      </p>
      <ul class="rule__conditions" role="list">
        <li v-for="(condition, index) in description.conditions" :key="index">
          <Badge variant="secondary" class="rule__tag">
            <MapPin v-if="condition.kind === 'attribute'" aria-hidden="true" />
            <CalendarClock v-else aria-hidden="true" />
            <span class="rule__label">{{ condition.label }}</span>
            <span class="rule__text">{{ condition.text }}</span>
          </Badge>
        </li>
      </ul>
    </template>
    <p v-else class="hint">Bu kural etiketlere çevrilemedi, ham hali aşağıda.</p>
    <details :open="description === null">
      <summary>JSON'u göster</summary>
      <pre tabindex="0" aria-labelledby="rule-title">{{ formattedRule }}</pre>
    </details>
  </div>
</template>

<style scoped>
.rule {
  display: grid;
  gap: 12px;
  min-width: 0;
}

.rule__conditions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 0;
  list-style: none;
}

.rule__tag {
  flex-wrap: wrap;
  gap: 2px 8px;
  justify-content: flex-start;
  height: auto;
  min-height: 36px;
  padding: 6px 14px;
  border-radius: 18px;
  font-size: 0.875rem;
  white-space: normal;
  overflow-wrap: anywhere;
}

.rule__tag svg {
  flex: none;
  color: var(--brand-action);
}

.rule__label {
  color: var(--brand-muted);
}

.rule__text {
  font-weight: 600;
}

details {
  min-width: 0;
}

summary {
  display: inline-flex;
  align-items: center;
  min-height: 44px;
  color: var(--brand-action);
  font-size: 0.9375rem;
  font-weight: 600;
}

summary::before {
  width: 7px;
  height: 7px;
  margin-right: 10px;
  border-right: 2px solid;
  border-bottom: 2px solid;
  content: '';
  transform: rotate(-45deg);
  transition: transform var(--panel-duration) var(--panel-ease);
}

details[open] > summary::before {
  transform: rotate(45deg);
}

summary::-webkit-details-marker {
  display: none;
}

pre {
  max-height: 22rem;
  padding: 16px 20px;
  overflow: auto;
  border-radius: 12px;
  background: var(--brand-ink);
  color: var(--brand-canvas);
  font-family: var(--panel-font-mono);
  font-size: 0.8125rem;
  line-height: 1.6;
}
</style>
