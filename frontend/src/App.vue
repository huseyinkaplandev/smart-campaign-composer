<script setup lang="ts">
import { useEventListener, useMediaQuery } from '@vueuse/core';
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import type { ApiMode } from './api';
import type { CampaignApi, CampaignStatus } from './api/contract';
import { hrefOf, readAddress, writeAddress } from './campaign-address';
import type { PageAddress } from './campaign-address';
import AppIcon from './components/AppIcon.vue';
import ApprovalStep from './components/ApprovalStep.vue';
import AudienceStep from './components/AudienceStep.vue';
import BriefStep from './components/BriefStep.vue';
import CampaignHistory from './components/CampaignHistory.vue';
import CampaignSummary from './components/CampaignSummary.vue';
import ContentStep from './components/ContentStep.vue';
import DeliveryStep from './components/DeliveryStep.vue';
import ErrorNotice from './components/ErrorNotice.vue';
import InfoHint from './components/InfoHint.vue';
import MenuHistory from './components/MenuHistory.vue';
import StepDrawer from './components/StepDrawer.vue';
import StepMenu from './components/StepMenu.vue';
import StepProgress from './components/StepProgress.vue';
import StepSection from './components/StepSection.vue';
import type { StepState } from './components/StepSection.vue';
import ToastStack from './components/ToastStack.vue';
import { useCampaign } from './composables/use-campaign';
import type { CampaignAction } from './composables/use-campaign';
import { useFocusGuard } from './composables/use-focus-guard';
import { useKeyboardInset } from './composables/use-keyboard-inset';
import { useRecentCampaigns } from './composables/use-recent-campaigns';
import { useToasts } from './composables/use-toasts';
import type { FailureResolution } from './failure';

const props = defineProps<{ api: CampaignApi; apiMode: ApiMode }>();

const { campaign, pendingAction, failure, ...actions } = useCampaign(props.api);

const {
  recentCampaigns,
  isUnavailable: isHistoryUnavailable,
  refresh: refreshHistory,
} = useRecentCampaigns(props.api);

// What the page shows; the address always says the same.
const shownAddress = ref(readAddress());

function goTo(change: Partial<PageAddress>) {
  shownAddress.value = { ...shownAddress.value, ...change };
  writeAddress(shownAddress.value);
}

const allHref = computed(() => hrefOf({ ...shownAddress.value, isHistoryOpen: true }));

const draftBrief = ref('');
const isEditingBrief = ref(true);

const isMockModel = ref(false);

// Without an answer the note stays hidden: it must never claim a mode.
onMounted(async () => {
  const mode = await props.api.getMode().catch(() => null);
  isMockModel.value = mode?.llm_mode === 'mock';
});

const isBusy = computed(() => pendingAction.value !== null);

type StepName = 'brief' | 'audience' | 'content' | 'approval' | 'delivery';

const STEPS: { name: StepName; title: string; lockedHint: string }[] = [
  { name: 'brief', title: 'Brief', lockedHint: '' },
  { name: 'audience', title: 'Kitle', lockedHint: 'Brief gönderilince kitle önerilir.' },
  { name: 'content', title: 'İçerik', lockedHint: 'Kitle hazır olunca içerik üretilir.' },
  { name: 'approval', title: 'Onay', lockedHint: 'İçerik hazır olunca onaya açılır.' },
  { name: 'delivery', title: 'Canlı durum', lockedHint: 'Onaydan sonra gönderim burada izlenir.' },
];

const ACTION_STEPS: Record<CampaignAction | 'poll', StepName> = {
  open: 'brief',
  create: 'brief',
  segment: 'audience',
  content: 'content',
  approve: 'approval',
  poll: 'delivery',
};

const PROGRESS_TEXTS: Record<CampaignAction, string> = {
  open: 'Kampanya yükleniyor…',
  create: 'Kampanya açılıyor…',
  segment: 'Claude kitleyi öneriyor…',
  content: 'Claude SMS ve email metnini yazıyor…',
  approve: 'Alıcı listesi alınıyor…',
};

