import { describe, expect, it } from 'vitest';
import { ApiError, TransportError } from './api/contract';
import type { ApiErrorBody } from './api/contract';
import { describeFailure, describeIssue } from './failure';

const issues = [{ path: '$.sms.body', code: 'too_long', message: 'too long' }];

const cases: [number, ApiErrorBody, string][] = [
  [400, { error: 'invalid_body' }, 'input'],
  [400, { error: 'unknown_mock_scenario' }, 'input'],
  [422, { error: 'brief_empty' }, 'input'],
  [422, { error: 'brief_too_long' }, 'input'],
  [422, { error: 'brief_invalid' }, 'input'],
  [422, { error: 'recipient_overflow', overflow_count: 4 }, 'input'],
  [422, { error: 'audience_empty' }, 'input'],
  [
    422,
    { error: 'brief_needs_criteria', reason: 'too_vague', unsupported_criteria: [] },
    'criteria',
  ],
  [422, { error: 'segment_invalid', errors: issues }, 'model'],
  [422, { error: 'content_invalid', errors: issues }, 'model'],
  [502, { error: 'llm_refusal' }, 'model'],
  [502, { error: 'llm_max_tokens' }, 'model'],
  [502, { error: 'llm_unavailable' }, 'model'],
  [504, { error: 'timeout' }, 'model'],
  [500, { error: 'internal_error' }, 'model'],
  [409, { error: 'campaign_status_conflict' }, 'conflict'],
  [404, { error: 'campaign_not_found' }, 'conflict'],
];

describe('describeFailure', () => {
  it.each(cases)('%i %o is shown as %s', (status, body, kind) => {
    expect(describeFailure(new ApiError(status, body)).kind).toBe(kind);
  });

  it('keeps validation issues and unsupported criteria', () => {
    expect(
      describeFailure(new ApiError(422, { error: 'content_invalid', errors: issues })).issues
    ).toEqual(issues);
    const criteria = describeFailure(
      new ApiError(422, {
        error: 'brief_needs_criteria',
        reason: 'everyone',
        unsupported_criteria: ['yaş'],
      })
    );
    expect(criteria.unsupportedCriteria).toEqual(['yaş']);
    expect(criteria.message).toContain('herkesi');
  });

  it('shows how many recipients overflow', () => {
    const failure = describeFailure(
      new ApiError(422, { error: 'recipient_overflow', overflow_count: 4 })
    );
    expect(failure.message).toContain('4 alıcıda');
    expect(failure.resolution).toBe('regenerate-content');
  });

  it.each(['timeout', 'network', 'unexpected_response'] as const)(
    'offers a retry and marks the outcome unknown for transport %s',
    (reason) => {
      const failure = describeFailure(new TransportError(reason));
      expect(failure).toMatchObject({ kind: 'model', resolution: 'retry', isOutcomeUnknown: true });
    }
  );

  it.each([502, 504])('shows a timeout as a timeout with status %i', (status) => {
    const failure = describeFailure(new ApiError(status, { error: 'timeout' }));
    expect(failure.title).toContain('zaman aşımına uğradı');
    expect(failure).toMatchObject({ resolution: 'retry', isOutcomeUnknown: true });
  });

  it('asks for a shorter brief when the body is not accepted', () => {
    const failure = describeFailure(new ApiError(400, { error: 'invalid_body' }));
    expect(failure.message).toContain('çok büyük');
    expect(failure.message).toContain('kısaltıp');
  });

  it('does not hide programming errors', () => {
    expect(() => describeFailure(new RangeError('bug'))).toThrow('bug');
  });
});

const ISSUE_CODES = [
  'duplicate_key',
  'empty',
  'empty_group',
  'invalid_character',
  'invalid_json',
  'invalid_type',
  'invalid_utf8',
  'invalid_value',
  'missing_key',
  'negation_missing',
  'out_of_range',
  'outcome_mismatch',
  'root_not_group',
  'too_deep',
  'too_large',
  'too_long',
  'too_many_conditions',
  'too_many_values',
  'trailing_data',
  'unfilled_placeholder',
  'unknown_attribute',
  'unknown_city',
  'unknown_event',
  'unknown_key',
  'unknown_link',
  'unknown_node',
  'unknown_operator',
  'unknown_variable',
];

describe('describeIssue', () => {
  it('has its own text for every code of the contract', () => {
    const texts = ISSUE_CODES.map(describeIssue);
    expect(new Set(texts).size).toBe(ISSUE_CODES.length);
    expect(texts).not.toContain(describeIssue('not_in_the_contract'));
    expect(texts.filter((text) => ISSUE_CODES.includes(text))).toEqual([]);
  });

  it.each(['not_in_the_contract', 'constructor', 'toString'])('has a fallback for %s', (code) => {
    expect(describeIssue(code)).toBe('Değer kabul edilmedi.');
  });
});
