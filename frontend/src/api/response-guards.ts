// Runtime checks of docs/api-contract.md, so a response that drifts from the
// contract becomes an error state instead of a broken page.
import type {
  ApiErrorBody,
  ApproveResponse,
  Campaign,
  CampaignStatus,
  ContentResponse,
  CreateCampaignResponse,
  ModeResponse,
  RecentCampaignsResponse,
  SegmentResponse,
} from './contract';

type JsonObject = Record<string, unknown>;

const STATUSES: readonly CampaignStatus[] = [
  'draft',
  'audience_ready',
  'content_ready',
  'sending',
  'completed',
  'failed',
];

function isObject(value: unknown): value is JsonObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isNumber(value: unknown) {
  return typeof value === 'number';
}

function isString(value: unknown) {
  return typeof value === 'string';
}

function isArrayOf(value: unknown, isItem: (item: unknown) => boolean) {
  return Array.isArray(value) && value.every(isItem);
}

function isNullOr(value: unknown, isValue: (value: unknown) => boolean) {
  return value === null || isValue(value);
}

function isIssue(value: unknown) {
  return (
    isObject(value) && isString(value.path) && isString(value.code) && isString(value.message)
  );
}

function isContent(value: unknown) {
  return (
    isObject(value) &&
    isObject(value.sms) &&
    isString(value.sms.body) &&
    isObject(value.email) &&
    isString(value.email.subject) &&
    isString(value.email.preheader) &&
    isString(value.email.body)
  );
}

function isChannelDelivery(value: unknown) {
  return (
    isObject(value) &&
    isNumber(value.total) &&
    isNumber(value.queued) &&
    isNumber(value.sent) &&
    isNumber(value.failed)
  );
}

function isDelivery(value: unknown) {
  return isObject(value) && isChannelDelivery(value.sms) && isChannelDelivery(value.email);
}

export function isModeResponse(value: unknown): value is ModeResponse {
  return isObject(value) && (value.llm_mode === 'mock' || value.llm_mode === 'claude');
}

export function isCreateCampaignResponse(value: unknown): value is CreateCampaignResponse {
  return isObject(value) && isNumber(value.id) && value.status === 'draft';
}

export function isSegmentResponse(value: unknown): value is SegmentResponse {
  return (
    isObject(value) &&
    isNumber(value.campaign_id) &&
    value.status === 'audience_ready' &&
    isObject(value.rule) &&
    isArrayOf(value.unsupported_criteria, isString) &&
    isNumber(value.matched) &&
    isNumber(value.sms_eligible) &&
    isNumber(value.email_eligible)
  );
}

export function isContentResponse(value: unknown): value is ContentResponse {
  return (
    isObject(value) &&
    isNumber(value.campaign_id) &&
    value.status === 'content_ready' &&
    isContent(value)
  );
}

export function isApproveResponse(value: unknown): value is ApproveResponse {
  return isObject(value) && isNumber(value.campaign_id) && value.status === 'sending';
}

export function isCampaign(value: unknown): value is Campaign {
  return (
    isObject(value) &&
    isNumber(value.id) &&
    isString(value.brief) &&
    STATUSES.some((status) => status === value.status) &&
    isNullOr(value.rule, isObject) &&
    isArrayOf(value.unsupported_criteria, isString) &&
    isNullOr(value.matched, isNumber) &&
    isNullOr(value.sms_eligible, isNumber) &&
    isNullOr(value.email_eligible, isNumber) &&
    isNullOr(value.content, isContent) &&
    isNullOr(value.delivery, isDelivery)
  );
}

function isRecentCampaign(value: unknown) {
  return (
    isObject(value) &&
    isNumber(value.id) &&
    isString(value.brief_start) &&
    STATUSES.some((status) => status === value.status) &&
    isString(value.created_at) &&
    isNullOr(value.delivery, isDelivery)
  );
}

export function isRecentCampaignsResponse(value: unknown): value is RecentCampaignsResponse {
  return isObject(value) && isArrayOf(value.campaigns, isRecentCampaign);
}

export function isErrorBody(value: unknown): value is ApiErrorBody {
  if (!isObject(value) || !isString(value.error)) {
    return false;
  }
  switch (value.error) {
    case 'segment_invalid':
    case 'content_invalid':
      return isArrayOf(value.errors, isIssue);
    case 'brief_needs_criteria':
      return (
        (value.reason === 'too_vague' || value.reason === 'everyone') &&
        isArrayOf(value.unsupported_criteria, isString)
      );
    case 'recipient_overflow':
      return isNumber(value.overflow_count);
    default:
      return true;
  }
}