const SUCCESS_TOASTS: Record<CampaignAction, string | null> = {
  open: null,
  create: null,
  segment: 'Kitle önerisi hazır',
  content: 'İçerik hazır',
  approve: 'Onay alındı, gönderim başladı',
};

const DELIVERY_STATES: Record<CampaignStatus, StepState> = {
  draft: 'locked',
  audience_ready: 'locked',
  content_ready: 'locked',
  sending: 'active',
  completed: 'done',
  failed: 'failed',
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
    delivery: DELIVERY_STATES[shown.status],
  };
});

// While the brief is edited only the failures it can fix stay visible.
const shownFailure = computed(() => {
  const current = failure.value;
  if (current === null) {
    return null;
  }
  if (current.action === 'open') {
    return { step: 'brief', current };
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

const briefErrorId = computed(() =>
  shownFailure.value?.step === 'brief' && shownFailure.value.current.action !== 'open'
    ? 'brief-error'
    : null
);

const progressStep = computed(() =>
  pendingAction.value === null ? null : ACTION_STEPS[pendingAction.value]
);

watch(
  () => campaign.value?.id,
  (campaignId) => {
    isEditingBrief.value = campaignId === undefined;
    if (campaignId !== undefined) {
      goTo({ campaignId });
    }
  }
);

watch(
  () => [campaign.value?.id, campaign.value?.status],
  () => void refreshHistory(),
  { immediate: true }
);

function openFromAddress() {
  const { campaignId } = shownAddress.value;
  return campaignId === null ? undefined : actions.open(campaignId);
}

void openFromAddress();

const { toasts, show: showToast, dismissLatest: dismissToast } = useToasts();

watch(pendingAction, (current, previous) => {
  if (current !== null || previous === null || failure.value !== null || campaign.value === null) {
    return;
  }
  const title = SUCCESS_TOASTS[previous];
  if (title !== null) {
    showToast({ kind: 'info', title, message: '', isAnnounced: true });
  }
});

watch(
  () => campaign.value?.status,
  (current, previous) => {
    // An opened campaign has ended before, not now.
    if (previous === undefined) {
      return;
    }
    if (current === 'completed') {
      showToast({ kind: 'info', title: 'Gönderim tamamlandı', message: '', isAnnounced: false });
    } else if (current === 'failed') {
      showToast({
        kind: 'error',
        title: 'Gönderim başarısız',
        message: 'Hiçbir mesaj gönderilemedi.',
        isAnnounced: false,
      });
    }
  }
);

// A failure counts only after its request has settled: a lost approval
// response may still turn out to be a success.
const settledFailure = computed(() => (pendingAction.value === null ? failure.value : null));

watch(settledFailure, (current, previous) => {
  const isRepeated = current?.action === previous?.action && current?.code === previous?.code;
  if (current !== null && !isRepeated) {
    showToast({
      kind: 'error',
      title: current.title,
      message: current.message,
      isAnnounced: false,
    });
  }
});

const isCompact = useMediaQuery('(max-width: 1023px)');
const drawer = useTemplateRef('drawer');

const menuItems = computed(() =>
  STEPS.map(({ name, title }) => ({ name, title, state: stepStates.value[name] }))
);

const menuHistory = computed(() => ({
  campaigns: recentCampaigns.value,
  openId: campaign.value?.id ?? null,
  isBusy: isBusy.value,
  isUnavailable: isHistoryUnavailable.value,
  allHref: allHref.value,
  isAllOpen: shownAddress.value.isHistoryOpen,
}));

const doneSteps = computed(() => menuItems.value.filter((item) => item.state === 'done').length);

// One region announces the progress and the step that is next.
const announcement = computed(() => {
  if (pendingAction.value !== null) {
    return progressText.value;
  }
  const active = menuItems.value.find((item) => item.state === 'active');
  return failure.value !== null || active === undefined ? '' : `Sıradaki adım: ${active.title}`;
});

const drawerAnnouncement = computed(() =>
  settledFailure.value === null
    ? announcement.value
    : `${settledFailure.value.title}. ${settledFailure.value.message}`
);

const panel = useTemplateRef('panel');
useFocusGuard(panel);
useKeyboardInset();

async function focusList() {
  await nextTick();
  panel.value?.querySelector<HTMLElement>('#steps')?.focus({ preventScroll: true });
  document.documentElement.scrollTop = 0;
}

async function focusIn(step: string, selector = '') {
  await nextTick();
  panel.value?.querySelector<HTMLElement>(`#step-${step} ${selector}`.trim())?.focus();
}

// The focus waits on a step while its request runs, and follows the flow only
// from there: it is never taken from a control.
function followFlow(from: StepName, to: StepName, selector?: string) {
  if (document.activeElement?.id === `step-${from}`) {
    void focusIn(to, selector);
  }
}

watch(
  progressStep,
  (current) => {
    if (current === 'audience') {
      followFlow('brief', 'audience');
    }
  },
  { flush: 'post' }
);

watch(
  settledFailure,
  (current) => {
    if (current?.action === 'create') {
      followFlow('brief', 'brief', 'textarea');
    }
  },
  { flush: 'post' }
);

watch(
  () => campaign.value?.status,
  (current) => {
    if (current === 'sending') {
      followFlow('approval', 'delivery');
    }
  },
  { flush: 'post' }
);

useEventListener(window, 'keydown', (event) => {
  const isTaken = event.defaultPrevented || document.querySelector('dialog[open]') !== null;
  if (event.key === 'Escape' && !isTaken) {
    dismissToast();
  }
});

function submitBrief() {
  return actions.submitBrief(draftBrief.value);
}

function editBrief() {
  draftBrief.value = campaign.value?.brief ?? draftBrief.value;
  isEditingBrief.value = true;
  void focusIn('brief', 'textarea');
}

function cancelEditing() {
  isEditingBrief.value = false;
  void focusIn('brief', 'button');
}

function startNewCampaign(brief: string) {
  actions.reset();
  goTo({ campaignId: null, isHistoryOpen: false });
  draftBrief.value = brief;
  void focusIn('brief', 'textarea');
}

function openCampaign(campaignId: number) {
  drawer.value?.close();
  goTo({ campaignId, isHistoryOpen: false });
  void focusIn('brief');
  return actions.open(campaignId);
}

function openHistory() {
  drawer.value?.close();
  goTo({ isHistoryOpen: true });
  void refreshHistory();
  void focusList();
}

function closeHistory() {
  goTo({ isHistoryOpen: false });
  void focusIn('brief');
}

function leaveHistoryFor(stepName: string) {
  if (shownAddress.value.isHistoryOpen) {
    goTo({ isHistoryOpen: false });
    void focusIn(stepName);
  }
}

// The browser went back or forward. A link to a step ends up here too, and
// changes nothing.
useEventListener(window, 'popstate', () => {
  const previous = shownAddress.value;
  shownAddress.value = readAddress();
  const { campaignId } = shownAddress.value;
  if (campaignId === previous.campaignId) {
    return;
  }
  if (campaignId === null) {
    actions.reset();
  } else {
    void actions.open(campaignId);
  }
});

function retry() {
  switch (failure.value?.action) {
    case 'open':
      return openFromAddress();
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
  <div ref="panel" class="panel">
    <a class="skip" href="#steps">
      {{ shownAddress.isHistoryOpen ? 'Listeye geç' : 'Adımlara geç' }}
    </a>

    <nav v-if="!isCompact" class="sidebar" aria-label="Adım menüsü">
      <StepMenu :items="menuItems" @navigate="leaveHistoryFor">
        <template #history>
          <MenuHistory v-bind="menuHistory" @open="openCampaign" @open-all="openHistory" />
        </template>
      </StepMenu>
    </nav>
    <StepDrawer
      v-else
      ref="drawer"
      :items="menuItems"
      :announcement="drawerAnnouncement"
      @navigate="leaveHistoryFor"
    >
      <template #history>
        <MenuHistory v-bind="menuHistory" @open="openCampaign" @open-all="openHistory" />
      </template>
    </StepDrawer>

    <header class="topbar">
      <Button
        v-if="isCompact"
        type="button"
        variant="ghost"
        size="icon"
        aria-label="Adımları göster"
        aria-haspopup="dialog"
        @click="drawer?.open($event.currentTarget)"
      >
        <AppIcon name="list" size="md" />
      </Button>
      <div class="brand">
        <span class="mark"><AppIcon name="paper-plane-tilt" size="md" /></span>
        <div class="title">
          <h1>Smart Campaign Composer</h1>
          <InfoHint
            v-if="isMockModel"
            class="mock-chip"
            label="Örnek veri"
            text="Bu modda brief okunmaz, hep aynı örnek kural ve içerik gelir. Gerçek üretim için anahtar gerekir."
          >
            <Badge variant="secondary" aria-hidden="true">Örnek veri</Badge>
          </InfoHint>
        </div>
      </div>
      <Button
        type="button"
        variant="outline"
        class="new-campaign"
        :disabled="isBusy"
        @click="startNewCampaign('')"
      >
        <AppIcon name="plus" />
        <span class="new-campaign__text">Yeni kampanya</span>
      </Button>
      <InfoHint
        v-if="props.apiMode === 'mock'"
        class="mode"
        label="Sahte API"
        text="Sahte API: veriler gerçek değil"
      >
        <span class="mode__dot" />
      </InfoHint>
    </header>

    <div v-if="shownAddress.isHistoryOpen" class="content">
      <main id="steps" class="steps" tabindex="-1">
        <CampaignHistory
          :campaigns="recentCampaigns"
          :open-id="campaign?.id ?? null"
          :is-busy="isBusy"
          :is-unavailable="isHistoryUnavailable"
          @open="openCampaign"
          @close="closeHistory"
        />
      </main>
    </div>
    <div v-else class="content">
      <main id="steps" class="steps" tabindex="-1">
        <StepSection
          v-for="(step, index) in STEPS"
          :key="step.name"
          :id="`step-${step.name}`"
          :data-step="step.name"
          :number="index + 1"
          :title="step.title"
          :state="stepStates[step.name]"
          :locked-hint="step.lockedHint"
          :is-busy="progressStep === step.name"
        >
          <StepProgress
            v-if="step.name === 'brief' && pendingAction === 'open'"
            :text="progressText"
          />
          <BriefStep
            v-else-if="step.name === 'brief'"
            v-model="draftBrief"
            :submitted-brief="campaign?.brief ?? null"
            :is-editing="isEditingBrief"
            :can-edit="isBeforeApproval"
            :is-busy="isBusy"
            :progress-text="progressStep === 'brief' ? progressText : null"
            @submit="submitBrief"
            @edit="editBrief"
            :error-id="briefErrorId"
            @cancel="cancelEditing"
          />
          <template v-else-if="shownCampaign !== null">
            <AudienceStep
              v-if="step.name === 'audience'"
              :campaign="shownCampaign"
              :can-regenerate="isBeforeApproval"
              :is-busy="isBusy"
              :progress-text="progressStep === 'audience' ? progressText : null"
              @generate="actions.generateSegment"
            />
            <ContentStep
              v-else-if="step.name === 'content'"
              :content="shownCampaign.content"
              :can-generate="isBeforeApproval"
              :is-busy="isBusy"
              :progress-text="progressStep === 'content' ? progressText : null"
              @generate="actions.generateContent"
            />
            <ApprovalStep
              v-else-if="step.name === 'approval'"
              :campaign="shownCampaign"
              :is-busy="isBusy"
              :progress-text="progressStep === 'approval' ? progressText : null"
              @approve="actions.approve"
            />
            <DeliveryStep
              v-else
              :campaign="shownCampaign"
              :is-busy="isBusy"
              @restart="startNewCampaign('')"
            />
          </template>
          <ErrorNotice
            v-if="shownFailure !== null && shownFailure.step === step.name"
            :id="`${step.name}-error`"
            :failure="shownFailure.current"
            :is-busy="isBusy"
            @resolve="resolveFailure"
          />
        </StepSection>
      </main>

      <CampaignSummary
        :campaign="shownCampaign"
        :done-steps="doneSteps"
        :total-steps="STEPS.length"
      />
    </div>

    <ToastStack :toasts="toasts" />
    <p class="sr-only" aria-live="polite">{{ announcement }}</p>
  </div>
</template>

<style scoped>
.panel {
  --panel-space: 32px;
  --panel-gutter: max(
    var(--panel-space),
    env(safe-area-inset-left),
    env(safe-area-inset-right)
  );

  display: grid;
  grid-template-rows: auto 1fr;
  grid-template-columns: 264px minmax(0, 1fr);
  min-height: 100dvh;
}

.skip {
  position: fixed;
  top: calc(8px + env(safe-area-inset-top));
  left: calc(8px + env(safe-area-inset-left));
  z-index: 30;
  padding: 12px 20px;
  border-radius: 999px;
  background: var(--brand-ink);
  color: var(--brand-canvas);
  font-weight: 600;
  transform: translateY(calc(-200% - env(safe-area-inset-top)));
}

.skip:focus-visible {
  transform: none;
}

.sidebar {
  grid-row: 1 / -1;
  background: var(--brand-ink);
}

.sidebar > * {
  position: sticky;
  top: 0;
  max-height: 100dvh;
  overflow-y: auto;
}

.topbar {
  position: sticky;
  top: 0;
  z-index: 10;
  grid-column: 2;
  display: flex;
  gap: 12px;
  align-items: center;
  min-height: var(--panel-header-height);
  padding: calc(8px + env(safe-area-inset-top)) var(--panel-gutter) 8px;
  border-bottom: 1px solid var(--brand-line);
  background: var(--brand-surface);
}

h1 {
  font-size: 1.125rem;
  font-weight: 600;
  line-height: 1.2;
  letter-spacing: -0.01em;
}

.brand {
  display: flex;
  flex: 1;
  gap: 8px;
  align-items: center;
  min-width: 0;
}

.title {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
  align-items: center;
  min-width: 0;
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

/* As wide as the chip; the touch target stays 44px high. */
.mock-chip :deep(.trigger) {
  width: auto;
  margin: -12px 0;
  border-radius: 12px;
}

.mock-chip :deep(.trigger:focus-visible) {
  outline-offset: -10px;
}

.new-campaign {
  flex: none;
}

.mode__dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--panel-field-line);
}

.content {
  grid-column: 2;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 300px;
  gap: 24px;
  align-items: start;
  justify-self: center;
  width: 100%;
  max-width: 1300px;
  padding: 32px var(--panel-gutter) calc(64px + env(safe-area-inset-bottom));
}

.steps {
  display: grid;
  gap: 16px;
  min-width: 0;
}

.steps:focus-visible {
  outline-offset: 8px;
}

.content > :only-child {
  grid-column: 1 / -1;
}

.content > :nth-child(2) {
  position: sticky;
  top: calc(var(--panel-header-height) + 32px);
}

@media (max-width: 1279px) {
  .content {
    grid-template-columns: minmax(0, 1fr);
  }

  .content > :nth-child(2) {
    position: static;
  }
}

@media (max-width: 1023px) {
  .panel {
    --panel-space: 24px;

    grid-template-columns: minmax(0, 1fr);
  }

  .sidebar {
    display: none;
  }

  .topbar,
  .content {
    grid-column: 1;
  }

  .topbar {
    padding-left: max(12px, env(safe-area-inset-left));
  }

  .content {
    padding-top: 24px;
  }
}

@media (max-width: 639px) {
  .panel {
    --panel-space: 16px;
  }

  h1 {
    font-size: 1rem;
  }

  .topbar {
    gap: 8px;
  }

  .new-campaign {
    width: 44px;
    padding: 0;
  }

  .new-campaign__text {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .mark {
    width: 32px;
    height: 32px;
    border-radius: 10px;
  }

  .content {
    padding-top: 16px;
    padding-bottom: calc(48px + env(safe-area-inset-bottom));
  }
}
</style>
