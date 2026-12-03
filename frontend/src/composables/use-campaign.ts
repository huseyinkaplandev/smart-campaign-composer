import { onScopeDispose, ref, shallowReadonly, shallowRef } from 'vue';
import { POLL_INTERVAL_MS } from '../api/contract';
import type { Campaign, CampaignApi } from '../api/contract';
import { describeFailure } from '../failure';
import type { Failure } from '../failure';

export type CampaignAction = 'open' | 'create' | 'segment' | 'content' | 'approve';

export interface ActionFailure extends Failure {
  action: CampaignAction | 'poll';
}

export function useCampaign(api: CampaignApi) {
  const campaign = shallowRef<Campaign | null>(null);
  const pendingAction = ref<CampaignAction | null>(null);
  const failure = shallowRef<ActionFailure | null>(null);

  // Raised on reset and unmount, so late responses of an abandoned campaign
  // are dropped.
  let session = 0;
  let pollTimer: ReturnType<typeof setTimeout> | undefined;

  function stopPolling() {
    clearTimeout(pollTimer);
    pollTimer = undefined;
  }

  async function poll(campaignId: number) {
    const startedIn = session;
    try {
      const latest = await api.getCampaign(campaignId);
      if (startedIn !== session) {
        return;
      }
      campaign.value = latest;
      if (failure.value?.action === 'poll') {
        failure.value = null;
      }
    } catch (error) {
      if (startedIn !== session) {
        return;
      }
      const described = describeFailure(error);
      if (described.kind === 'conflict') {
        failure.value = { ...described, action: 'poll' };
        return;
      }
      failure.value = {
        ...described,
        action: 'poll',
        title: 'Durum alınamadı, yeniden deneniyor',
        resolution: 'none',
      };
    }
    if (campaign.value?.status === 'sending') {
      pollTimer = setTimeout(() => void poll(campaignId), POLL_INTERVAL_MS);
    }
  }

  function startPolling(campaignId: number) {
    stopPolling();
    void poll(campaignId);
  }

  // Reads the campaign again when the server may know something the page does
  // not. The original failure stays visible if this read fails too.
  async function resync(campaignId: number) {
    const startedIn = session;
    let latest: Campaign;
    try {
      latest = await api.getCampaign(campaignId);
    } catch {
      return;
    }
    if (startedIn !== session) {
      return;
    }
    campaign.value = latest;
    const isUnknownApprove =
      failure.value?.action === 'approve' && failure.value.isOutcomeUnknown;
    if (isUnknownApprove && latest.status !== 'content_ready') {
      failure.value = null;
    }
    if (latest.status === 'sending') {
      startPolling(campaignId);
    }
  }

  async function run<Result>(
    action: CampaignAction,
    request: () => Promise<Result>,
    apply: (result: Result) => void
  ) {
    if (pendingAction.value !== null) {
      return;
    }
    const startedIn = session;
    pendingAction.value = action;
    failure.value = null;
    try {
      const result = await request();
      if (startedIn === session) {
        apply(result);
      }
    } catch (error) {
      if (startedIn !== session) {
        return;
      }
      const described = { ...describeFailure(error), action };
      failure.value = described;
      const isStale = described.isOutcomeUnknown || described.code === 'campaign_status_conflict';
      if (isStale && action !== 'create' && campaign.value !== null) {
        await resync(campaign.value.id);
      }
    } finally {
      if (startedIn === session) {
        pendingAction.value = null;
      }
    }
  }

  // Replaces whatever is on the page with a campaign of the server.
  function open(campaignId: number) {
    reset();
    return run(
      'open',
      () => api.getCampaign(campaignId),
      (opened) => {
        campaign.value = opened;
        if (opened.status === 'sending') {
          startPolling(campaignId);
        }
      }
    );
  }

  function generateSegment() {
    const current = campaign.value;
    if (current === null) {
      return Promise.resolve();
    }
    return run(
      'segment',
      () => api.generateSegment(current.id),
      (segment) => {
        campaign.value = {
          ...current,
          status: segment.status,
          rule: segment.rule,
          unsupported_criteria: segment.unsupported_criteria,
          matched: segment.matched,
          sms_eligible: segment.sms_eligible,
          email_eligible: segment.email_eligible,
          content: null,
        };
      }
    );
  }

  // The contract has no endpoint that changes a brief, so every submitted
  // brief is a new campaign. The previous one stays on the page until the new
  // one exists.
  async function submitBrief(brief: string) {
    let isCreated = false;
    await run(
      'create',
      () => api.createCampaign(brief),
      (created) => {
        isCreated = true;
        campaign.value = {
          id: created.id,
          brief,
          status: created.status,
          rule: null,
          unsupported_criteria: [],
          matched: null,
          sms_eligible: null,
          email_eligible: null,
          content: null,
          delivery: null,
        };
      }
    );
    if (isCreated) {
      await generateSegment();
    }
  }

  function generateContent() {
    const current = campaign.value;
    if (current === null) {
      return Promise.resolve();
    }
    return run(
      'content',
      () => api.generateContent(current.id),
      (content) => {
        campaign.value = {
          ...current,
          status: content.status,
          content: { sms: content.sms, email: content.email },
        };
      }
    );
  }

  function approve() {
    const current = campaign.value;
    if (current === null) {
      return Promise.resolve();
    }
    return run(
      'approve',
      () => api.approveCampaign(current.id),
      (approved) => {
        campaign.value = { ...current, status: approved.status };
        startPolling(current.id);
      }
    );
  }

  function reset() {
    session += 1;
    stopPolling();
    campaign.value = null;
    pendingAction.value = null;
    failure.value = null;
  }

  onScopeDispose(reset);

  return {
    campaign: shallowReadonly(campaign),
    pendingAction: shallowReadonly(pendingAction),
    failure: shallowReadonly(failure),
    open,
    submitBrief,
    generateSegment,
    generateContent,
    approve,
    reset,
  };
}
