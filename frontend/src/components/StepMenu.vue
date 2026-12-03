<script setup lang="ts">
import { computed } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Stepper,
  StepperDescription,
  StepperIndicator,
  StepperItem,
  StepperSeparator,
  StepperTitle,
} from '@/components/ui/stepper';
import AppIcon from './AppIcon.vue';
import InfoHint from './InfoHint.vue';
import StatusIcon from './StatusIcon.vue';
import { STEP_STATE_TEXTS } from './StepSection.vue';
import type { StepState } from './StepSection.vue';

export interface StepMenuItem {
  name: string;
  title: string;
  state: StepState;
}

export interface StepMenuProps {
  items: StepMenuItem[];
  isBusy: boolean;
  isMockModel: boolean;
  isMockApi: boolean;
}

const props = defineProps<StepMenuProps>();
const emit = defineEmits<{ navigate: [stepName: string]; newCampaign: [] }>();

// Past the last step when no step is active: the whole flow is over.
const currentStep = computed(() => {
  const index = props.items.findIndex((item) => item.state === 'active');
  return index === -1 ? props.items.length + 1 : index + 1;
});
</script>

<template>
  <div class="menu on-dark">
    <div class="brand">
      <span class="mark"><AppIcon name="paper-plane-tilt" size="md" /></span>
      <div class="title">
        <p class="name">Smart Campaign Composer</p>
        <InfoHint
          v-if="props.isMockModel"
          class="mock-chip"
          is-on-dark
          label="Örnek veri"
          text="Bu modda brief okunmaz, hep aynı örnek kural gelir, içerik birkaç hazır metin arasında döner. Gerçek üretim için anahtar gerekir."
        >
          <Badge variant="secondary" class="mock-chip__badge" aria-hidden="true">Örnek veri</Badge>
        </InfoHint>
        <InfoHint
          v-if="props.isMockApi"
          is-on-dark
          label="Sahte API"
          text="Sahte API: veriler gerçek değil"
        >
          <span class="mode__dot" />
        </InfoHint>
      </div>
      <slot />
    </div>
    <div class="menu__scroll">
      <Stepper
        as="ol"
        role="list"
        class="rail"
        aria-label="Kampanya adımları"
        orientation="vertical"
        :linear="false"
        :announce="false"
        :model-value="currentStep"
      >
        <StepperItem
          v-for="(item, index) in props.items"
          :key="item.name"
          as="li"
          :step="index + 1"
          :completed="item.state === 'done'"
          :class="`rail__step rail__step--${item.state}`"
          :aria-current="item.state === 'active' ? 'step' : undefined"
        >
          <a class="rail__link" :href="`#step-${item.name}`" @click="emit('navigate', item.name)">
            <StepperIndicator as="span" class="rail__marker" aria-hidden="true">
              <StatusIcon :status="item.state" size="lg" :number="index + 1" />
            </StepperIndicator>
            <span class="rail__text">
              <StepperTitle as="span" class="rail__title">{{ item.title }}</StepperTitle>
              <StepperDescription as="span" class="rail__state">
                {{ STEP_STATE_TEXTS[item.state] }}
              </StepperDescription>
            </span>
          </a>
          <StepperSeparator
            v-if="index < props.items.length - 1"
            class="rail__line"
            aria-hidden="true"
          />
        </StepperItem>
      </Stepper>
      <slot name="history" />
    </div>
    <div class="menu__footer">
      <Button
        type="button"
        variant="secondary"
        class="new-campaign"
        :disabled="props.isBusy"
        @click="emit('newCampaign')"
      >
        <AppIcon name="plus" />
        Yeni kampanya
      </Button>
    </div>
  </div>
</template>

<style scoped>
/* Only the part between the brand and the button scrolls. */
.menu {
  display: flex;
  flex-direction: column;
  height: 100%;
  color: var(--brand-canvas);
}

.brand {
  display: flex;
  flex: none;
  gap: 12px;
  align-items: flex-start;
  padding: 16px 16px 12px 24px;
}

.mark {
  display: grid;
  flex: none;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 12px;
  background: var(--brand-action);
  color: #fff;
}

.title {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  gap: 6px 8px;
  align-items: center;
  min-width: 0;
}

.name {
  flex-basis: 100%;
  font-weight: 600;
  line-height: 1.25;
  overflow-wrap: anywhere;
}

/* Keeps the name on two lines next to the close button of the drawer. */
@media (max-width: 359px) {
  .brand {
    gap: 8px;
    padding-left: 16px;
  }
}

/* As wide as the chip; the touch target stays 44px high. */
.mock-chip :deep(.trigger) {
  width: auto;
  margin: -12px 0;
  border-radius: 12px;
}

.mock-chip :deep(.trigger:focus-visible) {
  outline-color: var(--brand-mint);
  outline-offset: -10px;
}

.mock-chip__badge {
  background: rgb(239 235 228 / 14%);
  color: var(--brand-canvas);
}

.mode__dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--panel-field-line);
}

.menu__scroll {
  display: grid;
  flex: 1;
  gap: 8px;
  align-content: start;
  min-height: 0;
  padding: 4px 16px 16px;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.menu__footer {
  flex: none;
  padding: 12px 16px 16px;
  border-top: 1px solid rgb(239 235 228 / 16%);
}

.new-campaign {
  width: 100%;
}

.new-campaign:focus-visible {
  outline-color: var(--brand-mint);
}

.rail {
  display: grid;
  gap: 4px;
}

.rail__step {
  position: relative;
  display: block;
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

@media (hover: hover) {
  .rail__link:hover {
    background: rgb(239 235 228 / 6%);
  }
}

.rail__link:focus-visible {
  outline-color: var(--brand-mint);
  outline-offset: -2px;
}

.rail__marker {
  display: grid;
  flex: none;
  place-items: center;
  width: var(--icon-lg);
  height: var(--icon-lg);
  background: transparent;
}

.rail__text {
  display: grid;
  line-height: 1.3;
}

.rail__title {
  font-size: 1rem;
  font-weight: 500;
  color: var(--panel-on-dark-muted);
}

.rail__state {
  font-size: 0.8125rem;
  color: var(--panel-on-dark-muted);
}

/* From this marker to the next one, across the gap between the two links. */
.rail__line {
  position: absolute;
  top: calc(50% + 18px);
  left: 27px;
  z-index: 1;
  width: 2px;
  height: calc(100% - 32px);
  border-radius: 1px;
  background: rgb(239 235 228 / 20%);
  pointer-events: none;
}

.rail__line::after {
  position: absolute;
  inset: 0;
  border-radius: inherit;
  background: var(--brand-mint);
  content: '';
  transform: scaleY(0);
  transform-origin: top;
  transition: transform var(--panel-enter-duration) var(--panel-ease);
}

.rail__step--done .rail__line::after {
  transform: none;
}

.rail__step--active .rail__link {
  background: rgb(239 235 228 / 12%);
}

.rail__step--active .rail__title,
.rail__step--done .rail__title,
.rail__step--failed .rail__title {
  color: var(--brand-canvas);
}

.rail__step--active .rail__title {
  font-weight: 600;
}

.rail__step--locked .rail__link {
  opacity: 0.75;
}
</style>
