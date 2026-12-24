import { describe, expect, it } from 'vitest';
import { MOBILE_PATTERN } from '../features/exhibitions/visit.component';
import { chatLink, exhibitionToday, formatMobile } from './exhibitions-api';

describe('formatMobile', () => {
  it.each([
    ['919876543210', '+91 98765 43210'],
    ['447700900123', '+447700900123'],
    ['', ''],
  ])('%s -> %s', (m, want) => expect(formatMobile(m)).toBe(want));
});

describe('chatLink', () => {
  it('opens the chat with the number', () =>
    expect(chatLink('919876543210')).toBe('https://wa.me/919876543210'));
});

describe('exhibitionToday', () => {
  it('counts the day in India time', () => {
    expect(exhibitionToday(new Date('2026-12-25T18:29:00Z'))).toBe('2026-12-25');
    expect(exhibitionToday(new Date('2026-12-25T18:31:00Z'))).toBe('2026-12-26');
  });
});

describe('MOBILE_PATTERN', () => {
  it.each(['9876543210', '+91 98765 43210', '098765-43210', '00 44 7700 900123'])(
    'accepts %s',
    (m) => expect(MOBILE_PATTERN.test(m)).toBe(true),
  );
  it.each(['12345', 'abc9876543210', ''])('refuses %s', (m) =>
    expect(MOBILE_PATTERN.test(m)).toBe(false),
  );
});
