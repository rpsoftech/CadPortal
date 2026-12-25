import { describe, expect, it } from 'vitest';
import {
  cleanTagPrint,
  DEFAULT_TAG_PRINT,
  loadTagPrint,
  MAX_TAG_METALS,
  parseTagCodes,
  saveTagPrint,
} from './print-tags-dialog.component';

describe('parseTagCodes', () => {
  it('splits on new lines, commas and spaces and drops blanks', () => {
    expect(parseTagCodes(' Lakshmiji-1-1,\nLakshmiji-1-2 ;  Ganesh-2-1\n\n')).toEqual([
      'Lakshmiji-1-1',
      'Lakshmiji-1-2',
      'Ganesh-2-1',
    ]);
    expect(parseTagCodes('   ')).toEqual([]);
  });
});

describe('folding tag settings', () => {
  const memory = () => {
    const m = new Map<string, string>();
    return {
      getItem: (k: string) => m.get(k) ?? null,
      setItem: (k: string, v: string) => void m.set(k, v),
    };
  };
  it('prints up to four weights, two on each half', () => {
    expect(MAX_TAG_METALS).toBe(4);
  });
  it('starts with 27.6 mm halves and the print moved 1.7 mm right', () => {
    expect(loadTagPrint(memory())).toEqual({ fold_mm: 27.6, half2_mm: 27.6, shift_mm: 1.7 });
    expect(DEFAULT_TAG_PRINT.shift_mm).toBe(1.7);
  });
  it('keeps what this computer saved', () => {
    const s = memory();
    saveTagPrint({ fold_mm: 27.2, half2_mm: 27.8, shift_mm: -0.5 }, s);
    expect(loadTagPrint(s)).toEqual({ fold_mm: 27.2, half2_mm: 27.8, shift_mm: -0.5 });
  });
  it('replaces values the server would refuse with the defaults', () => {
    expect(cleanTagPrint({ fold_mm: 5, half2_mm: 'abc', shift_mm: 15 })).toEqual(DEFAULT_TAG_PRINT);
    expect(cleanTagPrint({ shift_mm: 0 }).shift_mm).toBe(0);
  });
});
