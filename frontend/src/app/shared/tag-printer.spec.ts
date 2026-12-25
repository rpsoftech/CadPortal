import { describe, expect, it } from 'vitest';
import {
  cleanTagPrinter,
  DEFAULT_TAG_PRINTER,
  loadTagPrinter,
  saveTagPrinter,
  TAG_PRINTER_KEY,
  tagFileName,
} from './tag-printer';

const memory = () => {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
  };
};

describe('tag printer setup', () => {
  it('starts with picture output and no shift', () => {
    expect(loadTagPrinter(memory())).toEqual(DEFAULT_TAG_PRINTER);
    expect(DEFAULT_TAG_PRINTER.output).toBe('image');
  });

  it('keeps what was saved on this computer', () => {
    const s = memory();
    saveTagPrinter({ output: 'png', shift_x_mm: -3.5, shift_y_mm: 1, flip: true, half_mm: 20 }, s);
    expect(loadTagPrinter(s)).toEqual({
      output: 'png',
      shift_x_mm: -3.5,
      shift_y_mm: 1,
      flip: true,
      half_mm: 20,
    });
  });

  it('keeps shifts and halves within what the server takes', () => {
    expect(
      cleanTagPrinter({ shift_x_mm: 99, shift_y_mm: -99, half_mm: 5, output: 'gif' as never }),
    ).toEqual({ output: 'image', shift_x_mm: 20, shift_y_mm: -20, flip: false, half_mm: 10 });
  });

  it('ignores a broken saved value', () => {
    const s = memory();
    s.setItem(TAG_PRINTER_KEY, '{not json');
    expect(loadTagPrinter(s)).toEqual(DEFAULT_TAG_PRINTER);
  });

  it('names a zip for PNG files', () => {
    expect(tagFileName('item-tags', 'png')).toBe('item-tags.zip');
    expect(tagFileName('item-tags', 'image')).toBe('item-tags.pdf');
  });
});
