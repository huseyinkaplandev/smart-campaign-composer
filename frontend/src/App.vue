<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { ApiMode } from './api';
import type { CampaignApi } from './api/contract';
import ApprovalStep from './components/ApprovalStep.vue';
import AudienceStep from './components/AudienceStep.vue';
import BriefStep from './components/BriefStep.vue';
import ContentStep from './components/ContentStep.vue';
import DeliveryStep from './components/DeliveryStep.vue';
import ErrorNotice from './components/ErrorNotice.vue';
import StepSection from './components/StepSection.vue';
import type { StepState } from './components/StepSection.vue';
import { useCampaign } from './composables/use-campaign';
import type { CampaignAction } from './composables/use-campaign';
import type { FailureResolution } from './failure';

const props = defineProps<{ api: CampaignApi; apiMode: ApiMode }>();

const { campaign, pendingAction, failure, ...actions } = useCampaign(props.api);

const draftBrief = ref('');
const isEditingBrief = ref(true);

const isBusy = computed(() => pendingAction.value !== null);

type StepName = 'brief' | 'audience' | 'content' | 'approval' | 'delivery';

const STEPS: { name: StepName; title: string; lockedHint: string }[] = [
  { name: 'brief', title: 'Brief', lockedHint: '' },
  { name: 'audience', title: 'Kitle', lockedHint: 'Brief gönderilince kitle önerilir.' },
  { name: 'content', title: 'İçerik', lockedHint: 'Kitle hazır olunca içerik üretilir.' },
  { name: 'approval', title: 'Onay', lockedHint: 'İçerik hazır olunca onaya açılır.' },
  { name: 'delivery', title: 'Canlı durum', lockedHint: 'Onaydan sonra gönderim burada izlenir.' },
];

const STATE_LABELS: Record<StepState, string> = {
  locked: 'bekliyor',
  active: 'sırada',
  done: 'tamam',
};

const ACTION_STEPS: Record<CampaignAction | 'poll', StepName> = {
  create: 'brief',
  segment: 'audience',
  content: 'content',
  approve: 'approval',
  poll: 'delivery',
};

const PROGRESS_TEXTS: Record<CampaignAction, string> = {
  create: 'Kampanya açılıyor…',
  segment: 'Claude kitleyi öneriyor…',
  content: 'Claude SMS ve email metnini yazıyor…',
  approve: 'Alıcı listesi alınıyor…',
};

const progressText = computed(() =>
  pendingAction.value === null ? '' : PROGRESS_TEXTS[pendingAction.value]
);

const isBeforeApproval = computed(
  () =>
    campaign.value !== null &&
    ['draft', 'audience_ready', 'content_ready'].includes(campaign.value.status)
);

// The steps below the brief are hidden while it is being edited: they belong
// to the brief the user is about to replace.
const shownCampaign = computed(() => (isEditingBrief.value ? null : campaign.value));

const stepStates = computed<Record<StepName, StepState>>(() => {
  const shown = shownCampaign.value;
  if (shown === null) {
    return {
      brief: 'active',
      audience: 'locked',
      content: 'locked',
      approval: 'locked',
      delivery: 'locked',
    };
  }
  const isSent = !isBeforeApproval.value;
  const afterContent: StepState = shown.content === null ? 'locked' : 'active';
  return {
    brief: 'done',
    audience: shown.rule === null ? 'active' : 'done',
    content: shown.rule === null ? 'locked' : shown.content === null ? 'active' : 'done',
    approval: isSent ? 'done' : afterContent,
    delivery: !isSent ? 'locked' : shown.status === 'sending' ? 'active' : 'done',
  };
});

// While the brief is edited only the failures it can fix stay visible.
const shownFailure = computed(() => {
  const current = failure.value;
  if (current === null) {
    return null;
  }
  if (!isEditingBrief.value) {
    return current.action === 'create' ? null : { step: ACTION_STEPS[current.action], current };
  }
  if (current.action === 'create') {
    return { step: 'brief', current };
  }
  return current.resolution === 'edit-brief'
    ? { step: 'brief', current: { ...current, resolution: 'none' as const } }
    : null;
});

