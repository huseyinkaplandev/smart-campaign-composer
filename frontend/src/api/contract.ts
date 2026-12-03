// Types of docs/api-contract.md. Change the two together.

export type CampaignStatus =
  | 'draft'
  | 'audience_ready'
  | 'content_ready'
  | 'sending'
  | 'completed'
  | 'failed';

export type SegmentRule = Record<string, unknown>;

export interface SmsContent {
  body: string;
}

export interface EmailContent {
  subject: string;
  preheader: string;
  body: string;
}

export interface CampaignContent {
  sms: SmsContent;
  email: EmailContent;
}

export interface ChannelDelivery {
  total: number;
  queued: number;
  sent: number;
  failed: number;
}

export interface CampaignDelivery {
  sms: ChannelDelivery;
  email: ChannelDelivery;
}

export interface CreateCampaignResponse {
  id: number;
  status: 'draft';
}

export interface SegmentResponse {
  campaign_id: number;
  status: 'audience_ready';
  rule: SegmentRule;
  unsupported_criteria: string[];
  matched: number;
  sms_eligible: number;
  email_eligible: number;
}

export interface ContentResponse extends CampaignContent {
  campaign_id: number;
  status: 'content_ready';
}

export interface ApproveResponse {
  campaign_id: number;
  status: 'sending';
}

export interface Campaign {
  id: number;
  brief: string;
  status: CampaignStatus;
  rule: SegmentRule | null;
  unsupported_criteria: string[];
  matched: number | null;
  sms_eligible: number | null;
  email_eligible: number | null;
  content: CampaignContent | null;
  delivery: CampaignDelivery | null;
}

export interface RecentCampaign {
  id: number;
  brief_start: string;
  status: CampaignStatus;
  created_at: string;
  delivery: CampaignDelivery | null;
}

export interface RecentCampaignsResponse {
  campaigns: RecentCampaign[];
}

export interface ValidationIssue {
  path: string;
  code: string;
  message: string;
}

export type PlainErrorCode =
  | 'invalid_body'
  | 'unknown_mock_scenario'
  | 'campaign_not_found'
  | 'internal_error'
  | 'brief_empty'
  | 'brief_too_long'
  | 'brief_invalid'
  | 'campaign_status_conflict'
  | 'llm_refusal'
  | 'llm_max_tokens'
  | 'llm_unavailable'
  | 'timeout'
  | 'audience_empty';

export type ApiErrorBody =
  | { error: PlainErrorCode }
  | { error: 'segment_invalid'; errors: ValidationIssue[] }
  | { error: 'content_invalid'; errors: ValidationIssue[] }
  | {
      error: 'brief_needs_criteria';
      reason: 'too_vague' | 'everyone';
      unsupported_criteria: string[];
    }
  | { error: 'recipient_overflow'; overflow_count: number };

export const BRIEF_MAX_CHARACTERS = 2000;
export const BRIEF_START_CHARACTERS = 80;
export const RECENT_CAMPAIGN_LIMIT = 20;
export const POLL_INTERVAL_MS = 2000;

export type LlmMode = 'mock' | 'claude';

export interface ModeResponse {
  llm_mode: LlmMode;
}

export interface CampaignApi {
  getMode(): Promise<ModeResponse>;
  createCampaign(brief: string): Promise<CreateCampaignResponse>;
  generateSegment(campaignId: number): Promise<SegmentResponse>;
  generateContent(campaignId: number): Promise<ContentResponse>;
  approveCampaign(campaignId: number): Promise<ApproveResponse>;
  getCampaign(campaignId: number): Promise<Campaign>;
  listRecentCampaigns(): Promise<RecentCampaignsResponse>;
}

// An error response that follows the contract.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: ApiErrorBody
  ) {
    super(body.error);
    this.name = 'ApiError';
  }
}

// No usable response: the outcome on the server is unknown.
export class TransportError extends Error {
  constructor(readonly reason: 'timeout' | 'network' | 'unexpected_response') {
    super(reason);
    this.name = 'TransportError';
  }
}
