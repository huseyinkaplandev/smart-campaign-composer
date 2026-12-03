import { flushPromises } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { effectScope } from 'vue';
import type { EffectScope } from 'vue';
import { TransportError } from '../api/contract';
import type { Campaign, CampaignApi, ContentResponse, SegmentResponse } from '../api/contract';
import { useCampaign } from './use-campaign';

const segment: SegmentResponse = {
  campaign_id: 1,
  status: 'audience_ready',
  rule: { all: [] },
  unsupported_criteria: [],
  matched: 3,
  sms_eligible: 2,
  email_eligible: 1,
};

const content: ContentResponse = {
  campaign_id: 1,
  status: 'content_ready',
  sms: { body: 'sms' },
  email: { subject: 'subject', preheader: 'preheader', body: 'body' },
};

const sending: Campaign = {
  id: 1,
  brief: 'kitle',
  status: 'sending',
  rule: segment.rule,
  unsupported_criteria: [],
  matched: 3,
  sms_eligible: 2,
  email_eligible: 1,
  content: { sms: content.sms, email: content.email },
  delivery: null,
};

function deferred<Value>() {
  let resolve!: (value: Value) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<Value>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function createStubApi() {
  return {
    getMode: vi.fn<CampaignApi['getMode']>(async () => ({ llm_mode: 'claude' })),
    createCampaign: vi.fn<CampaignApi['createCampaign']>(async () => ({ id: 1, status: 'draft' })),
    generateSegment: vi.fn<CampaignApi['generateSegment']>(async () => segment),
    generateContent: vi.fn<CampaignApi['generateContent']>(async () => content),
    approveCampaign: vi.fn<CampaignApi['approveCampaign']>(async () => ({
      campaign_id: 1,
      status: 'sending',
    })),
    getCampaign: vi.fn<CampaignApi['getCampaign']>(async () => sending),
    listRecentCampaigns: vi.fn<CampaignApi['listRecentCampaigns']>(async () => ({
      campaigns: [],
    })),
  };
}

let api: ReturnType<typeof createStubApi>;
let scope: EffectScope;
let flow: ReturnType<typeof useCampaign>;

beforeEach(() => {
  vi.useFakeTimers();
  api = createStubApi();
  scope = effectScope();
  flow = scope.run(() => useCampaign(api))!;
});

afterEach(() => {
  scope.stop();
  vi.useRealTimers();
});

async function reachContent() {
  await flow.submitBrief('kitle');
  await flow.generateContent();
}

describe('double submission', () => {
  it('sends one approval for two calls in a row', async () => {
    await reachContent();
    const approval = deferred<{ campaign_id: number; status: 'sending' }>();
    api.approveCampaign.mockReturnValue(approval.promise);
    const first = flow.approve();
    const second = flow.approve();
    expect(api.approveCampaign).toHaveBeenCalledTimes(1);
    approval.resolve({ campaign_id: 1, status: 'sending' });
    await Promise.all([first, second]);
    expect(api.approveCampaign).toHaveBeenCalledTimes(1);
    expect(flow.campaign.value?.status).toBe('sending');
  });

  it('starts no other action while one runs', async () => {
    await reachContent();
    api.generateContent.mockReturnValue(new Promise(() => {}));
    void flow.generateContent();
    await flow.approve();
    await flow.generateSegment();
    expect(api.approveCampaign).not.toHaveBeenCalled();
    expect(api.generateSegment).toHaveBeenCalledTimes(1);
    expect(flow.pendingAction.value).toBe('content');
  });

  it('creates one campaign for a brief submitted twice', async () => {
    await Promise.all([flow.submitBrief('kitle'), flow.submitBrief('kitle')]);
    expect(api.createCampaign).toHaveBeenCalledTimes(1);
    expect(api.generateSegment).toHaveBeenCalledTimes(1);
  });
});

describe('late responses', () => {
  it('drops a success that arrives after reset', async () => {
    await flow.submitBrief('kitle');
    const late = deferred<ContentResponse>();
    api.generateContent.mockReturnValue(late.promise);
    void flow.generateContent();
    flow.reset();
    late.resolve(content);
    await flushPromises();
    expect(flow.campaign.value).toBeNull();
    expect(flow.pendingAction.value).toBeNull();
  });

  it('drops a failure that arrives after reset', async () => {
    await flow.submitBrief('kitle');
    const late = deferred<ContentResponse>();
    api.generateContent.mockReturnValue(late.promise);
    void flow.generateContent();
    flow.reset();
    late.reject(new TransportError('network'));
    await flushPromises();
    expect(flow.failure.value).toBeNull();
    expect(api.getCampaign).not.toHaveBeenCalled();
  });

  it('does not unlock the next request when an abandoned one ends', async () => {
    await flow.submitBrief('kitle');
    const late = deferred<ContentResponse>();
    api.generateContent.mockReturnValue(late.promise);
    void flow.generateContent();
    flow.reset();
    api.createCampaign.mockReturnValue(new Promise(() => {}));
    void flow.submitBrief('yeni');
    late.resolve(content);
    await flushPromises();
    expect(flow.pendingAction.value).toBe('create');
  });

  it('does not generate a segment for a campaign created after reset', async () => {
    const late = deferred<{ id: number; status: 'draft' }>();
    api.createCampaign.mockReturnValue(late.promise);
    void flow.submitBrief('kitle');
    flow.reset();
    late.resolve({ id: 1, status: 'draft' });
    await flushPromises();
    expect(flow.campaign.value).toBeNull();
    expect(api.generateSegment).not.toHaveBeenCalled();
  });

  it('drops a poll result that arrives after reset and stops polling', async () => {
    await reachContent();
    const late = deferred<Campaign>();
    api.getCampaign.mockReturnValue(late.promise);
    await flow.approve();
    flow.reset();
    late.resolve(sending);
    await flushPromises();
    expect(flow.campaign.value).toBeNull();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
  });

  it('drops a poll failure that arrives after the page is closed', async () => {
    await reachContent();
    const late = deferred<Campaign>();
    api.getCampaign.mockReturnValue(late.promise);
    await flow.approve();
    scope.stop();
    late.reject(new TransportError('network'));
    await flushPromises();
    expect(flow.failure.value).toBeNull();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
  });

  it('drops a resync that arrives after reset', async () => {
    await reachContent();
    const late = deferred<Campaign>();
    api.approveCampaign.mockRejectedValue(new TransportError('timeout'));
    api.getCampaign.mockReturnValue(late.promise);
    void flow.approve();
    await flushPromises();
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
    flow.reset();
    late.resolve(sending);
    await flushPromises();
    expect(flow.campaign.value).toBeNull();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.getCampaign).toHaveBeenCalledTimes(1);
  });
});
