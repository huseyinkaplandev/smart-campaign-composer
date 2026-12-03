import { describe, expect, it } from 'vitest';
import { ApiError } from './contract';
import type { ApiErrorBody } from './contract';
import { createMockApi } from './mock-api';

function setup(startTime = 0) {
  let time = startTime;
  const api = createMockApi({ latencyMs: 0, now: () => time });
  return {
    api,
    advance: (milliseconds: number) => {
      time += milliseconds;
    },
  };
}

async function rejection(promise: Promise<unknown>): Promise<{ status: number; body: ApiErrorBody }> {
  const error = await promise.then(
    () => undefined,
    (reason: unknown) => reason
  );
  if (!(error instanceof ApiError)) {
    throw new Error(`expected ApiError, got ${String(error)}`);
  }
  return { status: error.status, body: error.body };
}

async function approvedCampaign(brief = 'kitle') {
  const context = setup();
  const { id } = await context.api.createCampaign(brief);
  await context.api.generateSegment(id);
  await context.api.generateContent(id);
  await context.api.approveCampaign(id);
  return { ...context, id };
}

describe('mock API', () => {
  it('creates a draft campaign without rule, content or delivery', async () => {
    const { api } = setup();
    const created = await api.createCampaign('kitle');
    expect(created).toEqual({ id: 1, status: 'draft' });
    expect(await api.getCampaign(1)).toEqual({
      id: 1,
      brief: 'kitle',
      status: 'draft',
      rule: null,
      unsupported_criteria: [],
      matched: null,
      sms_eligible: null,
      email_eligible: null,
      content: null,
      delivery: null,
    });
  });

  it('rejects an empty brief and one over 2000 characters', async () => {
    const { api } = setup();
    expect(await rejection(api.createCampaign('  '))).toEqual({
      status: 422,
      body: { error: 'brief_empty' },
    });
    expect(await rejection(api.createCampaign('a'.repeat(2001)))).toEqual({
      status: 422,
      body: { error: 'brief_too_long' },
    });
    await expect(api.createCampaign('a'.repeat(2000))).resolves.toBeDefined();
  });

  it('answers 404 for an unknown campaign', async () => {
    const { api } = setup();
    const expected = { status: 404, body: { error: 'campaign_not_found' } };
    expect(await rejection(api.getCampaign(7))).toEqual(expected);
    expect(await rejection(api.generateSegment(7))).toEqual(expected);
    expect(await rejection(api.generateContent(7))).toEqual(expected);
    expect(await rejection(api.approveCampaign(7))).toEqual(expected);
  });

  it('clears the content when the segment is generated again', async () => {
    const { api } = setup();
    const { id } = await api.createCampaign('kitle');
    await api.generateSegment(id);
    await api.generateContent(id);
    const segment = await api.generateSegment(id);
    expect(segment.status).toBe('audience_ready');
    const campaign = await api.getCampaign(id);
    expect(campaign.status).toBe('audience_ready');
    expect(campaign.content).toBeNull();
  });

  it('answers 409 for a step that its status does not allow', async () => {
    const { api } = setup();
    const { id } = await api.createCampaign('kitle');
    const conflict = { status: 409, body: { error: 'campaign_status_conflict' } };
    expect(await rejection(api.generateContent(id))).toEqual(conflict);
    expect(await rejection(api.approveCampaign(id))).toEqual(conflict);

    const approved = await approvedCampaign();
    expect(await rejection(approved.api.approveCampaign(approved.id))).toEqual(conflict);
    expect(await rejection(approved.api.generateSegment(approved.id))).toEqual(conflict);
    expect(await rejection(approved.api.generateContent(approved.id))).toEqual(conflict);
  });

  it('moves the delivery counts and completes when the queue is empty', async () => {
    const { api, id, advance } = await approvedCampaign();
    const started = await api.getCampaign(id);
    expect(started.status).toBe('sending');
    expect(started.delivery?.sms.queued).toBe(started.sms_eligible);

    advance(2000);
    const running = await api.getCampaign(id);
    expect(running.status).toBe('sending');
    for (const channel of [running.delivery!.sms, running.delivery!.email]) {
      expect(channel.sent).toBeGreaterThan(0);
      expect(channel.queued + channel.sent + channel.failed).toBe(channel.total);
    }

    advance(60_000);
    const finished = await api.getCampaign(id);
    expect(finished.status).toBe('completed');
    expect(finished.delivery?.sms.queued).toBe(0);
    expect(finished.delivery?.email.queued).toBe(0);
  });

  it('fails the campaign when no message is sent', async () => {
    const { api, id, advance } = await approvedCampaign('kitle #delivery:failed');
    advance(60_000);
    const campaign = await api.getCampaign(id);
    expect(campaign.status).toBe('failed');
    expect(campaign.delivery?.sms.sent).toBe(0);
  });

  it('rejects approval of an empty audience', async () => {
    const { api } = setup();
    const { id } = await api.createCampaign('kitle #audience:empty');
    await api.generateSegment(id);
    await api.generateContent(id);
    expect(await rejection(api.approveCampaign(id))).toEqual({
      status: 422,
      body: { error: 'audience_empty' },
    });
    expect((await api.getCampaign(id)).status).toBe('content_ready');
  });

  it.each([
    ['too_vague', 422, 'brief_needs_criteria'],
    ['everyone', 422, 'brief_needs_criteria'],
    ['segment_invalid', 422, 'segment_invalid'],
    ['llm_refusal', 502, 'llm_refusal'],
    ['timeout', 504, 'timeout'],
    ['internal_error', 500, 'internal_error'],
  ])('forces %s on the segment step without changing the status', async (marker, status, code) => {
    const { api } = setup();
    const { id } = await api.createCampaign(`kitle #segment:${marker}`);
    const error = await rejection(api.generateSegment(id));
    expect(error.status).toBe(status);
    expect(error.body.error).toBe(code);
    expect((await api.getCampaign(id)).status).toBe('draft');
  });

  it('forces content and approval errors', async () => {
    const { api } = setup();
    const { id } = await api.createCampaign('kitle #content:content_invalid');
    await api.generateSegment(id);
    expect((await rejection(api.generateContent(id))).body.error).toBe('content_invalid');

    const overflow = await api.createCampaign('kitle #approve:recipient_overflow');
    await api.generateSegment(overflow.id);
    await api.generateContent(overflow.id);
    expect(await rejection(api.approveCampaign(overflow.id))).toEqual({
      status: 422,
      body: { error: 'recipient_overflow', overflow_count: 12 },
    });
  });

  it('lists the newest campaigns first, with a short brief and the message counts', async () => {
    const { api, id, advance } = await approvedCampaign(`  uzun\n${'ş'.repeat(80)}`);
    advance(60_000);
    const second = await api.createCampaign('ikinci');
    const { campaigns } = await api.listRecentCampaigns();
    expect(campaigns.map((campaign) => campaign.id)).toEqual([second.id, id]);
    expect(campaigns[0]).toMatchObject({ brief_start: 'ikinci', status: 'draft', delivery: null });
    expect(campaigns[1]).toMatchObject({
      brief_start: `uzun ${'ş'.repeat(75)}…`,
      status: 'completed',
      delivery: (await api.getCampaign(id)).delivery,
    });
  });
});
