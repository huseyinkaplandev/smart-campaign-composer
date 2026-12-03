import { describe, expect, it } from 'vitest';
import { describeRule } from './segment-rule';

describe('describeRule', () => {
  it('describes every known condition', () => {
    expect(
      describeRule({
        all: [
          { attribute: 'city', op: 'eq', value: 'İzmir' },
          { attribute: 'city', op: 'neq', value: 'Bursa' },
          { attribute: 'city', op: 'in', values: ['İstanbul', 'Ankara', 'Bursa'] },
          { attribute: 'city', op: 'not_in', values: ['Adana'] },
          { event: 'add_to_cart', op: 'occurred', within_days: 7 },
          { event: 'purchase', op: 'not_occurred', within_days: 90 },
          {
            event: 'add_to_cart',
            op: 'occurred_without_later',
            later_event: 'purchase',
            within_days: 30,
          },
        ],
      })
    ).toEqual({
      match: 'all',
      conditions: [
        { kind: 'attribute', label: 'Şehir', text: 'İzmir' },
        { kind: 'attribute', label: 'Şehir', text: 'Bursa hariç' },
        { kind: 'attribute', label: 'Şehir', text: 'İstanbul, Ankara veya Bursa' },
        { kind: 'attribute', label: 'Şehir', text: 'Adana hariç' },
        { kind: 'event', label: 'Son 7 gün', text: 'Sepete ekledi' },
        { kind: 'event', label: 'Son 90 gün', text: 'Satın almadı' },
        { kind: 'event', label: 'Son 30 gün', text: 'Sepete ekledi, sonrasında satın almadı' },
      ],
    });
  });

  it('falls back on anything it does not know, nested groups included', () => {
    const known = { attribute: 'city', op: 'eq', value: 'İzmir' };
    const unknownRules = [
      {},
      { all: [] },
      { all: 'city' },
      { all: [known], any: [known] },
      { not: [known] },
      { all: [known, { any: [known] }] },
      { all: [known, null] },
      { all: [[known]] },
      { all: [{ ...known, extra: 1 }] },
      { all: [{ attribute: 'age', op: 'eq', value: '30' }] },
      { all: [{ attribute: 'city', op: 'contains', value: 'İz' }] },
      { all: [{ attribute: 'city', op: 'in', value: 'İzmir' }] },
      { all: [{ attribute: 'city', op: 'in', values: [] }] },
      { all: [{ attribute: 'city', op: 'in', values: ['İzmir', 3] }] },
      { all: [{ event: 'page_view', op: 'occurred', within_days: 7 }] },
      { all: [{ event: 'constructor', op: 'occurred', within_days: 7 }] },
      { all: [{ event: 'purchase', op: 'occurred' }] },
      { all: [{ event: 'purchase', op: 'occurred', within_days: 1.5 }] },
      { all: [{ event: 'purchase', op: 'occurred', within_days: 366 }] },
      { all: [{ event: 'add_to_cart', op: 'occurred_without_later', within_days: 7 }] },
      {
        all: [
          {
            event: 'purchase',
            op: 'occurred_without_later',
            later_event: 'purchase',
            within_days: 7,
          },
        ],
      },
    ];
    for (const rule of unknownRules) {
      expect(describeRule(rule), JSON.stringify(rule)).toBeNull();
    }
  });
});