const progressStep = computed(() =>
  pendingAction.value === null ? null : ACTION_STEPS[pendingAction.value]
);

watch(
  () => campaign.value?.id,
  (campaignId) => {
    isEditingBrief.value = campaignId === undefined;
  }
);

function submitBrief() {
  return actions.submitBrief(draftBrief.value);
}

function editBrief() {
  draftBrief.value = campaign.value?.brief ?? draftBrief.value;
  isEditingBrief.value = true;
}

function startNewCampaign(brief: string) {
  actions.reset();
  draftBrief.value = brief;
}

function retry() {
  switch (failure.value?.action) {
    case 'create':
      return submitBrief();
    case 'segment':
      return actions.generateSegment();
    case 'content':
      return actions.generateContent();
    case 'approve':
      return actions.approve();
  }
}

function resolveFailure(resolution: FailureResolution) {
  switch (resolution) {
    case 'retry':
      return retry();
    case 'edit-brief':
      return editBrief();
    case 'regenerate-content':
      return actions.generateContent();
    case 'new-campaign':
      return startNewCampaign(campaign.value?.brief ?? '');
  }
}
</script>

<template>
  <div class="page">
    <header class="masthead">
      <h1>Smart Campaign Composer</h1>
      <p>Claude önerir, kurallar denetler, siz onaylarsınız.</p>
      <p v-if="props.apiMode === 'mock'" class="mode">Sahte API: veriler gerçek değil</p>
    </header>

    <ol class="rail" aria-label="Kampanya adımları">
      <li
        v-for="step in STEPS"
        :key="step.name"
        :class="`rail__step rail__step--${stepStates[step.name]}`"
        :aria-current="stepStates[step.name] === 'active' ? 'step' : undefined"
      >
        <span>{{ step.title }}</span>
        <span class="rail__state">{{ STATE_LABELS[stepStates[step.name]] }}</span>
      </li>
    </ol>

    <main>
      <StepSection
        v-for="(step, index) in STEPS"
        :key="step.name"
        :data-step="step.name"
        :number="index + 1"
        :title="step.title"
        :state="stepStates[step.name]"
        :locked-hint="step.lockedHint"
        :is-busy="progressStep === step.name"
      >
        <BriefStep
          v-if="step.name === 'brief'"
          v-model="draftBrief"
          :submitted-brief="campaign?.brief ?? null"
          :is-editing="isEditingBrief"
          :can-edit="isBeforeApproval"
          :is-busy="isBusy"
          @submit="submitBrief"
          @edit="editBrief"
          @cancel="isEditingBrief = false"
        />
        <template v-else-if="shownCampaign !== null">
          <AudienceStep
            v-if="step.name === 'audience'"
            :campaign="shownCampaign"
            :can-regenerate="isBeforeApproval"
            :is-busy="isBusy"
            @generate="actions.generateSegment"
          />
          <ContentStep
            v-else-if="step.name === 'content'"
            :content="shownCampaign.content"
            :can-generate="isBeforeApproval"
            :is-busy="isBusy"
            @generate="actions.generateContent"
          />
          <ApprovalStep
            v-else-if="step.name === 'approval'"
            :campaign="shownCampaign"
            :is-busy="isBusy"
            @approve="actions.approve"
          />
          <DeliveryStep
            v-else
            :campaign="shownCampaign"
            :is-busy="isBusy"
            @restart="startNewCampaign('')"
          />
        </template>
        <p v-if="progressStep === step.name" class="progress">{{ progressText }}</p>
        <ErrorNotice
          v-if="shownFailure !== null && shownFailure.step === step.name"
          :failure="shownFailure.current"
          :is-busy="isBusy"
          @resolve="resolveFailure"
        />
      </StepSection>
    </main>

    <p class="visually-hidden" aria-live="polite">{{ progressText }}</p>
  </div>
</template>

