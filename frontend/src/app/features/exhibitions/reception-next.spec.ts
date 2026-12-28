import { describe, expect, it } from 'vitest';
import { CustomerDialogResult } from './customer-dialog.component';
import { receptionNext } from './reception-next';

const base = { id: 7, name: 'Mehta Jewellers' } as CustomerDialogResult;

describe('receptionNext', () => {
  it('sends a new visitor without a card to their page for the card photo', () => {
    const n = receptionNext({ ...base, visit_exhibition_id: 3, card_photo_key: '' });
    expect(n.commands).toEqual(['/customers', 7]);
    expect(n.queryParams).toEqual({ visitorsOf: 3 });
    expect(n.message).toContain('visiting card');
  });

  it("lands on today's visitor list when the card is already saved", () => {
    const n = receptionNext({
      ...base,
      existing: true,
      visit_exhibition_id: 3,
      card_photo_key: 'k',
      visit_already: true,
    });
    expect(n.commands).toEqual(['/exhibitions', 3]);
    expect(n.queryParams).toEqual({ tab: 'visitors' });
    expect(n.message).toBe('Mehta Jewellers was already marked as a visitor');
  });

  it('opens the customer page when no exhibition was ticked', () => {
    const n = receptionNext({ ...base });
    expect(n.commands).toEqual(['/customers', 7]);
    expect(n.queryParams).toBeUndefined();
  });
});
