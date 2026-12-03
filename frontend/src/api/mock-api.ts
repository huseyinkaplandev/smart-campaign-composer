import {
  ApiError,
  BRIEF_MAX_CHARACTERS,
  BRIEF_START_CHARACTERS,
  RECENT_CAMPAIGN_LIMIT,
} from './contract';
import type {
  ApiErrorBody,
  Campaign,
  CampaignApi,
  CampaignContent,
  CampaignDelivery,
  CampaignStatus,
  ChannelDelivery,
  PlainErrorCode,
  SegmentRule,
} from './contract';

// In-memory stand-in for the backend, following docs/api-contract.md.
//
// A marker in the brief forces an error: `#<step>:<code>`, for example
// `#create:brief_invalid`, `#segment:too_vague`, `#segment:everyone`,
// `#segment:llm_refusal`, `#content:content_invalid`,
// `#approve:recipient_overflow`. `#audience:empty` makes the audience empty
// and `#delivery:failed` makes every message fail.

interface MockOptions {
  latencyMs?: number;
  now?: () => number;
}

interface StoredCampaign {
  id: number;
  brief: string;
  status: CampaignStatus;
  rule: SegmentRule | null;
  unsupportedCriteria: string[];
  matched: number | null;
  smsEligible: number | null;
  emailEligible: number | null;
  content: CampaignContent | null;
  createdAt: number;
  approvedAt: number | null;
}

type Step = 'create' | 'segment' | 'content' | 'approve' | 'get';

const MESSAGES_PER_SECOND = 95;

const PLAIN_ERROR_STATUS: Record<PlainErrorCode, number> = {
  invalid_body: 400,
  unknown_mock_scenario: 400,
  campaign_not_found: 404,
  campaign_status_conflict: 409,
  brief_empty: 422,
  brief_too_long: 422,
  brief_invalid: 422,
  audience_empty: 422,
  internal_error: 500,
  llm_refusal: 502,
  llm_max_tokens: 502,
  llm_unavailable: 502,
  timeout: 504,
};

const SAMPLE_RULE: SegmentRule = {
  all: [
    { attribute: 'city', op: 'in', values: ['İstanbul', 'Ankara'] },
    {
      event: 'add_to_cart',
      op: 'occurred_without_later',
      later_event: 'purchase',
      within_days: 30,
    },
  ],
};

const SAMPLE_CONTENT: CampaignContent = {
  sms: {
    body: 'Merhaba {{first_name}}, sepetinizdeki ürünler sizi bekliyor. Bu haftaya özel ücretsiz kargo ile tamamlayın.',
  },
  email: {
    subject: '{{first_name}}, sepetinizdeki ürünler sizi bekliyor',
    preheader: 'Bu haftaya özel ücretsiz kargo',
    body: 'Merhaba {{first_name}},\n\nSepetinize eklediğiniz ürünler hâlâ sizi bekliyor. Alışverişinizi bu hafta tamamlayın, kargo bizden olsun.\n\nİyi alışverişler',
  },
};

const DETAILED_ERRORS: Record<string, { status: number; body: ApiErrorBody }> = {
  too_vague: {
    status: 422,
    body: { error: 'brief_needs_criteria', reason: 'too_vague', unsupported_criteria: [] },
  },
  everyone: {
    status: 422,
    body: {
      error: 'brief_needs_criteria',
      reason: 'everyone',
      unsupported_criteria: ['en sadık müşteriler'],
    },
  },
  segment_invalid: {
    status: 422,
    body: {
      error: 'segment_invalid',
      errors: [{ path: '$.all[0].value', code: 'unknown_city', message: 'city is not in the list' }],
    },
  },
  content_invalid: {
    status: 422,
    body: {
      error: 'content_invalid',
      errors: [{ path: '$.sms.body', code: 'too_long', message: 'SMS is 172 of 160 characters' }],
    },
  },
  recipient_overflow: {
    status: 422,
    body: { error: 'recipient_overflow', overflow_count: 12 },
  },
};

function plainError(code: PlainErrorCode) {
  return new ApiError(PLAIN_ERROR_STATUS[code], { error: code });
}

function throwForcedError(step: Step, brief: string) {
  const code = new RegExp(`#${step}:([a-z_]+)`).exec(brief)?.[1];
  if (code === undefined) {
    return;
  }
  const detailed = DETAILED_ERRORS[code];
  if (detailed !== undefined) {
    throw new ApiError(detailed.status, detailed.body);
  }
  if (code in PLAIN_ERROR_STATUS) {
    throw plainError(code as PlainErrorCode);
  }
  throw new Error(`unknown mock marker #${step}:${code}`);
}

function requireStatus(campaign: StoredCampaign, allowed: CampaignStatus[]) {
  if (!allowed.includes(campaign.status)) {
    throw plainError('campaign_status_conflict');
  }
}

function briefStart(brief: string) {
  const characters = [...brief.trim().replace(/\s+/g, ' ')];
  const start = characters.slice(0, BRIEF_START_CHARACTERS).join('');
  return characters.length > BRIEF_START_CHARACTERS ? `${start.trimEnd()}…` : start;
}

