import type { SegmentRule } from './api/contract';

// Display only. The backend owns the rule language (backend/internal/segment);
// a rule this file does not fully recognise is shown as raw JSON instead.

export interface RuleCondition {
  kind: 'attribute' | 'event';
  label: string;
  text: string;
}

export interface RuleDescription {
  match: 'all' | 'any';
  conditions: RuleCondition[];
}

const MAX_WITHIN_DAYS = 365;

const EVENT_TEXTS = new Map<unknown, { done: string; notDone: string }>([
  ['add_to_cart', { done: 'sepete ekledi', notDone: 'sepete eklemedi' }],
  ['purchase', { done: 'satın aldı', notDone: 'satın almadı' }],
]);

const listFormat = new Intl.ListFormat('tr-TR', { type: 'disjunction' });

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function hasExactKeys(value: Record<string, unknown>, keys: string[]) {
  return (
    Object.keys(value).length === keys.length && keys.every((key) => Object.hasOwn(value, key))
  );
}

function isTextList(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.length > 0 && value.every((item) => typeof item === 'string')
  );
}

function capitalize(text: string) {
  return text.charAt(0).toLocaleUpperCase('tr-TR') + text.slice(1);
}

function describeCity(condition: Record<string, unknown>): RuleCondition | null {
  const { op, value, values } = condition;
  const isSingle = op === 'eq' || op === 'neq';
  const isList = op === 'in' || op === 'not_in';
  if (condition.attribute !== 'city' || (!isSingle && !isList)) {
    return null;
  }
  const cities = isSingle ? [value] : values;
  if (
    !hasExactKeys(condition, ['attribute', 'op', isSingle ? 'value' : 'values']) ||
    !isTextList(cities)
  ) {
    return null;
  }
  const isExcluded = op === 'neq' || op === 'not_in';
  const text = isExcluded ? `${cities.join(', ')} hariç` : listFormat.format(cities);
  return { kind: 'attribute', label: 'Şehir', text };
}

function describeEvent(condition: Record<string, unknown>): RuleCondition | null {
  const { op, within_days: days } = condition;
  const event = EVENT_TEXTS.get(condition.event);
  if (
    event === undefined ||
    typeof days !== 'number' ||
    !Number.isInteger(days) ||
    days < 1 ||
    days > MAX_WITHIN_DAYS
  ) {
    return null;
  }
  const label = `Son ${days} gün`;
  if (op === 'occurred_without_later') {
    // With the same event twice the rule matches everyone who did it at all
    // (the last occurrence has nothing after it), so the text would mislead.
    const laterEvent = EVENT_TEXTS.get(condition.later_event);
    if (
      laterEvent === undefined ||
      laterEvent === event ||
      !hasExactKeys(condition, ['event', 'op', 'later_event', 'within_days'])
    ) {
      return null;
    }
    const text = capitalize(`${event.done}, sonrasında ${laterEvent.notDone}`);
    return { kind: 'event', label, text };
  }
  if (
    (op !== 'occurred' && op !== 'not_occurred') ||
    !hasExactKeys(condition, ['event', 'op', 'within_days'])
  ) {
    return null;
  }
  return { kind: 'event', label, text: capitalize(op === 'occurred' ? event.done : event.notDone) };
}

function describeCondition(condition: unknown): RuleCondition | null {
  return isRecord(condition) ? (describeCity(condition) ?? describeEvent(condition)) : null;
}

export function describeRule(rule: SegmentRule): RuleDescription | null {
  const match = hasExactKeys(rule, ['all']) ? 'all' : hasExactKeys(rule, ['any']) ? 'any' : null;
  if (match === null) {
    return null;
  }
  const items = rule[match];
  if (!Array.isArray(items) || items.length === 0) {
    return null;
  }
  const conditions = items.map(describeCondition);
  return conditions.every((condition) => condition !== null) ? { match, conditions } : null;
}
