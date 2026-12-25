import { describe, expect, it } from 'vitest';
import { MANUAL_CODE_RE, nextDesignCode } from './new-design-dialog.component';

describe('nextDesignCode', () => {
  it.each([
    ['LR', 0, 'LR0001'],
    ['LR', 6, 'LR0007'],
    ['PS', 41, 'PS0042'],
    ['LR', 9999, 'LR10000'], // grows rather than truncating, like the server
  ])('%s after %i is %s', (prefix, last, want) => {
    expect(nextDesignCode(prefix, last)).toBe(want);
  });
});

describe('MANUAL_CODE_RE (same rule as the server)', () => {
  it.each(['Lakshmiji-1-1', 'GANESH_2_3', 'LR0001', 'Ab'])('accepts %s', (code) => {
    expect(MANUAL_CODE_RE.test(code)).toBe(true);
  });
  it.each([
    'Lakshmi ji-1-1',
    '-Lakshmiji',
    'Lakshmiji--1',
    'Lakshmiji-1-V1',
    'lakshmiji-v2',
    'a',
    'a'.repeat(41),
    'Ganesh/1',
    'Ganesh.1',
  ])('refuses %s', (code) => {
    expect(MANUAL_CODE_RE.test(code)).toBe(false);
  });
});
