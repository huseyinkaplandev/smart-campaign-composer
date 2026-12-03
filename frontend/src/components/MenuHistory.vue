<script setup lang="ts">
import { computed } from 'vue';
import type { RecentCampaign } from '../api/contract';
import { STATUS_LABELS } from '../status-labels';

const MENU_LIMIT = 5;

const props = defineProps<{
  campaigns: readonly RecentCampaign[];
  openId: number | null;
  isBusy: boolean;
  isUnavailable: boolean;
  allHref: string;
  isAllOpen: boolean;
}>();
const emit = defineEmits<{ open: [campaignId: number]; openAll: [] }>();

const rows = computed(() =>
  props.campaigns.slice(0, MENU_LIMIT).map((campaign) => ({
    ...campaign,
    statusText: STATUS_LABELS[campaign.status],
  }))
);
</script>

<template>
  <section
    v-if="rows.length > 0 || props.isUnavailable"
    class="history"
    aria-labelledby="menu-history-title"
  >
    <h2 id="menu-history-title">Geçmiş kampanyalar</h2>
    <p v-if="props.isUnavailable" class="history__note">Liste şu an güncellenemiyor.</p>
    <ul v-if="rows.length > 0" role="list">
      <li v-for="row in rows" :key="row.id">
        <button
          type="button"
          class="history__row"
          :data-campaign="row.id"
          :aria-current="row.id === props.openId ? 'true' : undefined"
          :disabled="props.isBusy"
          @click="emit('open', row.id)"
        >
          <span class="history__brief">{{ row.brief_start }}</span>
          <span class="history__status" :class="`history__status--${row.status}`">
            {{ row.statusText }}
          </span>
        </button>
      </li>
    </ul>
    <a
      class="history__all"
      :href="props.allHref"
      :aria-current="props.isAllOpen ? 'page' : undefined"
      @click.exact.prevent="emit('openAll')"
    >
      Tümünü gör
    </a>
  </section>
</template>

<style scoped>
.history {
  display: grid;
  gap: 4px;
  margin-top: 8px;
  padding-top: 16px;
  border-top: 1px solid rgb(239 235 228 / 16%);
}

h2 {
  padding: 0 12px 4px;
  color: var(--panel-on-dark-muted);
  font-size: 0.8125rem;
  font-weight: 600;
}

ul {
  display: grid;
  gap: 2px;
  padding: 0;
  list-style: none;
}

.history__note {
  padding: 0 12px;
  color: var(--panel-on-dark-muted);
  font-size: 0.8125rem;
}

.history__row {
  display: grid;
  gap: 2px;
  width: 100%;
  min-height: 48px;
  padding: 6px 12px;
  border-radius: 12px;
  line-height: 1.3;
  text-align: left;
  cursor: pointer;
  transition: background-color var(--panel-duration) var(--panel-ease);
}

.history__row[aria-current] {
  background: rgb(239 235 228 / 12%);
}

.history__row:disabled {
  cursor: default;
}

.history__brief {
  overflow: hidden;
  font-size: 0.875rem;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.history__status {
  color: var(--panel-on-dark-muted);
  font-size: 0.8125rem;
}

.history__status--completed {
  color: var(--brand-mint);
}

.history__all {
  display: flex;
  align-items: center;
  min-height: 44px;
  padding: 0 12px;
  border-radius: 12px;
  font-size: 0.875rem;
  font-weight: 600;
  text-decoration: underline;
  text-underline-offset: 4px;
}

@media (hover: hover) {
  .history__row:hover:not(:disabled),
  .history__all:hover {
    background: rgb(239 235 228 / 6%);
  }
}

.history__row:focus-visible,
.history__all:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}
</style>