function channelProgress(total: number, elapsedMs: number, allFail: boolean): ChannelDelivery {
  const processed = Math.min(total, Math.floor((elapsedMs / 1000) * MESSAGES_PER_SECOND));
  const failed = allFail ? processed : Math.floor(processed / 50);
  return { total, queued: total - processed, sent: processed - failed, failed };
}

export function createMockApi({ latencyMs = 900, now = Date.now }: MockOptions = {}): CampaignApi {
  const campaigns = new Map<number, StoredCampaign>();

  const wait = () => new Promise<void>((resolve) => setTimeout(resolve, latencyMs));

  function find(campaignId: number) {
    const campaign = campaigns.get(campaignId);
    if (campaign === undefined) {
      throw plainError('campaign_not_found');
    }
    return campaign;
  }

  function currentDelivery(campaign: StoredCampaign): CampaignDelivery | null {
    if (campaign.approvedAt === null) {
      return null;
    }
    const elapsed = now() - campaign.approvedAt;
    const allFail = campaign.brief.includes('#delivery:failed');
    const delivery = {
      sms: channelProgress(campaign.smsEligible ?? 0, elapsed, allFail),
      email: channelProgress(campaign.emailEligible ?? 0, elapsed, allFail),
    };
    if (delivery.sms.queued === 0 && delivery.email.queued === 0) {
      campaign.status = delivery.sms.sent + delivery.email.sent > 0 ? 'completed' : 'failed';
    }
    return delivery;
  }

  return {
    async getMode() {
      await wait();
      return { llm_mode: 'mock' };
    },

    async createCampaign(brief) {
      await wait();
      if (brief.trim() === '') {
        throw plainError('brief_empty');
      }
      if ([...brief].length > BRIEF_MAX_CHARACTERS) {
        throw plainError('brief_too_long');
      }
      throwForcedError('create', brief);
      const id = campaigns.size + 1;
      campaigns.set(id, {
        id,
        brief,
        status: 'draft',
        rule: null,
        unsupportedCriteria: [],
        matched: null,
        smsEligible: null,
        emailEligible: null,
        content: null,
        createdAt: now(),
        approvedAt: null,
      });
      return { id, status: 'draft' };
    },

    async generateSegment(campaignId) {
      await wait();
      const campaign = find(campaignId);
      requireStatus(campaign, ['draft', 'audience_ready', 'content_ready']);
      throwForcedError('segment', campaign.brief);
      const isEmpty = campaign.brief.includes('#audience:empty');
      const segment = {
        rule: structuredClone(SAMPLE_RULE),
        unsupported_criteria: ['son açılan e-posta'],
        matched: isEmpty ? 0 : 842,
        sms_eligible: isEmpty ? 0 : 611,
        email_eligible: isEmpty ? 0 : 734,
      };
      campaign.status = 'audience_ready';
      campaign.rule = segment.rule;
      campaign.unsupportedCriteria = segment.unsupported_criteria;
      campaign.matched = segment.matched;
      campaign.smsEligible = segment.sms_eligible;
      campaign.emailEligible = segment.email_eligible;
      campaign.content = null;
      return { campaign_id: campaignId, status: 'audience_ready', ...structuredClone(segment) };
    },

    async generateContent(campaignId) {
      await wait();
      const campaign = find(campaignId);
      requireStatus(campaign, ['audience_ready', 'content_ready']);
      throwForcedError('content', campaign.brief);
      campaign.status = 'content_ready';
      campaign.content = structuredClone(SAMPLE_CONTENT);
      return {
        campaign_id: campaignId,
        status: 'content_ready',
        ...structuredClone(SAMPLE_CONTENT),
      };
    },

    async approveCampaign(campaignId) {
      await wait();
      const campaign = find(campaignId);
      requireStatus(campaign, ['content_ready']);
      throwForcedError('approve', campaign.brief);
      if (campaign.smsEligible === 0 && campaign.emailEligible === 0) {
        throw plainError('audience_empty');
      }
      campaign.status = 'sending';
      campaign.approvedAt = now();
      return { campaign_id: campaignId, status: 'sending' };
    },

    async getCampaign(campaignId): Promise<Campaign> {
      await wait();
      const campaign = find(campaignId);
      throwForcedError('get', campaign.brief);
      const delivery = currentDelivery(campaign);
      return {
        id: campaign.id,
        brief: campaign.brief,
        status: campaign.status,
        rule: structuredClone(campaign.rule),
        unsupported_criteria: [...campaign.unsupportedCriteria],
        matched: campaign.matched,
        sms_eligible: campaign.smsEligible,
        email_eligible: campaign.emailEligible,
        content: structuredClone(campaign.content),
        delivery,
      };
    },

    async listRecentCampaigns() {
      await wait();
      return {
        campaigns: [...campaigns.values()]
          .sort((left, right) => right.id - left.id)
          .slice(0, RECENT_CAMPAIGN_LIMIT)
          .map((campaign) => {
            const delivery = currentDelivery(campaign);
            return {
              id: campaign.id,
              brief_start: briefStart(campaign.brief),
              status: campaign.status,
              created_at: new Date(campaign.createdAt).toISOString(),
              delivery,
            };
          }),
      };
    },
  };
}
