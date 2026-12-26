import { describe, expect, it } from 'vitest';
import { scanTarget } from './ex-order.component';

describe('scanTarget', () => {
  it('adds a piece to the line that already has the design', () => {
    expect(scanTarget(['LR0001', 'LR0002', ''], 'lr0002 ')).toEqual({ index: 1, existing: true });
  });
  it('fills the first empty line with a new design', () => {
    expect(scanTarget(['LR0001', '', ''], 'LR0003')).toEqual({ index: 1, existing: false });
  });
  it('asks for a new line when every line is filled', () => {
    expect(scanTarget(['LR0001'], 'LR0003')).toEqual({ index: -1, existing: false });
  });
});
