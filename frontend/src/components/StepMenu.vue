<script setup lang="ts">
import { Check, Lock, Send } from '@lucide/vue';
import InfoHint from './InfoHint.vue';
import type { StepState } from './StepSection.vue';

export interface StepMenuItem {
  name: string;
  title: string;
  state: StepState;
}

const props = defineProps<{ items: StepMenuItem[] }>();
const emit = defineEmits<{ navigate: [] }>();

const STATE_LABELS: Record<StepState, string> = {
  locked: 'bekliyor',
  active: 'sırada',
  done: 'tamam',
};
</script>

<template>
  <div class="menu">
    <div class="menu__intro">
      <span class="menu__mark" aria-hidden="true"><Send /></span>
      <InfoHint
        is-on-dark
        label="Nasıl çalışır?"
        text="Claude önerir, kurallar denetler, siz onaylarsınız."
      />
    </div>
    <ol class="rail" aria-label="Kampanya adımları">
      <li
        v-for="(item, index) in props.items"
        :key="item.name"
        :class="`rail__step rail__step--${item.state}`"
        :aria-current="item.state === 'active' ? 'step' : undefined"
      >
        <a class="rail__link" :href="`#step-${item.name}`" @click="emit('navigate')">
          <span class="rail__marker" aria-hidden="true">
            <Check v-if="item.state === 'done'" />
            <Lock v-else-if="item.state === 'locked'" />
            <template v-else>{{ index + 1 }}</template>
          </span>
          <span class="rail__text">
            <span class="rail__title">{{ item.title }}</span>
            <span class="rail__state">{{ STATE_LABELS[item.state] }}</span>
          </span>
        </a>
      </li>
    </ol>
  </div>
</template>

<style scoped>
.menu {
  display: grid;
  gap: 32px;
  align-content: start;
  padding: 24px 16px;
  color: var(--brand-canvas);
}

.menu__intro {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 0 12px;
}

.menu__mark {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 12px;
  background: var(--brand-action);
  color: #fff;
}

.menu__mark svg {
  width: 20px;
  height: 20px;
}

.rail {
  display: grid;
  gap: 4px;
}

.rail__link {
  display: flex;
  gap: 12px;
  align-items: center;
  min-height: 56px;
  padding: 8px 12px;
  border-radius: 12px;
  transition: background-color var(--panel-duration) var(--panel-ease);
}

.rail__link:hover {
  background: rgb(239 235 228 / 6%);
}

.rail__link:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}

.rail__marker {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  border: 1px solid rgb(239 235 228 / 25%);
  border-radius: 50%;
  color: var(--panel-on-dark-muted);
  font-size: 0.875rem;
  font-weight: 600;
}

.rail__marker svg {
  width: 16px;
  height: 16px;
}

.rail__text {
  display: grid;
  line-height: 1.3;
}

.rail__title {
  font-weight: 500;
  color: var(--panel-on-dark-muted);
}

.rail__state {
  font-size: 0.8125rem;
  color: var(--panel-on-dark-muted);
}

.rail__step--active .rail__link {
  background: rgb(239 235 228 / 12%);
}

.rail__step--active .rail__marker {
  border-color: transparent;
  background: var(--brand-canvas);
  color: var(--brand-ink);
}

.rail__step--active .rail__title,
.rail__step--done .rail__title {
  color: var(--brand-canvas);
}

.rail__step--active .rail__title {
  font-weight: 600;
}

.rail__step--done .rail__marker {
  border-color: transparent;
  background: var(--brand-mint);
  color: var(--brand-ink);
}
</style>
