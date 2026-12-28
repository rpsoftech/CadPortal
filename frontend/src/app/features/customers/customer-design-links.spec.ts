import { describe, expect, it } from 'vitest';
import { linkMessage } from './customer-design-links.component';

describe('linkMessage', () => {
  it('greets by name and carries the link', () => {
    expect(linkMessage('https://x/pick/abc', 'Mehta', 'GGJS Surat')).toBe(
      'Hi Mehta, thank you for visiting us at GGJS Surat. Pick the designs you like here and send us your order: https://x/pick/abc',
    );
  });
  it('leaves the name out for a visitor saved without one', () => {
    expect(linkMessage('u', 'Visitor', 'GGJS')).toMatch(/^Hi, thank you/);
  });
});
