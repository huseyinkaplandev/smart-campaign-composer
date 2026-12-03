import { ApiError, TransportError } from './contract';
import type { CampaignApi } from './contract';
import {
  isApproveResponse,
  isCampaign,
  isContentResponse,
  isCreateCampaignResponse,
  isErrorBody,
  isModeResponse,
  isRecentCampaignsResponse,
  isSegmentResponse,
} from './response-guards';

export const REQUEST_TIMEOUT_MS = 90_000;

async function request<Result>(
  method: 'GET' | 'POST',
  path: string,
  isResult: (value: unknown) => value is Result,
  body?: unknown
) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  try {
    const response = await fetch(path, {
      method,
      signal: controller.signal,
      ...(body !== undefined && {
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      }),
    });
    // The proxy rejects a very large body itself, with an HTML page.
    if (response.status === 413) {
      throw new ApiError(response.status, { error: 'invalid_body' });
    }
    const text = await response.text();
    const parsed = parseJson(text);
    if (response.ok && isResult(parsed)) {
      return parsed;
    }
    if (!response.ok && isErrorBody(parsed)) {
      throw new ApiError(response.status, parsed);
    }
    throw new TransportError('unexpected_response');
  } catch (error) {
    if (error instanceof ApiError || error instanceof TransportError) {
      throw error;
    }
    throw new TransportError(controller.signal.aborted ? 'timeout' : 'network');
  } finally {
    clearTimeout(timer);
  }
}

function parseJson(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

export function createHttpApi(): CampaignApi {
  return {
    getMode: () => request('GET', '/api/mode', isModeResponse),
    createCampaign: (brief) =>
      request('POST', '/api/campaigns', isCreateCampaignResponse, { brief }),
    generateSegment: (campaignId) =>
      request('POST', `/api/campaigns/${campaignId}/segment`, isSegmentResponse),
    generateContent: (campaignId) =>
      request('POST', `/api/campaigns/${campaignId}/content`, isContentResponse),
    approveCampaign: (campaignId) =>
      request('POST', `/api/campaigns/${campaignId}/approve`, isApproveResponse),
    getCampaign: (campaignId) => request('GET', `/api/campaigns/${campaignId}`, isCampaign),
    listRecentCampaigns: () =>
      request('GET', '/api/campaigns/recent', isRecentCampaignsResponse),
  };
}
