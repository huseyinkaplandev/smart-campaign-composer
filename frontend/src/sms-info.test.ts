import { describe, expect, it } from 'vitest';
import { describeSms } from './sms-info';

describe('describeSms', () => {
  it('counts a plain text as GSM-7', () => {
    expect(describeSms('a'.repeat(160))).toEqual({
      characters: 160,
      encoding: 'GSM-7',
      segments: 1,
    });
    expect(describeSms('a'.repeat(161)).segments).toBe(2);
  });

  it('counts extension characters as two septets', () => {
    expect(describeSms('€'.repeat(81))).toEqual({
      characters: 81,
      encoding: 'GSM-7',
      segments: 2,
    });
  });

  it('switches to UCS-2 for Turkish letters outside GSM-7', () => {
    expect(describeSms('ş'.repeat(70))).toEqual({
      characters: 70,
      encoding: 'UCS-2',
      segments: 1,
    });
    expect(describeSms('ş'.repeat(71)).segments).toBe(2);
    expect(describeSms('öüÖÜÇ').encoding).toBe('GSM-7');
    expect(describeSms('ç').encoding).toBe('UCS-2');
  });
});
