import { describe, expect, it } from 'vitest';
import { BillingDoc } from '../../core/billing-api';
import { applyDesign, dropDesign, isBlank, lineInput, newLine, sameAsSent } from './billing-line';

const fill = (g: ReturnType<typeof newLine>) =>
  g.patchValue({ item_name: 'Chain', gross_weight_g: '10.5', net_weight_g: '10', touch: '91.6' });

describe('billing line', () => {
  it('is blank until something is typed, and copies only the metal', () => {
    const g = newLine(false, 'silver');
    expect(isBlank(g)).toBe(true);
    expect(g.getRawValue().metal).toBe('silver');
    expect(g.getRawValue().purity).toBe('');
  });

  it('sends plain decimal strings, with 0 for empty wastage and labour', () => {
    const g = newLine(false, 'gold');
    fill(g);
    expect(g.valid).toBe(true);
    expect(lineInput(g)).toMatchObject({
      gross_weight_g: '10.500',
      net_weight_g: '10.000',
      touch: '91.600',
      wastage_pct: '0.000',
      labour_value: '0.00',
      pieces: null,
    });
  });

  it('compares numbers by value: empty is 0, and an unreadable one is never the same', () => {
    const g = newLine(false, 'gold');
    fill(g);
    const sent = { notes: '', lines: [lineInput(g)] };
    const saved = (labour_value: string) =>
      ({ notes: '', lines: [{ ...sent.lines[0], labour_value }] }) as unknown as BillingDoc;
    expect(sameAsSent(saved('0'), sent)).toBe(true);
    expect(sameAsSent(saved(''), sent)).toBe(true);
    expect(sameAsSent(saved('5'), sent)).toBe(false);
    const bad = { notes: '', lines: [{ ...sent.lines[0], labour_value: 'x' }] };
    expect(sameAsSent(saved('x'), bad)).toBe(false);
  });

  it('refuses net over gross, and checks again when gross changes', () => {
    const g = newLine(false, 'gold');
    fill(g);
    g.controls.gross_weight_g.setValue('9');
    expect(g.controls.net_weight_g.errors).toEqual({ msg: 'More than gross' });
    g.controls.gross_weight_g.setValue('10');
    expect(g.controls.net_weight_g.valid).toBe(true);
  });

  it('allows 3 decimals of labour in grams or percent, 2 in rupees', () => {
    const g = newLine(false, 'gold');
    g.controls.labour_value.setValue('0.125');
    expect(g.controls.labour_value.valid).toBe(false);
    g.controls.labour_type.setValue('fine');
    expect(g.controls.labour_value.valid).toBe(true);
  });

  it('needs a category and pieces for opening stock, but not a name', () => {
    const g = newLine(true, 'gold');
    g.patchValue({ gross_weight_g: '5', net_weight_g: '5', touch: '92' });
    expect(g.controls.item_name.valid).toBe(true);
    expect(g.controls.category_id.valid).toBe(false);
    expect(g.controls.pieces.valid).toBe(false);
  });

  it('takes a locked design alloy, and drops the design when typed over', () => {
    const g = newLine(false, 'gold');
    applyDesign(g, {
      code: 'LR0001',
      name: '',
      category_id: 2,
      locked_alloy: '18KR',
      earlier_code: '',
    });
    expect(g.getRawValue()).toMatchObject({
      item_name: 'LR0001',
      design_code: 'LR0001',
      purity: '18KR',
      lock: '18KR',
    });
    dropDesign(g, false);
    expect(g.getRawValue()).toMatchObject({ design_code: '', lock: '', category_id: null });
  });
});
