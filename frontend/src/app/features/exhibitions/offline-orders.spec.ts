import { describe, expect, it } from 'vitest';
import {
  PendingOrder,
  isOffline,
  keepDesigns,
  newRef,
  pendingKey,
  readDesigns,
  readPending,
  searchDesigns,
  unknownCodes,
  writePending,
} from './offline-orders';

class MemStore implements Storage {
  private m = new Map<string, string>();
  full = false;
  get length() {
    return this.m.size;
  }
  clear() {
    this.m.clear();
  }
  getItem(k: string) {
    return this.m.get(k) ?? null;
  }
  key(i: number) {
    return [...this.m.keys()][i] ?? null;
  }
  removeItem(k: string) {
    this.m.delete(k);
  }
  setItem(k: string, v: string) {
    if (this.full) throw new Error('QuotaExceededError');
    this.m.set(k, v);
  }
}

const designs = [
  { code: 'Ganesh-1-1', name: 'Ganesh', size: '5 inch', locked_alloy: '' },
  { code: 'Lakshmi-1-1', name: 'Lakshmi', size: '', locked_alloy: '999' },
  { code: 'Ganesh-1-10', name: 'Ganesh big', size: '', locked_alloy: '' },
];

const order = (ref: string): PendingOrder => ({
  ref,
  exhibitionId: 3,
  savedAt: 1,
  customer: null,
  newCustomer: { name: 'Mehta', country_code: '91', mobile: '9876543210' },
  notes: '',
  sendWhatsApp: true,
  lines: [{ design_code: 'Ganesh-1-1', pieces: 2, purity: '999' }],
  error: '',
});

describe('offline orders on the phone', () => {
  it('makes references the server takes', () => {
    const r = newRef(1_798_000_000_000, () => 0.5);
    expect(r).toMatch(/^[A-Za-z0-9-]{8,64}$/);
    expect(newRef()).not.toBe(newRef());
  });

  it('keeps waiting orders per staff login and says when the phone is full', () => {
    const s = new MemStore();
    expect(writePending(s, pendingKey(1), [order('ph-a'), order('ph-b')])).toBe(true);
    expect(readPending(s, pendingKey(1)).map((o) => o.ref)).toEqual(['ph-a', 'ph-b']);
    expect(readPending(s, pendingKey(2))).toEqual([]);
    s.full = true;
    expect(writePending(s, pendingKey(1), [order('ph-c')])).toBe(false);
    expect(readPending(s, pendingKey(1)).length).toBe(2);
    s.full = false;
    writePending(s, pendingKey(1), []);
    expect(s.getItem(pendingKey(1))).toBeNull();
  });

  it('searches the phone copy of the designs: exact code first', () => {
    const s = new MemStore();
    keepDesigns(s, designs, 5);
    const copy = readDesigns(s)!;
    expect(copy.at).toBe(5);
    expect(searchDesigns(copy.designs, 'ganesh-1-1').map((d) => d.code)).toEqual([
      'Ganesh-1-1',
      'Ganesh-1-10',
    ]);
    expect(searchDesigns(copy.designs, 'laksh')[0].locked_alloy).toBe('999');
    expect(searchDesigns(copy.designs, 'g')).toEqual([]);
    expect(
      unknownCodes(copy.designs, [
        { design_code: 'GANESH-1-1', pieces: 1, purity: '' },
        { design_code: 'Nope-1', pieces: 1, purity: '' },
      ]),
    ).toEqual(['Nope-1']);
  });

  it('tells a missing answer from a refusal', () => {
    expect(isOffline({ status: 0 })).toBe(true);
    expect(isOffline({ status: 503 })).toBe(true);
    expect(isOffline({ status: 400 })).toBe(false);
    expect(isOffline({ status: 409 })).toBe(false);
  });
});
