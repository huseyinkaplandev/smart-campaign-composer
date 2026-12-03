import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, TransportError } from './contract';
import { createHttpApi } from './http-api';

const segment = {
  campaign_id: 5,
  status: 'audience_ready',
  rule: { all: [] },
  unsupported_criteria: ['x'],
  matched: 3,
  sms_eligible: 2,
  email_eligible: 1,
};

const messages = {
  sms: { body: 'sms' },
  email: { subject: 'subject', preheader: 'preheader', body: 'body' },
};

const content = { campaign_id: 5, status: 'content_ready', ...messages };

const channel = { total: 3, queued: 1, sent: 1, failed: 1 };

const campaign = {
  id: 5,
  brief: 'kitle',
  status: 'sending',
  rule: { all: [] },
  unsupported_criteria: [],
  matched: 3,
  sms_eligible: 2,
  email_eligible: 1,
  content: messages,
  delivery: { sms: channel, email: channel },
};

const fetchMock = vi.fn<typeof fetch>();

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('HTTP API', () => {
  it('sends the brief as JSON and returns the response', async () => {
    fetchMock.mockResolvedValue(jsonResponse(201, { id: 5, status: 'draft' }));
    await expect(createHttpApi().createCampaign('kitle')).resolves.toEqual({
      id: 5,
      status: 'draft',
    });
    const [path, options] = fetchMock.mock.calls[0]!;
    expect(path).toBe('/api/campaigns');
    expect(options?.method).toBe('POST');
    expect(options?.body).toBe('{"brief":"kitle"}');
    expect(options?.headers).toEqual({ 'Content-Type': 'application/json' });
  });

  it.each([
    ['generateSegment', 'POST', '/api/campaigns/5/segment', segment],
    ['generateContent', 'POST', '/api/campaigns/5/content', content],
    ['approveCampaign', 'POST', '/api/campaigns/5/approve', { campaign_id: 5, status: 'sending' }],
    ['getCampaign', 'GET', '/api/campaigns/5', campaign],
  ] as const)(
    '%s calls %s %s without a body and returns the response',
    async (method, httpMethod, expectedPath, body) => {
      fetchMock.mockResolvedValue(jsonResponse(200, body));
      await expect(createHttpApi()[method](5)).resolves.toEqual(body);
      const [path, options] = fetchMock.mock.calls[0]!;
      expect(path).toBe(expectedPath);
      expect(options?.method).toBe(httpMethod);
      expect(options?.body).toBeUndefined();
    }
  );

  it('reads the mode and reports an unknown one as an unexpected response', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { llm_mode: 'mock' }));
    await expect(createHttpApi().getMode()).resolves.toEqual({ llm_mode: 'mock' });
    expect(fetchMock.mock.calls[0]![0]).toBe('/api/mode');
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { llm_mode: 'other' }));
    await expect(createHttpApi().getMode()).rejects.toEqual(
      new TransportError('unexpected_response')
    );
  });

  it('reads the recent campaigns and rejects a list that drifts from the contract', async () => {
    const recent = {
      id: 5,
      brief_start: 'kitle',
      status: 'sending',
      created_at: '2026-12-03T10:00:00Z',
      delivery: { sms: channel, email: channel },
    };
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { campaigns: [recent] }));
    await expect(createHttpApi().listRecentCampaigns()).resolves.toEqual({ campaigns: [recent] });
    expect(fetchMock.mock.calls[0]![0]).toBe('/api/campaigns/recent');
    for (const body of [
      { campaigns: null },
      { campaigns: [{ ...recent, status: 'cancelled' }] },
      { campaigns: [{ ...recent, delivery: { sms: channel } }] },
    ]) {
      fetchMock.mockResolvedValueOnce(jsonResponse(200, body));
      await expect(createHttpApi().listRecentCampaigns()).rejects.toEqual(
        new TransportError('unexpected_response')
      );
    }
  });

  it.each([
    ['null', 'getCampaign', null],
    ['an empty object', 'generateSegment', {}],
    ['a rule that is not an object', 'generateSegment', { ...segment, rule: 'rule' }],
    ['a missing count', 'generateSegment', { ...segment, matched: null }],
    ['a missing preheader', 'generateContent', { ...content, email: { subject: '', body: '' } }],
    ['another status', 'approveCampaign', { campaign_id: 5, status: 'draft' }],
    ['an unknown status', 'getCampaign', { ...campaign, status: 'cancelled' }],
    ['a half delivery', 'getCampaign', { ...campaign, delivery: { sms: channel } }],
  ] as const)('reports a success with %s as an unexpected response', async (_name, method, body) => {
    fetchMock.mockResolvedValue(jsonResponse(200, body));
    await expect(createHttpApi()[method](5)).rejects.toEqual(
      new TransportError('unexpected_response')
    );
  });

  it.each([
    { error: 'content_invalid', errors: null },
    { error: 'segment_invalid', errors: [{ path: '$' }] },
    { error: 'brief_needs_criteria', reason: 'everyone', unsupported_criteria: 'x' },
    { error: 'recipient_overflow' },
  ])('reports the malformed error %o as an unexpected response', async (body) => {
    fetchMock.mockResolvedValue(jsonResponse(422, body));
    await expect(createHttpApi().generateContent(5)).rejects.toEqual(
      new TransportError('unexpected_response')
    );
  });

  it('turns a contract error into ApiError with its extra fields', async () => {
    const body = { error: 'recipient_overflow', overflow_count: 3 };
    fetchMock.mockResolvedValue(jsonResponse(422, body));
    const error = await createHttpApi()
      .approveCampaign(5)
      .catch((reason: unknown) => reason);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ status: 422, body });
  });

  it.each([
    ['an HTML error page', new Response('<html>', { status: 502 })],
    ['a success without JSON', new Response('', { status: 200 })],
    ['an error without a code', new Response('{}', { status: 500 })],
  ])('reports %s as an unexpected response', async (_name, response) => {
    fetchMock.mockResolvedValue(response);
    await expect(createHttpApi().getCampaign(5)).rejects.toEqual(
      new TransportError('unexpected_response')
    );
  });

  it('reports a body the proxy rejects as an invalid body', async () => {
    fetchMock.mockResolvedValue(new Response('<html>', { status: 413 }));
    const error = await createHttpApi()
      .createCampaign('kitle')
      .catch((reason: unknown) => reason);
    expect(error).toMatchObject({ status: 413, body: { error: 'invalid_body' } });
  });

  it('reports a connection failure', async () => {
    fetchMock.mockRejectedValue(new TypeError('failed to fetch'));
    await expect(createHttpApi().getCampaign(5)).rejects.toEqual(new TransportError('network'));
  });

  it('aborts a request after 90 seconds, not before', async () => {
    vi.useFakeTimers();
    fetchMock.mockImplementation(
      (_path, options) =>
        new Promise((_resolve, reject) => {
          options?.signal?.addEventListener('abort', () => reject(new DOMException('', 'AbortError')));
        })
    );
    const settled = vi.fn();
    void createHttpApi().generateContent(5).catch(settled);
    await vi.advanceTimersByTimeAsync(89_999);
    expect(settled).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(settled).toHaveBeenCalledWith(new TransportError('timeout'));
  });
});
