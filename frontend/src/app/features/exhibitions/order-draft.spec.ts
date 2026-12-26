import { beforeEach, describe, expect, it } from 'vitest';
import { Customer } from '../../core/exhibitions-api';
import {
  DRAFT_MAX_AGE_MS,
  draftKey,
  dropDraft,
  hasContent,
  keepDraft,
  readDraft,
} from './order-draft';

const cust = { id: 7, name: 'Shah Jewellers' } as Customer;
const empty = { customer: null, notes: '', sendWhatsApp: true, lines: [] };
const line = { code: 'GANESH-1-1', size: '3 in', pieces: 2, purity: '999' };

describe('order drafts', () => {
  const key = draftKey(3, 12);
  beforeEach(() => localStorage.clear());

  it('keys a draft by staff login and exhibition', () => {
    expect(draftKey(3, 12)).not.toBe(draftKey(4, 12));
    expect(draftKey(3, 12)).not.toBe(draftKey(3, 13));
  });

  it('keeps and reads back a half-done order', () => {
    keepDraft(
      localStorage,
      key,
      { customer: cust, notes: 'call back', sendWhatsApp: false, lines: [line] },
      1_000,
    );
    expect(readDraft(localStorage, key, 2_000)).toEqual({
      savedAt: 1_000,
      customer: cust,
      notes: 'call back',
      sendWhatsApp: false,
      lines: [line],
    });
  });

  it('forgets an empty form instead of keeping it', () => {
    keepDraft(localStorage, key, { ...empty, lines: [line] }, 1_000);
    keepDraft(localStorage, key, { ...empty, lines: [{ ...line, code: ' ' }] }, 2_000);
    expect(localStorage.getItem(key)).toBeNull();
    expect(hasContent({ ...empty, notes: 'x' })).toBe(true);
    expect(hasContent(empty)).toBe(false);
  });

  it('drops a draft older than a day', () => {
    keepDraft(localStorage, key, { ...empty, customer: cust }, 1_000);
    expect(readDraft(localStorage, key, 1_000 + DRAFT_MAX_AGE_MS)).toBeNull();
    expect(localStorage.getItem(key)).toBeNull();
  });

  it('drops a draft it cannot read', () => {
    localStorage.setItem(key, '{not json');
    expect(readDraft(localStorage, key, 1_000)).toBeNull();
    expect(localStorage.getItem(key)).toBeNull();
  });

  it('cleans up odd values', () => {
    localStorage.setItem(
      key,
      JSON.stringify({ savedAt: 1, customer: null, notes: '', lines: [{ code: 'A', pieces: -3 }] }),
    );
    expect(readDraft(localStorage, key, 2)?.lines).toEqual([
      { code: 'A', size: '', pieces: 1, purity: '' },
    ]);
    expect(readDraft(localStorage, key, 2)?.sendWhatsApp).toBe(true);
  });

  it('forgets a saved order', () => {
    keepDraft(localStorage, key, { ...empty, customer: cust }, 1_000);
    dropDraft(localStorage, key);
    expect(readDraft(localStorage, key, 2_000)).toBeNull();
  });
});
