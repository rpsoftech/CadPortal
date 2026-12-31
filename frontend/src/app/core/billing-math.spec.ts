import { describe, expect, it } from 'vitest';
import {
  LabourType,
  MathLine,
  computeLine,
  computeTotals,
  formatScaled,
  padPlaces,
  parseScaled,
  trimZeros,
} from './billing-math';

const line = (over: Partial<MathLine> = {}): MathLine => ({
  metal: 'gold',
  pieces: '',
  gross_weight_g: '100',
  net_weight_g: '100',
  touch: '91.6',
  wastage_pct: '3',
  labour_type: 'per_gram',
  labour_value: '',
  ...over,
});

describe('computeLine', () => {
  it.each<[LabourType, string, string, string]>([
    ['per_gram', '', '94.600', '0.00'],
    ['percent', '2', '96.600', '0.00'],
    ['fine', '0.5', '95.100', '0.00'],
    ['per_gram', '50', '94.600', '5000.00'],
    ['fixed', '1500', '94.600', '1500.00'],
  ])('net 100, touch 91.6, wastage 3, %s %s', (labour_type, labour_value, fine_g, labour_rs) => {
    expect(computeLine(line({ labour_type, labour_value }))).toEqual({ fine_g, labour_rs });
  });

  it.each([
    // 0.001 x 50% = 0.0005 g: half goes up
    [{ net_weight_g: '0.001', touch: '50', wastage_pct: '' }, '0.001', '0.00'],
    [{ net_weight_g: '0.001', touch: '49.999', wastage_pct: '' }, '0.000', '0.00'],
    [{ net_weight_g: '0.001', touch: '100', wastage_pct: '' }, '0.001', '0.00'],
    // 0.001 g x Rs 4.99 = Rs 0.00499; x Rs 5 = Rs 0.005
    [{ net_weight_g: '0.001', labour_value: '4.99' }, '0.001', '0.00'],
    [{ net_weight_g: '0.001', labour_value: '5' }, '0.001', '0.01'],
    // 1.005 is not exact in floating point
    [{ net_weight_g: '1.005', touch: '100', wastage_pct: '0', labour_value: '1' }, '1.005', '1.01'],
    // over 100 % is allowed
    [{ touch: '100', wastage_pct: '100' }, '200.000', '0.00'],
  ])('rounds %o', (over, fine_g, labour_rs) => {
    expect(computeLine(line(over))).toEqual({ fine_g, labour_rs });
  });

  it('gives nothing while a number is missing or unreadable', () => {
    expect(computeLine(line({ net_weight_g: '' }))).toBeNull();
    expect(computeLine(line({ touch: '.' }))).toBeNull();
    expect(computeLine(line({ wastage_pct: '-1' }))).toBeNull();
    expect(computeLine(line({ net_weight_g: '1.0001' }))).toBeNull();
    expect(computeLine(line({ labour_type: 'fixed', labour_value: '1.005' }))).toBeNull();
  });
});

describe('computeTotals', () => {
  it('adds the rounded lines, gold and silver apart', () => {
    const half = line({
      net_weight_g: '0.001',
      gross_weight_g: '0.001',
      touch: '50',
      wastage_pct: '',
    });
    expect(computeTotals([half, { ...half, pieces: '2' }])).toEqual({
      gross_weight_g: '0.002',
      net_weight_g: '0.002',
      pieces: 2,
      fine_gold_g: '0.002',
      fine_silver_g: '0.000',
      labour_rs: '0.00',
    });
    const t = computeTotals([
      line({ labour_value: '50' }),
      line({ metal: 'silver', labour_type: 'fixed', labour_value: '1500', pieces: '3' }),
    ]);
    expect(t.fine_gold_g).toBe('94.600');
    expect(t.fine_silver_g).toBe('94.600');
    expect(t.labour_rs).toBe('6500.00');
    expect(t.pieces).toBe(3);
  });
});

describe('decimal strings', () => {
  it('parses and formats without floating point', () => {
    expect(parseScaled(' .5 ', 3)).toBe(500n);
    expect(parseScaled('5.', 3)).toBe(5000n);
    expect(parseScaled('', 3)).toBeNull();
    expect(parseScaled('1e3', 3)).toBeNull();
    expect(formatScaled(5n, 3)).toBe('0.005');
    expect(formatScaled(12n, 0)).toBe('12');
    expect(trimZeros('100.000')).toBe('100');
    expect(trimZeros('91.600')).toBe('91.6');
    expect(trimZeros('100')).toBe('100');
    expect(padPlaces('94.6', 3)).toBe('94.600');
    expect(padPlaces('5000', 2)).toBe('5000.00');
  });
});
