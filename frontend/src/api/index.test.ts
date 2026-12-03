import { describe, expect, it } from 'vitest';
import { readApiMode } from './index';

describe('readApiMode', () => {
  it('uses the mock in development and the real API in production by default', () => {
    expect(readApiMode(undefined, false)).toBe('mock');
    expect(readApiMode('', false)).toBe('mock');
    expect(readApiMode(undefined, true)).toBe('http');
    expect(readApiMode('', true)).toBe('http');
  });

  it('follows the variable in both', () => {
    for (const isProduction of [true, false]) {
      expect(readApiMode('mock', isProduction)).toBe('mock');
      expect(readApiMode('http', isProduction)).toBe('http');
    }
  });

  it('refuses an unknown mode', () => {
    expect(() => readApiMode('real', false)).toThrow('VITE_API_MODE');
  });
});
