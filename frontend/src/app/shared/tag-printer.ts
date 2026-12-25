import { TagOutput } from '../core/exhibitions-api';

/** How this computer's label printer needs tags, kept in the browser so each computer keeps its own. */
export interface TagPrinterSetup {
  output: TagOutput;
  shift_x_mm: number;
  shift_y_mm: number;
  flip: boolean;
  half_mm: number;
}

export const TAG_PRINTER_KEY = 'cadportal.tagPrinter';

export const DEFAULT_TAG_PRINTER: TagPrinterSetup = {
  output: 'image',
  shift_x_mm: 0,
  shift_y_mm: 0,
  flip: false,
  half_mm: 27.7,
};

const clamp = (v: unknown, lo: number, hi: number, def: number): number => {
  const n = Number(v);
  return Number.isFinite(n) ? Math.min(hi, Math.max(lo, n)) : def;
};

/** Cleans a saved or typed setup: shifts within 20 mm, halves 10 to 60 mm, a known output. */
export function cleanTagPrinter(v: Partial<TagPrinterSetup> | null | undefined): TagPrinterSetup {
  const d = DEFAULT_TAG_PRINTER;
  const out = v?.output;
  return {
    output: out === 'pdf' || out === 'image' || out === 'png' ? out : d.output,
    shift_x_mm: clamp(v?.shift_x_mm, -20, 20, 0),
    shift_y_mm: clamp(v?.shift_y_mm, -20, 20, 0),
    flip: v?.flip === true,
    half_mm: clamp(v?.half_mm, 10, 60, d.half_mm),
  };
}

export function loadTagPrinter(
  store: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage,
): TagPrinterSetup {
  try {
    const raw = store?.getItem(TAG_PRINTER_KEY);
    return cleanTagPrinter(raw ? JSON.parse(raw) : null);
  } catch {
    return { ...DEFAULT_TAG_PRINTER };
  }
}

export function saveTagPrinter(
  v: TagPrinterSetup,
  store: Pick<Storage, 'setItem'> | undefined = globalThis.localStorage,
): void {
  try {
    store?.setItem(TAG_PRINTER_KEY, JSON.stringify(cleanTagPrinter(v)));
  } catch {
    // Private windows can refuse storage; the setup then lasts for this visit only.
  }
}

/** The file name a print downloads as. */
export function tagFileName(base: string, output: TagOutput): string {
  return base + (output === 'png' ? '.zip' : '.pdf');
}