<style>
:root {
  color-scheme: light;
  --paper: #f1f4f0;
  --surface: #fbfcfa;
  --ink: #13231d;
  --muted: #586860;
  --line: #cfd8d1;
  --line-strong: #8fa097;
  --accent: #0a6b4b;
  --code: #d6f0e2;
  --danger: #8f1d16;
  --danger-surface: #f8e3df;
  --warning: #6b4700;
  --warning-surface: #f7ebcb;
  --radius: 6px;
  --font-text: 'Avenir Next', 'Segoe UI Variable Text', 'Segoe UI', 'Noto Sans', sans-serif;
  --font-number: ui-monospace, 'SF Mono', 'Cascadia Mono', 'DejaVu Sans Mono', monospace;
}

*,
*::before,
*::after {
  box-sizing: border-box;
}

body {
  margin: 0;
  background: var(--paper);
  color: var(--ink);
  font-family: var(--font-text);
  font-size: 1rem;
  line-height: 1.55;
}

h1,
h2,
h3,
p {
  margin: 0;
}

h1 {
  font-size: clamp(1.75rem, 4vw, 2.5rem);
  font-weight: 650;
  line-height: 1.1;
  letter-spacing: -0.02em;
}

h2 {
  font-size: 1.375rem;
  font-weight: 650;
  line-height: 1.2;
}

h3 {
  font-size: 1rem;
  font-weight: 650;
}

:focus-visible {
  outline: 3px solid var(--accent);
  outline-offset: 2px;
}

.button {
  padding: 0.625rem 1.125rem;
  border: 1px solid currentcolor;
  border-radius: var(--radius);
  background: transparent;
  color: inherit;
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}

.button:hover:not(:disabled) {
  background: rgb(19 35 29 / 8%);
}

.button--primary {
  border-color: var(--accent);
  background: var(--accent);
  color: #fff;
}

.button--primary:hover:not(:disabled) {
  background: #075139;
}

.button:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.75rem 1rem;
  align-items: center;
}

.text {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.muted {
  color: var(--muted);
  font-size: 0.9375rem;
}

.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
</style>

<style scoped>
.page {
  display: grid;
  grid-template-columns: 11rem minmax(0, 46rem);
  gap: 0 4rem;
  justify-content: center;
  padding: 3rem 1.5rem 5rem;
}

.masthead {
  grid-column: 1 / -1;
  display: grid;
  gap: 0.5rem;
  padding-bottom: 2.5rem;
}

.mode {
  justify-self: start;
  padding: 0.25rem 0.75rem;
  border-radius: var(--radius);
  background: var(--warning-surface);
  color: var(--warning);
  font-size: 0.875rem;
}

.rail {
  position: sticky;
  top: 2rem;
  align-self: start;
  display: grid;
  gap: 0.5rem;
  margin: 0;
  padding: 0;
  list-style: none;
}

.rail__step {
  display: flex;
  justify-content: space-between;
  gap: 0.5rem;
  padding-left: 0.75rem;
  border-left: 3px solid var(--line);
  color: var(--muted);
}

.rail__step--active {
  border-color: var(--accent);
  color: var(--ink);
  font-weight: 650;
}

.rail__step--done {
  border-color: var(--ink);
  color: var(--ink);
}

.rail__state {
  font-size: 0.875rem;
  font-weight: 400;
  color: var(--muted);
}

main > :last-child {
  border-bottom: 1px solid var(--line);
}

.progress {
  color: var(--accent);
  font-weight: 600;
  animation: pulse 1.6s ease-in-out infinite;
}

@keyframes pulse {
  50% {
    opacity: 0.45;
  }
}

@media (prefers-reduced-motion: reduce) {
  .progress {
    animation: none;
  }
}

@media (max-width: 52rem) {
  .page {
    grid-template-columns: minmax(0, 1fr);
    padding: 2rem 1.25rem 4rem;
  }

  .rail {
    position: static;
    grid-auto-flow: column;
    padding-bottom: 2rem;
    overflow-x: auto;
  }

  .rail__step {
    display: grid;
  }
}
</style>
