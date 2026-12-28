import { describe, expect, it } from 'vitest';
import { ExOrder, WhatsAppMessage } from '../../core/exhibitions-api';
import { unsentReason } from './ex-order.component';

const order = (o: Partial<ExOrder>): ExOrder =>
  ({ status: 'asked', whatsapp_sent_at: null, messages: [], ...o }) as ExOrder;
const msg = (m: Partial<WhatsAppMessage>): WhatsAppMessage =>
  ({ kind: 'order', status: 'failed', error: '', ...m }) as WhatsAppMessage;

describe('unsentReason', () => {
  it('says nothing once the slip was sent, or for a dropped order', () => {
    expect(unsentReason(order({ whatsapp_sent_at: '2026-12-26T04:00:00Z' }), true)).toBe('');
    expect(unsentReason(order({ status: 'dropped' }), true)).toBe('');
    // A visitor's request is not confirmed yet, so there is no slip to send.
    expect(unsentReason(order({ status: 'requested' }), true)).toBe('');
    expect(unsentReason(null, true)).toBe('');
  });
  it('points to the button when the slip has not gone', () => {
    expect(unsentReason(order({}), true)).toBe('Use Send on WhatsApp to send it.');
  });
  it('names the last failed try', () => {
    const o = order({
      messages: [msg({ error: 'old reason' }), msg({ error: 'number not on WhatsApp' })],
    });
    expect(unsentReason(o, true)).toBe(
      'The last try failed: number not on WhatsApp. Use Send on WhatsApp to send it.',
    );
  });
  it('says when WhatsApp sending is not set up', () => {
    expect(unsentReason(order({}), false)).toContain('not set up');
  });
});
